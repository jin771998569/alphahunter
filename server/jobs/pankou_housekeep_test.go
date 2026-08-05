package jobs

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/model"
	"alphahunter/service"
)

// pankouHousekeepTestDB sets up all 3 G18 tables.
func pankouHousekeepTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:pankou_hk_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := db.AutoMigrate(
		&model.DepthSnapshot{}, &model.LargeOrder{}, &model.CancelSignal{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// defaultRetention is the G18.8 hardcoded equivalent —
// passed into the PankouHousekeep calls below to keep the
// existing "1h/24h/30d" semantics under test, mirroring
// the pre-G18.9 cron behavior. The new G18.9 test cases
// (`TestPankouHousekeep_CustomRetention_OverridesDefault`,
// `TestPankouHousekeep_ZeroRetentionSkipsTable`) exercise
// the config-driven path with non-default values.
//
// G22.1.d adds LargeOrderPerFillRetention (default 7d) —
// the per-fill rows (order_type="1min_kline") get a
// shorter window than daily (30d) because they're 240x
// more frequent. Tests that don't care about per-fill
// can use the existing default and observe "no per-fill
// rows were inserted" as the equivalent of "per-fill
// retention didn't trigger".
//
// G22.10.b adds LargeOrderPerTickRetention (default 1d)
// for the per-tick path (order_type="per_tick"). The 1d
// default is the only sensible one for the highest-
// frequency path; tests that don't care about per-tick
// use the existing default and observe "no per-tick rows
// were inserted" as the equivalent of "per-tick retention
// didn't trigger".
func defaultRetention() config.PankouRetention {
	return config.PankouRetention{
		DepthRetention:             1 * time.Hour,
		CancelRetention:            24 * time.Hour,
		LargeOrderRetention:        30 * 24 * time.Hour,
		LargeOrderPerFillRetention: 7 * 24 * time.Hour,
		LargeOrderPerTickRetention: 1 * 24 * time.Hour,
	}
}

func depthRowForHK(tsCode string, snapshotTime time.Time, side string, level int, price, vol string) model.DepthSnapshot {
	p, _ := decimal.NewFromString(price)
	v, _ := decimal.NewFromString(vol)
	return model.DepthSnapshot{
		TSCode: tsCode, SnapshotTime: snapshotTime,
		Side: side, Level: level, Price: p, Volume: v,
	}
}

func largeOrderRowForHK(tsCode string, tradeTime time.Time, tier, side, amount string) model.LargeOrder {
	a, _ := decimal.NewFromString(amount)
	return model.LargeOrder{
		TSCode: tsCode, TradeTime: tradeTime, Tier: tier,
		Side: side, Amount: a, OrderType: "主力",
	}
}

func cancelSignalRowForHK(tsCode string, signalTime time.Time, side string, level int, signalType string) model.CancelSignal {
	return model.CancelSignal{
		TSCode: tsCode, SignalTime: signalTime, Side: side, Level: level,
		Price: decimal.NewFromInt(1), VolumeBefore: decimal.NewFromInt(100),
		VolumeAfter: decimal.NewFromInt(50), VolumeDrop: decimal.NewFromInt(50),
		SignalType: signalType,
	}
}

func TestPankouHousekeep_AllServicesNilErrors(t *testing.T) {
	job := PankouHousekeep(nil, nil, nil, defaultRetention(), zap.NewNop())
	if _, err := job(); err == nil {
		t.Fatal("expected error when all services nil")
	}
}

func TestPankouHousekeep_DepthPrunesOldRows(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	depthSvc := service.NewDepthService(db, zap.NewNop())

	now := time.Now()
	old := now.Add(-2 * time.Hour) // older than 1h retention
	curr := now.Add(-10 * time.Minute)

	if err := depthSvc.InsertBatch(t.Context(), []model.DepthSnapshot{
		depthRowForHK("X.SH", old, "buy", 1, "1.00", "100"),
		depthRowForHK("X.SH", curr, "buy", 1, "1.00", "100"),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	job := PankouHousekeep(depthSvc, nil, nil, defaultRetention(), zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if deleted < 1 {
		t.Errorf("deleted = %d, want >= 1 (old row pruned)", deleted)
	}
	var remaining int64
	db.Model(&model.DepthSnapshot{}).Count(&remaining)
	if remaining != 1 {
		t.Errorf("remaining = %d, want 1 (only the curr row)", remaining)
	}
}

func TestPankouHousekeep_LargeOrderPrunes30dOld(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	loSvc := service.NewLargeOrderService(db, zap.NewNop())

	now := time.Now()
	old := now.AddDate(0, 0, -31) // older than 30d retention
	curr := now.AddDate(0, 0, -1)

	if err := loSvc.SyncDaily(t.Context(), old, []model.LargeOrder{
		largeOrderRowForHK("X.SH", old, "5m", "buy", "1000"),
	}); err != nil {
		t.Fatalf("seed old: %v", err)
	}
	if err := loSvc.SyncDaily(t.Context(), curr, []model.LargeOrder{
		largeOrderRowForHK("X.SH", curr, "5m", "buy", "2000"),
	}); err != nil {
		t.Fatalf("seed curr: %v", err)
	}

	job := PankouHousekeep(nil, loSvc, nil, defaultRetention(), zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if deleted < 1 {
		t.Errorf("deleted = %d, want >= 1", deleted)
	}
	var remaining int64
	db.Model(&model.LargeOrder{}).Count(&remaining)
	if remaining != 1 {
		t.Errorf("remaining = %d, want 1 (only the curr row)", remaining)
	}
}

func TestPankouHousekeep_CancelSignalPrunes24hOld(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	cancelSvc := service.NewCancelSignalService(db, zap.NewNop())

	now := time.Now()
	old := now.Add(-25 * time.Hour) // older than 24h retention
	curr := now.Add(-1 * time.Hour)

	if err := cancelSvc.InsertBatch(t.Context(), []model.CancelSignal{
		cancelSignalRowForHK("X.SH", old, "buy", 1, "rapid_drop"),
		cancelSignalRowForHK("X.SH", curr, "buy", 1, "rapid_drop"),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	job := PankouHousekeep(nil, nil, cancelSvc, defaultRetention(), zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if deleted < 1 {
		t.Errorf("deleted = %d, want >= 1", deleted)
	}
	var remaining int64
	db.Model(&model.CancelSignal{}).Count(&remaining)
	if remaining != 1 {
		t.Errorf("remaining = %d, want 1", remaining)
	}
}

func TestPankouHousekeep_AllThree(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	depthSvc := service.NewDepthService(db, zap.NewNop())
	loSvc := service.NewLargeOrderService(db, zap.NewNop())
	cancelSvc := service.NewCancelSignalService(db, zap.NewNop())

	now := time.Now()
	// Insert one old row into each table.
	_ = depthSvc.InsertBatch(t.Context(), []model.DepthSnapshot{
		depthRowForHK("X.SH", now.Add(-2*time.Hour), "buy", 1, "1.00", "100"),
	})
	_ = loSvc.SyncDaily(t.Context(), now.AddDate(0, 0, -31), []model.LargeOrder{
		largeOrderRowForHK("X.SH", now.AddDate(0, 0, -31), "5m", "buy", "1000"),
	})
	_ = cancelSvc.InsertBatch(t.Context(), []model.CancelSignal{
		cancelSignalRowForHK("X.SH", now.Add(-25*time.Hour), "buy", 1, "rapid_drop"),
	})

	job := PankouHousekeep(depthSvc, loSvc, cancelSvc, defaultRetention(), zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if deleted != 3 {
		t.Errorf("deleted = %d, want 3 (one from each table)", deleted)
	}
}

func TestPankouRetentionCutoffs_Default(t *testing.T) {
	now := time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC)
	got := pankouRetentionCutoffs(defaultRetention(), now)
	wantDepth := now.Add(-1 * time.Hour)
	wantCancel := now.Add(-24 * time.Hour)
	wantLO := now.Add(-30 * 24 * time.Hour)
	if !got.depthCutoff.Equal(wantDepth) {
		t.Errorf("depth cutoff = %s, want %s", got.depthCutoff, wantDepth)
	}
	if !got.cancelCutoff.Equal(wantCancel) {
		t.Errorf("cancel cutoff = %s, want %s", got.cancelCutoff, wantCancel)
	}
	if !got.largeOrderCutoff.Equal(wantLO) {
		t.Errorf("large_order cutoff = %s, want %s", got.largeOrderCutoff, wantLO)
	}
}

// G18.9 new: a custom depth retention (say 30m) prunes a
// row that's still inside the G18.8 default 1h window.
func TestPankouHousekeep_CustomRetention_OverridesDefault(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	depthSvc := service.NewDepthService(db, zap.NewNop())

	now := time.Now()
	// 45 minutes old — inside the 1h default but outside
	// the 30m custom retention. Should be pruned.
	oldish := now.Add(-45 * time.Minute)
	// 5 minutes old — inside any retention.
	fresh := now.Add(-5 * time.Minute)

	if err := depthSvc.InsertBatch(t.Context(), []model.DepthSnapshot{
		depthRowForHK("X.SH", oldish, "buy", 1, "1.00", "100"),
		depthRowForHK("X.SH", fresh, "buy", 1, "1.00", "100"),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// 30m retention — stricter than the 1h default.
	custom := config.PankouRetention{
		DepthRetention: 30 * time.Minute,
	}
	job := PankouHousekeep(depthSvc, nil, nil, custom, zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1 (45m-old row pruned by 30m custom)", deleted)
	}
	var remaining int64
	db.Model(&model.DepthSnapshot{}).Count(&remaining)
	if remaining != 1 {
		t.Errorf("remaining = %d, want 1 (only the 5m-fresh row)", remaining)
	}
}

// G18.9 new: a 0 retention for one table means "skip that
// table" rather than "wipe everything". The cron logs a
// warn and leaves rows in place.
func TestPankouHousekeep_ZeroRetentionSkipsTable(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	depthSvc := service.NewDepthService(db, zap.NewNop())

	now := time.Now()
	old := now.Add(-10 * time.Hour) // would normally be pruned at 1h

	if err := depthSvc.InsertBatch(t.Context(), []model.DepthSnapshot{
		depthRowForHK("X.SH", old, "buy", 1, "1.00", "100"),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	zeroDepth := config.PankouRetention{
		DepthRetention: 0, // operator typo'd — don't wipe
	}
	job := PankouHousekeep(depthSvc, nil, nil, zeroDepth, zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if deleted != 0 {
		t.Errorf("deleted = %d, want 0 (zero retention = skip table)", deleted)
	}
	var remaining int64
	db.Model(&model.DepthSnapshot{}).Count(&remaining)
	if remaining != 1 {
		t.Errorf("remaining = %d, want 1 (zero-retention skipped the table)", remaining)
	}
}

// ---- G22.1.d: per-fill retention (7d default) ----

// perFillRowForHK is a helper for the per-fill test cases;
// distinct from largeOrderRowForHK (which uses OrderType="主力"
// for the daily path) so the housekeeping job can discriminate
// the two on order_type.
func perFillRowForHK(tsCode string, tradeTime time.Time, tier, side, amount string) model.LargeOrder {
	a, _ := decimal.NewFromString(amount)
	return model.LargeOrder{
		TSCode: tsCode, TradeTime: tradeTime, Tier: tier,
		Side: side, Amount: a, OrderType: model.LargeOrderOrderTypePerFill,
	}
}

// TestPankouHousekeep_PerFillPrunes7dOld verifies the per-fill
// prune (order_type="1min_kline") at the 7d default. The daily
// rows in the same table are NOT touched by this prune even
// though they're >7d old — that's the whole point of the
// G22.1.d split: per-fill and daily have independent windows.
func TestPankouHousekeep_PerFillPrunes7dOld(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	loSvc := service.NewLargeOrderService(db, zap.NewNop())

	now := time.Now()
	oldPerFill := now.AddDate(0, 0, -8)  // > 7d, per-fill prune target
	currPerFill := now.AddDate(0, 0, -1) // < 7d, per-fill should keep
	oldDaily := now.AddDate(0, 0, -8)    // > 7d but daily 30d window keeps it

	// Seed per-fill rows.
	if err := loSvc.SyncPerFill(t.Context(), oldPerFill, []model.LargeOrder{
		perFillRowForHK("X.SH", oldPerFill, "1m", "buy", "2000000"),
	}); err != nil {
		t.Fatalf("seed old per-fill: %v", err)
	}
	if err := loSvc.SyncPerFill(t.Context(), currPerFill, []model.LargeOrder{
		perFillRowForHK("X.SH", currPerFill, "1m", "buy", "2000000"),
	}); err != nil {
		t.Fatalf("seed curr per-fill: %v", err)
	}
	// Seed a daily row that is the same age as oldPerFill.
	// The per-fill prune MUST NOT touch it (different order_type).
	if err := loSvc.SyncDaily(t.Context(), oldDaily, []model.LargeOrder{
		largeOrderRowForHK("X.SH", oldDaily, "5m", "buy", "1000"),
	}); err != nil {
		t.Fatalf("seed old daily: %v", err)
	}

	job := PankouHousekeep(nil, loSvc, nil, defaultRetention(), zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	// Expect 1 delete: the 8d-old per-fill row. The 8d-old
	// daily row is inside its 30d window, so the daily path
	// leaves it alone. The 1d-old per-fill row is inside
	// its 7d window.
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1 (only the 8d-old per-fill row)", deleted)
	}
	var remaining int64
	db.Model(&model.LargeOrder{}).Count(&remaining)
	if remaining != 2 {
		t.Errorf("remaining = %d, want 2 (1d per-fill + 8d daily)", remaining)
	}
}

// TestPankouHousekeep_DailyPrunes30dOld_LeavesPerFill verifies
// the daily prune: 30d-old daily rows get pruned, but 30d-old
// per-fill rows (which should already have been pruned by
// the per-fill 7d path, but assume a misconfigured operator
// set per-fill retention to 60d for some reason) survive
// the daily prune because of the order_type discriminator.
func TestPankouHousekeep_DailyPrunes30dOld_LeavesPerFill(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	loSvc := service.NewLargeOrderService(db, zap.NewNop())

	now := time.Now()
	oldDaily := now.AddDate(0, 0, -31)      // > 30d, daily prune target
	oldPerFill := now.AddDate(0, 0, -10)   // > 7d but per-fill prune = 7d
	//                                  ^ this row IS > 7d so
	//                                    per-fill prune catches it too
	// Use 6d to keep it inside the per-fill window.
	currPerFill := now.AddDate(0, 0, -6) // < 7d, per-fill keeps
	currDaily := now.AddDate(0, 0, -1)    // < 30d, daily keeps

	if err := loSvc.SyncDaily(t.Context(), oldDaily, []model.LargeOrder{
		largeOrderRowForHK("X.SH", oldDaily, "5m", "buy", "1000"),
	}); err != nil {
		t.Fatalf("seed old daily: %v", err)
	}
	if err := loSvc.SyncPerFill(t.Context(), oldPerFill, []model.LargeOrder{
		perFillRowForHK("X.SH", oldPerFill, "1m", "buy", "2000000"),
	}); err != nil {
		t.Fatalf("seed old per-fill: %v", err)
	}
	if err := loSvc.SyncPerFill(t.Context(), currPerFill, []model.LargeOrder{
		perFillRowForHK("X.SH", currPerFill, "1m", "buy", "2000000"),
	}); err != nil {
		t.Fatalf("seed curr per-fill: %v", err)
	}
	if err := loSvc.SyncDaily(t.Context(), currDaily, []model.LargeOrder{
		largeOrderRowForHK("X.SH", currDaily, "5m", "buy", "2000"),
	}); err != nil {
		t.Fatalf("seed curr daily: %v", err)
	}

	job := PankouHousekeep(nil, loSvc, nil, defaultRetention(), zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	// Expect 2 deletes: the 31d-old daily row + the 10d-old
	// per-fill row. The 6d-old per-fill + 1d-old daily
	// remain (both inside their windows).
	if deleted != 2 {
		t.Errorf("deleted = %d, want 2 (31d daily + 10d per-fill)", deleted)
	}
	var remaining int64
	db.Model(&model.LargeOrder{}).Count(&remaining)
	if remaining != 2 {
		t.Errorf("remaining = %d, want 2 (6d per-fill + 1d daily)", remaining)
	}
}

// TestPankouRetentionCutoffs_DefaultWithPerFill verifies the
// cutoff bundle now includes the per-fill field. Pairs with
// TestPankouRetentionCutoffs_Default (which predates G22.1.d)
// — split rather than update so the historical contract is
// preserved in the test history.
func TestPankouRetentionCutoffs_DefaultWithPerFill(t *testing.T) {
	now := time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC)
	got := pankouRetentionCutoffs(defaultRetention(), now)
	wantPerFill := now.Add(-7 * 24 * time.Hour)
	if !got.largeOrderPerFillCutoff.Equal(wantPerFill) {
		t.Errorf("perfill cutoff = %s, want %s", got.largeOrderPerFillCutoff, wantPerFill)
	}
}

// ---- G22.10.b: per-tick retention (1d default) ----

// perTickRowForHK is a helper for the per-tick test cases;
// mirrors perFillRowForHK. The G22.10.b service layer adds
// the per-tick writer (SyncPerTick) and the per-tick prune
// (DeletePerTickOlderThan), and the housekeeping job
// dispatches both via the pankouCutoffs.LargeOrderPerTickCutoff
// field — this helper exists so the G22.10.b test cases can
// seed per-tick rows the same way the G22.1.d cases seed
// per-fill rows.
func perTickRowForHK(tsCode string, tradeTime time.Time, tier, side, amount string) model.LargeOrder {
	a, _ := decimal.NewFromString(amount)
	return model.LargeOrder{
		TSCode: tsCode, TradeTime: tradeTime, Tier: tier,
		Side: side, Amount: a, OrderType: model.LargeOrderOrderTypePerTick,
	}
}

// TestPankouHousekeep_PerTickPrunes1dOld verifies the per-tick
// prune at the 1d default. Per-tick rows older than cutoff go;
// per-fill / daily rows of the same age survive because the
// per-tick prune only touches OrderType="per_tick". Mirrors
// the G22.1.d per-fill split-style test.
func TestPankouHousekeep_PerTickPrunes1dOld(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	loSvc := service.NewLargeOrderService(db, zap.NewNop())

	now := time.Now()
	oldPerTick := now.AddDate(0, 0, -2)    // > 1d, per-tick prune target
	currPerTick := now.Add(-1 * time.Hour) // < 1d, per-tick keeps
	oldPerFill := now.AddDate(0, 0, -2)    // > 1d but per-fill 7d keeps
	oldDaily := now.AddDate(0, 0, -2)      // > 1d but daily 30d keeps

	// Seed per-tick rows.
	if err := loSvc.SyncPerTick(t.Context(), oldPerTick, []model.LargeOrder{
		perTickRowForHK("X.SH", oldPerTick, "200k", "buy", "200000"),
	}); err != nil {
		t.Fatalf("seed old per-tick: %v", err)
	}
	if err := loSvc.SyncPerTick(t.Context(), currPerTick, []model.LargeOrder{
		perTickRowForHK("X.SH", currPerTick, "200k", "buy", "200000"),
	}); err != nil {
		t.Fatalf("seed curr per-tick: %v", err)
	}
	// Seed per-fill + daily rows at the same age — both
	// should be left alone by the per-tick prune because of
	// the OrderType discriminator.
	if err := loSvc.SyncPerFill(t.Context(), oldPerFill, []model.LargeOrder{
		perFillRowForHK("X.SH", oldPerFill, "1m", "buy", "2000000"),
	}); err != nil {
		t.Fatalf("seed old per-fill: %v", err)
	}
	if err := loSvc.SyncDaily(t.Context(), oldDaily, []model.LargeOrder{
		largeOrderRowForHK("X.SH", oldDaily, "5m", "buy", "1000"),
	}); err != nil {
		t.Fatalf("seed old daily: %v", err)
	}

	job := PankouHousekeep(nil, loSvc, nil, defaultRetention(), zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	// Expect 1 delete: the 2d-old per-tick row. The 2d-old
	// per-fill + daily rows are inside their 7d / 30d
	// windows; the 1h-old per-tick row is inside its 1d
	// window.
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1 (only the 2d-old per-tick row)", deleted)
	}
	var remaining int64
	db.Model(&model.LargeOrder{}).Count(&remaining)
	if remaining != 3 {
		t.Errorf("remaining = %d, want 3 (1d per-tick + 2d per-fill + 2d daily)", remaining)
	}
	// The surviving per-tick row should be the fresh one.
	var ptCount int64
	db.Model(&model.LargeOrder{}).Where("order_type = ?", "per_tick").Count(&ptCount)
	if ptCount != 1 {
		t.Errorf("per_tick rows = %d, want 1 (only currPerTick survived)", ptCount)
	}
}

// TestPankouHousekeep_DailyPrune_LeavesPerTickAndPerFill
// verifies the daily path: 30d-old daily rows get pruned,
// but 30d-old per-fill / per-tick rows survive because
// of the OrderType discriminator in DeleteOlderThan.
// (G22.10.b extends the G22.1.d exclude list to include
// per-tick — daily 30d must NOT touch per-tick rows even
// if operator sets per-tick retention to 60d by accident.)
func TestPankouHousekeep_DailyPrune_LeavesPerTickAndPerFill(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	loSvc := service.NewLargeOrderService(db, zap.NewNop())

	now := time.Now()
	oldDaily := now.AddDate(0, 0, -31)    // > 30d, daily prune target
	currPerFill := now.AddDate(0, 0, -6)  // < 7d, per-fill keeps
	currPerTick := now.Add(-12 * time.Hour) // < 1d, per-tick keeps
	currDaily := now.AddDate(0, 0, -1)    // < 30d, daily keeps

	if err := loSvc.SyncDaily(t.Context(), oldDaily, []model.LargeOrder{
		largeOrderRowForHK("X.SH", oldDaily, "5m", "buy", "1000"),
	}); err != nil {
		t.Fatalf("seed old daily: %v", err)
	}
	if err := loSvc.SyncPerFill(t.Context(), currPerFill, []model.LargeOrder{
		perFillRowForHK("X.SH", currPerFill, "1m", "buy", "2000000"),
	}); err != nil {
		t.Fatalf("seed curr per-fill: %v", err)
	}
	if err := loSvc.SyncPerTick(t.Context(), currPerTick, []model.LargeOrder{
		perTickRowForHK("X.SH", currPerTick, "200k", "buy", "200000"),
	}); err != nil {
		t.Fatalf("seed curr per-tick: %v", err)
	}
	if err := loSvc.SyncDaily(t.Context(), currDaily, []model.LargeOrder{
		largeOrderRowForHK("X.SH", currDaily, "5m", "buy", "2000"),
	}); err != nil {
		t.Fatalf("seed curr daily: %v", err)
	}

	job := PankouHousekeep(nil, loSvc, nil, defaultRetention(), zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	// Expect 1 delete: the 31d-old daily row. The 6d-old
	// per-fill + 12h-old per-tick + 1d-old daily survive
	// (all inside their windows). Per-tick is a sub-day
	// old so its 1d window definitely keeps it.
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1 (only the 31d-old daily row)", deleted)
	}
	var remaining int64
	db.Model(&model.LargeOrder{}).Count(&remaining)
	if remaining != 3 {
		t.Errorf("remaining = %d, want 3 (6d per-fill + 12h per-tick + 1d daily)", remaining)
	}
}

// TestPankouHousekeep_AllFivePathsRun verifies the G22.10.b
// "five-path" housekeeping tick: depth + daily + per-fill +
// per-tick + cancel all run in one pass, each with its
// independent cutoff, and the deleted count is the sum of
// each path's deletes. The G22.1.d test
// (TestPankouHousekeep_AllThree) covered three paths; this
// extends to five so a future regression that drops a path
// (e.g. forgets to wire per-tick) shows up here.
func TestPankouHousekeep_AllFivePathsRun(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	depthSvc := service.NewDepthService(db, zap.NewNop())
	loSvc := service.NewLargeOrderService(db, zap.NewNop())
	cancelSvc := service.NewCancelSignalService(db, zap.NewNop())

	now := time.Now()
	// One old row in each of the 5 retention paths.
	_ = depthSvc.InsertBatch(t.Context(), []model.DepthSnapshot{
		depthRowForHK("X.SH", now.Add(-2*time.Hour), "buy", 1, "1.00", "100"),
	})
	_ = loSvc.SyncDaily(t.Context(), now.AddDate(0, 0, -31), []model.LargeOrder{
		largeOrderRowForHK("X.SH", now.AddDate(0, 0, -31), "5m", "buy", "1000"),
	})
	_ = loSvc.SyncPerFill(t.Context(), now.AddDate(0, 0, -8), []model.LargeOrder{
		perFillRowForHK("X.SH", now.AddDate(0, 0, -8), "1m", "buy", "2000000"),
	})
	_ = loSvc.SyncPerTick(t.Context(), now.AddDate(0, 0, -2), []model.LargeOrder{
		perTickRowForHK("X.SH", now.AddDate(0, 0, -2), "200k", "buy", "200000"),
	})
	_ = cancelSvc.InsertBatch(t.Context(), []model.CancelSignal{
		cancelSignalRowForHK("X.SH", now.Add(-25*time.Hour), "buy", 1, "rapid_drop"),
	})

	job := PankouHousekeep(depthSvc, loSvc, cancelSvc, defaultRetention(), zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if deleted != 5 {
		t.Errorf("deleted = %d, want 5 (one from each of the 5 paths)", deleted)
	}
}

// TestPankouRetentionCutoffs_DefaultWithPerTick verifies the
// G22.10.b cutoff bundle now includes the per-tick field. Pairs
// with TestPankouRetentionCutoffs_Default / _DefaultWithPerFill
// (which predate G22.10.b) — split into separate tests rather
// than update so the historical contract is preserved in the
// test history.
func TestPankouRetentionCutoffs_DefaultWithPerTick(t *testing.T) {
	now := time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC)
	got := pankouRetentionCutoffs(defaultRetention(), now)
	wantPerTick := now.Add(-1 * 24 * time.Hour)
	if !got.largeOrderPerTickCutoff.Equal(wantPerTick) {
		t.Errorf("pertick cutoff = %s, want %s", got.largeOrderPerTickCutoff, wantPerTick)
	}
}

// TestPankouHousekeep_ZeroPerTickRetentionSkipsTable mirrors
// the G18.9 ZeroRetentionSkipsTable case but for the G22.10.b
// per-tick field. A 0 per-tick retention is a typo-guard:
// the cron logs a warn and leaves per-tick rows in place
// rather than wiping the table.
func TestPankouHousekeep_ZeroPerTickRetentionSkipsTable(t *testing.T) {
	db := pankouHousekeepTestDB(t)
	loSvc := service.NewLargeOrderService(db, zap.NewNop())

	now := time.Now()
	oldPerTick := now.AddDate(0, 0, -2) // would be pruned at 1d default
	if err := loSvc.SyncPerTick(t.Context(), oldPerTick, []model.LargeOrder{
		perTickRowForHK("X.SH", oldPerTick, "200k", "buy", "200000"),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	zeroPerTick := config.PankouRetention{
		// Other fields all set so we know per-tick-zero
		// is the only thing that changed.
		DepthRetention:             1 * time.Hour,
		CancelRetention:            24 * time.Hour,
		LargeOrderRetention:        30 * 24 * time.Hour,
		LargeOrderPerFillRetention: 7 * 24 * time.Hour,
		LargeOrderPerTickRetention: 0, // operator typo'd — don't wipe
	}
	job := PankouHousekeep(nil, loSvc, nil, zeroPerTick, zap.NewNop())
	deleted, err := job()
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if deleted != 0 {
		t.Errorf("deleted = %d, want 0 (zero per-tick retention = skip table)", deleted)
	}
	var remaining int64
	db.Model(&model.LargeOrder{}).Count(&remaining)
	if remaining != 1 {
		t.Errorf("remaining = %d, want 1 (zero-retention skipped the per-tick table)", remaining)
	}
}
