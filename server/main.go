// Package main is the entry point of alphahunter server.
//
// Bootstrapping happens in dependency order; each subsystem is owned
// by its own package under server/initialize.
//
// Current ordering (Phase G3):
//
//	InitConfig → InitLogger → InitGorm → InitRedis
//	  → InitSourceManager → InitRouter → InitScheduler (if enabled)
//
// HTTP server uses graceful shutdown: SIGINT / SIGTERM triggers a 5s
// drain window; outstanding connections are forcibly closed after.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	"alphahunter/core"
	"alphahunter/global"
	"alphahunter/initialize"
	"alphahunter/jobs"
	"alphahunter/model"
	"alphahunter/service"
)

func main() {
	// ---- bootstrap subsystems ----
	initialize.InitConfig()
	initialize.InitLogger()
	initialize.InitGorm()
	initialize.InitKnowledgeService()
	initialize.InitMarketFactsService()
	initialize.InitRedis()
	mgr := initialize.InitSourceManager()
	// WebSocket market-data hub (Phase G13.2). Depends on config +
	// logger only, but must be initialized before InitRouter so the
	// route can capture the live hub instance.
	wsHub := initialize.InitWSHub()
	var wsCancel context.CancelFunc
	if wsHub != nil {
		wsCtx, cancel := context.WithCancel(context.Background())
		wsCancel = cancel
		go wsHub.Run(wsCtx)
		go func() {
			err := jobs.QuotePushTick(wsCtx, wsHub, mgr, jobs.QuotePushConfig{
				Interval:         global.AH_CONFIG.WS.PushInterval,
				FetchTimeout:     global.AH_CONFIG.WS.FetchTimeout,
				TradingHoursOnly: global.AH_CONFIG.WS.TradingHoursOnly,
				Logger:           global.AH_LOG,
			})
			if err != nil && !errors.Is(err, context.Canceled) {
				global.AH_LOG.Warn("quote push ticker stopped unexpectedly", zap.Error(err))
			}
		}()
	}
	// G22.7: job-progress WebSocket hub. Shares the bus with the
	// market hub (different channel), no separate push ticker —
	// events are pushed by service-layer publishers (backtest
	// service today, future cron-driven jobs). Initialized right
	// after the market hub so the bus global is hot.
	jobHub := initialize.InitJobHub()
	var jobCancel context.CancelFunc
	if jobHub != nil {
		jobCtx, cancel := context.WithCancel(context.Background())
		jobCancel = cancel
		go jobHub.Run(jobCtx)
	}
	// LLM (Phase G10.0): independent of DB/Redis, but after config + log.
	// Returns nil + nil if no providers are enabled (Phase G10.1+
	// features will refuse to operate in that case).
	if _, err := initialize.InitLLMManager(); err != nil {
		global.AH_LOG.Fatal("llm manager init failed", zap.Error(err))
	}
	// News aggregator (Phase G10.6). Independent of LLM/DB; nil if
	// config.news.enabled=false.
	initialize.InitNews()
	// Notify manager (Phase G10.3). Independent of LLM/DB; nil if
	// no notify channels are configured.
	initialize.InitNotify()
	// Analysis service (Phase G10.2). Depends on LLM Manager + DB +
	// (optional) MarketService + NewsAggregator. Returns nil if LLM
	// is disabled.
	analysisSvc := initialize.InitAnalysisService()
	// Agent chat service (Phase G10.9). Same dependencies as
	// AnalysisService (LLM + DB + optional market).
	initialize.InitAgentService()
	// Tech analysis service (Phase G11.4). Depends on DB + MarketService;
	// no LLM dependency so it's always wired when those two are up.
	initialize.InitTechAnalysisService()
	// Backtest service (Phase G12.3). Depends on DB + MarketService.
	initialize.InitBacktestService()
	// G22.7: wire the bus-backed JobPublisher into the backtest
	// service. Must happen AFTER both BacktestService and
	// InitJobHub are up. If either is nil (db missing or WS
	// disabled), the publisher stays nil and BacktestService
	// silently no-ops on emitProgress — the same behaviour as
	// before G22.7.
	if global.AH_JOB_HUB != nil && global.AH_BACKTEST_SVC != nil {
		global.AH_JOB_PUBLISHER = service.NewBusJobPublisher(global.AH_JOB_HUB)
		global.AH_BACKTEST_SVC.SetPublisher(global.AH_JOB_PUBLISHER)
		global.AH_LOG.Info("backtest service: JobPublisher wired",
			zap.String("phase", "G22.7"),
		)
	}
	// Chip distribution service (Phase G16.2). Depends only on db;
	// no source / LLM dependency. The G16.3 nightly job will write
	// cached snapshots here; the G16.2 API endpoint reads them
	// back via GetLatest (with on-demand CalculateAndUpsert fallback).
	initialize.InitChipService()
	// G17.2b persistence layers (no separate manager files; the
	// constructors are small enough to wire inline). Both depend
	// only on db; the G17.3 nightly jobs call source via the
	// dispatcher-deps Manager and the service for the DB write.
	if global.AH_DB != nil {
		global.AH_TOP_LIST_SVC = service.NewTopListService(global.AH_DB, global.AH_LOG)
		global.AH_ZT_POOL_SVC = service.NewZtPoolService(global.AH_DB, global.AH_LOG)
		global.AH_LOG.Info("G17 services wired",
			zap.String("phase", "G17.2b"),
		)
	}
	// G18.2 persistence layers (盘口 + 大单 + 撤单代理). All
	// depend only on db. The G18.3 two-tier pollers will
	// read source.Manager (via the dispatcher) and write
	// through these services.
	if global.AH_DB != nil {
		global.AH_DEPTH_SVC = service.NewDepthService(global.AH_DB, global.AH_LOG)
		global.AH_LARGE_ORDER_SVC = service.NewLargeOrderService(global.AH_DB, global.AH_LOG)
		global.AH_CANCEL_SIGNAL_SVC = service.NewCancelSignalService(global.AH_DB, global.AH_LOG)
		global.AH_LOG.Info("G18 services wired",
			zap.String("phase", "G18.2"),
		)
	}
	// G19.0 AI 选股 persistence + LLM-call layer. Needs
	// both DB and LLM manager — passes nil for the latter
	// if the LLM manager didn't wire (e.g. operator turned
	// off all providers in config.yaml). Handler 503s
	// cleanly in that case (see api/v1/ai_pick.go).
	if global.AH_DB != nil {
		global.AH_AI_PICK_SVC = service.NewAIPickService(global.AH_DB, global.AH_LLM_MGR, global.AH_LOG)
		global.AH_LOG.Info("G19 services wired",
			zap.String("phase", "G19.0"),
		)
	}
	// G26 AI screening funnel. The services are wired even while their
	// scheduler entries remain disabled, so the read-only research
	// workbench can inspect manually-created runs.
	if global.AH_DB != nil {
		industryWeights := service.IndustryStrengthWeights{
			Momentum:   global.AH_CONFIG.AISelection.Industry.Momentum,
			ThemeHeat:  global.AH_CONFIG.AISelection.Industry.ThemeHeat,
			Capital:    global.AH_CONFIG.AISelection.Industry.Capital,
			Sentiment:  global.AH_CONFIG.AISelection.Industry.Sentiment,
			Prosperity: global.AH_CONFIG.AISelection.Industry.Prosperity,
			Crowding:   global.AH_CONFIG.AISelection.Industry.Crowding,
		}
		global.AH_INDUSTRY_STRENGTH_SVC = service.NewIndustryStrengthService(global.AH_DB, industryWeights, global.AH_LOG)
		filter := service.SelectionFilterConfig{
			MinListingDays:  global.AH_CONFIG.AISelection.Filter.MinListingDays,
			MinAmount20D:    global.AH_CONFIG.AISelection.Filter.MinAmount20D,
			MinTurnoverRate: global.AH_CONFIG.AISelection.Filter.MinTurnoverRate,
			MaxTurnoverRate: global.AH_CONFIG.AISelection.Filter.MaxTurnoverRate,
		}
		global.AH_SCREEN_SVC = service.NewScreenService(global.AH_DB, filter, service.DefaultStockFactorWeights(), global.AH_CONFIG.AISelection.CandidatesMax, global.AH_CONFIG.AISelection.TopIndustries, global.AH_LOG)
		global.AH_PICK_EVAL_SVC = service.NewPickEvaluationService(global.AH_DB, global.AH_CONFIG.AISelection.Evaluation.BenchmarkCode, global.AH_LOG)
		global.AH_LOG.Info("G26 AI screening services wired")
	}
	// G21.0 news / 公告流 persistence layer. Depends on
	// db only (the news.Provider dependencies are injected
	// by the G21.2 sync job, not at boot — the news
	// service is a pure persistence layer that doesn't
	// need to know about eastmoney / sina). Handler 503s
	// if the service is nil (db unavailable at boot).
	if global.AH_DB != nil {
		global.AH_NEWS_SVC = service.NewNewsService(global.AH_DB, global.AH_LOG)
		global.AH_LOG.Info("G21 services wired",
			zap.String("phase", "G21.0"),
		)
	}
	// G20.1 auto-trade (paper-trade) orchestrator. Depends
	// on db + PortfolioService + TransactionService. Wired
	// here so the G20.2 cron can find it via global. nil if
	// db unavailable at boot — dispatch.go skips cron
	// registration cleanly in that case.
	if global.AH_DB != nil {
		portSvc := service.NewPortfolioService(global.AH_DB)
		transSvc := service.NewTransactionService(global.AH_DB)
		global.AH_AUTO_TRADE_SVC = service.NewAutoTradeService(global.AH_DB, portSvc, transSvc, global.AH_LOG)
		global.AH_LOG.Info("G20 services wired",
			zap.String("phase", "G20.1"),
		)
	}
	// G20.3a paper-trade analytics service. Pure read over
	// the G7 portfolio / position / position_transaction +
	// kline_daily tables. nil if db unavailable; the
	// /paper-trade/* routes are skipped in that case.
	if global.AH_DB != nil {
		portSvc := service.NewPortfolioService(global.AH_DB)
		global.AH_PAPER_TRADE_SVC = service.NewPaperTradeService(global.AH_DB, portSvc, global.AH_LOG)
		global.AH_LOG.Info("G20.3 services wired",
			zap.String("phase", "G20.3a"),
		)
	}
	// G18.10 order-book imbalance + spread signal compute
	// services. Both are pure read-then-write on
	// depth_snapshot rows; nil if db unavailable. The
	// G18.10 extra_signals_sync cron skips registration
	// cleanly via the dispatch guard when both are nil.
	if global.AH_DB != nil {
		// G22.8: build the PankouSignalConfig sub-struct
		// from the full PankouConfig block. The 3 signal
		// thresholds live in service.PankouSignalConfig;
		// the 6 poller timeouts (depth / large_order)
		// are passed directly to the job layer below.
		signalCfg := service.PankouSignalConfig{
			ImbalanceThreshold:  global.AH_CONFIG.PankouConfig.ImbalanceThreshold,
			SpreadWideningRatio: global.AH_CONFIG.PankouConfig.SpreadWideningRatio,
			DedupSeconds:        global.AH_CONFIG.PankouConfig.DedupSeconds,
		}
		global.AH_IMBALANCE_SVC = service.NewOrderBookImbalanceService(global.AH_DB, global.AH_LOG, signalCfg)
		global.AH_SPREAD_SVC = service.NewSpreadSignalService(global.AH_DB, global.AH_LOG, global.AH_CONFIG.PankouConfig.SpreadWindow, signalCfg)
		global.AH_BOOK_LOCK_SVC = service.NewBookLockSignalService(global.AH_DB, global.AH_LOG, signalCfg)
		// G18.10 cleanup: wire the book_lock companion
		// service into the spread service. spread.Compute
		// calls bookLock.DetectAndWrite inline when
		// bid >= ask, so we get book_lock writes for free
		// on every hot-tier tick.
		global.AH_SPREAD_SVC.SetBookLockService(global.AH_BOOK_LOCK_SVC)
		global.AH_LOG.Info("G18.10 services wired (G22.8 PankouConfig)",
			zap.String("phase", "G18.10a+G22.8"),
		)
	}
	// Financial + industry services (Phase G5, wired in G12.9 to
	// complete the missing handlers). Both depend only on db.
	initialize.InitFinancialService()
	initialize.InitIndustryService()
	// Forecast service (Phase G13.3). Depends only on db. Runtime is
	// "static" by default (deterministic double); "onnx" requires a
	// binary built with -tags onnxruntime or the service stays 503.
	initialize.InitForecastService()
	// Auth service (Phase G7.1). Depends only on db. Always wired
	// when db is up; nil otherwise. Routes register but panic on
	// first auth request if svc is nil (same as LLM pattern).
	initialize.InitAuthManager()
	// Watchlist service (Phase G7.2). Depends only on db. Routes are
	// registered inside the Auth-required group so 401 fires first
	// when no token is present.
	initialize.InitWatchlistManager()
	// Portfolio service (Phase G7.3). Same pattern: Auth-required
	// group, db-only dependency.
	initialize.InitPortfolioManager()
	// Position service (Phase G7.4). Joins quote_realtime for live
	// P&L; depends only on db.
	initialize.InitPositionManager()
	// Transaction service (Phase G7.6). Buy/sell transaction log +
	// realized P&L playback. Depends only on db.
	initialize.InitTransactionManager()
	// Snapshot service (Phase G7.7). Daily portfolio value roll-up
	// (cost basis / market value / unrealized P&L). Depends on db +
	// PositionService (reuses Summary aggregation).
	initialize.InitSnapshotManager()
	// GORM AutoMigrate (Phase G8.0 + G10.x additions). Idempotent —
	// safe to run on every boot; creates tables / columns that don't
	// exist, leaves existing ones alone. The catalog lives in
	// model.MigrateAll so production and the model/jobs TestMain
	// setups share one source of truth (G13 fix follow-up).
	if err := model.MigrateAll(global.AH_DB); err != nil {
		global.AH_LOG.Fatal("automigrate failed", zap.Error(err))
	}
	global.AH_LOG.Info("automigrate complete")
	r := initialize.InitRouter()

	// ---- scheduler (optional) ----
	var sched *core.Scheduler
	if global.AH_CONFIG.Scheduler.Enabled {
		sched = initialize.InitScheduler(mgr, global.AH_DB, analysisSvc, global.AH_NOTIFY_MGR, global.AH_FORECAST_SVC)
		global.AH_SCHED = sched
		if sched != nil {
			sched.Start()
			// Optional one-shot pass: drain every enabled job once at
			// boot so the catalog tables are populated before the first
			// cron tick. Useful for dev / smoke tests where the natural
			// cron schedule wouldn't fire inside the test window.
			if global.AH_CONFIG.Scheduler.WarmupOnStart {
				for _, j := range global.AH_CONFIG.Scheduler.Jobs {
					if !j.Enabled {
						continue
					}
					if !sched.Run(j.Name) {
						global.AH_LOG.Warn("warmup: unknown job, skipped",
							zap.String("name", j.Name),
						)
					}
				}
			}
		}
	}

	// ---- scheduler admin service (Phase G14.1) ----
	// Wires the DB-driven CRUD service that powers the admin UI.
	// Build it whenever db is up so the admin UI works even when
	// config.scheduler.enabled=false (changes will be persisted to
	// the DB; they just won't reach the live cron until the next
	// boot when scheduler is re-enabled). When sched is nil the
	// service skips the live re-registration step (applyToLiveScheduler
	// is a no-op).
	global.AH_SCHED_CFG_SVC = initialize.InitSchedulerConfigService(
		sched, global.AH_DB, mgr, analysisSvc, global.AH_NOTIFY_MGR, global.AH_FORECAST_SVC, global.AH_CHIP_SVC,
	)

	// ---- start HTTP server ----
	addr := fmt.Sprintf("%s:%d", global.AH_CONFIG.Server.Host, global.AH_CONFIG.Server.Port)
	srv := &http.Server{
		Addr:    addr,
		Handler: r,
	}

	go func() {
		global.AH_LOG.Info("http server listening", zap.String("addr", addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			global.AH_LOG.Fatal("server failed", zap.Error(err))
		}
	}()

	// ---- graceful shutdown ----
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	global.AH_LOG.Info("shutdown signal received, draining...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Scheduler first (stop firing new jobs before HTTP closes).
	if sched != nil {
		if err := sched.Stop(ctx); err != nil {
			global.AH_LOG.Warn("scheduler stop incomplete", zap.Error(err))
		}
	}

	// Stop the quote push ticker and close upgraded WebSocket clients.
	// net/http does not own hijacked WebSocket conns after upgrade, so
	// srv.Shutdown alone would leave them hanging until process exit.
	if wsCancel != nil {
		wsCancel()
	}
	if wsHub != nil {
		wsHub.Stop()
	}
	// G22.7: stop the job hub after the market hub. The order
	// doesn't strictly matter (each hub has its own runloop and
	// bus subscription) but stopping market first matches the
	// "longest-running" → "shortest-running" convention so any
	// late in-flight market tick doesn't try to reach a stopped
	// job hub. Both use the same bus, so once the bus is closed
	// (which we don't do explicitly — the process exit cleans
	// up) every subscription ends.
	if jobCancel != nil {
		jobCancel()
	}
	if jobHub != nil {
		jobHub.Stop()
	}

	// Drain in-flight async backtest workers before HTTP closes so
	// SIGTERM doesn't kill a half-finished run mid-persist. The
	// service is best-effort here — if workers don't finish in 5s
	// they get orphaned (their goroutines keep running until the
	// process exits). Phase G13.1.
	if global.AH_BACKTEST_SVC != nil {
		global.AH_BACKTEST_SVC.Wait()
	}

	if err := srv.Shutdown(ctx); err != nil {
		global.AH_LOG.Fatal("forced shutdown", zap.Error(err))
	}
	global.AH_LOG.Info("server exited cleanly")
}
