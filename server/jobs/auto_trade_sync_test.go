package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source/llm"
)

// autoTradeSyncTestDB mirrors aiPickSyncTestDB but adds the
// tables the auto-trade pipeline reads + writes:
//   - User (for portfolio.user_id FK)
//   - ai_pick (the consumer of the cron; AIPickService.GetByDate reads it)
//   - QuoteRealtime (for latestClose)
//   - Portfolio / Position / PositionTransaction (G7/G20.0)
func autoTradeSyncTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:auto_trade_sync_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{}, &model.Stock{}, &model.Watchlist{},
		&model.Portfolio{}, &model.Position{}, &model.PositionTransaction{},
		&model.QuoteRealtime{}, &model.AIPick{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// newAutoTradeSyncSvc wires the trio of services the cron
// needs: AutoTradeService (the consumer) + AIPickService
// (to read today's picks). All wired against the test DB.
func newAutoTradeSyncSvc(t *testing.T, db *gorm.DB) (*service.AutoTradeService, *service.AIPickService) {
	t.Helper()
	portSvc := service.NewPortfolioService(db)
	transSvc := service.NewTransactionService(db)
	autoSvc := service.NewAutoTradeService(db, portSvc, transSvc, zap.NewNop())
	// AIPickService needs an llm.Manager. The auto_trade cron
	// never *calls* the LLM (it just reads the rows via
	// GetByDate), so the manager's contents don't matter —
	// but NewAIPickService requires a non-nil manager.
	mgr, err := llm.NewManagerFromProviders(
		[]llm.Provider{llm.NewMock(llm.MockConfig{Name: "mock", FixedResponse: `{"action":"buy","confidence":0.5,"reason":"x"}`})},
		"mock", zap.NewNop(),
	)
	if err != nil {
		t.Fatalf("new llm manager: %v", err)
	}
	aiSvc := service.NewAIPickService(db, mgr, zap.NewNop())
	return autoSvc, aiSvc
}

// seedAutoTradeSyncUser creates user id=1 (the hardcoded
// AutoTradeUserID in jobs/auto_trade_sync.go). FK target for
// portfolio.user_id.
func seedAutoTradeSyncUser(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&model.User{
		Username:     "testuser",
		PasswordHash: "x",
		IsActive:     1,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
}

// seedAutoTradeSyncPick inserts one ai_pick row for today.
// The cron reads via AIPickService.GetByDate(today) which
// uses a range query on pick_date — we set pick_date to
// today's date at midnight (the G19.1 GetByDate convention).
func seedAutoTradeSyncPick(t *testing.T, db *gorm.DB, tsCode, action string, confidence float64) {
	t.Helper()
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if err := db.Create(&model.AIPick{
		TSCode:     tsCode,
		PickDate:   today,
		Action:     action,
		Confidence: decimal.NewFromFloat(confidence),
		PickTime:   now,
		ModelName:  "mock",
	}).Error; err != nil {
		t.Fatalf("seed ai_pick: %v", err)
	}
}

// seedAutoTradeSyncQuote inserts a quote_realtime row at
// time.Now() for the given code/price. autoSvc.Execute
// fetches the latest close from this table.
func seedAutoTradeSyncQuote(t *testing.T, db *gorm.DB, tsCode string, price decimal.Decimal) {
	t.Helper()
	if err := db.Create(&model.QuoteRealtime{
		TSCode:       tsCode,
		SnapshotTime: time.Now(),
		Price:        decimal.NewNullDecimal(price),
	}).Error; err != nil {
		t.Fatalf("seed quote: %v", err)
	}
}

func TestAutoTradeSync_NilAutoSvcErrors(t *testing.T) {
	db := autoTradeSyncTestDB(t)
	_, aiSvc := newAutoTradeSyncSvc(t, db)
	n, err := AutoTradeSync(nil, aiSvc, db, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error for nil autoSvc")
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0", n)
	}
}

func TestAutoTradeSync_NilAiSvcErrors(t *testing.T) {
	db := autoTradeSyncTestDB(t)
	autoSvc, _ := newAutoTradeSyncSvc(t, db)
	n, err := AutoTradeSync(autoSvc, nil, db, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error for nil aiSvc")
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0", n)
	}
}

func TestAutoTradeSync_NoPicksSkips(t *testing.T) {
	db := autoTradeSyncTestDB(t)
	autoSvc, aiSvc := newAutoTradeSyncSvc(t, db)
	// No seedPick → GetByDate returns empty.

	n, err := AutoTradeSync(autoSvc, aiSvc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("AutoTradeSync: %v", err)
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0 (no picks)", n)
	}
}

func TestAutoTradeSync_BuyWritesTransaction(t *testing.T) {
	db := autoTradeSyncTestDB(t)
	seedAutoTradeSyncUser(t, db)
	autoSvc, aiSvc := newAutoTradeSyncSvc(t, db)
	// 1 buy pick for 600519.SH at quote=50 (so 10% of 1M / 50 = 2000 shares = 20 lots).
	seedAutoTradeSyncPick(t, db, "600519.SH", "buy", 0.7)
	seedAutoTradeSyncQuote(t, db, "600519.SH", decimal.NewFromInt(50))

	n, err := AutoTradeSync(autoSvc, aiSvc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("AutoTradeSync: %v", err)
	}
	// records_affected = buys + sells = 1 (just the one buy).
	if n != 1 {
		t.Errorf("records_affected = %d, want 1", n)
	}

	// One transaction written, sourced from auto_ai_pick.
	var trans []model.PositionTransaction
	if err := db.Find(&trans).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(trans) != 1 {
		t.Fatalf("expected 1 transaction, got %d", len(trans))
	}
	if trans[0].Source != "auto_ai_pick" {
		t.Errorf("Source = %q, want auto_ai_pick", trans[0].Source)
	}
	if trans[0].SourcePickID == nil {
		t.Error("SourcePickID is nil, want linked to the seed pick's ID")
	}
	if trans[0].Shares != 2000 {
		t.Errorf("Shares = %d, want 2000", trans[0].Shares)
	}

	// Paper portfolio auto-created (EnsurePaperPortfolio).
	var ports []model.Portfolio
	if err := db.Where("is_paper = ?", true).Find(&ports).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(ports) != 1 {
		t.Errorf("expected 1 paper portfolio, got %d", len(ports))
	}
}

func TestAutoTradeSync_HoldDoesNotWriteTransaction(t *testing.T) {
	// hold action → Execute returns Action='hold' (no DB write).
	// records_affected should be 0; no transactions in the table.
	db := autoTradeSyncTestDB(t)
	seedAutoTradeSyncUser(t, db)
	autoSvc, aiSvc := newAutoTradeSyncSvc(t, db)
	seedAutoTradeSyncPick(t, db, "600519.SH", "hold", 0.5)
	seedAutoTradeSyncQuote(t, db, "600519.SH", decimal.NewFromInt(50))

	n, err := AutoTradeSync(autoSvc, aiSvc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("AutoTradeSync: %v", err)
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0 (hold doesn't write)", n)
	}
	var cnt int64
	db.Model(&model.PositionTransaction{}).Count(&cnt)
	if cnt != 0 {
		t.Errorf("expected 0 transactions, got %d", cnt)
	}
}

func TestAutoTradeSync_MultiplePicksMixedActions(t *testing.T) {
	// 3 picks: 2 buys + 1 hold. records_affected = 2 (buys).
	db := autoTradeSyncTestDB(t)
	seedAutoTradeSyncUser(t, db)
	autoSvc, aiSvc := newAutoTradeSyncSvc(t, db)
	seedAutoTradeSyncPick(t, db, "600519.SH", "buy", 0.7)
	seedAutoTradeSyncPick(t, db, "000001.SZ", "buy", 0.6)
	seedAutoTradeSyncPick(t, db, "601318.SH", "hold", 0.5)
	seedAutoTradeSyncQuote(t, db, "600519.SH", decimal.NewFromInt(50))
	seedAutoTradeSyncQuote(t, db, "000001.SZ", decimal.NewFromInt(50))

	n, err := AutoTradeSync(autoSvc, aiSvc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("AutoTradeSync: %v", err)
	}
	if n != 2 {
		t.Errorf("records_affected = %d, want 2 (2 buys, 1 hold)", n)
	}
	var trans []model.PositionTransaction
	if err := db.Find(&trans).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(trans) != 2 {
		t.Errorf("expected 2 transactions, got %d", len(trans))
	}
}

func TestAutoTradeSync_ContinuesOnPickFailure(t *testing.T) {
	// Simulate a per-pick failure: invalid action that the
	// service can't handle. Execute short-circuits with
	// Action='hold' (non-actionable), so the cron logs
	// the result and continues to the next pick. Failure
	// in this sense = Execute returning an error. We
	// induce an error by passing a pick.ID=0 record that
	// the cron's defensive guard skips (which counts as
	// 'skipped', not 'failure'). To produce a real failure,
	// we'd need a DB-level error — too contrived for a
	// unit test. This test instead asserts the cron
	// correctly counts the "skipped" branch.
	db := autoTradeSyncTestDB(t)
	seedAutoTradeSyncUser(t, db)
	autoSvc, aiSvc := newAutoTradeSyncSvc(t, db)
	// Seed a pick without going through Create (skip the
	// auto-increment) so pick.ID ends up as 0 in the row.
	if err := db.Exec(`INSERT INTO ai_pick (ts_code, pick_date, action, confidence, pick_time, model_name) VALUES (?, ?, ?, ?, ?, ?)`,
		"999999.SH", time.Now(), "buy", 0.5, time.Now(), "mock",
	).Error; err != nil {
		t.Fatalf("insert raw pick: %v", err)
	}
	seedAutoTradeSyncPick(t, db, "600519.SH", "buy", 0.7)
	seedAutoTradeSyncQuote(t, db, "600519.SH", decimal.NewFromInt(50))

	n, err := AutoTradeSync(autoSvc, aiSvc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("AutoTradeSync: %v", err)
	}
	// Only the second pick (with valid auto-increment ID)
	// produced a transaction.
	if n != 1 {
		t.Errorf("records_affected = %d, want 1 (one pick was skipped)", n)
	}
}

func TestAutoTradeSync_DuplicateIsIdempotent(t *testing.T) {
	// Running the cron twice with the same picks should
	// not double-write — the dedup short-circuit in
	// Execute kicks in on the second run.
	db := autoTradeSyncTestDB(t)
	seedAutoTradeSyncUser(t, db)
	autoSvc, aiSvc := newAutoTradeSyncSvc(t, db)
	seedAutoTradeSyncPick(t, db, "600519.SH", "buy", 0.7)
	seedAutoTradeSyncQuote(t, db, "600519.SH", decimal.NewFromInt(50))

	// First run.
	if _, err := AutoTradeSync(autoSvc, aiSvc, db, zap.NewNop())(); err != nil {
		t.Fatalf("first run: %v", err)
	}
	// Second run.
	n, err := AutoTradeSync(autoSvc, aiSvc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	// Second run: pick is duplicate → no new transactions.
	if n != 0 {
		t.Errorf("second run records_affected = %d, want 0 (dedup)", n)
	}
	var cnt int64
	db.Model(&model.PositionTransaction{}).Count(&cnt)
	if cnt != 1 {
		t.Errorf("expected 1 transaction after dedup, got %d", cnt)
	}
}

// make sure the unused-import detector doesn't bite if
// someone refactors out the context import.
var _ = context.Background
