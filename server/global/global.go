// Package global holds package-level singletons used across the app.
//
// Convention: every global is prefixed `AH_` (alphahunter) to avoid
// clashing with stdlib / third-party names when imported.
//
// Initialized by the initialize/ package; do NOT touch from main().
package global

import (
	"github.com/redis/go-redis/v9"
	"github.com/spf13/viper"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/core"
	"alphahunter/core/wshub"
	"alphahunter/service"
	"alphahunter/service/agent"
	"alphahunter/source"
	"alphahunter/source/llm"
	"alphahunter/source/notify"
)

var (
	// AH_CONFIG is the unmarshaled config.Config instance.
	AH_CONFIG config.Config

	// AH_VP is the Viper instance, kept for hot-reload and env-var binding.
	AH_VP *viper.Viper

	// AH_LOG is the Zap logger.
	AH_LOG *zap.Logger

	// AH_DB is the GORM handle (MySQL).
	AH_DB *gorm.DB

	// AH_REDIS is the go-redis client (cache).
	AH_REDIS *redis.Client

	// AH_SOURCE_MGR is the data-source Manager, wired at boot after
	// config + log + db are up. Used by jobs/ and api/ to fetch data
	// without knowing which provider actually served them.
	AH_SOURCE_MGR *source.Manager

	// AH_LLM_MGR is the LLM provider registry, wired at boot after
	// config + log are up. Used by service/ (decision reports) and
	// future api/v1/agent.go chat endpoints. nil if no providers are
	// enabled (caller should fall back to mock explicitly).
	AH_LLM_MGR *llm.Manager

	// AH_MARKET_SVC is the read-side market service (Phase G4.2).
	// Built in initialize/source_manager.go right after the Manager
	// is wired. api/v1/market.go reads this directly.
	AH_MARKET_SVC *service.MarketService

	// AH_ANALYSIS_SVC is the LLM-driven decision-dashboard service
	// (Phase G10.2). Built in initialize/analysis_manager.go. nil if
	// LLM providers are disabled — handlers respond 503 in that case.
	AH_ANALYSIS_SVC *service.AnalysisService

	// AH_NEWS_AGG is the news aggregator (Phase G10.6). Implements
	// service.NewsProvider and is injected into AnalysisService at
	// construction. nil if config.news.enabled=false.
	AH_NEWS_AGG *service.NewsAggregator

	// AH_NOTIFY_MGR is the notify Manager (Phase G10.3). Routes
	// dashboard messages to all enabled webhook channels (wechat /
	// feishu / etc). nil if no channels are configured.
	AH_NOTIFY_MGR *notify.Manager

	// AH_AGENT_SVC is the multi-turn Agent chat service (Phase
	// G10.9). Built in initialize/agent_manager.go. nil if LLM
	// providers are disabled.
	AH_AGENT_SVC *agent.Service

	// AH_TECH_SVC is the technical-analysis service (Phase G11.4).
	// Built in initialize/tech_analysis_manager.go. nil if the
	// service could not be wired (db or marketSvc unavailable).
	AH_TECH_SVC *service.TechAnalysisService

	// AH_BACKTEST_SVC is the backtesting service (Phase G12.3).
	// Built in initialize/backtest_manager.go. nil when db or
	// marketSvc aren't available.
	AH_BACKTEST_SVC *service.BacktestService

	// AH_FINANCIAL_SVC is the fundamental-data service (Phase G5,
	// added in Phase G12.9 alongside the missing handler). nil
	// when db isn't available.
	AH_FINANCIAL_SVC *service.FinancialService

	// AH_INDUSTRY_SVC is the industry-classification service (Phase
	// G5, added in Phase G12.9 alongside the inverse-lookup handler).
	// nil when db isn't available.
	AH_INDUSTRY_SVC *service.IndustryService

	// AH_FORECAST_SVC is the ONNX forecast service (Phase G13.3).
	// Built in initialize/forecast_manager.go. nil when db is
	// missing, forecast.enabled=false, or the configured runtime
	// can't start (e.g. runtime="onnx" on a binary built without
	// -tags onnxruntime). Handlers return 503 when nil.
	AH_FORECAST_SVC *service.ForecastService

	// AH_SCHED is the cron Scheduler singleton, nil when scheduler is
	// disabled in config. Set in main.go after InitScheduler.
	AH_SCHED *core.Scheduler

	// AH_SCHED_CFG_SVC is the DB-driven admin-UI service (Phase
	// G14.1). Wraps the scheduler_jobs table with CRUD that
	// re-registers the live cron on every mutation. Built in
	// initialize/scheduler_manager.go; nil when db is unavailable
	// (then the admin routes return 503).
	AH_SCHED_CFG_SVC *service.SchedulerConfigService

	// AH_WS_HUB is the in-memory WebSocket pub/sub hub for live market
	// data (Phase G13.2). nil when config.ws.enabled=false. The Run
	// goroutine is started by main.go in commit 2 of G13.2.
	AH_WS_HUB *wshub.Hub

	// AH_WS_BUS is the shared MessageBus instance backing BOTH the
	// market hub (channel "ws.quote") and the job hub (channel
	// "ws.job"). One bus + two channels is the natural model — the
	// bus is a transport, channels are its namespaces. nil when
	// config.ws.enabled=false. Set by InitWSHub in G22.7.
	AH_WS_BUS wshub.MessageBus

	// AH_JOB_HUB is the in-memory WebSocket pub/sub hub for job
	// progress events (Phase G22.7). nil when the hub isn't wired
	// (config.ws.enabled=false). Shares AH_WS_BUS with the market
	// hub — same bus instance, different channel. The Run
	// goroutine is started by main.go right after InitJobHub.
	AH_JOB_HUB *wshub.JobHub

	// AH_JOB_PUBLISHER is the service-layer publisher that
	// services (BacktestService today, future cron-driven jobs)
	// call to push progress events to AH_JOB_HUB. nil when the
	// hub isn't wired. Constructed in main.go after both
	// InitBacktestService and InitJobHub have run, then injected
	// into BacktestService via SetPublisher.
	AH_JOB_PUBLISHER *service.BusJobPublisher

	// AH_AUTH_SVC is the auth service (Phase G7.1) — user signup,
	// login, JWT issue / verify. Built in initialize/auth_manager.go
	// after db + config are wired. Always non-nil (no provider gating
	// like LLM services).
	AH_AUTH_SVC *service.AuthService

	// AH_WATCHLIST_SVC is the per-user stock watchlist service
	// (Phase G7.2). Built in initialize/watchlist_manager.go.
	// nil when db isn't available.
	AH_WATCHLIST_SVC *service.WatchlistService

	// AH_PORTFOLIO_SVC is the per-user portfolio service
	// (Phase G7.3). Built in initialize/portfolio_manager.go.
	// nil when db isn't available.
	AH_PORTFOLIO_SVC *service.PortfolioService

	// AH_POSITION_SVC is the per-portfolio position service
	// (Phase G7.4). Built in initialize/position_manager.go.
	// Depends on db; nil otherwise.
	AH_POSITION_SVC *service.PositionService

	// AH_TRANSACTION_SVC is the buy/sell transaction log service
	// (Phase G7.6). Built in initialize/transaction_manager.go.
	// Records immutable buy/sell rows + updates position (shares / avg_cost)
	// + computes per-sell realized P&L via history playback.
	AH_TRANSACTION_SVC *service.TransactionService

	// AH_SNAPSHOT_SVC is the portfolio snapshot service (Phase G7.7).
	// Built in initialize/snapshot_manager.go. Records daily point-in-time
	// portfolio value (cost basis / market value / unrealized P&L) so the
	// PortfolioView yield curve can be served as O(1) time-series reads
	// instead of replaying transaction history on every chart render.
	AH_SNAPSHOT_SVC *service.SnapshotService

	// AH_CHIP_SVC is the chip-distribution service (Phase G16.2).
	// Built in initialize/chip_manager.go. nil when db is not
	// available; routes return 503 in that case. The service itself
	// depends only on db (no LLM, no source manager) — it reads
	// kline_daily and writes chip_distribution_results.
	AH_CHIP_SVC *service.ChipService

	// AH_TOP_LIST_SVC is the 龙虎榜 persistence layer (Phase G17.2b).
	// Wired in main.go (no separate manager file — the
	// constructor is small). nil when db is not available; the
	// G17.3 nightly job falls back to skip-registration when the
	// service is uninitialized.
	AH_TOP_LIST_SVC *service.TopListService

	// AH_ZT_POOL_SVC is the 涨停板 persistence layer (Phase G17.2b).
	// Same wiring notes as AH_TOP_LIST_SVC.
	AH_ZT_POOL_SVC *service.ZtPoolService

	// AH_DEPTH_SVC is the 盘口 depth-snapshot persistence layer
	// (Phase G18.2). Wired in main.go right after the G17
	// services; depends only on db. nil when db is unavailable.
	AH_DEPTH_SVC *service.DepthService

	// AH_LARGE_ORDER_SVC is the 大单 flow persistence layer
	// (Phase G18.2). Same wiring shape as AH_DEPTH_SVC.
	AH_LARGE_ORDER_SVC *service.LargeOrderService

	// AH_CANCEL_SIGNAL_SVC is the 撤单代理信号 persistence
	// layer (Phase G18.2). Same wiring shape as AH_DEPTH_SVC.
	// Holds the pure ComputeSignals helper as a method receiver
	// (not a method — see service/cancel_signal_service.go) so
	// the G18.3 poller can call it without taking a DB dep.
	AH_CANCEL_SIGNAL_SVC *service.CancelSignalService

	// AH_AI_PICK_SVC is the AI 选股 persistence + LLM-call
	// layer (Phase G19.0). Depends on db + llm.Manager —
	// nil when either is unavailable (handler 503 in that case).
	AH_AI_PICK_SVC *service.AIPickService

	// AH_SCREEN_SVC is the deterministic industry-first AI screening service.
	AH_SCREEN_SVC *service.ScreenService

	// AH_INDUSTRY_STRENGTH_SVC persists deterministic industry snapshots.
	AH_INDUSTRY_STRENGTH_SVC *service.IndustryStrengthService

	// AH_PICK_EVAL_SVC backfills paper-pick T+N outcomes.
	AH_PICK_EVAL_SVC *service.PickEvaluationService

	// AH_NEWS_SVC is the news / 公告流 persistence layer
	// (Phase G21.0). Depends on db only. nil when db is
	// unavailable; handler 503s in that case.
	AH_NEWS_SVC *service.NewsService

	// AH_KNOWLEDGE_SVC is the owner-scoped private research-material
	// ingestion and evidence search service (Phase G23.0). It is nil
	// when knowledge.enabled=false or the database is unavailable.
	AH_KNOWLEDGE_SVC *service.KnowledgeService

	// AH_MARKET_FACTS_SVC is the provenance-aware, read-only market facts
	// service (Phase G23.1). nil when facts are disabled or DB is unavailable.
	AH_MARKET_FACTS_SVC *service.MarketFactsService

	// AH_AUTO_TRADE_SVC is the G20.1 paper-trade orchestrator
	// that turns ai_pick signals into position_transaction rows
	// in a per-user "AI 模拟盘" portfolio. Depends on db +
	// PortfolioService + TransactionService. nil when db is
	// unavailable; the G20.2 cron 503s in that case (the
	// scheduler skips registration when nil, see dispatch.go).
	AH_AUTO_TRADE_SVC *service.AutoTradeService

	// AH_PAPER_TRADE_SVC is the G20.3a read-only analytics
	// layer powering the /paper-trade dashboard. Depends on
	// db + PortfolioService. nil when db unavailable; the
	// /paper-trade/* routes are skipped in that case (see
	// router/router.go).
	AH_PAPER_TRADE_SVC *service.PaperTradeService

	// AH_IMBALANCE_SVC is the G18.10 order-book-imbalance
	// signal compute layer. Reads from depth_snapshot,
	// writes to orderbook_imbalance. nil when db unavailable
	// (the G18.10 extra_signals_sync cron skips registration
	// cleanly via the dispatch guard).
	AH_IMBALANCE_SVC *service.OrderBookImbalanceService

	// AH_SPREAD_SVC is the G18.10 spread-widening signal
	// compute layer. Same nil-handling as AH_IMBALANCE_SVC.
	AH_SPREAD_SVC *service.SpreadSignalService

	// AH_BOOK_LOCK_SVC is the G18.10 cleanup book_lock
	// signal compute layer. Writes a row when the L1
	// book is crossed (bid > ask) or locked (bid == ask).
	// Wired into spread.Compute inline (which already
	// has the L1 bid/ask) so no separate cron tick.
	// Same nil-handling as AH_SPREAD_SVC.
	AH_BOOK_LOCK_SVC *service.BookLockSignalService
)
