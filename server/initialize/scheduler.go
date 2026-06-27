package initialize

import (
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/core"
	"alphahunter/global"
	"alphahunter/jobs"
	"alphahunter/source"
)

// InitScheduler builds a *core.Scheduler and registers all enabled
// jobs from config. Returns nil when scheduler is disabled in config.
//
// Each registered job is wrapped in jobs.RunWithLogging so every
// execution (success or failure) writes a job_log row.
func InitScheduler(mgr *source.Manager, db *gorm.DB) *core.Scheduler {
	cfg := global.AH_CONFIG.Scheduler
	if !cfg.Enabled {
		global.AH_LOG.Info("scheduler disabled in config")
		return nil
	}

	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		global.AH_LOG.Warn("invalid scheduler timezone, fallback to UTC",
			zap.String("tz", cfg.Timezone),
			zap.Error(err),
		)
		loc = time.UTC
	}

	sched := core.NewScheduler(loc, global.AH_LOG)

	for _, jobCfg := range cfg.Jobs {
		if !jobCfg.Enabled {
			global.AH_LOG.Info("job disabled, skipping",
				zap.String("name", jobCfg.Name),
			)
			continue
		}

		fn, ok := buildJobFunc(jobCfg.Name, mgr, db)
		if !ok {
			global.AH_LOG.Warn("unknown job name, skipping",
				zap.String("name", jobCfg.Name),
			)
			continue
		}

		if err := sched.Register(jobCfg.Name, jobCfg.Spec, fn); err != nil {
			global.AH_LOG.Error("job registration failed",
				zap.String("name", jobCfg.Name),
				zap.String("spec", jobCfg.Spec),
				zap.Error(err),
			)
		}
	}

	return sched
}

// buildJobFunc returns the runnable for a given job name wrapped in
// RunWithLogging. Returns ok=false if the name is not recognized —
// callers should log a warning and skip.
//
// Add new jobs here.
func buildJobFunc(name string, mgr *source.Manager, db *gorm.DB) (func(), bool) {
	switch name {
	case "stock_list_sync":
		// jobs.StockListSync takes a source.Source (not Manager) so it
		// doesn't know about fallback. We hand it the primary; if the
		// primary's FetchStockList fails permanently, the job's err
		// propagates to job_log as a failure. Future work: pass the
		// Manager and let jobs reuse trySources.
		return jobs.RunWithLogging(db, name,
			jobs.StockListSync(mgr.Primary(), db, global.AH_LOG)), true

	// financial_sync, index_list_sync, industry_sync, kline_sync,
	// quote_sync, model_training_sync — to be added in G4-G6.

	default:
		return nil, false
	}
}

// _ keeps imports anchored in case buildJobFunc grows.
var _ = config.SchedulerJob{}