// Package core holds infrastructure primitives that aren't tied to a
// specific domain (jobs/ business logic lives in jobs/, not here).
//
// Currently:
//   - Scheduler — thin robfig/cron wrapper with named-job tracking.
package core

import (
	"context"
	"sort"
	"time"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap"
)

// JobSnapshot is the JSON-shaped view of one registered job, used by
// /api/v1/system/scheduler for ops diagnostics.
type JobSnapshot struct {
	Name    string    `json:"name"`
	Spec    string    `json:"spec"`
	NextRun time.Time `json:"next_run"`
	PrevRun time.Time `json:"prev_run"`
}

// registeredJob is the internal record we keep alongside cron.EntryID
// so we can recover the human-readable spec on Snapshot() — robfig/cron
// itself doesn't expose the spec string after AddFunc. We also stash
// the function so Run(name) can fire a job on demand (used by the
// warmup_on_start boot path).
type registeredJob struct {
	spec string
	id   cron.EntryID
	fn   func()
}

// Scheduler wraps robfig/cron with named-job tracking and a small
// helper surface (Snapshot, RunNow).
type Scheduler struct {
	cron *cron.Cron
	log  *zap.Logger
	jobs map[string]registeredJob // name -> job metadata
}

// NewScheduler builds a Scheduler. tz is the timezone for cron
// interpretation (Asia/Shanghai in production). log may be nil.
func NewScheduler(tz *time.Location, log *zap.Logger) *Scheduler {
	if log == nil {
		log = zap.NewNop()
	}
	if tz == nil {
		tz = time.UTC
	}
	return &Scheduler{
		cron: cron.New(
			cron.WithSeconds(), // 6-field spec (sec min hour dom mon dow)
			cron.WithLocation(tz),
			cron.WithChain(cron.SkipIfStillRunning(
				cron.VerbosePrintfLogger(zap.NewStdLog(log)),
			)),
		),
		log:  log,
		jobs: make(map[string]registeredJob),
	}
}

// Register adds a named job. spec is a 6-field cron expression.
// Re-registering the same name overwrites the previous entry.
//
// fn runs synchronously inside the cron goroutine. The scheduler's
// global chain skips a tick when the previous invocation is still
// running. Each call is wrapped at the call site with
// jobs.RunWithLogging so failures are recorded.
func (s *Scheduler) Register(name, spec string, fn func()) error {
	id, err := s.cron.AddFunc(spec, fn)
	if err != nil {
		return err
	}
	s.jobs[name] = registeredJob{spec: spec, id: id, fn: fn}
	s.log.Info("job registered",
		zap.String("name", name),
		zap.String("spec", spec),
	)
	return nil
}

// Run fires the registered job once, synchronously, on the calling
// goroutine. Used by warmup_on_start to drain a one-shot pass at boot
// before the cron timer would naturally tick.
//
// Returns false if no job is registered under that name. The function
// itself is responsible for its own job_log write (jobs.RunWithLogging
// does this in our default wiring).
func (s *Scheduler) Run(name string) bool {
	rj, ok := s.jobs[name]
	if !ok || rj.fn == nil {
		return false
	}
	s.log.Info("job fired on demand", zap.String("name", name))
	rj.fn()
	return true
}

// Start begins firing jobs. Non-blocking.
func (s *Scheduler) Start() {
	s.cron.Start()
	s.log.Info("scheduler started", zap.Int("jobs", len(s.jobs)))
}

// Stop blocks until all running jobs complete, then disables future
// triggers. Honors ctx for a max wait; returns ctx.Err() on timeout.
func (s *Scheduler) Stop(ctx context.Context) error {
	stopCtx := s.cron.Stop()
	select {
	case <-stopCtx.Done():
		s.log.Info("scheduler stopped cleanly")
		return nil
	case <-ctx.Done():
		s.log.Warn("scheduler stop timed out", zap.Error(ctx.Err()))
		return ctx.Err()
	}
}

// PrevRun returns the previous successful run time of a registered
// job, or the zero time if the job is unknown or has never fired.
// Reads from the underlying cron.Entry so the source of truth
// stays in robfig/cron.
func (s *Scheduler) PrevRun(name string) time.Time {
	rj, ok := s.jobs[name]
	if !ok {
		return time.Time{}
	}
	return s.cron.Entry(rj.id).Prev
}

// Snapshot returns all registered jobs sorted by name with their next
// and previous run times. Used by /api/v1/system/scheduler.
//
// robfig/cron only populates Entry.Next after Start(); before that,
// Entry.Next is the zero time. We compute Next ourselves via the
// schedule so Snapshot works whether or not the scheduler has been
// started yet.
func (s *Scheduler) Snapshot() []JobSnapshot {
	now := time.Now()
	out := make([]JobSnapshot, 0, len(s.jobs))
	for name, j := range s.jobs {
		entry := s.cron.Entry(j.id)
		next := entry.Next
		if next.IsZero() {
			next = entry.Schedule.Next(now)
		}
		out = append(out, JobSnapshot{
			Name:    name,
			Spec:    j.spec,
			NextRun: next,
			PrevRun: entry.Prev,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// JobNames returns the list of registered job names (sorted).
func (s *Scheduler) JobNames() []string {
	out := make([]string, 0, len(s.jobs))
	for name := range s.jobs {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Unregister removes a job from the cron and the in-memory map.
// No-op if the name is unknown. Used when the DB-driven config
// service (G14.1) wants to flip a job's enabled flag or change its
// spec — it removes the old entry and re-registers fresh.
func (s *Scheduler) Unregister(name string) {
	rj, ok := s.jobs[name]
	if !ok {
		return
	}
	s.cron.Remove(rj.id)
	delete(s.jobs, name)
	s.log.Info("job unregistered", zap.String("name", name))
}

// HasJob reports whether a job is currently registered with the
// underlying cron. Cheap O(1) map lookup.
func (s *Scheduler) HasJob(name string) bool {
	_, ok := s.jobs[name]
	return ok
}

// Entry returns the robfig cron.Entry for a registered job, or nil
// if the name is unknown. Used by the G14.1 SchedulerConfigService
// to read next/prev fire times without re-parsing the spec.
func (s *Scheduler) Entry(name string) *cron.Entry {
	rj, ok := s.jobs[name]
	if !ok {
		return nil
	}
	e := s.cron.Entry(rj.id)
	return &e
}

// RegisterFn is a thin pass-through alias for Register. Kept for
// readability at the call site in initialize/scheduler_manager.go
// (the DB-driven wiring) where the name-to-fn mapping lives.
func (s *Scheduler) RegisterFn(name, spec string, fn func()) error {
	return s.Register(name, spec, fn)
}
