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
	Mgr            *source.Manager
	DB             *gorm.DB
	AnalysisSvc    *service.AnalysisService
	NotifyMgr      *notify.Manager
	ForecastSvc    *service.ForecastService
	ChipSvc        *service.ChipService
	MarketFactsSvc *service.MarketFactsService
	// PollerTimeouts (G22.8) is the per-job-config
	// timeout block built from pankou_config in
	// config.yaml. 0 = use the G18.5 hardcoded default
	// (resolved inside each DepthPollHot / DepthPollCold
	// / LargeOrderPollHot / LargeOrderPollCold
	// closure via resolvedDepthTimeouts /
	// resolvedLargeOrderTimeouts). Built once at boot
	// in main.go from global.AH_CONFIG.PankouConfig.
	PollerTimeouts PankouPollerTimeouts
}

// knownJobNames enumerates every job the dispatcher knows how to
// run. Adding a new job type means: (1) implement the job function
// in this switch, (2) add its name here, (3) add an entry to
// config.yaml so it shows up in the admin page by default.
var knownJobNames = map[string]struct{}{
	"stock_list_sync":        {},
	"kline_sync":             {},
	"quote_sync":             {},
	"index_list_sync":        {},
	"industry_sync":          {},
	"financial_sync":         {},
	"market_facts_sync":      {},
	"daily_analysis":         {},
	"forecast_batch":         {},
	"snapshot_daily":         {},
	"chip_distribution_sync": {},
	"top_list_sync":          {},
	"zt_pool_sync":           {},
	"depth_poll_hot":         {},
	"depth_poll_cold":        {},
	"large_order_poll_hot":   {},
	"large_order_poll_cold":  {},
	"pertick_poll":           {},
	"pankou_housekeep":       {},
	"ai_pick_sync":           {},
	"industry_snapshot_sync": {},
	"screen_run_sync":        {},
	"pick_evaluation_sync":   {},
	"news_sync":              {},
	"auto_trade_sync":        {},
	"extra_signals_sync":     {},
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
	// G22.8: bind the per-tick + per-request poller timeouts
	// from the dispatcher deps (built once at boot in
	// main.go from pankou_config in config.yaml). All 4
	// poller closures below accept this struct directly; 0
	// fields fall back to the G18.5 hardcoded defaults via
	// resolvedDepthTimeouts / resolvedLargeOrderTimeouts.
	timeouts := deps.PollerTimeouts
	switch name {
	case "stock_list_sync":
		// G15.1: pass deps.Mgr (manager) so the FetchStockList
		// walks primary → fallback. tencent's FetchStockList
		// returns ErrNotImplemented; without the manager's
		// trySources fallback the call would log
		// "not implemented" and never reach the akshare
		// adapter that actually serves the A-share catalog.
		// (Same pattern as financial_sync / depth_poll_*;
		// G18.7 already documented it for the market depth
		// poller family.)
		return RunWithLogging(deps.DB, name,
			StockListSync(deps.Mgr, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "kline_sync":
		// G15.1: see StockListSync comment — kline_sync
		// also benefits from fallback (tencent → akshare →
		// tushare) when the primary is rate-limited.
		return RunWithLogging(deps.DB, name,
			KlineSync(deps.Mgr, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "quote_sync":
		// G15.1: same rationale. The current tencent
		// implementation is the best realtime source
		// today, but fallback ensures we don't lose
		// tick data when tencent's endpoint hiccups.
		return RunWithLogging(deps.DB, name,
			QuoteSync(deps.Mgr, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "index_list_sync":
		// G15.1: tencent does not implement FetchIndexList
		// — passing the primary (tencent) used to fail
		// with "not implemented" before G15.1 and bypass
		// the akshare fallback. Now goes tencent (NI) →
		// akshare (ok) → tushare.
		return RunWithLogging(deps.DB, name,
			IndexListSync(deps.Mgr, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "industry_sync":
		// G15.1: tencent does not implement FetchIndustryList
		// — same shape as index_list_sync.
		return RunWithLogging(deps.DB, name,
			IndustrySync(deps.Mgr, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "financial_sync":
		cfg := global.AH_CONFIG.FinancialSync
		return RunWithLogging(deps.DB, name,
			FinancialSync(deps.Mgr, deps.DB, global.AH_LOG, FinancialSyncOptions{
				MaxStocksPerRun:    cfg.MaxStocksPerRun,
				RequestInterval:    cfg.RequestInterval,
				CredentialsPresent: strings.TrimSpace(global.AH_CONFIG.DataSource.TushareToken) != "",
			}), lock, lockTTL), true

	case "market_facts_sync":
		if deps.MarketFactsSvc == nil {
			global.AH_LOG.Warn("market_facts_sync: marketFactsSvc nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			MarketFactsSync(deps.DB, deps.MarketFactsSvc, global.AH_LOG), lock, lockTTL), true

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
		// G15.1: pass deps.Mgr (manager) so FetchTopList
		// walks primary → fallback. tencent's FetchTopList
		// returns ErrNotImplemented; without fallback the
		// call would never reach the akshare 龙虎榜 adapter.
		return RunWithLogging(deps.DB, name,
			TopListSync(global.AH_TOP_LIST_SVC, deps.Mgr, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "zt_pool_sync":
		if global.AH_ZT_POOL_SVC == nil {
			global.AH_LOG.Warn("zt_pool_sync: ztPoolSvc nil, skipping registration")
			return nil, false
		}
		// G15.1: same rationale as top_list_sync — pass
		// deps.Mgr for 涨停板 fallback.
		return RunWithLogging(deps.DB, name,
			ZtPoolSync(global.AH_ZT_POOL_SVC, deps.Mgr, deps.DB, global.AH_LOG), lock, lockTTL), true

	// ---- G18.3: 盘口 (market depth) + 大单 + 撤单代理 ----
	// Two-tier polling:
	//   - hot tier: 10s tick, watchlist ∪ config hot codes, computes
	//     cancel signals (rapid drop detection needs the fine tick)
	//   - cold tier: 5min tick, all is_active=1 stocks minus hot set
	//
	// Housekeeping prunes all 3 G18 tables on a 1h tick. Retention
	// windows: depth 1h, cancel 24h, large_order 30d.

	case "depth_poll_hot":
		if global.AH_DEPTH_SVC == nil {
			global.AH_LOG.Warn("depth_poll_hot: depthSvc nil, skipping registration")
			return nil, false
		}
		// G18.7: pass deps.Mgr (the manager) so the per-source
		// FetchDepth walks primary → fallback. tencent's
		// FetchDepth returns ErrNotImplemented; without the
		// manager's trySources fallback the hot tier used to
		// log "not implemented" every 10s tick and never reach
		// the akshare adapter that actually implements the call.
		// G22.8: pass the PankouPollerTimeouts built from
		// pankou_config.depth_* (operator can tune without
		// re-compile; 0 = G18.5 default).
		return RunWithLogging(deps.DB, name,
			DepthPollHot(global.AH_DEPTH_SVC, global.AH_CANCEL_SIGNAL_SVC, deps.Mgr, deps.DB, global.AH_LOG, timeouts), lock, lockTTL), true

	case "depth_poll_cold":
		if global.AH_DEPTH_SVC == nil {
			global.AH_LOG.Warn("depth_poll_cold: depthSvc nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			DepthPollCold(global.AH_DEPTH_SVC, deps.Mgr, deps.DB, global.AH_LOG, timeouts), lock, lockTTL), true

	case "large_order_poll_hot":
		if global.AH_LARGE_ORDER_SVC == nil {
			global.AH_LOG.Warn("large_order_poll_hot: largeOrderSvc nil, skipping registration")
			return nil, false
		}
		// G22.1: large_order_source from pankou_config picks
		// daily / perfill / hybrid. Empty / unknown → "perfill"
		// (G22.8 0-or-explicit rule; resolveLargeOrderSource
		// inside the closure does the fallback).
		return RunWithLogging(deps.DB, name,
			LargeOrderPollHot(global.AH_LARGE_ORDER_SVC, deps.Mgr, deps.DB, global.AH_LOG, timeouts, global.AH_CONFIG.PankouConfig.LargeOrderSource), lock, lockTTL), true

	case "large_order_poll_cold":
		if global.AH_LARGE_ORDER_SVC == nil {
			global.AH_LOG.Warn("large_order_poll_cold: largeOrderSvc nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			LargeOrderPollCold(global.AH_LARGE_ORDER_SVC, deps.Mgr, deps.DB, global.AH_LOG, timeouts, global.AH_CONFIG.PankouConfig.LargeOrderSource), lock, lockTTL), true

	case "pertick_poll":
		// G22.10.b: realtime per-tick poller. 3s tick,
		// market-hours-only, hot codes only. Skips
		// registration when LargeOrderService is nil (db
		// unavailable) — same shape as the other
		// large_order_* pollers.
		if global.AH_LARGE_ORDER_SVC == nil {
			global.AH_LOG.Warn("pertick_poll: largeOrderSvc nil, skipping registration")
			return nil, false
		}
		// PerTickPollConfig: 0-or-explicit on every field
		// (G22.8) — operator can override interval /
		// timeouts via config.yaml later. For now the
		// defaults (3s tick, 60s hot timeout, 5s request
		// timeout) are hardcoded in pertick_poll.go.
		return RunWithLogging(deps.DB, name,
			PerTickPoll(global.AH_LARGE_ORDER_SVC, deps.Mgr, deps.DB, global.AH_LOG, PerTickPollConfig{}), lock, lockTTL), true

	case "ai_pick_sync":
		// Phase G19.3: post-close daily pick batch. Skips
		// registration when the AIPickService isn't wired
		// (no LLM providers enabled in config.yaml) so
		// the scheduler doesn't try to invoke a nil
		// service.
		if global.AH_AI_PICK_SVC == nil {
			global.AH_LOG.Warn("ai_pick_sync: aiPickSvc nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			AIPickSync(global.AH_AI_PICK_SVC, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "industry_snapshot_sync":
		if global.AH_INDUSTRY_STRENGTH_SVC == nil {
			global.AH_LOG.Warn("industry_snapshot_sync: service nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			IndustrySnapshotSync(global.AH_INDUSTRY_STRENGTH_SVC, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "screen_run_sync":
		if global.AH_SCREEN_SVC == nil {
			global.AH_LOG.Warn("screen_run_sync: service nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			ScreenRunSync(global.AH_SCREEN_SVC, global.AH_LOG), lock, lockTTL), true

	case "pick_evaluation_sync":
		if global.AH_PICK_EVAL_SVC == nil {
			global.AH_LOG.Warn("pick_evaluation_sync: service nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			PickEvaluationSync(global.AH_PICK_EVAL_SVC, global.AH_LOG), lock, lockTTL), true

	case "news_sync":
		// Phase G21.2: post-close daily news + 公告流
		// persistence. Skips registration when either
		// the NewsService or the NewsAggregator is nil
		// (db unavailable, or config.news.enabled=false
		// → no providers wired).
		if global.AH_NEWS_SVC == nil {
			global.AH_LOG.Warn("news_sync: newsSvc nil, skipping registration")
			return nil, false
		}
		if global.AH_NEWS_AGG == nil {
			global.AH_LOG.Warn("news_sync: newsAgg nil, skipping registration (config.news.enabled=false?)")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			NewsSync(global.AH_NEWS_SVC, global.AH_NEWS_AGG, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "auto_trade_sync":
		// Phase G20.2: post-close paper-trade driver. Walks
		// today's ai_pick rows and converts each to a
		// position_transaction in the per-user paper portfolio
		// via AutoTradeService.Execute. Skips registration
		// when either AutoTradeService or AIPickService is
		// nil (db unavailable, or LLM providers disabled).
		if global.AH_AUTO_TRADE_SVC == nil {
			global.AH_LOG.Warn("auto_trade_sync: autoTradeSvc nil, skipping registration")
			return nil, false
		}
		if global.AH_AI_PICK_SVC == nil {
			global.AH_LOG.Warn("auto_trade_sync: aiPickSvc nil, skipping registration (llm providers disabled?)")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			AutoTradeSync(global.AH_AUTO_TRADE_SVC, global.AH_AI_PICK_SVC, deps.DB, global.AH_LOG), lock, lockTTL), true

	case "pankou_housekeep":
		// All three G18 services may be nil; the housekeeping
		// function itself short-circuits when all three are nil
		// (so admin can disable just one without breaking the
		// others). The dispatch registration proceeds as long
		// as at least one is wired.
		if global.AH_DEPTH_SVC == nil && global.AH_LARGE_ORDER_SVC == nil && global.AH_CANCEL_SIGNAL_SVC == nil {
			global.AH_LOG.Warn("pankou_housekeep: all G18 services nil, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			PankouHousekeep(global.AH_DEPTH_SVC, global.AH_LARGE_ORDER_SVC, global.AH_CANCEL_SIGNAL_SVC, global.AH_CONFIG.PankouRetention, global.AH_LOG), lock, lockTTL), true

	case "extra_signals_sync":
		// Phase G18.10: compute order-book imbalance +
		// spread-widening signals from the depth_snapshot
		// table (written by depth_poll_hot every 10s). Skips
		// registration when both services are nil. The
		// signal cron walks the same hot-code set as
		// depth_poll_hot so it has fresh data to read.
		if global.AH_IMBALANCE_SVC == nil && global.AH_SPREAD_SVC == nil {
			global.AH_LOG.Warn("extra_signals_sync: no signal services wired, skipping registration")
			return nil, false
		}
		return RunWithLogging(deps.DB, name,
			ExtraSignalsSync(global.AH_IMBALANCE_SVC, global.AH_SPREAD_SVC, deps.DB, global.AH_LOG), lock, lockTTL), true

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
