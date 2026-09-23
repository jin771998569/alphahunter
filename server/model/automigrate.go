package model

import "gorm.io/gorm"

// MigrateAll runs GORM AutoMigrate against every persistent model in
// this package, creating tables / columns / indexes that don't yet
// exist and leaving existing schema alone. Idempotent — safe to call
// on every process boot and every test setup.
//
// Single source of truth for the AutoMigrate catalog. main.go's
// bootstrap and the model_test.go / job_log_test.go TestMain setups
// both call this helper so production and test environments stay in
// lockstep with the Go struct tags.
//
// Phase G13 fix follow-up: previously the model list lived inline in
// main.go only, and the TestMain setups relied on the operator having
// run alembic / `make run` once before `go test`. That coupling bit
// any contributor who wiped their DB — 8 G7 / forecast / job_log
// tables stayed missing until the next production boot. Centralising
// it here removes that foot-gun.
func MigrateAll(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	return db.AutoMigrate(
		// Catalog / market (G1)
		&Stock{}, &IndexBasic{}, &Industry{},
		&KlineDaily{}, &Kline30M{}, &QuoteRealtime{},
		// Financial (G5)
		&FinancialBalance{}, &FinancialCashflow{},
		&FinancialIncome{}, &FinancialIndicator{},
		// Forecast (G6)
		&Prediction{}, &ModelTraining{},
		// AI analysis (G10.2)
		&AnalysisReport{}, &IndustrySnapshot{},
		// AI stock selection (G26) — industry snapshots are extended
		// with deterministic factor values and degradation warnings.
		// Agent chat (G10.9)
		&AgentConversation{},
		// Technical analysis (G11.4)
		&TechAnalysisResult{}, &SignalPoint{},
		// Backtest (G12.3)
		&BacktestRun{}, &BacktestTrade{},
		// Chip distribution (G16.1)
		&ChipDistributionResult{},
		// Top-list & limit-up pool (G17.0)
		&TopList{}, &ZtPool{},
		// Market depth / large order / cancel signal (G18.0)
		&DepthSnapshot{}, &LargeOrder{}, &CancelSignal{},
		&OrderBookImbalance{}, &SpreadSignal{}, &BookLockSignal{},
		// AI stock picks (G19.0) — LLM-generated buy/sell/hold
		// signals with confidence + reason + raw response.
		&AIPick{},
		// AI stock selection (G26)
		&ScreenRun{}, &ScreenResult{},
		&PickEvaluation{},
		// News / 公告流 (G21.0) — persisted news + announcements
		// for each stock, with sentiment + category + source. The
		// natural key is (ts_code, source, title) — re-fetches of
		// the same article are deduped at the unique index.
		&News{},
		// Knowledge foundation (G23.0)
		&KnowledgeDocument{}, &KnowledgeChunk{},
		// Market facts (G23.1)
		&MarketFact{}, &MarketFactSource{},
		// User domain (G7)
		&User{}, &Watchlist{},
		&Portfolio{}, &Position{}, &PositionTransaction{},
		&PortfolioSnapshot{},
		// Scheduler job log (G3)
		&JobLog{},
		// Scheduler config (G14.1) — DB-driven cron spec / enabled
		// flag, edited via the admin /scheduler page. The yaml's
		// scheduler.jobs[] is only the one-time seed for this table.
		&SchedulerJob{},
	)
}
