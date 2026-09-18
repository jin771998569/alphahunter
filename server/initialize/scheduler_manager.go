package initialize

import (
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/core"
	"alphahunter/global"
	"alphahunter/jobs"
	"alphahunter/service"
	"alphahunter/source"
	"alphahunter/source/notify"
)

// InitSchedulerConfigService builds the SchedulerConfigService that
// powers the DB-driven admin UI (Phase G14.1).
//
// The service needs a JobResolver closure to look up job functions
// (so it can re-register them with the live cron after a spec
// change). We can't import jobs from service/ without creating a
// cycle, so the resolver is built here in the init layer where
// both packages are available.
//
// Parameters:
//   - sched: the live cron scheduler. May be nil (when
//     config.scheduler.enabled=false). The service tolerates nil —
//     CRUD still works against the DB; the change just won't reach
//     the live cron until next boot.
//   - db: required. The service panics if nil (no DB == no admin UI).
//   - mgr / analysisSvc / notifyMgr / forecastSvc: passed through
//     to jobs.DispatchDeps so the resolver can build the runnables
//     for known job names. May be nil — individual jobs that need
//     them skip registration gracefully and the resolver returns
//     (nil, false) for those names.
//
// Returns nil when db is nil so the caller can safely no-op
// (`if svc != nil { ... }`) without checking — matching the pattern
// used by every other AH_*_SVC singleton.
func InitSchedulerConfigService(
	sched *core.Scheduler,
	db *gorm.DB,
	mgr *source.Manager,
	analysisSvc *service.AnalysisService,
	notifyMgr *notify.Manager,
	forecastSvc *service.ForecastService,
	chipSvc *service.ChipService,
) *service.SchedulerConfigService {
	if db == nil {
		global.AH_LOG.Warn("InitSchedulerConfigService: db nil, scheduler admin UI disabled")
		return nil
	}

	deps := jobs.DispatchDeps{
		Mgr:            mgr,
		DB:             db,
		AnalysisSvc:    analysisSvc,
		NotifyMgr:      notifyMgr,
		ForecastSvc:    forecastSvc,
		MarketFactsSvc: global.AH_MARKET_FACTS_SVC,
		ChipSvc:        chipSvc,
		// G22.8: same PollerTimeouts wiring as
		// initialize/scheduler.go — the admin UI's
		// re-registration path needs the operator
		// overrides too.
		PollerTimeouts: jobs.PankouPollerTimeouts{
			DepthHotTimeout:          global.AH_CONFIG.PankouConfig.DepthHotTimeout,
			DepthColdTimeout:         global.AH_CONFIG.PankouConfig.DepthColdTimeout,
			DepthRequestTimeout:      global.AH_CONFIG.PankouConfig.DepthRequestTimeout,
			LargeOrderHotTimeout:     global.AH_CONFIG.PankouConfig.LargeOrderHotTimeout,
			LargeOrderColdTimeout:    global.AH_CONFIG.PankouConfig.LargeOrderColdTimeout,
			LargeOrderRequestTimeout: global.AH_CONFIG.PankouConfig.LargeOrderRequestTimeout,
		},
	}

	// Build the same distributed lock the live cron uses so the
	// resolver returns the same wrapped runnable shape. When
	// locking is disabled (config.scheduler.lock_enabled=false) or
	// Redis is unavailable, lock=nil → RunWithLogging runs unlocked.
	jobsLock, jobsLockTTL := buildJobLock()

	// The closure captures deps + lock so callers (the service)
	// only need the (name) signature. We name the returned func
	// so the service can re-register with the same shape.
	resolver := func(name string) (func(), bool) {
		return jobs.ResolveJobFunc(name, deps, jobsLock, jobsLockTTL)
	}

	svc := service.NewSchedulerConfigService(db, sched, resolver, global.AH_LOG)
	global.AH_LOG.Info("SchedulerConfigService initialized",
		// best-effort "live?" signal so ops can tell at a glance
		// whether the admin UI will mutate the live cron or just
		// the DB.
		zap.Bool("live", sched != nil),
	)
	return svc
}
