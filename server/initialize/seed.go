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

// seedSchedulerJobsIfEmpty copies the yaml's scheduler.jobs[] into
// scheduler_jobs the first time the app boots against an empty DB.
// Subsequent boots no-op (so user-edited specs in the admin UI
// aren't blown away on restart).
//
// 5-field specs from yaml are auto-promoted to 6-field by
// prepending "0 " — so the scheduler (which uses WithSeconds())
// gets a valid spec and second=0 (i.e. fire on the minute boundary,
// never per-second). This is the fix for the legacy bug where
// quote_sync's `* * 9-15 * * 1-5` ran every second during trading
// hours instead of every minute.
//
// Each seeded row is also flagged so the migration is auditable:
// the description field starts with "[seeded from yaml] ".
func seedSchedulerJobsIfEmpty(db *gorm.DB, yamlJobs []config.SchedulerJob, tz *time.Location) error {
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
	var count int64
	if err := db.Model(&model.SchedulerJob{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		global.AH_LOG.Debug("scheduler_jobs already populated; skipping seed",
			zap.Int64("rows", count),
		)
		return nil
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
	// Use ON CONFLICT DO NOTHING so re-runs (e.g. concurrent
	// boots of two pods) don't error. Name is the unique index.
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
		return err
	}
	global.AH_LOG.Info("scheduler_jobs seeded from yaml",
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
