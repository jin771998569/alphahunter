package service

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/model"
)

// setupChipTestDB creates an in-memory sqlite with the tables
// ChipService needs: kline_daily (read source) + chip_distribution_results
// (write target). Idempotent setup so each test starts from empty.
func setupChipTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.KlineDaily{}, &model.ChipDistributionResult{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// seedKlines inserts a series of synthetic daily klines for tsCode.
// Prices walk linearly from basePrice upward by `step` per day;
// turnover is the literal decimal(8,4) value stored in the column
// (i.e. a percentage like 5.5 means 5.5%, NOT 0.055). This matches
// how the real kline_sync job writes turnover_rate from tushare /
// akshare feeds.
//
// start is the trade date of the first bar; subsequent bars advance
// by one calendar day each. Tests that need a longer history call
// seedKlines with a non-zero start + n > the days-since-2026-01-01
// window. Without an explicit start, bars start at 2026-01-01.
func seedKlines(t *testing.T, db *gorm.DB, tsCode string, start time.Time, n int, basePrice, step, turnoverPct float64) {
	t.Helper()
	for i := 0; i < n; i++ {
		p := basePrice + step*float64(i)
		bar := model.KlineDaily{
			TSCode:    tsCode,
			TradeDate: start.AddDate(0, 0, i),
			Open:      dec(p - 0.1),
			High:      dec(p + 0.2),
			Low:       dec(p - 0.2),
			Close:     dec(p),
			Vol:       dec(1e5),
			Amount:    dec(p * 1e5),
			TurnoverRate: decimal.NullDecimal{
				Decimal: decimal.NewFromFloat(turnoverPct),
				Valid:   true,
			},
		}
		if err := db.Create(&bar).Error; err != nil {
			t.Fatalf("seed kline %d: %v", i, err)
		}
	}
}

// dec is a small helper to make a non-null decimal from a float.
// Kept as a one-liner so equality assertions in the test cases stay
// stable across decimal exponent representations.
func dec(v float64) decimal.NullDecimal {
	return decimal.NullDecimal{Decimal: decimal.NewFromFloat(v), Valid: true}
}

// -----------------------------------------------------------------------------
// ChipBarInput
// -----------------------------------------------------------------------------

func TestChipBarInput_SkipsInvalidTurnover(t *testing.T) {
	// null turnover → 0
	// turnover > 98 → clamp to 0.98
	// negative → 0
	bars := []model.KlineDaily{
		{TSCode: "X", Open: dec(1), High: dec(2), Low: dec(1), Close: dec(1.5),
			Vol: dec(100), Amount: dec(150)},
		{TSCode: "X", Open: dec(1.5), High: dec(2.5), Low: dec(1.5), Close: dec(2),
			Vol: dec(100), Amount: dec(200),
			TurnoverRate: decimal.NullDecimal{Decimal: decimal.NewFromInt(120), Valid: true}},
		{TSCode: "X", Open: dec(2), High: dec(3), Low: dec(2), Close: dec(2.5),
			Vol: dec(100), Amount: dec(250),
			TurnoverRate: decimal.NullDecimal{Decimal: decimal.NewFromInt(-5), Valid: true}},
	}
	out := ChipBarInput(bars)
	if len(out) != 3 {
		t.Fatalf("len = %d, want 3", len(out))
	}
	if out[0].Turnover != 0 {
		t.Errorf("null turnover → 0; got %v", out[0].Turnover)
	}
	if out[1].Turnover != 0.98 {
		t.Errorf("120%% → 0.98; got %v", out[1].Turnover)
	}
	if out[2].Turnover != 0 {
		t.Errorf("negative → 0; got %v", out[2].Turnover)
	}
}

func TestChipBarInput_PreservesOrderAndFields(t *testing.T) {
	bars := []model.KlineDaily{
		{TSCode: "X", Open: dec(10), High: dec(11), Low: dec(9.5), Close: dec(10.5),
			Vol: dec(1000), Amount: dec(10500),
			TurnoverRate: decimal.NullDecimal{Decimal: decimal.NewFromFloat(5.5), Valid: true}},
	}
	out := ChipBarInput(bars)
	if len(out) != 1 {
		t.Fatalf("len = %d, want 1", len(out))
	}
	got := out[0]
	if got.Open != 10 || got.High != 11 || got.Low != 9.5 || got.Close != 10.5 {
		t.Errorf("OHLC mismatch: %+v", got)
	}
	if got.Vol != 1000 {
		t.Errorf("Vol = %v, want 1000", got.Vol)
	}
	if got.Amount != 10500 {
		t.Errorf("Amount = %v, want 10500", got.Amount)
	}
	// 5.5% percentage → 0.055 fraction
	if math.Abs(got.Turnover-0.055) > 1e-9 {
		t.Errorf("Turnover = %v, want 0.055", got.Turnover)
	}
}

// -----------------------------------------------------------------------------
// CalculateAndUpsert + GetLatest round-trip
// -----------------------------------------------------------------------------

func TestChipService_CalculateAndUpsert_RoundTrip(t *testing.T) {
	db := setupChipTestDB(t)
	seedKlines(t, db, "600519.SH", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 60, 100, 0.5, 3.0) // 60 bars, +0.5/day, 3% turnover

	svc := NewChipService(db, nil)
	ctx := context.Background()

	row, err := svc.CalculateAndUpsert(ctx, ChipRequest{TSCode: "600519.SH", Days: 60, Bins: 40})
	if err != nil {
		t.Fatalf("CalculateAndUpsert: %v", err)
	}
	if row == nil {
		t.Fatal("expected non-nil row")
	}
	if row.TSCode != "600519.SH" {
		t.Errorf("TSCode = %q, want 600519.SH", row.TSCode)
	}
	if row.Days != 60 || row.Bins != 40 {
		t.Errorf("Days/Bins = (%d, %d), want (60, 40)", row.Days, row.Bins)
	}
	if !row.CurrentPrice.Valid || row.CurrentPrice.Decimal.InexactFloat64() <= 0 {
		t.Errorf("CurrentPrice not populated: %+v", row.CurrentPrice)
	}
	if !row.AvgCost.Valid {
		t.Errorf("AvgCost not populated: %+v", row.AvgCost)
	}
	if !row.ProfitRatio.Valid {
		t.Errorf("ProfitRatio not populated: %+v", row.ProfitRatio)
	}
	if row.BinsJSON == "" {
		t.Error("BinsJSON empty")
	}
	// BinsJSON should be a valid JSON array of {price, ratio}
	var bins []model.ChipBinRow
	if err := json.Unmarshal([]byte(row.BinsJSON), &bins); err != nil {
		t.Fatalf("BinsJSON not valid JSON: %v", err)
	}
	if len(bins) != 40 {
		t.Errorf("BinsJSON length = %d, want 40", len(bins))
	}
}

func TestChipService_UpsertOverwritesSameAsOf(t *testing.T) {
	db := setupChipTestDB(t)
	seedKlines(t, db, "000001.SZ", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 30, 10, 0.1, 2.0)

	svc := NewChipService(db, nil)
	ctx := context.Background()

	// First call → inserts one row.
	first, err := svc.CalculateAndUpsert(ctx, ChipRequest{TSCode: "000001.SZ", Days: 30})
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	firstID := first.ID

	// Second call on the same day → overwrites, not a new row.
	second, err := svc.CalculateAndUpsert(ctx, ChipRequest{TSCode: "000001.SZ", Days: 30})
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if second.ID != firstID {
		t.Errorf("expected overwrite (same ID), got first=%d second=%d", firstID, second.ID)
	}

	var count int64
	if err := db.Model(&model.ChipDistributionResult{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Errorf("row count = %d, want 1 (overwrite, not insert)", count)
	}
}

func TestChipService_GetLatest_NoDataReturnsErrNotFound(t *testing.T) {
	db := setupChipTestDB(t)
	svc := NewChipService(db, nil)
	_, err := svc.GetLatest(context.Background(), "999999.SH")
	if !IsNotFound(err) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestChipService_GetLatest_ReturnsNewest(t *testing.T) {
	db := setupChipTestDB(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	seedKlines(t, db, "300750.SZ", base, 5, 50, 1, 4.0)               // 2026-01-01..05
	seedKlines(t, db, "300750.SZ", base.AddDate(0, 0, 5), 5, 55, 1, 4.0) // 2026-01-06..10, last date 2026-01-10

	svc := NewChipService(db, nil)
	ctx := context.Background()

	// Two calculations on overlapping windows produce the same as_of
	// (the last bar's trade date), so we get one row, not two.
	if _, err := svc.CalculateAndUpsert(ctx, ChipRequest{TSCode: "300750.SZ", Days: 5}); err != nil {
		t.Fatalf("upsert1: %v", err)
	}
	if _, err := svc.CalculateAndUpsert(ctx, ChipRequest{TSCode: "300750.SZ", Days: 10}); err != nil {
		t.Fatalf("upsert2: %v", err)
	}
	// Different TSCode + same as_of would write a different row, but
	// that's not what we're testing here. Insert a manual older row
	// for the same code to verify the "newest" sort picks it.
	older := &model.ChipDistributionResult{
		TSCode: "300750.SZ",
		AsOf:   time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC),
		Days:   10, Bins: 20,
		CurrentPrice: dec(50), AvgCost: dec(48), ProfitRatio: dec(0.5),
		MinPrice: dec(45), MaxPrice: dec(55), BinsJSON: "[]",
	}
	if err := db.Create(older).Error; err != nil {
		t.Fatalf("insert older: %v", err)
	}

	latest, err := svc.GetLatest(ctx, "300750.SZ")
	if err != nil {
		t.Fatalf("GetLatest: %v", err)
	}
	if !latest.AsOf.Equal(time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("as_of = %v, want 2026-01-10", latest.AsOf)
	}
}

func TestChipService_GetLatest_NormalizesCode(t *testing.T) {
	db := setupChipTestDB(t)
	seedKlines(t, db, "ABCDEF.SH", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 5, 10, 0.1, 5.0)
	svc := NewChipService(db, nil)
	ctx := context.Background()
	if _, err := svc.CalculateAndUpsert(ctx, ChipRequest{TSCode: "ABCDEF.SH"}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	// lower-case + spaces should resolve
	got, err := svc.GetLatest(ctx, " abcdef.sh ")
	if err != nil {
		t.Fatalf("GetLatest: %v", err)
	}
	if got.TSCode != "ABCDEF.SH" {
		t.Errorf("TSCode = %q, want ABCDEF.SH (uppercased)", got.TSCode)
	}
}

func TestChipService_EmptyKlinesReturnsErrNotFound(t *testing.T) {
	db := setupChipTestDB(t)
	svc := NewChipService(db, nil)
	_, err := svc.CalculateAndUpsert(context.Background(), ChipRequest{TSCode: "111111.SH"})
	if !IsNotFound(err) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestChipService_BadCodeReturnsErrBadRequest(t *testing.T) {
	db := setupChipTestDB(t)
	svc := NewChipService(db, nil)
	_, err := svc.CalculateAndUpsert(context.Background(), ChipRequest{TSCode: "  "})
	if !IsBadRequest(err) {
		t.Errorf("expected ErrBadRequest, got %v", err)
	}
}

func TestChipService_ClampsExcessiveValues(t *testing.T) {
	db := setupChipTestDB(t)
	seedKlines(t, db, "688981.SH", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 600, 1, 0.01, 1.0) // 600 bars
	svc := NewChipService(db, nil)
	ctx := context.Background()
	// Request 5000 days and 1000 bins — should clamp to max 500 / 300.
	row, err := svc.CalculateAndUpsert(ctx, ChipRequest{
		TSCode: "688981.SH", Days: 5000, Bins: 1000,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if row.Days != 500 {
		t.Errorf("Days = %d, want 500 (clamped)", row.Days)
	}
	if row.Bins != 300 {
		t.Errorf("Bins = %d, want 300 (clamped)", row.Bins)
	}
}

// TestChip_FetchKlines_DoesNotUseLimitedInSubquery guards the
// MySQL ER 1235 fix: MySQL rejects LIMIT inside an IN subquery,
// so fetchKlines must pluck the recent trade_dates in a separate
// query instead of nesting a limited subquery inside IN (same
// regression as zt_pool_service).
func TestChip_FetchKlines_DoesNotUseLimitedInSubquery(t *testing.T) {
	db := setupChipTestDB(t)
	var sqlLog bytes.Buffer
	dryDB := db.Session(&gorm.Session{
		DryRun: true,
		Logger: logger.New(log.New(&sqlLog, "", 0), logger.Config{LogLevel: logger.Info}),
	})
	svc := NewChipService(dryDB, nil)
	if _, err := svc.fetchKlines(context.Background(), "600519.SH", 30); err != nil {
		t.Fatalf("fetchKlines dry run: %v", err)
	}
	if strings.Contains(strings.ToUpper(sqlLog.String()), "IN (SELECT") {
		t.Fatalf("fetchKlines must avoid MySQL-incompatible limited IN subquery, SQL: %s", sqlLog.String())
	}
}
