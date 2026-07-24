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
func defaultRetention() config.PankouRetention {
	return config.PankouRetention{
		DepthRetention:      1 * time.Hour,
		CancelRetention:     24 * time.Hour,
		LargeOrderRetention: 30 * 24 * time.Hour,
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
