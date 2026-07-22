package service

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
)

func newCancelSignalTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:cancel_signal_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.CancelSignal{}); err != nil {
		t.Fatalf("automigrate cancel_signal: %v", err)
	}
	return db
}

func TestCancelSignal_InsertBatch_Persists(t *testing.T) {
	db := newCancelSignalTestDB(t)
	svc := NewCancelSignalService(db, nil)
	ctx := context.Background()

	now := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	rows := []model.CancelSignal{
		{
			TSCode: "600519.SH", SignalTime: now,
			Side: "buy", Level: 1, Price: decimal.RequireFromString("1700.50"),
			VolumeBefore: decimal.RequireFromString("100"),
			VolumeAfter:  decimal.RequireFromString("50"),
			VolumeDrop:   decimal.RequireFromString("50"),
			SignalType:   SignalTypeRapidDrop,
		},
		{
			TSCode: "600519.SH", SignalTime: now,
			Side: "sell", Level: 1, Price: decimal.RequireFromString("1701.00"),
			VolumeBefore: decimal.RequireFromString("200"),
			VolumeAfter:  decimal.Zero,
			VolumeDrop:   decimal.RequireFromString("200"),
			SignalType:   SignalTypeSuddenClear,
		},
	}
	if err := svc.InsertBatch(ctx, rows); err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	var count int64
	db.Model(&model.CancelSignal{}).Count(&count)
	if count != 2 {
		t.Errorf("rows = %d, want 2", count)
	}
}

func TestCancelSignal_InsertBatch_EmptyIsNoop(t *testing.T) {
	db := newCancelSignalTestDB(t)
	svc := NewCancelSignalService(db, nil)
	if err := svc.InsertBatch(context.Background(), nil); err != nil {
		t.Errorf("InsertBatch(nil): %v", err)
	}
}

func TestCancelSignal_GetByCode(t *testing.T) {
	db := newCancelSignalTestDB(t)
	svc := NewCancelSignalService(db, nil)
	ctx := context.Background()

	t1 := time.Date(2026, 7, 22, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	_ = svc.InsertBatch(ctx, []model.CancelSignal{
		{TSCode: "X.SH", SignalTime: t1, Side: "buy", Level: 1, SignalType: SignalTypeRapidDrop},
		{TSCode: "X.SH", SignalTime: t2, Side: "sell", Level: 1, SignalType: SignalTypeSuddenClear},
	})
	got, err := svc.GetByCode(ctx, "X.SH", t2)
	if err != nil {
		t.Fatalf("GetByCode: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("rows = %d, want 1 (only t2)", len(got))
	}
	if got[0].Side != "sell" {
		t.Errorf("got[0].Side = %s, want sell", got[0].Side)
	}
}

func TestCancelSignal_GetByCode_EmptyInputsReturnBadRequest(t *testing.T) {
	db := newCancelSignalTestDB(t)
	svc := NewCancelSignalService(db, nil)
	if _, err := svc.GetByCode(context.Background(), "", time.Now()); !IsBadRequest(err) {
		t.Errorf("empty tsCode: err = %v, want IsBadRequest", err)
	}
	if _, err := svc.GetByCode(context.Background(), "X.SH", time.Time{}); !IsBadRequest(err) {
		t.Errorf("zero since: err = %v, want IsBadRequest", err)
	}
}

func TestCancelSignal_DeleteOlderThan(t *testing.T) {
	db := newCancelSignalTestDB(t)
	svc := NewCancelSignalService(db, nil)
	ctx := context.Background()

	old := time.Date(2026, 7, 22, 8, 0, 0, 0, time.UTC)
	curr := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	_ = svc.InsertBatch(ctx, []model.CancelSignal{
		{TSCode: "X.SH", SignalTime: old, Side: "buy", Level: 1, SignalType: SignalTypeRapidDrop},
		{TSCode: "X.SH", SignalTime: curr, Side: "sell", Level: 1, SignalType: SignalTypeSuddenClear},
	})
	cutoff := time.Date(2026, 7, 22, 9, 0, 0, 0, time.UTC)
	deleted, err := svc.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1", deleted)
	}
}

// ---- ComputeSignals (pure function) tests ----

func makeSnap(side string, level int, price, vol string) model.DepthSnapshot {
	p, _ := decimal.NewFromString(price)
	v, _ := decimal.NewFromString(vol)
	return model.DepthSnapshot{
		Side: side, Level: level, Price: p, Volume: v,
	}
}

func TestComputeSignals_RapidDrop(t *testing.T) {
	now := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	prev := []model.DepthSnapshot{
		makeSnap("buy", 1, "1700.50", "100"),
	}
	curr := []model.DepthSnapshot{
		makeSnap("buy", 1, "1700.50", "50"), // -50 = 50% drop → rapid_drop
	}
	got := ComputeSignals("600519.SH", prev, curr, now)
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1", len(got))
	}
	if got[0].SignalType != SignalTypeRapidDrop {
		t.Errorf("SignalType = %s, want rapid_drop", got[0].SignalType)
	}
	if !got[0].VolumeDrop.Equal(decimal.RequireFromString("50")) {
		t.Errorf("VolumeDrop = %s, want 50", got[0].VolumeDrop)
	}
	if !got[0].VolumeBefore.Equal(decimal.RequireFromString("100")) {
		t.Errorf("VolumeBefore = %s, want 100", got[0].VolumeBefore)
	}
}

func TestComputeSignals_SuddenClear(t *testing.T) {
	now := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	prev := []model.DepthSnapshot{
		makeSnap("sell", 1, "1701.00", "200"),
	}
	curr := []model.DepthSnapshot{
		makeSnap("sell", 1, "1701.00", "0"),
	}
	got := ComputeSignals("X.SH", prev, curr, now)
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1", len(got))
	}
	if got[0].SignalType != SignalTypeSuddenClear {
		t.Errorf("SignalType = %s, want sudden_clear", got[0].SignalType)
	}
	if !got[0].VolumeAfter.Equal(decimal.Zero) {
		t.Errorf("VolumeAfter = %s, want 0", got[0].VolumeAfter)
	}
}

func TestComputeSignals_BelowThresholdIsNoop(t *testing.T) {
	now := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	prev := []model.DepthSnapshot{
		makeSnap("buy", 1, "1700.50", "100"),
	}
	// Drop only 20% → not a signal
	curr := []model.DepthSnapshot{
		makeSnap("buy", 1, "1700.50", "80"),
	}
	got := ComputeSignals("X.SH", prev, curr, now)
	if len(got) != 0 {
		t.Errorf("rows = %d, want 0 (drop < 30%%)", len(got))
	}
}

func TestComputeSignals_VolumeGrewIsNoop(t *testing.T) {
	now := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	prev := []model.DepthSnapshot{
		makeSnap("buy", 1, "1700.50", "100"),
	}
	curr := []model.DepthSnapshot{
		makeSnap("buy", 1, "1700.50", "200"),
	}
	got := ComputeSignals("X.SH", prev, curr, now)
	if len(got) != 0 {
		t.Errorf("rows = %d, want 0 (volume grew, not a cancel)", len(got))
	}
}

func TestComputeSignals_NewLevelIsNoop(t *testing.T) {
	now := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	// prev doesn't have level 3
	prev := []model.DepthSnapshot{
		makeSnap("buy", 1, "1700.50", "100"),
		makeSnap("buy", 2, "1700.00", "200"),
	}
	curr := []model.DepthSnapshot{
		makeSnap("buy", 1, "1700.50", "100"),
		makeSnap("buy", 2, "1700.00", "200"),
		makeSnap("buy", 3, "1699.50", "300"), // new level, no prior data
	}
	got := ComputeSignals("X.SH", prev, curr, now)
	if len(got) != 0 {
		t.Errorf("rows = %d, want 0 (new levels are not cancels)", len(got))
	}
}

func TestComputeSignals_EmptyInputsIsNoop(t *testing.T) {
	now := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	if got := ComputeSignals("X.SH", nil, nil, now); got != nil {
		t.Errorf("nil/nil: %v, want nil", got)
	}
	one := []model.DepthSnapshot{makeSnap("buy", 1, "1.00", "100")}
	if got := ComputeSignals("X.SH", one, nil, now); got != nil {
		t.Errorf("one/nil: %v, want nil", got)
	}
}

func TestComputeSignals_MultipleLevels(t *testing.T) {
	now := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	prev := []model.DepthSnapshot{
		makeSnap("buy", 1, "1700.50", "100"),
		makeSnap("buy", 2, "1700.00", "200"),
		makeSnap("buy", 3, "1699.50", "300"),
	}
	// Level 1: -80% → rapid_drop
	// Level 2: -20% → no signal
	// Level 3: → 0 → sudden_clear
	curr := []model.DepthSnapshot{
		makeSnap("buy", 1, "1700.50", "20"),
		makeSnap("buy", 2, "1700.00", "160"),
		makeSnap("buy", 3, "1699.50", "0"),
	}
	got := ComputeSignals("X.SH", prev, curr, now)
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2 (level 1 + level 3)", len(got))
	}
	// Sorted by (side, level) so levels come out in order
	if got[0].Level != 1 || got[0].SignalType != SignalTypeRapidDrop {
		t.Errorf("got[0]: level=%d type=%s, want 1/rapid_drop", got[0].Level, got[0].SignalType)
	}
	if got[1].Level != 3 || got[1].SignalType != SignalTypeSuddenClear {
		t.Errorf("got[1]: level=%d type=%s, want 3/sudden_clear", got[1].Level, got[1].SignalType)
	}
}
