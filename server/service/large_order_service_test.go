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

// ---- G22.1: SyncPerFill (1-min kline per-fill path) ----

func TestLargeOrder_SyncPerFill_Persists(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	now := time.Now().Truncate(time.Minute)
	rows := []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: now, Tier: "1m", Side: "buy",
			Amount: decimal.RequireFromString("1500000"), OrderType: "1min_kline"},
		{TSCode: "600519.SH", TradeTime: now.Add(-time.Minute), Tier: "500k", Side: "buy",
			Amount: decimal.RequireFromString("600000"), OrderType: "1min_kline"},
	}
	if err := svc.SyncPerFill(context.Background(), now, rows); err != nil {
		t.Fatalf("SyncPerFill: %v", err)
	}
	var count int64
	db.Model(&model.LargeOrder{}).Count(&count)
	if count != 2 {
		t.Errorf("rows in DB = %d, want 2", count)
	}
}

func TestLargeOrder_SyncPerFill_OverwritesSameKey(t *testing.T) {
	// Same composite key (ts_code, trade_time, tier) but with
	// a corrected amount — re-poll should overwrite, not duplicate.
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	now := time.Now().Truncate(time.Minute)
	first := []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: now, Tier: "1m", Side: "buy",
			Amount: decimal.RequireFromString("1500000"), OrderType: "1min_kline"},
	}
	if err := svc.SyncPerFill(context.Background(), now, first); err != nil {
		t.Fatalf("SyncPerFill first: %v", err)
	}
	second := []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: now, Tier: "1m", Side: "sell",
			Amount: decimal.RequireFromString("2000000"), OrderType: "1min_kline"},
	}
	if err := svc.SyncPerFill(context.Background(), now, second); err != nil {
		t.Fatalf("SyncPerFill second: %v", err)
	}
	var count int64
	db.Model(&model.LargeOrder{}).Count(&count)
	if count != 1 {
		t.Errorf("rows in DB = %d, want 1 (upsert overwrote)", count)
	}
	var row model.LargeOrder
	db.Where("ts_code = ? AND trade_time = ? AND tier = ?", "600519.SH", now, "1m").First(&row)
	if !row.Amount.Equal(decimal.RequireFromString("2000000")) {
		t.Errorf("amount = %s, want 2000000 (overwritten)", row.Amount)
	}
	if row.Side != "sell" {
		t.Errorf("side = %q, want sell (overwritten)", row.Side)
	}
}

func TestLargeOrder_SyncPerFill_EmptyIsNoop(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	if err := svc.SyncPerFill(context.Background(), time.Now(), nil); err != nil {
		t.Errorf("SyncPerFill(nil): %v", err)
	}
	if err := svc.SyncPerFill(context.Background(), time.Now(), []model.LargeOrder{}); err != nil {
		t.Errorf("SyncPerFill(empty slice): %v", err)
	}
	var count int64
	db.Model(&model.LargeOrder{}).Count(&count)
	if count != 0 {
		t.Errorf("rows in DB = %d, want 0", count)
	}
}

func TestLargeOrder_SyncPerFill_CoexistsWithDaily(t *testing.T) {
	// G22.1: per-fill (1-min HH:MM) and daily (HH:MM=00:00) rows
	// live in the same table without conflict — different
	// trade_time + different order_type.
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	dailyDate := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	perFillMinute := time.Date(2026, 7, 22, 9, 35, 0, 0, time.UTC)
	daily := []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: dailyDate, Tier: "5m", Side: "buy",
			Amount: decimal.RequireFromString("5000000"), OrderType: "主力"},
	}
	perFill := []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: perFillMinute, Tier: "1m", Side: "sell",
			Amount: decimal.RequireFromString("1500000"), OrderType: "1min_kline"},
	}
	if err := svc.SyncDaily(context.Background(), dailyDate, daily); err != nil {
		t.Fatalf("SyncDaily: %v", err)
	}
	if err := svc.SyncPerFill(context.Background(), perFillMinute, perFill); err != nil {
		t.Fatalf("SyncPerFill: %v", err)
	}
	var count int64
	db.Model(&model.LargeOrder{}).Count(&count)
	if count != 2 {
		t.Errorf("rows in DB = %d, want 2 (daily + per-fill coexist)", count)
	}
	// Verify order_type discriminator
	var dailyRow, perFillRow model.LargeOrder
	db.Where("order_type = ?", "主力").First(&dailyRow)
	db.Where("order_type = ?", "1min_kline").First(&perFillRow)
	if dailyRow.TradeTime != dailyDate {
		t.Errorf("daily trade_time = %s, want %s", dailyRow.TradeTime, dailyDate)
	}
	if perFillRow.TradeTime != perFillMinute {
		t.Errorf("perfill trade_time = %s, want %s", perFillRow.TradeTime, perFillMinute)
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
