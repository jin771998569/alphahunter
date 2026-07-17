package initialize

import (
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/core"
	"alphahunter/global"
	"alphahunter/jobs"
	"alphahunter/service"
	"alphahunter/source"
	"alphahunter/source/notify"
)

// InitScheduler builds a *core.Scheduler and registers all enabled
// jobs from config. Returns nil when scheduler is disabled in config.
//
// Each registered job is wrapped in jobs.RunWithLogging so every
// execution (success or failure) writes a job_log row.
//
// analysisSvc / notifyMgr / forecastSvc may be nil (when LLM
// providers / notify channels / forecast runtime are disabled) —
// daily_analysis and forecast_batch register only when their service
// dependency is non-nil, since running them without it would be a
// silent no-op or a stuck cron tick.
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
	// lock is non-nil only if config.scheduler.lock_enabled AND
	// global.AH_REDIS is non-nil. Each job gets the same lock
	// instance — they share the namespace prefix.
	jobsLock, jobsLockTTL := buildJobLock()

	for _, jobCfg := range cfg.Jobs {
		if !jobCfg.Enabled {
			global.AH_LOG.Info("job disabled, skipping",
				zap.String("name", jobCfg.Name),
			)
			continue
		}

		fn, ok := buildJobFunc(jobCfg.Name, mgr, db, analysisSvc, notifyMgr, forecastSvc, jobsLock, jobsLockTTL)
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

// buildJobLock constructs the RedisJobLock (G14.2) from config +
// the global Redis client. Returns (nil, 0) when locking is
// disabled or Redis is unavailable — RunWithLogging treats nil
// as "no lock, single-pod behavior" and 0 as "no TTL", so the
// function must return both at the same time.
func buildJobLock() (*jobs.RedisJobLock, time.Duration) {
	cfg := global.AH_CONFIG.Scheduler
	if !cfg.LockEnabled {
		return nil, 0
	}
	if global.AH_REDIS == nil {
		global.AH_LOG.Warn("scheduler.lock_enabled=true but AH_REDIS is nil; jobs run unlocked (no coordination across pods)",
			zap.String("phase", "G14.2"),
		)
		return nil, 0
	}
	ttl := cfg.LockTTL
	if ttl <= 0 {
		ttl = 1 * time.Hour // safe default; covers any reasonable cron job
		global.AH_LOG.Info("scheduler.lock_ttl not set; defaulting to 1h",
			zap.Duration("lock_ttl", ttl),
		)
	}
	return jobs.NewRedisJobLock(global.AH_REDIS), ttl
}

// buildJobFunc returns the runnable for a given job name wrapped in
// RunWithLogging. Returns ok=false if the name is not recognized —
// callers should log a warning and skip.
//
// All data-source jobs take a source.Source (not Manager). We hand
// each one the primary source; if the primary fails permanently, the
// err propagates to job_log as a failure. Fallback across providers
// is a future refinement — for now we keep the call shape symmetric
// so tests can pass a mock source directly.
//
// Add new jobs here.
func buildJobFunc(
	name string,
	mgr *source.Manager,
	db *gorm.DB,
	analysisSvc *service.AnalysisService,
	notifyMgr *notify.Manager,
	forecastSvc *service.ForecastService,
	jobsLock *jobs.RedisJobLock,
	jobsLockTTL time.Duration,
) (func(), bool) {
	primary := mgr.Primary()
	switch name {
	case "stock_list_sync":
		return jobs.RunWithLogging(db, name,
			jobs.StockListSync(primary, db, global.AH_LOG), jobsLock, jobsLockTTL), true

	case "kline_sync":
		// Daily 16:30 Asia/Shanghai — pull last 30 days EOD bars for
		// every active stock. ON CONFLICT (ts_code, trade_date) DO
		// UPDATE keeps the table idempotent across re-runs.
		return jobs.RunWithLogging(db, name,
			jobs.KlineSync(primary, db, global.AH_LOG), jobsLock, jobsLockTTL), true

	case "quote_sync":
		// Per-minute during trading hours (09:30-11:30 + 13:00-15:00
		// Asia/Shanghai) — append fresh snapshot rows. quote_realtime
		// has no unique constraint on (ts_code, snapshot_time) so we
		// plain INSERT, not upsert.
		return jobs.RunWithLogging(db, name,
			jobs.QuoteSync(primary, db, global.AH_LOG), jobsLock, jobsLockTTL), true

	case "index_list_sync":
		// Weekly Monday 00:30 — refresh index_basic catalog. ON
		// CONFLICT (ts_code) DO UPDATE keeps name / market / publisher
		// / category in sync.
		return jobs.RunWithLogging(db, name,
			jobs.IndexListSync(primary, db, global.AH_LOG), jobsLock, jobsLockTTL), true

	case "industry_sync":
		// Weekly Monday 01:00 — refresh industry tree. ON CONFLICT
		// (code) DO UPDATE keeps level + parent_code + name in sync.
		return jobs.RunWithLogging(db, name,
			jobs.IndustrySync(primary, db, global.AH_LOG), jobsLock, jobsLockTTL), true

	case "daily_analysis":
		// Phase G10.3 — runs AI decision dashboard for every stock in
		// config.daily_analysis.stocks and pushes to notify channels.
		// Returns ok=false (and caller logs warning) when analysisSvc
		// or notifyMgr are nil — running this without either would be
		// a silent no-op or pure waste.
		if analysisSvc == nil {
			global.AH_LOG.Warn("daily_analysis: analysisSvc nil, skipping registration")
			return nil, false
		}
		if notifyMgr == nil {
			global.AH_LOG.Warn("daily_analysis: notifyMgr nil, will run but skip push")
		}
		return jobs.RunWithLogging(db, name,
			jobs.DailyAnalysis(analysisSvc, notifyMgr, db, global.AH_LOG), jobsLock, jobsLockTTL), true

	case "forecast_batch":
		// Phase G13.4 — drives ForecastService.RunOnce across the
		// active stock catalog. Disabled-by-default in config.yaml so
		// that operators opt in once their forecast runtime is
		// wired (real ONNX with a trained artifact, or accept the
		// deterministic StaticRuntime for smoke fills). Returns
		// ok=false when forecastSvc is nil so job_log doesn't
		// accumulate cron entries that bubble "forecast not wired"
		// every tick.
		if forecastSvc == nil {
			global.AH_LOG.Warn("forecast_batch: forecastSvc nil, skipping registration")
			return nil, false
		}
		return jobs.RunWithLogging(db, name,
			jobs.ForecastBatch(forecastSvc, global.AH_LOG), jobsLock, jobsLockTTL), true

	case "snapshot_daily":
		// Phase G7.7 — daily portfolio value roll-up so the
		// PortfolioView yield curve has O(1) reads. Default-disabled
		// (set enabled=true in config.yaml once you have at least one
		// user with a portfolio). Returns ok=false when snapshotSvc
		// is nil so empty deployments don't accumulate warn-logs.
		if global.AH_SNAPSHOT_SVC == nil {
			global.AH_LOG.Warn("snapshot_daily: snapshotSvc nil, skipping registration")
			return nil, false
		}
		return jobs.RunWithLogging(db, name,
			jobs.SnapshotDaily(global.AH_SNAPSHOT_SVC, global.AH_LOG), jobsLock, jobsLockTTL), true

	default:
		return nil, false
	}
}

// _ keeps imports anchored in case buildJobFunc grows.
var _ = config.SchedulerJob{}
