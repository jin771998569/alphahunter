package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/core"
	"alphahunter/model"
)

// SchedulerConfigService owns the runtime configuration of the cron
// scheduler. Until G14.1 the only place to edit a job's spec was
// config.yaml; this service promotes scheduler_jobs to the source
// of truth so the admin UI can re-schedule / enable-disable jobs
// without a backend restart.
//
// The architecture has two parts:
//
//  1. Persistence (model.SchedulerJob) — the row, edited by the UI.
//     This service reads + writes that table.
//
//  2. The live core.Scheduler — robfig/cron's in-memory registration.
//     On every CRUD mutation this service re-registers (or unregisters)
//     the live entry so behavior tracks the DB immediately, no restart
//     needed.
//
// The name-to-function mapping is a static dispatch table in
// jobs/dispatch.go; we receive a `resolver` closure (built by the
// init layer with the right deps captured) so we can re-register
// jobs without circular imports (the service can't import jobs
// in a way that brings service.AnalysisService back into jobs).
type SchedulerConfigService struct {
	db       *gorm.DB
	sch      *core.Scheduler
	resolver JobResolver
	log      *zap.Logger
}

// JobResolver returns the runnable for a given job name, or (nil,
// false) if the name is unknown / the job's deps aren't wired.
// Typically built in initialize/scheduler_manager.go by closing
// over the source manager + service deps.
type JobResolver func(name string) (fn func(), ok bool)

// NewSchedulerConfigService wires the service. db is required.
// sch and resolver may be nil — in that case mutations only
// update the DB (the live cron won't reflect changes until the
// next restart). This graceful degradation is important so the
// admin UI still works when scheduler is disabled in config.
func NewSchedulerConfigService(db *gorm.DB, sch *core.Scheduler, resolver JobResolver, log *zap.Logger) *SchedulerConfigService {
	if db == nil {
		panic("service.SchedulerConfigService: db is required")
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &SchedulerConfigService{db: db, sch: sch, resolver: resolver, log: log}
}

// -----------------------------------------------------------------------------
// DTOs
// -----------------------------------------------------------------------------

// SchedulerJobDTO is the wire shape returned by the read APIs.
// Mirrors model.SchedulerJob but flattens CreatedAt/UpdatedAt
// to RFC3339 strings (GORM's default time.Time JSON is RFC3339
// nano — we keep the same convention for API consumers).
type SchedulerJobDTO struct {
	ID          uint64    `json:"id"`
	Name        string    `json:"name"`
	Spec        string    `json:"spec"`
	Enabled     bool      `json:"enabled"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// Live state — populated from the live cron. Falls back to the
	// DB row's value if the cron entry is missing (e.g. scheduler
	// not started yet, or a row that was created via the API while
	// the scheduler is disabled).
	NextRun time.Time `json:"next_run"`
	PrevRun time.Time `json:"prev_run"`
	// Live reflects whether the job is currently registered with
	// the cron. When false the row is persisted but the job won't
	// fire — useful signal for ops dashboards.
	Live bool `json:"live"`
}

// UpdateJobRequest is the body of PUT /api/v1/system/scheduler/:name.
type UpdateJobRequest struct {
	Spec        *string `json:"spec,omitempty"`
	Enabled     *bool   `json:"enabled,omitempty"`
	Description *string `json:"description,omitempty"`
}

// CreateJobRequest is the body of POST /api/v1/system/scheduler.
type CreateJobRequest struct {
	Name        string `json:"name"`
	Spec        string `json:"spec"`
	Enabled     *bool  `json:"enabled,omitempty"`
	Description string `json:"description,omitempty"`
}

// -----------------------------------------------------------------------------
// Read
// -----------------------------------------------------------------------------

// List returns all jobs (enabled + disabled) sorted by name.
func (s *SchedulerConfigService) List(ctx context.Context) ([]SchedulerJobDTO, error) {
	var rows []model.SchedulerJob
	if err := s.db.WithContext(ctx).
		Order("name asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap("SchedulerConfigService:List", err)
	}
	out := make([]SchedulerJobDTO, 0, len(rows))
	for _, r := range rows {
		dto := toDTO(r)
		if s.sch != nil {
			entry := s.sch.Entry(r.Name)
			dto.Live = s.sch.HasJob(r.Name)
			if entry != nil {
				dto.NextRun = entry.Next
				dto.PrevRun = entry.Prev
			}
		}
		out = append(out, dto)
	}
	return out, nil
}

// Get returns one job by name. Returns ErrNotFound if missing.
func (s *SchedulerConfigService) Get(ctx context.Context, name string) (*SchedulerJobDTO, error) {
	var row model.SchedulerJob
	if err := s.db.WithContext(ctx).Where("name = ?", name).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Wrap("SchedulerConfigService:Get:"+name, ErrNotFound)
		}
		return nil, Wrap("SchedulerConfigService:Get", err)
	}
	dto := toDTO(row)
	if s.sch != nil {
		dto.Live = s.sch.HasJob(name)
		entry := s.sch.Entry(name)
		if entry != nil {
			dto.NextRun = entry.Next
			dto.PrevRun = entry.Prev
		}
	}
	return &dto, nil
}

// -----------------------------------------------------------------------------
// Write
// -----------------------------------------------------------------------------

// Create inserts a new job. Fails with ErrBadRequest if the name is
// unknown to the dispatch table (we can't add brand-new job types
// via the API — only the predefined ones registered in
// initialize/scheduler_manager.go).
func (s *SchedulerConfigService) Create(ctx context.Context, req CreateJobRequest) (*SchedulerJobDTO, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, Wrap("SchedulerConfigService:Create:name-empty", ErrBadRequest)
	}
	spec := strings.TrimSpace(req.Spec)
	if err := ValidateCronSpec(spec); err != nil {
		return nil, Wrap(fmt.Sprintf("SchedulerConfigService:Create:bad-spec:%s", spec), ErrBadRequest)
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	// Reject unknown names — without a registered function the
	// job can't run. The resolver is the source of truth for
	// "is this name implementable"; if no resolver is wired
	// (scheduler disabled at boot) we fall through and let the
	// applyToLiveScheduler no-op skip the registration.
	if s.resolver != nil {
		if _, ok := s.resolver(name); !ok {
			return nil, Wrap(
				fmt.Sprintf("SchedulerConfigService:Create:unknown-job:%s", name),
				ErrBadRequest,
			)
		}
	}
	row := model.SchedulerJob{
		Name:        name,
		Spec:        spec,
		Enabled:     enabled,
		Description: req.Description,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, Wrap("SchedulerConfigService:Create", err)
	}
	s.applyToLiveScheduler(&row, enabled)
	return s.Get(ctx, name)
}

// Update changes spec / enabled / description for an existing job.
// nil pointers mean "don't change". Re-registers with the live
// cron immediately so the change takes effect without a restart.
func (s *SchedulerConfigService) Update(ctx context.Context, name string, req UpdateJobRequest) (*SchedulerJobDTO, error) {
	var row model.SchedulerJob
	if err := s.db.WithContext(ctx).Where("name = ?", name).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Wrap("SchedulerConfigService:Update:"+name, ErrNotFound)
		}
		return nil, Wrap("SchedulerConfigService:Update", err)
	}
	if req.Spec != nil {
		spec := strings.TrimSpace(*req.Spec)
		if err := ValidateCronSpec(spec); err != nil {
			return nil, Wrap(fmt.Sprintf("SchedulerConfigService:Update:bad-spec:%s", spec), ErrBadRequest)
		}
		row.Spec = spec
	}
	if req.Enabled != nil {
		row.Enabled = *req.Enabled
	}
	if req.Description != nil {
		row.Description = *req.Description
	}
	if err := s.db.WithContext(ctx).
		Clauses(clause.Returning{}).
		Save(&row).Error; err != nil {
		return nil, Wrap("SchedulerConfigService:Update:save", err)
	}
	s.applyToLiveScheduler(&row, row.Enabled)
	return s.Get(ctx, name)
}

// Delete removes a job from the DB. Also unregisters from the live
// cron so it stops firing immediately. Cannot be undone via API —
// the next boot will re-seed from yaml if the yaml entry is still
// present and the DB is empty (which it won't be — we just deleted
// from it). So this is effectively a hard delete.
func (s *SchedulerConfigService) Delete(ctx context.Context, name string) error {
	res := s.db.WithContext(ctx).Where("name = ?", name).Delete(&model.SchedulerJob{})
	if res.Error != nil {
		return Wrap("SchedulerConfigService:Delete", res.Error)
	}
	if res.RowsAffected == 0 {
		return Wrap("SchedulerConfigService:Delete:"+name, ErrNotFound)
	}
	if s.sch != nil {
		s.sch.Unregister(name)
	}
	return nil
}

// -----------------------------------------------------------------------------
// Helpers
// -----------------------------------------------------------------------------

// applyToLiveScheduler brings the live cron entry in line with the
// DB row. Idempotent:
//   - enabled=true  + not in cron -> register
//   - enabled=false + in cron     -> unregister
//   - enabled=true  + in cron but spec changed -> re-register
//
// The `function` is the only thing we can't recover from the DB —
// we look it up via the resolver closure built at init time.
//
// If the scheduler or resolver isn't wired (nil), this is a no-op;
// the change takes effect on next restart.
func (s *SchedulerConfigService) applyToLiveScheduler(row *model.SchedulerJob, enabled bool) {
	if s.sch == nil {
		return
	}
	if !enabled {
		s.sch.Unregister(row.Name)
		return
	}
	if s.resolver == nil {
		s.log.Warn("applyToLiveScheduler: no resolver wired (scheduler disabled?), skipping",
			zap.String("name", row.Name),
		)
		return
	}
	fn, ok := s.resolver(row.Name)
	if !ok || fn == nil {
		s.log.Warn("applyToLiveScheduler: resolver returned false, skipping",
			zap.String("name", row.Name),
		)
		return
	}
	// Re-register only if spec changed. Snapshot returns the
	// current in-memory spec.
	current := ""
	for _, snap := range s.sch.Snapshot() {
		if snap.Name == row.Name {
			current = snap.Spec
			break
		}
	}
	if current == row.Spec && s.sch.HasJob(row.Name) {
		// No-op: spec unchanged and still registered.
		return
	}
	s.sch.Unregister(row.Name) // safe even if not registered
	if err := s.sch.Register(row.Name, row.Spec, fn); err != nil {
		s.log.Error("applyToLiveScheduler: register failed",
			zap.String("name", row.Name),
			zap.String("spec", row.Spec),
			zap.Error(err),
		)
	}
}

func toDTO(r model.SchedulerJob) SchedulerJobDTO {
	return SchedulerJobDTO{
		ID:          r.ID,
		Name:        r.Name,
		Spec:        r.Spec,
		Enabled:     r.Enabled,
		Description: r.Description,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}

// ValidateCronSpec parses a 6-field cron expression and returns
// an error if it's invalid. Used by both Create and Update to
// fail fast before the DB write.
func ValidateCronSpec(spec string) error {
	if spec == "" {
		return errors.New("spec empty")
	}
	parser := cron.NewParser(cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	_, err := parser.Parse(spec)
	return err
}
