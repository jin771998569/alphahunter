package service

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/model"
)

// autoTradeTestDB mirrors the transaction-service test helper: an
// in-memory sqlite with all the tables the auto-trade pipeline
// touches. QuoteRealtime is added so latestClose() can read
// prices back.
func autoTradeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	// WARN log level is the G18-era default; explicitly silence to
	// avoid the GORM "SLOW SQL" lines cluttering test output.
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{}, &model.Portfolio{}, &model.Position{}, &model.PositionTransaction{},
		&model.QuoteRealtime{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// seedAutoTradeQuote inserts one quote_realtime row at time.Now().
// Renamed from `seedQuote` to avoid collision with the
// snapshot_service_test helper (same name, different signature).
func seedAutoTradeQuote(t *testing.T, db *gorm.DB, tsCode string, price decimal.Decimal) {
	t.Helper()
	if err := db.Create(&model.QuoteRealtime{
		TSCode:       tsCode,
		SnapshotTime: time.Now(),
		Price:        decimal.NewNullDecimal(price),
	}).Error; err != nil {
		t.Fatalf("seed quote: %v", err)
	}
}

// seedUser creates a User row (we need a real FK target for
// portfolio.user_id). G20.0 hardcodes userID=1 in the cron; the
// tests follow the same convention.
func seedUser(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&model.User{
		Username:     "testuser",
		PasswordHash: "x",
		IsActive:     1,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
}

func newAutoTradeSvc(t *testing.T, db *gorm.DB) *AutoTradeService {
	t.Helper()
	pf := NewPortfolioService(db)
	tr := NewTransactionService(db)
	return NewAutoTradeService(db, pf, tr, nil)
}

func TestAutoTrade_Execute_HoldSkips(t *testing.T) {
	db := autoTradeTestDB(t)
	svc := newAutoTradeSvc(t, db)
	pick := model.AIPick{ID: 1, TSCode: "600519.SH", Action: "hold", Confidence: decimal.NewFromFloat(0.5)}

	res, err := svc.Execute(context.Background(), pick, 1)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Action != "hold" {
		t.Errorf("Action = %q, want hold", res.Action)
	}
	if res.TransactionID != 0 {
		t.Errorf("hold should not write a transaction, got tx id=%d", res.TransactionID)
	}
	// No paper portfolio should have been created (hold doesn't need one).
	var cnt int64
	db.Model(&model.Portfolio{}).Count(&cnt)
	if cnt != 0 {
		t.Errorf("hold should not create paper portfolio, got %d", cnt)
	}
}

func TestAutoTrade_Execute_UnknownActionSkips(t *testing.T) {
	db := autoTradeTestDB(t)
	svc := newAutoTradeSvc(t, db)
	pick := model.AIPick{ID: 2, TSCode: "600519.SH", Action: "sideways", Confidence: decimal.NewFromFloat(0.5)}

	res, err := svc.Execute(context.Background(), pick, 1)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Action != "hold" {
		t.Errorf("Action = %q, want hold (unknown action)", res.Action)
	}
	if !contains(res.Note, "non-actionable") {
		t.Errorf("Note = %q, want it to mention non-actionable", res.Note)
	}
}

func TestAutoTrade_Execute_BuyFirstTime(t *testing.T) {
	db := autoTradeTestDB(t)
	seedUser(t, db)
	svc := newAutoTradeSvc(t, db)
	// price=50 (not 1500 — with 1M cash and 10% allocation, 100k/50=2000
	// shares = 20 lots, which fits the "happy path" assertion. At price=1500
	// the math is 100k/1500=66 shares → 0 lots → correctly skipped, but
	// that's covered by TestAutoTrade_Execute_BuyInsufficientCashSkips).
	seedAutoTradeQuote(t, db, "600519.SH", decimal.NewFromInt(50))
	pick := model.AIPick{ID: 10, TSCode: "600519.SH", Action: "buy", Confidence: decimal.NewFromFloat(0.7)}

	res, err := svc.Execute(context.Background(), pick, 1)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Action != "buy" {
		t.Errorf("Action = %q, want buy", res.Action)
	}
	if res.Shares != 2000 {
		t.Errorf("Shares = %d, want 2000 (10%% of 1M / 50 = 2000 lots)", res.Shares)
	}
	if res.TransactionID == 0 {
		t.Errorf("buy should write a transaction, got tx id=0")
	}
	// Paper portfolio auto-created.
	var ports []model.Portfolio
	db.Where("is_paper = ?", true).Find(&ports)
	if len(ports) != 1 {
		t.Fatalf("expected 1 paper portfolio, got %d", len(ports))
	}
	if ports[0].UserID != 1 {
		t.Errorf("paper portfolio user_id = %d, want 1", ports[0].UserID)
	}
	// Transaction is stamped with source + source_pick_id.
	var trans []model.PositionTransaction
	db.Find(&trans)
	if len(trans) != 1 {
		t.Fatalf("expected 1 transaction, got %d", len(trans))
	}
	if trans[0].Source != "auto_ai_pick" {
		t.Errorf("Source = %q, want auto_ai_pick", trans[0].Source)
	}
	if trans[0].SourcePickID == nil || *trans[0].SourcePickID != 10 {
		t.Errorf("SourcePickID = %v, want 10", trans[0].SourcePickID)
	}
}

func TestAutoTrade_Execute_BuyDCA(t *testing.T) {
	// Two buys at different prices → avg_cost = volume-weighted average.
	// ¥1M @ price 50, 10% = 100k/50 = 2000 shares.
	// Then add another buy at price 100 → 100k/100 = 1000 shares.
	// After both: position.shares=3000, avg_cost = (2000*50 + 1000*100)/3000
	//            = (100k + 100k)/3000 = 200000/3000 = 66.6667
	db := autoTradeTestDB(t)
	seedUser(t, db)
	svc := newAutoTradeSvc(t, db)
	seedAutoTradeQuote(t, db, "600519.SH", decimal.NewFromInt(50))

	_, err := svc.Execute(context.Background(), model.AIPick{
		ID: 20, TSCode: "600519.SH", Action: "buy", Confidence: decimal.NewFromFloat(0.7),
	}, 1)
	if err != nil {
		t.Fatalf("Execute buy1: %v", err)
	}

	// Update the latest quote to a new price (next bar).
	if err := db.Exec("DELETE FROM quote_realtime").Error; err != nil {
		t.Fatalf("clear quotes: %v", err)
	}
	seedAutoTradeQuote(t, db, "600519.SH", decimal.NewFromInt(100))

	_, err = svc.Execute(context.Background(), model.AIPick{
		ID: 21, TSCode: "600519.SH", Action: "buy", Confidence: decimal.NewFromFloat(0.7),
	}, 1)
	if err != nil {
		t.Fatalf("Execute buy2: %v", err)
	}

	var pos model.Position
	if err := db.Where("ts_code = ?", "600519.SH").First(&pos).Error; err != nil {
		t.Fatalf("find pos: %v", err)
	}
	if pos.Shares != 3000 {
		t.Errorf("Shares = %d, want 3000", pos.Shares)
	}
	// 2000*50 + 1000*100 = 200000, / 3000 = 66.6667 (repeating).
	// Decimal store/retrieve via sqlite has 1e-10ish rounding noise,
	// so use a tolerance rather than exact Equal.
	expected := decimal.NewFromInt(200000).Div(decimal.NewFromInt(3000))
	if diff := pos.AvgCost.Sub(expected).Abs(); diff.GreaterThan(decimal.NewFromFloat(1e-10)) {
		t.Errorf("AvgCost = %s, want %s (diff %s)", pos.AvgCost.String(), expected.String(), diff.String())
	}
	// Two transactions, both source='auto_ai_pick' with their pick IDs.
	var trans []model.PositionTransaction
	if err := db.Order("id ASC").Find(&trans).Error; err != nil {
		t.Fatalf("find trans: %v", err)
	}
	if len(trans) != 2 {
		t.Fatalf("expected 2 transactions, got %d", len(trans))
	}
	if trans[0].SourcePickID == nil || *trans[0].SourcePickID != 20 {
		t.Errorf("trans[0].SourcePickID = %v, want 20", trans[0].SourcePickID)
	}
	if trans[1].SourcePickID == nil || *trans[1].SourcePickID != 21 {
		t.Errorf("trans[1].SourcePickID = %v, want 21", trans[1].SourcePickID)
	}
}

func TestAutoTrade_Execute_SellClosesPosition(t *testing.T) {
	db := autoTradeTestDB(t)
	seedUser(t, db)
	svc := newAutoTradeSvc(t, db)
	seedAutoTradeQuote(t, db, "600519.SH", decimal.NewFromInt(50))

	// First, buy.
	_, err := svc.Execute(context.Background(), model.AIPick{
		ID: 30, TSCode: "600519.SH", Action: "buy", Confidence: decimal.NewFromFloat(0.7),
	}, 1)
	if err != nil {
		t.Fatalf("Execute buy: %v", err)
	}

	// Then sell — update the latest quote to a higher price (so realized
	// is positive and the test can assert on it).
	if err := db.Exec("DELETE FROM quote_realtime").Error; err != nil {
		t.Fatalf("clear quotes: %v", err)
	}
	seedAutoTradeQuote(t, db, "600519.SH", decimal.NewFromInt(100))

	res, err := svc.Execute(context.Background(), model.AIPick{
		ID: 31, TSCode: "600519.SH", Action: "sell", Confidence: decimal.NewFromFloat(0.7),
	}, 1)
	if err != nil {
		t.Fatalf("Execute sell: %v", err)
	}
	if res.Action != "sell" {
		t.Errorf("Action = %q, want sell", res.Action)
	}
	if res.Shares != 2000 {
		t.Errorf("Shares = %d, want 2000 (full close)", res.Shares)
	}
	// After sell, position.shares should be 0.
	var pos model.Position
	if err := db.Where("ts_code = ?", "600519.SH").First(&pos).Error; err != nil {
		t.Fatalf("find pos: %v", err)
	}
	if pos.Shares != 0 {
		t.Errorf("After sell position.shares = %d, want 0", pos.Shares)
	}
}

func TestAutoTrade_Execute_SellNoPositionSkips(t *testing.T) {
	db := autoTradeTestDB(t)
	seedUser(t, db)
	svc := newAutoTradeSvc(t, db)
	seedAutoTradeQuote(t, db, "600519.SH", decimal.NewFromInt(50))

	// Sell without a prior buy.
	res, err := svc.Execute(context.Background(), model.AIPick{
		ID: 40, TSCode: "600519.SH", Action: "sell", Confidence: decimal.NewFromFloat(0.7),
	}, 1)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Action != "skipped" {
		t.Errorf("Action = %q, want skipped", res.Action)
	}
	if !contains(res.Note, "no position to sell") {
		t.Errorf("Note = %q, want 'no position to sell'", res.Note)
	}
}

func TestAutoTrade_Execute_BuyInsufficientCashSkips(t *testing.T) {
	// price is so high that 10% of 1M can only afford 0 lots.
	// 10% of 1M = 100k. 1 lot @ price=200k = 200k → 0 lots (floor).
	db := autoTradeTestDB(t)
	seedUser(t, db)
	svc := newAutoTradeSvc(t, db)
	seedAutoTradeQuote(t, db, "999999.SH", decimal.NewFromInt(200_000)) // 200k/share
	pick := model.AIPick{ID: 50, TSCode: "999999.SH", Action: "buy", Confidence: decimal.NewFromFloat(0.7)}

	res, err := svc.Execute(context.Background(), pick, 1)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Action != "skipped" {
		t.Errorf("Action = %q, want skipped", res.Action)
	}
	if !contains(res.Note, "insufficient cash") {
		t.Errorf("Note = %q, want 'insufficient cash'", res.Note)
	}
	// No transaction should have been written.
	var cnt int64
	db.Model(&model.PositionTransaction{}).Count(&cnt)
	if cnt != 0 {
		t.Errorf("expected 0 transactions, got %d", cnt)
	}
}

func TestAutoTrade_Execute_NoQuoteSkips(t *testing.T) {
	db := autoTradeTestDB(t)
	seedUser(t, db)
	svc := newAutoTradeSvc(t, db)
	// No seedQuote — the table is empty.
	pick := model.AIPick{ID: 60, TSCode: "600519.SH", Action: "buy", Confidence: decimal.NewFromFloat(0.7)}

	res, err := svc.Execute(context.Background(), pick, 1)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Action != "skipped" {
		t.Errorf("Action = %q, want skipped", res.Action)
	}
	if !contains(res.Note, "no quote_realtime") {
		t.Errorf("Note = %q, want 'no quote_realtime'", res.Note)
	}
}

func TestAutoTrade_Execute_DuplicateShortCircuits(t *testing.T) {
	// Calling Execute twice with the same pick_id should hit
	// the dedup short-circuit on the second call.
	db := autoTradeTestDB(t)
	seedUser(t, db)
	svc := newAutoTradeSvc(t, db)
	seedAutoTradeQuote(t, db, "600519.SH", decimal.NewFromInt(50))
	pick := model.AIPick{ID: 70, TSCode: "600519.SH", Action: "buy", Confidence: decimal.NewFromFloat(0.7)}

	// First call: writes a transaction.
	res1, err := svc.Execute(context.Background(), pick, 1)
	if err != nil {
		t.Fatalf("Execute1: %v", err)
	}
	if res1.Action != "buy" {
		t.Fatalf("Execute1 Action = %q, want buy", res1.Action)
	}
	// Second call: dedup short-circuit.
	res2, err := svc.Execute(context.Background(), pick, 1)
	if err != nil {
		t.Fatalf("Execute2: %v", err)
	}
	if res2.Action != "duplicate" {
		t.Errorf("Execute2 Action = %q, want duplicate", res2.Action)
	}
	// Only 1 transaction total.
	var cnt int64
	db.Model(&model.PositionTransaction{}).Count(&cnt)
	if cnt != 1 {
		t.Errorf("expected 1 transaction after dedup, got %d", cnt)
	}
}

func TestAutoTrade_Execute_EnsurePaperPortfolioIdempotent(t *testing.T) {
	// Two Execute calls (different picks) should reuse the same
	// paper portfolio (not create two).
	db := autoTradeTestDB(t)
	seedUser(t, db)
	svc := newAutoTradeSvc(t, db)
	seedAutoTradeQuote(t, db, "600519.SH", decimal.NewFromInt(50))
	seedAutoTradeQuote(t, db, "000001.SZ", decimal.NewFromInt(50))

	_, _ = svc.Execute(context.Background(), model.AIPick{ID: 80, TSCode: "600519.SH", Action: "buy", Confidence: decimal.NewFromFloat(0.7)}, 1)
	_, _ = svc.Execute(context.Background(), model.AIPick{ID: 81, TSCode: "000001.SZ", Action: "buy", Confidence: decimal.NewFromFloat(0.7)}, 1)

	var ports []model.Portfolio
	if err := db.Where("is_paper = ?", true).Find(&ports).Error; err != nil {
		t.Fatalf("find ports: %v", err)
	}
	if len(ports) != 1 {
		t.Errorf("expected 1 paper portfolio, got %d", len(ports))
	}
}

// contains is a tiny helper to assert on substring presence
// in test failure messages (avoid pulling in strings.Contains
// import noise when the test file already imports a bunch).
func contains(haystack, needle string) bool {
	return len(needle) <= len(haystack) && (haystack == needle ||
		indexOf(haystack, needle) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
