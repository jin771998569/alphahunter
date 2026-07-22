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

// newLargeOrderTestDB creates an in-memory sqlite with the
// large_order table migrated.
func newLargeOrderTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:large_order_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.LargeOrder{}); err != nil {
		t.Fatalf("automigrate large_order: %v", err)
	}
	return db
}

func newLargeOrderRow(tsCode string, tradeTime time.Time, tier, orderType, side, amount string) model.LargeOrder {
	a, _ := decimal.NewFromString(amount)
	return model.LargeOrder{
		TSCode:    tsCode,
		TradeTime: tradeTime,
		Tier:      tier,
		OrderType: orderType,
		Side:      side,
		Amount:    a,
	}
}

func TestLargeOrder_SyncDaily_Persists(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	ctx := context.Background()

	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	rows := []model.LargeOrder{
		newLargeOrderRow("600519.SH", date, "5m", "主力", "buy", "10000000"),
		newLargeOrderRow("600519.SH", date, "1m", "大单", "sell", "3000000"),
		newLargeOrderRow("000001.SZ", date, "500k", "中单", "buy", "500000"),
	}
	if err := svc.SyncDaily(ctx, date, rows); err != nil {
		t.Fatalf("SyncDaily: %v", err)
	}
	var count int64
	db.Model(&model.LargeOrder{}).Count(&count)
	if count != 3 {
		t.Errorf("rows = %d, want 3", count)
	}
}

func TestLargeOrder_SyncDaily_OverwritesSameKey(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	ctx := context.Background()

	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	first := []model.LargeOrder{
		newLargeOrderRow("600519.SH", date, "5m", "主力", "buy", "10000000"),
	}
	if err := svc.SyncDaily(ctx, date, first); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	// Second call with same natural key (ts_code, trade_time, tier) →
	// overwrite, not duplicate.
	second := []model.LargeOrder{
		newLargeOrderRow("600519.SH", date, "5m", "主力", "buy", "20000000"),
	}
	if err := svc.SyncDaily(ctx, date, second); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	var count int64
	db.Model(&model.LargeOrder{}).Count(&count)
	if count != 1 {
		t.Errorf("rows = %d, want 1 (overwrite, not duplicate)", count)
	}
	// Verify the amount got updated.
	var got model.LargeOrder
	if err := db.Where("ts_code = ? AND trade_time = ? AND tier = ?", "600519.SH", date, "5m").First(&got).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if !got.Amount.Equal(decimal.RequireFromString("20000000")) {
		t.Errorf("amount = %s, want 20000000 (overwrite applied)", got.Amount)
	}
}

func TestLargeOrder_SyncDaily_EmptyIsNoop(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	if err := svc.SyncDaily(context.Background(), time.Now(), nil); err != nil {
		t.Errorf("SyncDaily(nil): %v", err)
	}
}

func TestLargeOrder_SyncDaily_ZeroDateReturnsBadRequest(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	err := svc.SyncDaily(context.Background(), time.Time{}, []model.LargeOrder{{}})
	if !IsBadRequest(err) {
		t.Errorf("err = %v, want IsBadRequest", err)
	}
}

func TestLargeOrder_GetByCode_ReturnsDaysOfData(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	ctx := context.Background()

	d1 := time.Date(2026, 7, 21, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	_ = svc.SyncDaily(ctx, d1, []model.LargeOrder{
		newLargeOrderRow("600519.SH", d1, "5m", "主力", "buy", "1000"),
	})
	_ = svc.SyncDaily(ctx, d2, []model.LargeOrder{
		newLargeOrderRow("600519.SH", d2, "5m", "主力", "buy", "2000"),
		newLargeOrderRow("600519.SH", d2, "1m", "大单", "sell", "500"),
	})
	// days=10 → both dates
	got, err := svc.GetByCode(ctx, "600519.SH", 10)
	if err != nil {
		t.Fatalf("GetByCode: %v", err)
	}
	if len(got) != 3 {
		t.Errorf("rows = %d, want 3 (2 dates × 1-2 tiers each)", len(got))
	}
	// days=1 → only the most recent date
	got1, err := svc.GetByCode(ctx, "600519.SH", 1)
	if err != nil {
		t.Fatalf("GetByCode days=1: %v", err)
	}
	if len(got1) != 2 {
		t.Errorf("rows = %d, want 2 (only d2)", len(got1))
	}
}

func TestLargeOrder_GetByCode_ClampDays(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	ctx := context.Background()

	d1 := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	_ = svc.SyncDaily(ctx, d1, []model.LargeOrder{
		newLargeOrderRow("X.SH", d1, "5m", "主力", "buy", "1000"),
	})
	// days=0 → defaults to 1
	// days=9999 → clamps to 365
	// Both should not error
	if _, err := svc.GetByCode(ctx, "X.SH", 0); err != nil {
		t.Errorf("GetByCode days=0: %v", err)
	}
	if _, err := svc.GetByCode(ctx, "X.SH", 9999); err != nil {
		t.Errorf("GetByCode days=9999: %v", err)
	}
}

func TestLargeOrder_GetByCode_EmptyTsCodeReturnsBadRequest(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	_, err := svc.GetByCode(context.Background(), "", 10)
	if !IsBadRequest(err) {
		t.Errorf("err = %v, want IsBadRequest", err)
	}
}

func TestLargeOrder_GetByCodeSince(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	ctx := context.Background()

	d1 := time.Date(2026, 7, 21, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	_ = svc.SyncDaily(ctx, d1, []model.LargeOrder{
		newLargeOrderRow("X.SH", d1, "5m", "主力", "buy", "1000"),
	})
	_ = svc.SyncDaily(ctx, d2, []model.LargeOrder{
		newLargeOrderRow("X.SH", d2, "5m", "主力", "buy", "2000"),
	})
	got, err := svc.GetByCodeSince(ctx, "X.SH", d2)
	if err != nil {
		t.Fatalf("GetByCodeSince: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("rows = %d, want 1 (only d2)", len(got))
	}
}

func TestLargeOrder_GetByCodeSince_ZeroSinceReturnsBadRequest(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	_, err := svc.GetByCodeSince(context.Background(), "X.SH", time.Time{})
	if !IsBadRequest(err) {
		t.Errorf("err = %v, want IsBadRequest", err)
	}
}

func TestLargeOrder_DeleteOlderThan(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	ctx := context.Background()

	old := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	curr := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	_ = svc.SyncDaily(ctx, old, []model.LargeOrder{
		newLargeOrderRow("X.SH", old, "5m", "主力", "buy", "1000"),
	})
	_ = svc.SyncDaily(ctx, curr, []model.LargeOrder{
		newLargeOrderRow("X.SH", curr, "5m", "主力", "buy", "2000"),
	})
	cutoff := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	deleted, err := svc.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1", deleted)
	}
}
