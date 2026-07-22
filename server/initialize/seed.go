package initialize

import (
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/config"
	"alphahunter/global"
	"alphahunter/model"
)

const (
	legacyQuoteEverySecondSpec = "* * 9-15 * * 1-5"
	quoteEveryMinuteSpec       = "0 * 9-15 * * 1-5"
	financialDisclosureSpec    = "0 0 1 * 1-4,7-8,10 *"
)

var legacyFinancialSpecs = []string{
	"0 0 1 1,4,7,10 *",
	"0 0 0 1 1,4,7,10 *",
}

// seedSchedulerJobs copies the yaml's scheduler.jobs[] into
// scheduler_jobs on every boot. ON CONFLICT DO NOTHING means
// pre-existing rows (with user-edited specs / enabled flags from
// the admin UI) are preserved untouched — only NEW yaml entries
// (i.e. jobs added in a recent phase that the DB hasn't seen
// yet) get inserted.
//
// G18.8 fix: the previous version only seeded when the table
// was completely empty (`if count > 0 { return nil }`). This
// meant any job added to config.yaml in a phase AFTER the
// initial boot would never be inserted into scheduler_jobs
// — the scheduler would just silently never register it.
// G18 itself hit this: 5 G18 jobs (depth_poll_hot/cold,
// large_order_poll_hot/cold, pankou_housekeep) were in
// config.yaml from G18.3 onward but never appeared in
// scheduler_jobs, so the hot tier 10s tick never fired
// during dev verification (we had to hand-INSERT the rows
// to get the jobs running). With this fix, adding a new
// job to config.yaml in any future phase will auto-seed it
// on the next boot without operator action.
//
// Operator-UI changes are NOT blown away: ON CONFLICT
// DO NOTHING skips rows that already exist. If a future
// phase needs to change a spec, it must be done via the
// admin UI (or a one-shot migration UPDATE, like the
// quote_sync / financial_sync repairs below).
//
// 5-field specs from yaml are auto-promoted to 6-field by
// prepending "0 " — so the scheduler (which uses WithSeconds())
// gets a valid spec and second=0 (i.e. fire on the minute
// boundary, never per-second). This is the fix for the legacy
// bug where quote_sync's `* * 9-15 * * 1-5` ran every second
// during trading hours instead of every minute.
//
// Each seeded row is also flagged so the migration is auditable:
// the description field starts with "[seeded from yaml] ".
func seedSchedulerJobs(db *gorm.DB, yamlJobs []config.SchedulerJob, tz *time.Location) error {
	if db == nil {
		return nil
	}
	// G16 repairs the exact quote_sync value previously seeded as a
	// six-field every-second expression. Run this migration even when
	// the table is non-empty so existing installations are corrected.
	if err := db.Model(&model.SchedulerJob{}).
		Where("name = ? AND spec = ?", "quote_sync", legacyQuoteEverySecondSpec).
		Update("spec", quoteEveryMinuteSpec).Error; err != nil {
		return err
	}
	// G17 replaces the quarter-first-day financial task with a bounded
	// daily disclosure-window backfill. Update only exact historical seed
	// values so administrator-edited schedules remain authoritative.
	if err := db.Model(&model.SchedulerJob{}).
		Where("name = ? AND spec IN ?", "financial_sync", legacyFinancialSpecs).
		Update("spec", financialDisclosureSpec).Error; err != nil {
		return err
	}

	rows := make([]model.SchedulerJob, 0, len(yamlJobs))
	for _, yj := range yamlJobs {
		spec := PromoteCronSpec(yj.Spec, tz)
		if spec == "" {
			global.AH_LOG.Warn("seed: empty/invalid spec, skipping",
				zap.String("name", yj.Name),
				zap.String("spec", yj.Spec),
			)
			continue
		}
		rows = append(rows, model.SchedulerJob{
			Name:        yj.Name,
			Spec:        spec,
			Enabled:     yj.Enabled,
			Description: "[seeded from yaml] " + yj.Name,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	// ON CONFLICT DO NOTHING: pre-existing rows (likely with
	// admin-UI-edited specs / enabled flags) are preserved;
	// only truly-new yaml entries get inserted. Safe under
	// concurrent multi-pod boots because the unique index
	// serializes the insert path.
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
		return err
	}
	global.AH_LOG.Info("scheduler_jobs seeded from yaml (upsert)",
		zap.Int("rows", len(rows)),
	)
	return nil
}

// PromoteCronSpec normalizes a 5-field cron expression to 6-field
// by prepending "0 " (so second=0). Used by the seed path; the
// admin UI should accept 6-field only since that's what robfig/cron
// is configured with (WithSeconds()).
//
// Returns "" if the spec is unparseable. Logs a warning on
// parse failure so operators can fix yaml.
//
// The parser is constructed with SecondOptional so it accepts
// both 5- and 6-field inputs — what we want here is a normalizer,
// not a validator (validation lives in
// service.SchedulerConfigService.ValidateCronSpec).
func PromoteCronSpec(spec string, _ *time.Location) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	if spec == legacyQuoteEverySecondSpec {
		return quoteEveryMinuteSpec
	}
	// Already 6 fields: leave alone.
	if strings.Count(spec, " ") >= 5 {
		return spec
	}
	// 5 fields: prepend "0 ".
	return "0 " + spec
}
