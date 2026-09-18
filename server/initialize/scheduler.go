package initialize

import (
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/core"
	"alphahunter/global"
	"alphahunter/jobs"
	"alphahunter/service"
	"alphahunter/source"
	"alphahunter/source/notify"
)

// InitScheduler builds a *core.Scheduler and registers all jobs.
//
// Phase G14.1 split the boot path into two halves:
//
//  1. The DB-persisted scheduler_jobs table is the source of truth
//     for (name, spec, enabled, description). The yaml's
//     scheduler.jobs[] is now only the **initial seed**: on first
//     boot (empty DB) every enabled yaml job is copied to the DB
//     (5-field specs get auto-promoted to 6-field by prepending
//     "0 " so second=0 — see PromoteCronSpec). The exact legacy
//     quote_sync every-second value is migrated even in a populated
//     table.
//
//  2. After seeding, every DB row is registered with the live
//     cron. Edits via the API (service.SchedulerConfigService)
//     update the DB row AND re-register / unregister the live
//     entry immediately, so behavior tracks the DB without a
//     restart.
//
// Job functions are looked up via jobs.ResolveJobFunc — see
// jobs/dispatch.go for the single source of truth on the
// name -> function mapping.
//
// analysisSvc / notifyMgr / forecastSvc may be nil; jobs that
// require them (daily_analysis, forecast_batch, snapshot_daily)
// skip registration gracefully and log a warning.
func InitScheduler(
	mgr *source.Manager,
	db *gorm.DB,
	analysisSvc *service.AnalysisService,
	notifyMgr *notify.Manager,
	forecastSvc *service.ForecastService,
) *core.Scheduler {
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

	// G14.2: build the distributed lock once for the whole scheduler.
	jobsLock, jobsLockTTL := buildJobLock()

	// Phase G14.1: seed DB from yaml if empty, then register
	// every DB row with the live cron. After this point the
	// admin UI drives the table directly.
	// G22.8: populate PollerTimeouts from pankou_config so
	// operator tuning (depth_*/large_order_* timeouts) reaches
	// the 4 poller closures. 0 fields fall back to the
	// G18.5 hardcoded defaults via resolvedDepthTimeouts /
	// resolvedLargeOrderTimeouts.
	deps := jobs.DispatchDeps{
		Mgr:            mgr,
		DB:             db,
		AnalysisSvc:    analysisSvc,
		NotifyMgr:      notifyMgr,
		ForecastSvc:    forecastSvc,
		MarketFactsSvc: global.AH_MARKET_FACTS_SVC,
		PollerTimeouts: jobs.PankouPollerTimeouts{
			DepthHotTimeout:          global.AH_CONFIG.PankouConfig.DepthHotTimeout,
			DepthColdTimeout:         global.AH_CONFIG.PankouConfig.DepthColdTimeout,
			DepthRequestTimeout:      global.AH_CONFIG.PankouConfig.DepthRequestTimeout,
			LargeOrderHotTimeout:     global.AH_CONFIG.PankouConfig.LargeOrderHotTimeout,
			LargeOrderColdTimeout:    global.AH_CONFIG.PankouConfig.LargeOrderColdTimeout,
			LargeOrderRequestTimeout: global.AH_CONFIG.PankouConfig.LargeOrderRequestTimeout,
		},
	}

	if err := seedSchedulerJobs(db, cfg.Jobs, loc); err != nil {
		global.AH_LOG.Warn("scheduler seed failed; continuing with whatever the DB has",
			zap.Error(err),
		)
	}

	registerAllFromDB(sched, db, deps, jobsLock, jobsLockTTL)

	return sched
}

// buildJobLock constructs the RedisJobLock (G14.2) from config +
// the global Redis client. Returns (nil, 0) when locking is
// disabled or Redis is unavailable.
func buildJobLock() (*jobs.RedisJobLock, time.Duration) {
	cfg := global.AH_CONFIG.Scheduler
	if !cfg.LockEnabled {
		return nil, 0
	}
	if global.AH_REDIS == nil {
		global.AH_LOG.Warn("scheduler.lock_enabled=true but AH_REDIS is nil; jobs run unlocked")
		return nil, 0
	}
	ttl := cfg.LockTTL
	if ttl <= 0 {
		ttl = 1 * time.Hour
		global.AH_LOG.Info("scheduler.lock_ttl not set; defaulting to 1h",
			zap.Duration("lock_ttl", ttl),
		)
	}
	return jobs.NewRedisJobLock(global.AH_REDIS), ttl
}
