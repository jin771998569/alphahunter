// Package router builds the Gin engine and registers all routes.
//
// Keep this file thin: route registration only, no business logic.
// New routes go here as features are added.
package router

import (
	"github.com/gin-gonic/gin"

	"alphahunter/api/v1"
	"alphahunter/core/metrics"
	"alphahunter/global"
	"alphahunter/middleware"
)

// InitRouter builds the Gin engine with middleware + routes.
//
// Middleware order matters:
//  1. ZapLogger     — captures status / latency after handler runs
//  2. Recovery      — catches panics in handlers
//  3. Cors          — handles preflight + adds CORS headers
//  4. Metrics       — records per-request counters + latency histograms
//     (Phase G13.6). Skips /ws/* + unknown routes;
//     see core/metrics/middleware.go for rationale.
//     Only added when config.metrics.enabled=true.
func InitRouter() *gin.Engine {
	gin.SetMode(global.AH_CONFIG.Server.Mode)

	// Base middleware chain (always on).
	chain := []gin.HandlerFunc{
		middleware.ZapLogger(),
		gin.Recovery(),
		middleware.Cors(),
	}
	// Append the metrics middleware if enabled. The conditional
	// happens at registration time (not at request time) so the
	// hot path has zero overhead when metrics is off.
	if global.AH_CONFIG.Metrics.Enabled {
		chain = append(chain, metrics.HTTPMiddleware())
	}
	// Append the per-IP rate limiter (Phase G22.6). Placed
	// AFTER metrics so 429s show up in http_requests_total
	// with the right status code. Disabled when both
	// requests_per_second=0 and burst=0 (G22.8 0-or-explicit
	// rule), or explicitly via enabled=false — no per-request
	// cost in either case. The middleware itself short-
	// circuits to c.Next() on disabled.
	rlCfg := global.AH_CONFIG.RateLimit
	if rlCfg.Enabled && (rlCfg.RequestsPerSecond > 0 && rlCfg.Burst > 0) {
		chain = append(chain, middleware.RateLimit(
			rlCfg.RequestsPerSecond,
			rlCfg.Burst,
			rlCfg.ExcludePaths,
		))
	}

	r := gin.New()
	r.Use(chain...)

	// Health (no /api prefix — k8s probe convention)
	r.GET("/health", v1.HealthHandler)

	// Prometheus scrape endpoint (Phase G13.6). Top-level (no /api
	// prefix) so Prometheus can scrape without the v1 namespace.
	// Path defaults to "/metrics" but is overridable via
	// config.metrics.path so operators can hide it on a non-guessable
	// URL if the listener is internet-facing.
	if global.AH_CONFIG.Metrics.Enabled {
		scrapePath := global.AH_CONFIG.Metrics.Path
		if scrapePath == "" {
			scrapePath = "/metrics"
		}
		r.GET(scrapePath, gin.WrapH(metrics.Handler()))
	}

	// Market WebSocket (Phase G13.2). Expose both /ws/market for
	// the Vite /ws proxy and /api/v1/ws/market for API-versioned clients.
	wsMarketHandler := v1.MakeMarketWSHandler(global.AH_WS_HUB)
	wsStatsHandler := v1.MakeWSStatsHandler(global.AH_WS_HUB)
	r.GET("/ws/market", wsMarketHandler)

	// G22.7: job-progress WebSocket. Expose both /ws/job for the
	// Vite /ws proxy and /api/v1/ws/job for API-versioned clients.
	// The handler is nil-hub-safe (returns 503), so this is safe
	// even when AH_JOB_HUB is uninitialized (config.ws.enabled=false).
	wsJobHandler := v1.MakeJobWSHandler(global.AH_JOB_HUB)
	wsJobStatsHandler := v1.MakeJobWSStatsHandler(global.AH_JOB_HUB)
	r.GET("/ws/job", wsJobHandler)

	// API v1 group
	apiV1 := r.Group("/api/v1")
	{
		// Diagnostics
		apiV1.GET("/stock/count", v1.StockCountHandler)
		apiV1.GET("/system/scheduler", v1.SchedulerHandler)
		apiV1.POST("/system/scheduler/run", v1.RunJobHandler)
		// Scheduler admin CRUD (Phase G14.1). Always mounted so
		// handlers can return a diagnostic 503 when DB-backed service
		// wiring is unavailable. The route paths live under
		// /system/scheduler/jobs so they don't
		// collide with the existing /system/scheduler snapshot or
		// /system/scheduler/run manual trigger.
		apiV1.GET("/system/scheduler/jobs", v1.ListSchedulerJobsHandler)
		apiV1.POST("/system/scheduler/jobs", v1.CreateSchedulerJobHandler)
		apiV1.GET("/system/scheduler/jobs/:name", v1.GetSchedulerJobHandler)
		apiV1.PUT("/system/scheduler/jobs/:name", v1.UpdateSchedulerJobHandler)
		apiV1.DELETE("/system/scheduler/jobs/:name", v1.DeleteSchedulerJobHandler)

		// Market data (Phase G4.2). All DB-first via service.MarketService;
		// the daily kline endpoint falls through to source.Manager on
		// DB miss and writes the result back.
		apiV1.GET("/stocks", v1.ListStocksHandler)
		// Batch quote endpoint must be registered before /stocks/:code;
		// otherwise Gin can route /stocks/quote to the wildcard handler.
		apiV1.GET("/stocks/quote", v1.GetQuotesBatchHandler)
		apiV1.GET("/stocks/:code", v1.GetStockHandler)
		apiV1.GET("/stocks/:code/kline", v1.GetKlineHandler)
		apiV1.GET("/stocks/:code/quote", v1.GetQuoteHandler)
		apiV1.GET("/indices", v1.ListIndicesHandler)
		// G24.4: swap in the level-filter handler. The G5
		// ListIndustriesWithLevelHandler sat unused while /industries
		// kept serving the G4 no-filter version, so ?level= was silently
		// ignored and every row came back regardless.
		apiV1.GET("/industries", v1.ListIndustriesWithLevelHandler)
		apiV1.GET("/ws/market", wsMarketHandler)
		apiV1.GET("/ws/stats", wsStatsHandler)
		// G22.7: /ws/job + diagnostics. Registered even when the
		// hub is nil (the handler returns 503 in that case), so
		// the route shape is stable regardless of config.
		apiV1.GET("/ws/job", wsJobHandler)
		apiV1.GET("/ws/job/stats", wsJobStatsHandler)

		// AI analysis (Phase G10.2). Reads global.AH_ANALYSIS_SVC;
		// returns 503 if LLM providers are not configured.
		apiV1.POST("/analyses", v1.CreateAnalysisHandler)
		apiV1.GET("/analyses", v1.ListAnalysesHandler)
		apiV1.GET("/analyses/:id", v1.GetAnalysisHandler)

		// Agent chat (Phase G10.9). Reads global.AH_AGENT_SVC.
		apiV1.GET("/agent/strategies", v1.ListStrategiesHandler)
		apiV1.POST("/agent/chat", v1.AgentChatHandler)
		apiV1.GET("/agent", v1.ListAgentConversationsHandler)
		apiV1.GET("/agent/:id", v1.GetAgentConversationHandler)

		// Technical analysis (Phase G11.4). Reads global.AH_TECH_SVC.
		// Distinct from /analyses (the LLM dashboard service) —
		// these endpoints run the pure indicator pipeline and return
		// structured indicators + signals + patterns without an LLM.
		apiV1.GET("/analysis/:ts_code", v1.GetTechAnalysisHandler)
		apiV1.POST("/analysis/batch", v1.PostBatchTechAnalysisHandler)

		// Financial (Phase G5, wired in G12.9). Reads
		// global.AH_FINANCIAL_SVC.
		apiV1.GET("/stocks/:code/financial", v1.GetFinancialSnapshotHandler)
		apiV1.GET("/stocks/:code/financial/history", v1.GetFinancialHistoryHandler)

		// Industry (Phase G5, wired in G12.9). Reads
		// global.AH_INDUSTRY_SVC.
		apiV1.GET("/industry/:code/stocks", v1.ListIndustryStocksHandler)

		// Backtest (Phase G12.3 sync + G13.1 async). Reads
		// global.AH_BACKTEST_SVC.
		apiV1.GET("/backtest/strategies", v1.ListBacktestStrategiesHandler)
		apiV1.POST("/backtest/run", v1.RunBacktestHandler)
		apiV1.POST("/backtest/async-run", v1.RunAsyncBacktestHandler)
		apiV1.GET("/backtest/runs", v1.ListBacktestRunsHandler)
		apiV1.GET("/backtest/runs/:id", v1.GetBacktestRunHandler)

		// Forecast (Phase G13.3). Reads global.AH_FORECAST_SVC.
		// /forecast/rank is a static path registered before the
		// /forecast/:code wildcard so Gin routes them independently.
		apiV1.GET("/forecast/rank", v1.GetForecastRankHandler)
		apiV1.GET("/forecast/:code", v1.GetForecastHandler)

		// Chip distribution (Phase G16.2). Reads global.AH_CHIP_SVC.
		// Read-through cache: the G16.3 nightly job populates the
		// persisted snapshots; on a miss the handler computes on
		// demand and writes back so the next request is a hit.
		apiV1.GET("/chip/:ts_code", v1.GetChipDistributionHandler)

		// Top list (Phase G17.4) — daily 龙虎榜 snapshot.
		// /top-list?date= lists the day's snapshot;
		// /top-list/code/:tsCode?days= returns one stock's history.
		// G25.2: ?fallback=1 walks back to the latest trading day
		// with data (weekend/holiday → Friday); /top-list/weekly
		// aggregates the calendar week per stock.
		apiV1.GET("/top-list", v1.GetTopListByDateHandler)
		apiV1.GET("/top-list/weekly", v1.GetTopListWeeklyHandler)
		apiV1.GET("/top-list/code/:tsCode", v1.GetTopListByCodeHandler)

		// ZT pool (Phase G17.4) — daily 涨停板 snapshot.
		// Same shape as top-list: list by date, history by code.
		apiV1.GET("/zt-pool", v1.GetZtPoolByDateHandler)
		apiV1.GET("/zt-pool/code/:tsCode", v1.GetZtPoolByCodeHandler)

		// 盘口 (Phase G18.4) — depth + large order + cancel signal.
		// 5 endpoints mirroring the G16 chip / G17 top_list shape:
		//   /depth/:tsCode                  → latest snapshot (20 rows)
		//   /depth/:tsCode/history?minutes= → time-windowed history
		//   /depth/:tsCode/aggregate?period=5m → bucketed volume profile
		//                                       (G18.x.a; used by
		//                                       G18.x.b frontend chart)
		//   /large-order/:tsCode?minutes=   → daily-aggregated history
		//   /cancel-signal/:tsCode?minutes= → recent cancel events
		// The frontend (G18.5) will consume these for the per-stock
		// 盘口 panel.
		apiV1.GET("/depth/:tsCode", v1.GetDepthByCodeHandler)
		apiV1.GET("/depth/:tsCode/history", v1.GetDepthHistoryHandler)
		apiV1.GET("/depth/:tsCode/aggregate", v1.GetDepthAggregateByCodeHandler)
		apiV1.GET("/large-order/:tsCode", v1.GetLargeOrderByCodeHandler)
		apiV1.GET("/cancel-signal/:tsCode", v1.GetCancelSignalByCodeHandler)

		// AI 选股 (Phase G19.1) — ai_pick table read + generate.
		//   /ai-pick?date=                     → all picks for a date
		//   /ai-pick/code/:tsCode?days=        → history for one code
		//   /ai-pick/code/:tsCode/latest       → most recent pick
		//   /ai-pick/generate                  → POST, trigger LLM call
		// The daily batch is done by the G19.3 cron job; the
		// /generate endpoint is for the admin UI's manual pick
		// button and ad-hoc debugging.
		apiV1.GET("/ai-pick", v1.GetAIPickByDateHandler)
		apiV1.GET("/ai-pick/generate", v1.GetAIPickByDateHandler) // mirror (in case frontend hits GET first)
		apiV1.POST("/ai-pick/generate", v1.PostAIPickGenerateHandler)
		apiV1.GET("/ai-pick/code/:tsCode", v1.GetAIPickByCodeHandler)
		apiV1.GET("/ai-pick/code/:tsCode/latest", v1.GetAIPickLatestByCodeHandler)

		// News / 公告流 (Phase G21.1) — news read endpoints.
		//   /news?date=                       → all news for a date
		//   /news/code/:tsCode?days=          → history for one code
		//   /news/code/:tsCode/latest?limit=  → most recent N
		// The daily batch is done by the G21.2 cron job.
		apiV1.GET("/news", v1.GetNewsByDateHandler)
		apiV1.GET("/news/code/:tsCode", v1.GetNewsByCodeHandler)
		apiV1.GET("/news/code/:tsCode/latest", v1.GetNewsLatestByCodeHandler)

		// Auth (Phase G7.1). Public routes (signup / login) live
		// outside the auth group; /me requires Auth middleware.
		// Registered before the auth-required group so the order is
		// explicit.
		if global.AH_AUTH_SVC != nil {
			authH := v1.NewAuthHandler(global.AH_AUTH_SVC)
			apiV1.POST("/auth/signup", authH.PostSignup)
			apiV1.POST("/auth/login", authH.PostLogin)
			// Auth-required group: every route registered here
			// demands a valid Bearer token. Phase G7.2+ adds more
			// per-user endpoints here.
			authed := apiV1.Group("", middleware.Auth(global.AH_AUTH_SVC))
			authed.GET("/auth/me", authH.GetMe)
			// AI screening workbench (G26). The research output is
			// user-facing and therefore follows the same auth boundary
			// as the frontend route.
			authed.GET("/screen/runs", v1.GetScreenRunsHandler)
			authed.GET("/screen/runs/:id", v1.GetScreenRunHandler)
			authed.GET("/screen/industries", v1.GetScreenIndustriesHandler)
			authed.GET("/screen/results", v1.GetScreenResultsHandler)
			if global.AH_KNOWLEDGE_SVC != nil {
				knowledgeH := v1.NewKnowledgeHandler(global.AH_KNOWLEDGE_SVC, global.AH_CONFIG.Knowledge.MaxUploadBytes)
				authed.POST("/knowledge/documents", knowledgeH.PostDocument)
				authed.GET("/knowledge/documents", knowledgeH.ListDocuments)
				authed.GET("/knowledge/documents/:id", knowledgeH.GetDocument)
				authed.DELETE("/knowledge/documents/:id", knowledgeH.DeleteDocument)
				authed.GET("/knowledge/search", knowledgeH.Search)
			}
			if global.AH_MARKET_FACTS_SVC != nil {
				factsH := v1.NewMarketFactsHandler(global.AH_MARKET_FACTS_SVC)
				authed.GET("/facts/latest", factsH.GetLatest)
				authed.GET("/facts/history", factsH.GetHistory)
				authed.GET("/facts/conflicts", factsH.GetConflicts)
			}
			if global.AH_WATCHLIST_SVC != nil {
				wlH := v1.NewWatchlistHandler(global.AH_WATCHLIST_SVC)
				authed.GET("/watchlist", wlH.GetWatchlist)
				authed.POST("/watchlist", wlH.PostWatchlist)
				authed.POST("/watchlist/many", wlH.PostWatchlistMany)
				authed.PATCH("/watchlist/:id", wlH.PatchWatchlist)
				authed.DELETE("/watchlist/:id", wlH.DeleteWatchlist)
			}
			if global.AH_PORTFOLIO_SVC != nil {
				pfH := v1.NewPortfolioHandler(global.AH_PORTFOLIO_SVC)
				authed.GET("/portfolios", pfH.GetPortfolios)
				authed.POST("/portfolios", pfH.PostPortfolio)
				authed.GET("/portfolios/:id", pfH.GetPortfolio)
				authed.PATCH("/portfolios/:id", pfH.PatchPortfolio)
				authed.DELETE("/portfolios/:id", pfH.DeletePortfolio)
			}
			if global.AH_POSITION_SVC != nil {
				posH := v1.NewPositionHandler(global.AH_POSITION_SVC)
				// /portfolios/:id/positions 嵌套路由
				authed.GET("/portfolios/:id/positions", posH.GetPositions)
				authed.POST("/portfolios/:id/positions", posH.PostPosition)
				authed.DELETE("/portfolios/:id/positions/:pos_id", posH.DeletePosition)
				authed.GET("/portfolios/:id/summary", posH.GetPortfolioSummary)
			}
			if global.AH_TRANSACTION_SVC != nil {
				transH := v1.NewTransactionHandler(global.AH_TRANSACTION_SVC)
				// G7.6：buy/sell transaction log（per portfolio）
				authed.POST("/portfolios/:id/transactions", transH.PostTransaction)
				authed.GET("/portfolios/:id/transactions", transH.GetTransactions)
			}
			if global.AH_SNAPSHOT_SVC != nil {
				snapH := v1.NewSnapshotHandler(global.AH_SNAPSHOT_SVC)
				// G7.7：portfolio snapshot（daily value roll-up + 收益率曲线）
				authed.GET("/portfolios/:id/snapshots", snapH.GetSnapshots)
				authed.POST("/portfolios/:id/snapshots", snapH.PostSnapshot)
			}
			// Paper-trade analytics (Phase G20.3a) — read-only
			// dashboard data over the G7 portfolio / position /
			// position_transaction tables filtered to is_paper=1.
			// Backing service: service.PaperTradeService. No write
			// paths; the G20.2 cron auto-trades and the G20.0
			// service auto-seeds the paper portfolio.
			//   /paper-trade/summary        → snapshot
			//   /paper-trade/win-rate?days= → directional-correct count
			//   /paper-trade/equity-curve?days= → daily value + 沪深300
			// G24.2: must stay inside the authed group — the handlers
			// read middleware.CtxUserID and 401 when it's unset, so
			// mounting them on apiV1 (no Auth) 401'd every request,
			// valid Bearer token included.
			if global.AH_PAPER_TRADE_SVC != nil {
				paperH := v1.NewPaperTradeHandler(global.AH_PAPER_TRADE_SVC)
				authed.GET("/paper-trade/summary", paperH.GetPaperTradeSummary)
				authed.GET("/paper-trade/win-rate", paperH.GetPaperTradeWinRate)
				authed.GET("/paper-trade/equity-curve", paperH.GetPaperTradeEquityCurve)
			}
			// G18.10 extra signals (orderbook imbalance + spread
			// widening + book lock) — same shape as cancel-signal:
			//   /orderbook-imbalance/:tsCode?minutes= → extreme buy/sell
			//   /spread-signal/:tsCode?minutes=        → widening events
			//   /book-lock/:tsCode?minutes=            → crossed/locked L1 events
			// Backing service: G18.10a OrderBookImbalanceService +
			// SpreadSignalService + G18.10 cleanup
			// BookLockSignalService. No write paths; the
			// extra_signals_sync cron writes the data.
			// G24.3: must stay inside the authed group — the handlers
			// read middleware.CtxUserID and 401 when it's unset, so
			// mounting them on apiV1 (no Auth) 401'd every request,
			// valid Bearer token included (same bug class as the
			// G24.2 paper-trade fix).
			authed.GET("/orderbook-imbalance/:tsCode", v1.GetOrderBookImbalanceByCodeHandler)
			authed.GET("/spread-signal/:tsCode", v1.GetSpreadSignalByCodeHandler)
			authed.GET("/book-lock/:tsCode", v1.GetBookLockSignalByCodeHandler)
		}
	}

	return r
}
