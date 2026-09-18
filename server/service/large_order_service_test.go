package service

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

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

// ---- G22.10.b: SyncPerTick (realtime per-tick path) ----

// TestLargeOrder_SyncPerTick_Persists verifies the G22.10.b
// per-tick writer takes a batch of per_tick rows and lands
// them via the same `clause.OnConflict` upsert path as the
// daily / per-fill writers. The "per_tick" OrderType on
// every row is the G22.10.a source adapter's contract
// (model.LargeOrderOrderTypePerTick).
func TestLargeOrder_SyncPerTick_Persists(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	now := time.Now().Truncate(time.Second)
	rows := []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: now, Tier: "1m", Side: "buy",
			Amount: decimal.RequireFromString("200000"), OrderType: "per_tick"},
		{TSCode: "600519.SH", TradeTime: now.Add(-time.Second), Tier: "200k", Side: "sell",
			Amount: decimal.RequireFromString("150000"), OrderType: "per_tick"},
		{TSCode: "000001.SZ", TradeTime: now, Tier: "500k", Side: "buy",
			Amount: decimal.RequireFromString("800000"), OrderType: "per_tick"},
	}
	if err := svc.SyncPerTick(context.Background(), now, rows); err != nil {
		t.Fatalf("SyncPerTick: %v", err)
	}
	var count int64
	db.Model(&model.LargeOrder{}).Count(&count)
	if count != 3 {
		t.Errorf("rows in DB = %d, want 3", count)
	}
	// OrderType must round-trip as "per_tick" (not coerced
	// into another value by the upsert).
	var got model.LargeOrder
	db.Where("ts_code = ? AND trade_time = ? AND tier = ?", "600519.SH", now, "1m").First(&got)
	if got.OrderType != "per_tick" {
		t.Errorf("OrderType = %q, want per_tick (G22.10.a source contract)", got.OrderType)
	}
}

// TestLargeOrder_SyncPerTick_OverwritesSameKey verifies the
// G22.10.b per-tick writer re-polls are idempotent at the
// (ts_code, trade_time, tier) composite key — a second call
// with a corrected amount overwrites, not duplicates.
func TestLargeOrder_SyncPerTick_OverwritesSameKey(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	now := time.Now().Truncate(time.Second)
	first := []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: now, Tier: "1m", Side: "buy",
			Amount: decimal.RequireFromString("200000"), OrderType: "per_tick"},
	}
	if err := svc.SyncPerTick(context.Background(), now, first); err != nil {
		t.Fatalf("first: %v", err)
	}
	second := []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: now, Tier: "1m", Side: "sell",
			Amount: decimal.RequireFromString("250000"), OrderType: "per_tick"},
	}
	if err := svc.SyncPerTick(context.Background(), now, second); err != nil {
		t.Fatalf("second: %v", err)
	}
	var count int64
	db.Model(&model.LargeOrder{}).Count(&count)
	if count != 1 {
		t.Errorf("rows in DB = %d, want 1 (upsert overwrote)", count)
	}
	var got model.LargeOrder
	db.Where("ts_code = ? AND trade_time = ? AND tier = ?", "600519.SH", now, "1m").First(&got)
	if !got.Amount.Equal(decimal.RequireFromString("250000")) {
		t.Errorf("amount = %s, want 250000 (overwritten)", got.Amount)
	}
	if got.Side != "sell" {
		t.Errorf("side = %q, want sell (overwritten)", got.Side)
	}
}

// TestLargeOrder_SyncPerTick_EmptyIsNoop mirrors
// SyncDaily/SyncPerFill: empty / nil rows is a no-op, not
// an error. The cron layer relies on this to safely wire
// the after-hours / empty-watchlist / upstream-empty case
// without surfacing a spurious error to job_log.
func TestLargeOrder_SyncPerTick_EmptyIsNoop(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	if err := svc.SyncPerTick(context.Background(), time.Now(), nil); err != nil {
		t.Errorf("SyncPerTick(nil): %v", err)
	}
	if err := svc.SyncPerTick(context.Background(), time.Now(), []model.LargeOrder{}); err != nil {
		t.Errorf("SyncPerTick(empty): %v", err)
	}
	var count int64
	db.Model(&model.LargeOrder{}).Count(&count)
	if count != 0 {
		t.Errorf("rows in DB = %d, want 0", count)
	}
}

// TestLargeOrder_SyncPerTick_CoexistsWithDailyAndPerFill
// confirms the G22.10.b 3-way table sharing pattern: daily
// (HH:MM=00:00, OrderType="主力") + per-fill (HH:MM=09:30+,
// OrderType="1min_kline") + per-tick (HH:MM:SS today,
// OrderType="per_tick") all live in the same `large_order`
// table without conflict, discriminated by (trade_time,
// OrderType).
func TestLargeOrder_SyncPerTick_CoexistsWithDailyAndPerFill(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	dailyDate := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	perFillMinute := time.Date(2026, 7, 22, 9, 35, 0, 0, time.UTC)
	perTickTime := time.Date(2026, 7, 22, 9, 35, 12, 0, time.UTC) // HH:MM:SS = 09:35:12

	if err := svc.SyncDaily(context.Background(), dailyDate, []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: dailyDate, Tier: "5m", Side: "buy",
			Amount: decimal.RequireFromString("5000000"), OrderType: "主力"},
	}); err != nil {
		t.Fatalf("SyncDaily: %v", err)
	}
	if err := svc.SyncPerFill(context.Background(), perFillMinute, []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: perFillMinute, Tier: "1m", Side: "sell",
			Amount: decimal.RequireFromString("1500000"), OrderType: "1min_kline"},
	}); err != nil {
		t.Fatalf("SyncPerFill: %v", err)
	}
	if err := svc.SyncPerTick(context.Background(), perTickTime, []model.LargeOrder{
		{TSCode: "600519.SH", TradeTime: perTickTime, Tier: "200k", Side: "buy",
			Amount: decimal.RequireFromString("200000"), OrderType: "per_tick"},
	}); err != nil {
		t.Fatalf("SyncPerTick: %v", err)
	}
	var count int64
	db.Model(&model.LargeOrder{}).Count(&count)
	if count != 3 {
		t.Errorf("rows in DB = %d, want 3 (daily + per-fill + per-tick coexist)", count)
	}
	// Verify the 3-way OrderType discriminator round-trips.
	var dailyRow, perFillRow, perTickRow model.LargeOrder
	db.Where("order_type = ?", "主力").First(&dailyRow)
	db.Where("order_type = ?", "1min_kline").First(&perFillRow)
	db.Where("order_type = ?", "per_tick").First(&perTickRow)
	if dailyRow.TradeTime != dailyDate {
		t.Errorf("daily trade_time = %s, want %s", dailyRow.TradeTime, dailyDate)
	}
	if perFillRow.TradeTime != perFillMinute {
		t.Errorf("perfill trade_time = %s, want %s", perFillRow.TradeTime, perFillMinute)
	}
	if perTickRow.TradeTime != perTickTime {
		t.Errorf("pertick trade_time = %s, want %s", perTickRow.TradeTime, perTickTime)
	}
}

// ---- G22.10.b: DeletePerTickOlderThan (1d default retention) ----

// TestLargeOrder_DeletePerTickOlderThan verifies the G22.10.b
// per-tick prune at the 1d default. Per-tick rows older than
// cutoff go; daily / per-fill rows of the same age survive
// (independent windows). Mirrors the G22.1.d per-fill
// split-style test.
//
// Composite-key note: the (ts_code, trade_time, tier) key
// is shared across all three retention paths. To avoid
// per-tick and per-fill rows colliding on the same key
// (which would cause one to overwrite the other via
// `clause.OnConflict`), the test uses different `tier`
// values for each path. In production this collision
// could still happen for a tick at exactly the minute
// boundary whose amount puts it in the same tier as the
// per-fill bar that closes the same minute — a known
// edge case, not addressed in G22.10.b.
func TestLargeOrder_DeletePerTickOlderThan(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	ctx := context.Background()

	now := time.Now()
	oldPerTick := now.AddDate(0, 0, -2)    // > 1d, per-tick prune target
	currPerTick := now.Add(-1 * time.Hour) // < 1d, per-tick keeps
	oldPerFill := now.AddDate(0, 0, -2)    // > 1d but per-fill 7d keeps it
	oldDaily := now.AddDate(0, 0, -2)      // > 1d but daily 30d keeps it

	// Seed per-tick rows (OrderType="per_tick", Tier="200k" —
	// 10万 falls in the 200k tier per the per-tick staircase).
	if err := svc.SyncPerTick(ctx, oldPerTick, []model.LargeOrder{
		{TSCode: "X.SH", TradeTime: oldPerTick, Tier: "200k", Side: "buy",
			Amount: decimal.RequireFromString("200000"), OrderType: "per_tick"},
	}); err != nil {
		t.Fatalf("seed old per-tick: %v", err)
	}
	if err := svc.SyncPerTick(ctx, currPerTick, []model.LargeOrder{
		{TSCode: "X.SH", TradeTime: currPerTick, Tier: "200k", Side: "buy",
			Amount: decimal.RequireFromString("200000"), OrderType: "per_tick"},
	}); err != nil {
		t.Fatalf("seed curr per-tick: %v", err)
	}
	// Seed per-fill + daily rows at the same age — both
	// should be left alone by DeletePerTickOlderThan because
	// of the OrderType discriminator. Different Tier values
	// to avoid composite-key collision with the per-tick rows.
	if err := svc.SyncPerFill(ctx, oldPerFill, []model.LargeOrder{
		{TSCode: "X.SH", TradeTime: oldPerFill, Tier: "1m", Side: "buy",
			Amount: decimal.RequireFromString("1500000"), OrderType: "1min_kline"},
	}); err != nil {
		t.Fatalf("seed old per-fill: %v", err)
	}
	if err := svc.SyncDaily(ctx, oldDaily, []model.LargeOrder{
		{TSCode: "X.SH", TradeTime: oldDaily, Tier: "5m", Side: "buy",
			Amount: decimal.RequireFromString("5000000"), OrderType: "主力"},
	}); err != nil {
		t.Fatalf("seed old daily: %v", err)
	}

	cutoff := now.AddDate(0, 0, -1)
	deleted, err := svc.DeletePerTickOlderThan(ctx, cutoff)
	if err != nil {
		t.Fatalf("DeletePerTickOlderThan: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1 (only the 2d-old per-tick row)", deleted)
	}
	var remaining int64
	db.Model(&model.LargeOrder{}).Count(&remaining)
	if remaining != 3 {
		t.Errorf("remaining = %d, want 3 (1d per-tick + 2d per-fill + 2d daily)", remaining)
	}
	// Verify the surviving per-tick row is the fresh one.
	var ptCount int64
	db.Model(&model.LargeOrder{}).Where("order_type = ?", "per_tick").Count(&ptCount)
	if ptCount != 1 {
		t.Errorf("per_tick rows = %d, want 1 (only currPerTick survived)", ptCount)
	}
}

// TestLargeOrder_DeletePerTickOlderThan_ZeroCutoffReturnsBadRequest
// guards against a zero-cutoff footgun: a zero cutoff would
// be "delete everything" if it slipped through, so the
// service layer rejects it with ErrBadRequest (same shape
// as the other retention methods).
func TestLargeOrder_DeletePerTickOlderThan_ZeroCutoffReturnsBadRequest(t *testing.T) {
	db := newLargeOrderTestDB(t)
	svc := NewLargeOrderService(db, nil)
	_, err := svc.DeletePerTickOlderThan(context.Background(), time.Time{})
	if !IsBadRequest(err) {
		t.Errorf("err = %v, want IsBadRequest", err)
	}
}

// TestLargeOrder_GetByCode_DoesNotUseLimitedInSubquery guards the
// MySQL ER 1235 fix: MySQL rejects LIMIT inside an IN subquery,
// so GetByCode must pluck the recent trade_times in a separate
// query instead of nesting a limited subquery inside IN (same
// regression as zt_pool_service).
func TestLargeOrder_GetByCode_DoesNotUseLimitedInSubquery(t *testing.T) {
	db := newLargeOrderTestDB(t)
	var sqlLog bytes.Buffer
	dryDB := db.Session(&gorm.Session{
		DryRun: true,
		Logger: logger.New(log.New(&sqlLog, "", 0), logger.Config{LogLevel: logger.Info}),
	})
	svc := NewLargeOrderService(dryDB, nil)
	if _, err := svc.GetByCode(context.Background(), "600519.SH", 10); err != nil {
		t.Fatalf("GetByCode dry run: %v", err)
	}
	if strings.Contains(strings.ToUpper(sqlLog.String()), "IN (SELECT") {
		t.Fatalf("GetByCode must avoid MySQL-incompatible limited IN subquery, SQL: %s", sqlLog.String())
	}
}
