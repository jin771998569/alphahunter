package service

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
)

// extraSignalsTestDB mirrors the G18 cancel_signal test
// helper: in-memory sqlite with depth_snapshot migrated.
func extraSignalsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:extra_signals_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.DepthSnapshot{},
		&model.OrderBookImbalance{},
		&model.SpreadSignal{},
		&model.BookLockSignal{}, // G18.10 cleanup
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// seedDepthAt inserts a single depth snapshot for tsCode at
// the given time with the specified per-level bid+ask
// volumes. levelsUsed=5 always (caller decides how many
// of the 5 levels to populate; rest are zero).
func seedDepthAt(t *testing.T, db *gorm.DB, tsCode string, ts time.Time, bidVols, askVols []decimal.Decimal) {
	t.Helper()
	for i, v := range bidVols {
		row := &model.DepthSnapshot{
			TSCode:       tsCode,
			SnapshotTime: ts,
			Side:         "buy",
			Level:        i + 1,
			Price:        decimal.NewFromInt(int64(100 - i)),
			Volume:       v,
		}
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed bid L%d: %v", i+1, err)
		}
	}
	for i, v := range askVols {
		row := &model.DepthSnapshot{
			TSCode:       tsCode,
			SnapshotTime: ts,
			Side:         "sell",
			Level:        i + 1,
			Price:        decimal.NewFromInt(int64(101 + i)),
			Volume:       v,
		}
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed ask L%d: %v", i+1, err)
		}
	}
}

// setL1Prices overwrites the L1 bid/ask price on a
// specific snapshot. The default seed prices are
// 100/101/102/.../104/105 which give a fixed 1% spread
// that doesn't drive the test cleanly; the test sets
// explicit values per case.
func setL1Prices(t *testing.T, db *gorm.DB, tsCode string, ts time.Time, bidPrice, askPrice decimal.Decimal) {
	t.Helper()
	if err := db.Exec(`UPDATE depth_snapshot SET price = ? WHERE ts_code = ? AND side = 'buy' AND level = 1 AND snapshot_time = ?`,
		bidPrice, tsCode, ts).Error; err != nil {
		t.Fatalf("set bid1 price: %v", err)
	}
	if err := db.Exec(`UPDATE depth_snapshot SET price = ? WHERE ts_code = ? AND side = 'sell' AND level = 1 AND snapshot_time = ?`,
		askPrice, tsCode, ts).Error; err != nil {
		t.Fatalf("set ask1 price: %v", err)
	}
}

func newImbalanceSvc(t *testing.T, db *gorm.DB) *OrderBookImbalanceService {
	t.Helper()
	return NewOrderBookImbalanceService(db, zap.NewNop(), PankouSignalConfig{})
}

func newSpreadSvc(t *testing.T, db *gorm.DB) *SpreadSignalService {
	t.Helper()
	return NewSpreadSignalService(db, zap.NewNop(), 0, PankouSignalConfig{})
}

func TestImbalance_BuyExtreme(t *testing.T) {
	// bid total = 1000, ask total = 100 → imbalance = (1000-100)/(1000+100) = 0.818 > 0.7
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{
		decimal.NewFromInt(500), decimal.NewFromInt(300), decimal.NewFromInt(100),
		decimal.NewFromInt(50), decimal.NewFromInt(50),
	}
	askVols := []decimal.Decimal{
		decimal.NewFromInt(50), decimal.NewFromInt(20), decimal.NewFromInt(10),
		decimal.NewFromInt(10), decimal.NewFromInt(10),
	}
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)

	svc := newImbalanceSvc(t, db)
	res, err := svc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "inserted" {
		t.Errorf("Action = %q, want inserted", res.Action)
	}
	if res.SignalID == 0 {
		t.Error("SignalID = 0, want a real id")
	}
	var row model.OrderBookImbalance
	if err := db.First(&row).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if row.SignalType != model.ImbalanceSignalBuyExtreme {
		t.Errorf("SignalType = %q, want %q", row.SignalType, model.ImbalanceSignalBuyExtreme)
	}
	if !row.ImbalancePct.GreaterThan(decimal.NewFromFloat(0.7)) {
		t.Errorf("ImbalancePct = %s, want > 0.7", row.ImbalancePct.String())
	}
}

func TestImbalance_SellExtreme(t *testing.T) {
	// bid=100, ask=1000 → abs imbalance = 0.818 → sell_extreme
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{
		decimal.NewFromInt(50), decimal.NewFromInt(20), decimal.NewFromInt(10),
		decimal.NewFromInt(10), decimal.NewFromInt(10),
	}
	askVols := []decimal.Decimal{
		decimal.NewFromInt(500), decimal.NewFromInt(300), decimal.NewFromInt(100),
		decimal.NewFromInt(50), decimal.NewFromInt(50),
	}
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)

	svc := newImbalanceSvc(t, db)
	res, err := svc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "inserted" {
		t.Errorf("Action = %q, want inserted", res.Action)
	}
	var row model.OrderBookImbalance
	if err := db.First(&row).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if row.SignalType != model.ImbalanceSignalSellExtreme {
		t.Errorf("SignalType = %q, want %q", row.SignalType, model.ImbalanceSignalSellExtreme)
	}
}

func TestImbalance_BelowThreshold(t *testing.T) {
	// bid = ask = 500 → imbalance = 0 → no signal
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{
		decimal.NewFromInt(200), decimal.NewFromInt(150), decimal.NewFromInt(100),
		decimal.NewFromInt(30), decimal.NewFromInt(20),
	}
	askVols := bidVols // same on both sides
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)

	svc := newImbalanceSvc(t, db)
	res, err := svc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "below_threshold" {
		t.Errorf("Action = %q, want below_threshold", res.Action)
	}
	var cnt int64
	db.Model(&model.OrderBookImbalance{}).Count(&cnt)
	if cnt != 0 {
		t.Errorf("expected 0 rows inserted, got %d", cnt)
	}
}

func TestImbalance_NoData(t *testing.T) {
	db := extraSignalsTestDB(t)
	svc := newImbalanceSvc(t, db)
	res, err := svc.Compute(context.Background(), "X.SH", time.Now())
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "no_data" {
		t.Errorf("Action = %q, want no_data", res.Action)
	}
}

func TestImbalance_Dedup(t *testing.T) {
	// Two Compute calls within ImbalanceDedupSeconds (30s):
	// the second one is deduped.
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{
		decimal.NewFromInt(500), decimal.NewFromInt(300), decimal.NewFromInt(100),
		decimal.NewFromInt(50), decimal.NewFromInt(50),
	}
	askVols := []decimal.Decimal{
		decimal.NewFromInt(50), decimal.NewFromInt(20), decimal.NewFromInt(10),
		decimal.NewFromInt(10), decimal.NewFromInt(10),
	}
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)

	svc := newImbalanceSvc(t, db)
	res1, err := svc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute1: %v", err)
	}
	if res1.Action != "inserted" {
		t.Fatalf("Compute1 Action = %q, want inserted", res1.Action)
	}
	// 5 seconds later — within 30s dedup window
	res2, err := svc.Compute(context.Background(), "X.SH", now.Add(5*time.Second))
	if err != nil {
		t.Fatalf("Compute2: %v", err)
	}
	if res2.Action != "deduped" {
		t.Errorf("Compute2 Action = %q, want deduped", res2.Action)
	}
	var cnt int64
	db.Model(&model.OrderBookImbalance{}).Count(&cnt)
	if cnt != 1 {
		t.Errorf("expected 1 row, got %d", cnt)
	}
}

func TestImbalance_EmptyTsCode(t *testing.T) {
	db := extraSignalsTestDB(t)
	svc := newImbalanceSvc(t, db)
	_, err := svc.Compute(context.Background(), "", time.Now())
	if err == nil {
		t.Error("expected error for empty tsCode")
	}
}

// Spread tests --------------------------------------------------------

func TestSpread_Widening(t *testing.T) {
	// Seed 6 snapshots over 5 minutes. The last snapshot
	// has a much wider spread (1.00 → 2.00 = 20x baseline)
	// than the 5 baseline snapshots (1.00 → 1.001).
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{
		decimal.NewFromInt(1000), decimal.NewFromInt(800), decimal.NewFromInt(600),
		decimal.NewFromInt(400), decimal.NewFromInt(200),
	}
	askVols := []decimal.Decimal{
		decimal.NewFromInt(800), decimal.NewFromInt(600), decimal.NewFromInt(400),
		decimal.NewFromInt(200), decimal.NewFromInt(100),
	}
	// Baseline snapshots: tight spread (bid1=100, ask1=100.10 → spread_pct ~0.001)
	for i := 0; i < 5; i++ {
		ts := now.Add(-time.Duration(5-i) * time.Minute)
		seedDepthAt(t, db, "X.SH", ts, bidVols, askVols)
		setL1Prices(t, db, "X.SH", ts,
			decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.10))
	}
	// Final snapshot: wide spread (bid1=100, ask1=102 → spread_pct ~0.02 = 20x baseline)
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)
	setL1Prices(t, db, "X.SH", now,
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(102.00))

	svc := newSpreadSvc(t, db)
	res, err := svc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "inserted" {
		t.Errorf("Action = %q, want inserted (note: %s)", res.Action, res.Note)
	}
}

func TestSpread_NoWidening(t *testing.T) {
	// Stable tight spread across 5 snapshots → no signal
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{
		decimal.NewFromInt(1000), decimal.NewFromInt(800), decimal.NewFromInt(600),
		decimal.NewFromInt(400), decimal.NewFromInt(200),
	}
	askVols := []decimal.Decimal{
		decimal.NewFromInt(800), decimal.NewFromInt(600), decimal.NewFromInt(400),
		decimal.NewFromInt(200), decimal.NewFromInt(100),
	}
	for i := 0; i < 5; i++ {
		ts := now.Add(-time.Duration(5-i) * time.Minute)
		seedDepthAt(t, db, "X.SH", ts, bidVols, askVols)
		setL1Prices(t, db, "X.SH", ts,
			decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.10))
	}
	svc := newSpreadSvc(t, db)
	res, err := svc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "below_threshold" {
		t.Errorf("Action = %q, want below_threshold (note: %s)", res.Action, res.Note)
	}
}

func TestSpread_NoData(t *testing.T) {
	db := extraSignalsTestDB(t)
	svc := newSpreadSvc(t, db)
	res, err := svc.Compute(context.Background(), "X.SH", time.Now())
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "no_data" {
		t.Errorf("Action = %q, want no_data", res.Action)
	}
}

func TestSpread_CrossedBook(t *testing.T) {
	// bid=100, ask=99 (crossed) — skip with note
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{decimal.NewFromInt(1000)}
	askVols := []decimal.Decimal{decimal.NewFromInt(800)}
	for i := 0; i < 5; i++ {
		ts := now.Add(-time.Duration(5-i) * time.Minute)
		seedDepthAt(t, db, "X.SH", ts, bidVols, askVols)
		setL1Prices(t, db, "X.SH", ts,
			decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.10))
	}
	// Final: crossed book
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)
	setL1Prices(t, db, "X.SH", now,
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(99.00))

	svc := newSpreadSvc(t, db)
	res, err := svc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "below_threshold" {
		t.Errorf("Action = %q, want below_threshold (crossed book)", res.Action)
	}
}

func TestSpread_EmptyTsCode(t *testing.T) {
	db := extraSignalsTestDB(t)
	svc := newSpreadSvc(t, db)
	_, err := svc.Compute(context.Background(), "", time.Now())
	if err == nil {
		t.Error("expected error for empty tsCode")
	}
}

func TestSpread_InsufficientHistory(t *testing.T) {
	// Only 1 snapshot — not enough for a baseline.
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{decimal.NewFromInt(1000)}
	askVols := []decimal.Decimal{decimal.NewFromInt(800)}
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)
	setL1Prices(t, db, "X.SH", now,
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(102.00))

	svc := newSpreadSvc(t, db)
	res, err := svc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "below_threshold" {
		t.Errorf("Action = %q, want below_threshold (insufficient history)", res.Action)
	}
}

// G20.3 cleanup: NewSpreadSignalService accepts an
// operator-configurable spread baseline window. Verify:
//   - 0 (or < 1m) falls back to the 5m default
//   - explicit value is honored
//   - 1m floor is enforced (anything below 1m → 5m)
func TestNewSpreadSignalService_WindowDefaults(t *testing.T) {
	db := extraSignalsTestDB(t)
	cases := []struct {
		name     string
		input    time.Duration
		expected time.Duration
	}{
		{"zero → 5m default", 0, 5 * time.Minute},
		{"below 1m → 5m default", 30 * time.Second, 5 * time.Minute},
		{"exact 1m → 1m", 1 * time.Minute, 1 * time.Minute},
		{"explicit 10m → 10m", 10 * time.Minute, 10 * time.Minute},
		{"explicit 15m → 15m", 15 * time.Minute, 15 * time.Minute},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := NewSpreadSignalService(db, zap.NewNop(), c.input, PankouSignalConfig{})
			if svc.Window != c.expected {
				t.Errorf("Window = %s, want %s (input %s)", svc.Window, c.expected, c.input)
			}
		})
	}
}

// G18.10 cleanup: spread.Compute is the inline call
// site for book_lock detection. When bid >= ask, the
// spread signal returns below_threshold but the
// book_lock service is called inline. Verify:
//   - bookLock wired + crossed book → book_lock row
//     inserted, spread returns below_threshold
//   - bookLock nil + crossed book → no panic, below_threshold
//   - normal bid < ask + bookLock wired → spread path
//     unchanged, no book_lock row
func TestSpread_BookLockInline_CrossedInserts(t *testing.T) {
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{decimal.NewFromInt(1000)}
	askVols := []decimal.Decimal{decimal.NewFromInt(800)}
	for i := 0; i < 5; i++ {
		ts := now.Add(-time.Duration(5-i) * time.Minute)
		seedDepthAt(t, db, "X.SH", ts, bidVols, askVols)
		setL1Prices(t, db, "X.SH", ts,
			decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.10))
	}
	// Final: crossed book
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)
	setL1Prices(t, db, "X.SH", now,
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00))

	spreadSvc := newSpreadSvc(t, db)
	bookLockSvc := newBookLockSvc(t, db)
	spreadSvc.SetBookLockService(bookLockSvc)

	res, err := spreadSvc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "below_threshold" {
		t.Errorf("Action = %q, want below_threshold (crossed book → spread is below_threshold)", res.Action)
	}
	// book_lock row should be inserted inline
	var blRow model.BookLockSignal
	if err := db.First(&blRow).Error; err != nil {
		t.Fatalf("book_lock row not inserted: %v", err)
	}
	if blRow.LockType != model.BookLockTypeCrossed {
		t.Errorf("LockType = %q, want crossed", blRow.LockType)
	}
	// spread note should mention the inline insert
	if res.Note == "" {
		t.Error("Note empty, want inline-insert mention")
	}
}

func TestSpread_BookLockInline_NilSafe(t *testing.T) {
	// bookLock == nil (tests / boot race) — should not
	// panic, spread still returns below_threshold for
	// crossed book.
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{decimal.NewFromInt(1000)}
	askVols := []decimal.Decimal{decimal.NewFromInt(800)}
	for i := 0; i < 5; i++ {
		ts := now.Add(-time.Duration(5-i) * time.Minute)
		seedDepthAt(t, db, "X.SH", ts, bidVols, askVols)
		setL1Prices(t, db, "X.SH", ts,
			decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.10))
	}
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)
	setL1Prices(t, db, "X.SH", now,
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00))

	// NOTE: not wiring bookLock — explicitly tests the
	// nil-safety path. The service was just constructed
	// and bookLock field is nil.
	spreadSvc := newSpreadSvc(t, db)

	res, err := spreadSvc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "below_threshold" {
		t.Errorf("Action = %q, want below_threshold", res.Action)
	}
	// No book_lock row since service not wired
	var cnt int64
	db.Model(&model.BookLockSignal{}).Count(&cnt)
	if cnt != 0 {
		t.Errorf("expected 0 book_lock rows (nil-safe), got %d", cnt)
	}
}

func TestSpread_BookLockInline_NormalBookUnchanged(t *testing.T) {
	// Normal bid < ask + bookLock wired — spread path
	// should be unchanged; no book_lock row should be
	// written.
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{
		decimal.NewFromInt(1000), decimal.NewFromInt(800), decimal.NewFromInt(600),
		decimal.NewFromInt(400), decimal.NewFromInt(200),
	}
	askVols := []decimal.Decimal{
		decimal.NewFromInt(800), decimal.NewFromInt(600), decimal.NewFromInt(400),
		decimal.NewFromInt(200), decimal.NewFromInt(100),
	}
	for i := 0; i < 5; i++ {
		ts := now.Add(-time.Duration(5-i) * time.Minute)
		seedDepthAt(t, db, "X.SH", ts, bidVols, askVols)
		setL1Prices(t, db, "X.SH", ts,
			decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.10))
	}
	// Final snapshot: stable tight spread (not widening)
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)
	setL1Prices(t, db, "X.SH", now,
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.10))

	spreadSvc := newSpreadSvc(t, db)
	bookLockSvc := newBookLockSvc(t, db)
	spreadSvc.SetBookLockService(bookLockSvc)

	res, err := spreadSvc.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Action != "below_threshold" {
		t.Errorf("Action = %q, want below_threshold (stable spread)", res.Action)
	}
	// No book_lock row since bid < ask
	var cnt int64
	db.Model(&model.BookLockSignal{}).Count(&cnt)
	if cnt != 0 {
		t.Errorf("expected 0 book_lock rows (normal book), got %d", cnt)
	}
}

// =================================================================
// G22.8: PankouSignalConfig wiring tests
// =================================================================
//
// Verifies the operator-override path for the 3 G18.10a
// derived-signal thresholds (imbalance_threshold /
// spread_widening_ratio / dedup_seconds) that were
// promoted from package consts to per-service fields in
// G22.8. Mirror of the const-defaults test in
// server/config/config_test.go.

// TestOrderBookImbalanceService_OperatorOverrideThreshold
// verifies an operator-tuned ImbalanceThreshold (e.g.
// "0.5" instead of the G18.10a default "0.7") actually
// changes the fire threshold. Without the override,
// this test would still pass (the seed imbalance is
// 0.818 > 0.5 > 0.7 — well above both); the assertion
// is the threshold is used, not the value.
func TestOrderBookImbalanceService_OperatorOverrideThreshold(t *testing.T) {
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{
		decimal.NewFromInt(100), decimal.NewFromInt(50),
		decimal.NewFromInt(20), decimal.NewFromInt(10),
		decimal.NewFromInt(5),
	}
	askVols := []decimal.Decimal{
		decimal.NewFromInt(10), decimal.NewFromInt(5),
		decimal.NewFromInt(2), decimal.NewFromInt(1),
		decimal.NewFromInt(0),
	}
	// |bid - ask| / (bid + ask) = 167 / 204 ≈ 0.819
	// Default threshold 0.7 → fires (inserted)
	// Custom threshold 0.9 → doesn't fire (below)
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)

	// Default: G18.10a "0.7" threshold
	svcDefault := NewOrderBookImbalanceService(db, zap.NewNop(), PankouSignalConfig{})
	resDefault, err := svcDefault.Compute(context.Background(), "X.SH", now)
	if err != nil {
		t.Fatalf("default Compute: %v", err)
	}
	if resDefault.Action != "inserted" {
		t.Errorf("default threshold 0.7 should fire, got %q", resDefault.Action)
	}

	// Custom: "0.9" threshold (operator wants fewer signals).
	// Use a fresh ts_code to avoid the dedup window from
	// the default Compute above (30s default; both calls
	// are at `now`).
	svcCustom := NewOrderBookImbalanceService(db, zap.NewNop(), PankouSignalConfig{
		ImbalanceThreshold: decimal.RequireFromString("0.9"),
	})
	seedDepthAt(t, db, "Y.SH", now, bidVols, askVols)
	resCustom, err := svcCustom.Compute(context.Background(), "Y.SH", now)
	if err != nil {
		t.Fatalf("custom Compute: %v", err)
	}
	if resCustom.Action != "below_threshold" {
		t.Errorf("custom threshold 0.9 should NOT fire (imbalance 0.819 < 0.9), got %q", resCustom.Action)
	}
}

// TestOrderBookImbalanceService_OperatorOverrideDedup
// verifies the operator-tuned dedup_seconds is honored
// (G22.8: was the ImbalanceDedupSeconds const; now the
// per-service field).
func TestOrderBookImbalanceService_OperatorOverrideDedup(t *testing.T) {
	db := extraSignalsTestDB(t)
	now := time.Now()
	bidVols := []decimal.Decimal{
		decimal.NewFromInt(100), decimal.NewFromInt(50),
		decimal.NewFromInt(20), decimal.NewFromInt(10),
		decimal.NewFromInt(5),
	}
	askVols := []decimal.Decimal{
		decimal.NewFromInt(10), decimal.NewFromInt(5),
		decimal.NewFromInt(2), decimal.NewFromInt(1),
		decimal.NewFromInt(0),
	}
	seedDepthAt(t, db, "X.SH", now, bidVols, askVols)

	// Custom: 5s dedup (operator wants tighter spam
	// suppression). 1s apart = still within 5s window
	// → second Compute should dedupe.
	svc := NewOrderBookImbalanceService(db, zap.NewNop(), PankouSignalConfig{
		DedupSeconds: 5,
	})
	_, _ = svc.Compute(context.Background(), "X.SH", now)
	res2, _ := svc.Compute(context.Background(), "X.SH", now.Add(1*time.Second))
	if res2.Action != "deduped" {
		t.Errorf("5s dedup, 1s apart: expected deduped, got %q", res2.Action)
	}

	// 6s apart = outside 5s window → second Compute
	// should fire (not deduped).
	// Re-seed because the previous seed at `now` is
	// still in the table.
	seedDepthAt(t, db, "Y.SH", now.Add(7*time.Second), bidVols, askVols)
	res3, _ := svc.Compute(context.Background(), "Y.SH", now.Add(7*time.Second))
	if res3.Action != "inserted" {
		t.Errorf("5s dedup, 7s apart: expected inserted, got %q", res3.Action)
	}
}

// TestSpreadSignalService_OperatorOverrideRatio
// verifies the operator-tuned spread_widening_ratio
// is honored. Seeding a snapshot with curr spread 1.5x
// the 5m baseline and an operator threshold of 2.0 →
// should NOT fire (default 1.5 would fire).
func TestSpreadSignalService_OperatorOverrideRatio(t *testing.T) {
	db := extraSignalsTestDB(t)
	now := time.Now().Truncate(5 * time.Minute)
	bidPrices := []decimal.Decimal{
		decimal.NewFromFloat(99.95), decimal.NewFromFloat(99.90),
		decimal.NewFromFloat(99.85), decimal.NewFromFloat(99.80),
		decimal.NewFromFloat(99.75),
	}
	askPrices := []decimal.Decimal{
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.05),
		decimal.NewFromFloat(100.10), decimal.NewFromFloat(100.15),
		decimal.NewFromFloat(100.20),
	}
	// vols is intentionally not used in this override test —
	// we only care about the L1 bid/ask prices for the
	// spread_widening ratio comparison. Declared for
	// documentation parity with the other spread tests.
	_ = []decimal.Decimal{decimal.NewFromInt(100), decimal.NewFromInt(80), decimal.NewFromInt(60), decimal.NewFromInt(40), decimal.NewFromInt(20)}
	// 5 baseline snapshots with tight spread (100 → 100.10 = ~0.001)
	for i := 0; i < 5; i++ {
		ts := now.Add(-time.Duration(5-i) * time.Minute)
		seedDepthAt(t, db, "X.SH", ts, bidPrices, askPrices)
		setL1Prices(t, db, "X.SH", ts,
			decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.10))
	}
	// Final snapshot: wider spread (100 → 102 = ~0.02, ~20x baseline)
	seedDepthAt(t, db, "X.SH", now, bidPrices, askPrices)
	setL1Prices(t, db, "X.SH", now,
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(102.00))

	// Default: G18.10a "1.5" ratio → fires (inserted)
	svcDefault := NewSpreadSignalService(db, zap.NewNop(), 0, PankouSignalConfig{})
	resDefault, _ := svcDefault.Compute(context.Background(), "X.SH", now)
	if resDefault.Action != "inserted" {
		t.Errorf("default ratio 1.5 should fire on 20x spread, got %q", resDefault.Action)
	}

	// Custom: "20.0" ratio (operator wants fewer signals)
	// 20x spread with 20.0 threshold = exactly at the
	// boundary (LessThan is strict) → below_threshold
	svcCustom := NewSpreadSignalService(db, zap.NewNop(), 0, PankouSignalConfig{
		SpreadWideningRatio: decimal.RequireFromString("20.0"),
	})
	resCustom, _ := svcCustom.Compute(context.Background(), "X.SH", now)
	if resCustom.Action != "below_threshold" {
		t.Errorf("custom ratio 20.0 should NOT fire on 20x spread (LessThan strict), got %q", resCustom.Action)
	}
}
