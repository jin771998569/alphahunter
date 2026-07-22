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

// newDepthTestDB creates an in-memory sqlite with the
// depth_snapshot table migrated. Per-test isolation via
// unique DSN so parallel tests don't share state.
func newDepthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:depth_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.DepthSnapshot{}); err != nil {
		t.Fatalf("automigrate depth_snapshot: %v", err)
	}
	return db
}

// newDepthRow is a tiny builder that fills in the only
// required fields (ts_code, snapshot_time, side, level) and
// lets the caller override price / volume via the variadic
// patch. Keeps the test fixtures short.
func newDepthRow(tsCode string, snapshotTime time.Time, side string, level int, price, vol string) model.DepthSnapshot {
	p, _ := decimal.NewFromString(price)
	v, _ := decimal.NewFromString(vol)
	return model.DepthSnapshot{
		TSCode:       tsCode,
		SnapshotTime: snapshotTime,
		Side:         side,
		Level:        level,
		Price:        p,
		Volume:       v,
	}
}

func TestDepth_InsertBatch_Persists(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	ctx := context.Background()

	now := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	rows := []model.DepthSnapshot{
		newDepthRow("600519.SH", now, "buy", 1, "1700.50", "100"),
		newDepthRow("600519.SH", now, "buy", 2, "1700.00", "200"),
		newDepthRow("600519.SH", now, "sell", 1, "1701.00", "150"),
	}
	if err := svc.InsertBatch(ctx, rows); err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	var count int64
	db.Model(&model.DepthSnapshot{}).Count(&count)
	if count != 3 {
		t.Errorf("rows = %d, want 3", count)
	}
}

func TestDepth_InsertBatch_EmptyIsNoop(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	if err := svc.InsertBatch(context.Background(), nil); err != nil {
		t.Fatalf("InsertBatch(nil): %v", err)
	}
	if err := svc.InsertBatch(context.Background(), []model.DepthSnapshot{}); err != nil {
		t.Fatalf("InsertBatch([]): %v", err)
	}
}

func TestDepth_GetLatest_ReturnsMostRecent(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	ctx := context.Background()

	old := time.Date(2026, 7, 22, 9, 59, 0, 0, time.UTC)
	curr := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	oldRows := []model.DepthSnapshot{
		newDepthRow("600519.SH", old, "buy", 1, "1700.00", "100"),
	}
	currRows := []model.DepthSnapshot{
		newDepthRow("600519.SH", curr, "buy", 1, "1700.50", "200"),
		newDepthRow("600519.SH", curr, "sell", 1, "1701.00", "150"),
	}
	_ = svc.InsertBatch(ctx, oldRows)
	_ = svc.InsertBatch(ctx, currRows)

	got, err := svc.GetLatest(ctx, "600519.SH")
	if err != nil {
		t.Fatalf("GetLatest: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("rows = %d, want 2 (only the curr snapshot)", len(got))
	}
	// Spot-check: first row should be buy 1 at 1700.50
	if got[0].Side != "buy" || got[0].Level != 1 {
		t.Errorf("got[0]: side=%q level=%d, want buy/1", got[0].Side, got[0].Level)
	}
	if !got[0].Price.Equal(decimal.RequireFromString("1700.50")) {
		t.Errorf("got[0]: price = %s, want 1700.50", got[0].Price)
	}
}

func TestDepth_GetLatest_NotFoundReturnsErrNotFound(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	_, err := svc.GetLatest(context.Background(), "999999.SH")
	if !IsNotFound(err) {
		t.Errorf("err = %v, want IsNotFound", err)
	}
}

func TestDepth_GetLatest_EmptyTsCodeReturnsBadRequest(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	_, err := svc.GetLatest(context.Background(), "")
	if !IsBadRequest(err) {
		t.Errorf("err = %v, want IsBadRequest", err)
	}
}

func TestDepth_GetHistory_SinceFilter(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	ctx := context.Background()

	t1 := time.Date(2026, 7, 22, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 22, 9, 5, 0, 0, time.UTC)
	t3 := time.Date(2026, 7, 22, 9, 10, 0, 0, time.UTC)
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", t1, "buy", 1, "1.00", "10"),
	})
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", t2, "buy", 1, "2.00", "20"),
	})
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", t3, "buy", 1, "3.00", "30"),
	})

	// Since t2 → expect 2 rows (t2 and t3)
	got, err := svc.GetHistory(ctx, "X.SH", t2)
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("rows = %d, want 2", len(got))
	}
	// Since zero → expect all 3
	all, err := svc.GetHistory(ctx, "X.SH", time.Time{})
	if err != nil {
		t.Fatalf("GetHistory(no since): %v", err)
	}
	if len(all) != 3 {
		t.Errorf("all rows = %d, want 3", len(all))
	}
}

func TestDepth_DeleteOlderThan(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	ctx := context.Background()

	old := time.Date(2026, 7, 22, 8, 0, 0, 0, time.UTC)
	curr := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", old, "buy", 1, "1.00", "10"),
	})
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", curr, "buy", 1, "2.00", "20"),
	})
	cutoff := time.Date(2026, 7, 22, 9, 0, 0, 0, time.UTC)
	deleted, err := svc.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1", deleted)
	}
	var count int64
	db.Model(&model.DepthSnapshot{}).Count(&count)
	if count != 1 {
		t.Errorf("remaining = %d, want 1", count)
	}
}

func TestDepth_DeleteOlderThan_ZeroCutoffReturnsBadRequest(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	_, err := svc.DeleteOlderThan(context.Background(), time.Time{})
	if !IsBadRequest(err) {
		t.Errorf("err = %v, want IsBadRequest", err)
	}
}
