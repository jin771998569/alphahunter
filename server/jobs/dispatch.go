package jobs

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"alphahunter/global"
	"alphahunter/service"
	"alphahunter/source"
	"alphahunter/source/notify"
)

// JobFunc is the closure shape every scheduled job implements.
// Wrapped with RunWithLogging at registration time.
type JobFunc func()

// DispatchDeps bundles the runtime dependencies a job function may
// need. Built once at boot in initialize/scheduler_manager.go and
// reused by every ResolveJobFunc call.
type DispatchDeps struct {
	Mgr         *source.Manager
	DB          *gorm.DB
	AnalysisSvc *service.AnalysisService
	NotifyMgr   *notify.Manager
	ForecastSvc *service.ForecastService
	ChipSvc     *service.ChipService
}

// knownJobNames enumerates every job the dispatcher knows how to
// run. Adding a new job type means: (1) implement the job function
// in this switch, (2) add its name here, (3) add an entry to
// config.yaml so it shows up in the admin page by default.
var knownJobNames = map[string]struct{}{
	"stock_list_sync":      {},
	"kline_sync":           {},
	"quote_sync":           {},
	"index_list_sync":      {},
	"industry_sync":        {},
	"financial_sync":       {},
	"daily_analysis":       {},
	"forecast_batch":       {},
	"snapshot_daily":       {},
	"chip_distribution_sync": {},
	"top_list_sync":        {},
	"zt_pool_sync":         {},
}

// KnownJobName reports whether the scheduler knows how to run a
// job of the given name. Used by service.SchedulerConfigService
// to reject Create requests for unknown names (we can't add
// brand-new job types via the API — the implementation isn't
// serializable).
func KnownJobName(name string) bool {
	_, ok := knownJobNames[name]
	return ok
}

// ResolveJobFunc returns the runnable for a given job name wrapped
// in RunWithLogging. Returns (nil, false) if the name is unknown
// or if the job's optional dependency (e.g. analysisSvc for
// daily_analysis) is nil — callers should log a warning and skip.
//
// Lock semantics live with the caller: buildJobFunc is invoked
// at init with a configured RedisJobLock + TTL; resolveJobFunc
// then passes them through to RunWithLogging.
func ResolveJobFunc(name string, deps DispatchDeps, lock *RedisJobLock, lockTTL time.Duration) (JobFunc, bool) {
	if deps.Mgr == nil {
		return nil, false
	}
	primary := deps.Mgr.Primary()
	if primary == nil {
		// No data source — can't run any job. Caller (init layer)
		// should have caught this earlier, but be defensive.
		return nil, false
	}
	switch name {
	case "stock_list_sync":
		return RunWithLogging(deps.DB, name,
			StockListSync(primary, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "kline_sync":
		return RunWithLogging(deps.DB, name,
			KlineSync(primary, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "quote_sync":
		return RunWithLogging(deps.DB, name,
			QuoteSync(primary, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "index_list_sync":
		return RunWithLogging(deps.DB, name,
			IndexListSync(primary, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "industry_sync":
		return RunWithLogging(deps.DB, name,
			IndustrySync(primary, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "financial_sync":
		cfg := global.AH_CONFIG.FinancialSync
		return RunWithLogging(deps.DB, name,
			FinancialSync(deps.Mgr, deps.DB, global.AH_LOG, FinancialSyncOptions{
				MaxStocksPerRun:    cfg.MaxStocksPerRun,
				RequestInterval:    cfg.RequestInterval,
				CredentialsPresent: strings.TrimSpace(global.AH_CONFIG.DataSource.TushareToken) != "",
			}), lock, lockTTL), true

	case "daily_analysis":
		if deps.AnalysisSvc == nil {
			global.AH_LOG.Warn("daily_analysis: analysisSvc nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			DailyAnalysis(deps.AnalysisSvc, deps.NotifyMgr, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "forecast_batch":
		if deps.ForecastSvc == nil {
			global.AH_LOG.Warn("forecast_batch: forecastSvc nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			ForecastBatch(deps.ForecastSvc, global.AH_LOG), lock, lockTTL), true

	case "snapshot_daily":
		if global.AH_SNAPSHOT_SVC == nil {
			global.AH_LOG.Warn("snapshot_daily: snapshotSvc nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			SnapshotDaily(global.AH_SNAPSHOT_SVC, global.AH_LOG), lock, lockTTL), true

	case "chip_distribution_sync":
		if deps.ChipSvc == nil {
			global.AH_LOG.Warn("chip_distribution_sync: chipSvc nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			ChipDistributionSync(deps.ChipSvc, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "top_list_sync":
		if global.AH_TOP_LIST_SVC == nil {
			global.AH_LOG.Warn("top_list_sync: topListSvc nil, skipping registration")
			return nil, false
		}
		if primary == nil {
			// TopListSync needs a source; the dep mgr is set but
			// its primary is missing. Surface as a warn rather
			// than a silent skip.
			global.AH_LOG.Warn("top_list_sync: source manager primary nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			TopListSync(global.AH_TOP_LIST_SVC, primary, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "zt_pool_sync":
		if global.AH_ZT_POOL_SVC == nil {
			global.AH_LOG.Warn("zt_pool_sync: ztPoolSvc nil, skipping registration")
			return nil, false
		}
		if primary == nil {
			global.AH_LOG.Warn("zt_pool_sync: source manager primary nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			ZtPoolSync(global.AH_ZT_POOL_SVC, primary, deps.DB, global.AH_LOG), lock, lockTTL), true

	default:
		return nil, false
	}
}

// SnapshotDailyJobName is exposed for the service-layer dispatcher
// test; the real name lives in config + this map.
const SnapshotDailyJobName = "snapshot_daily"

// AllKnownNames returns a sorted slice of every job name the
// scheduler can run. Useful for API responses that need to
// enumerate options (e.g. an "add job" dropdown in the admin UI).
func AllKnownNames() []string {
	out := make([]string, 0, len(knownJobNames))
	for n := range knownJobNames {
		out = append(out, n)
	}
	// Cheap inline sort — len < 16, no need to import sort just
	// for this. Insertion sort by hand.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j-1] > out[j]; j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out
}

// ensure unused import warnings don't bite if someone refactors
// out one of the deps fields.
var _ = fmt.Sprintf
