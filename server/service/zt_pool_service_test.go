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

func newZtPoolTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:zt_pool_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.ZtPool{}); err != nil {
		t.Fatalf("automigrate zt_pool: %v", err)
	}
	return db
}

func newZtRow(code string, date time.Time, price, pct float64) model.ZtPool {
	return model.ZtPool{
		TSCode:       code,
		TradeDate:    date,
		Price:        decimal.NullDecimal{Decimal: decimal.NewFromFloat(price), Valid: true},
		PctChange:    decimal.NullDecimal{Decimal: decimal.NewFromFloat(pct), Valid: true},
		Amount:       decimal.NullDecimal{Decimal: decimal.NewFromFloat(2e9), Valid: true},
		TurnoverRate: decimal.NullDecimal{Decimal: decimal.NewFromFloat(0.5), Valid: true},
		ZtDays:       1,
	}
}

func TestZtPool_SyncDaily_Persists(t *testing.T) {
	db := newZtPoolTestDB(t)
	svc := NewZtPoolService(db, nil)
	ctx := context.Background()

	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	rows := []model.ZtPool{
		newZtRow("600519.SH", date, 1700.50, 10.01),
		newZtRow("000001.SZ", date, 10.0, 9.98),
		newZtRow("300750.SZ", date, 200.0, 19.95),
	}
	if err := svc.SyncDaily(ctx, date, rows); err != nil {
		t.Fatalf("SyncDaily: %v", err)
	}
	var count int64
	db.Model(&model.ZtPool{}).Count(&count)
	if count != 3 {
		t.Errorf("rows = %d, want 3", count)
	}
}

func TestZtPool_SyncDaily_OverwritesSameKey(t *testing.T) {
	db := newZtPoolTestDB(t)
	svc := NewZtPoolService(db, nil)
	ctx := context.Background()

	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	if err := svc.SyncDaily(ctx, date, []model.ZtPool{newZtRow("600519.SH", date, 1700.0, 10.0)}); err != nil {
		t.Fatalf("first: %v", err)
	}
	// Second call: same code + date, but different price.
	if err := svc.SyncDaily(ctx, date, []model.ZtPool{newZtRow("600519.SH", date, 1750.0, 9.95)}); err != nil {
		t.Fatalf("second: %v", err)
	}
	var count int64
	db.Model(&model.ZtPool{}).Count(&count)
	if count != 1 {
		t.Errorf("rows = %d, want 1 (overwrite)", count)
	}
	got, _ := svc.GetByDate(ctx, date)
	if len(got) != 1 {
		t.Fatalf("GetByDate: %d rows", len(got))
	}
	if !got[0].Price.Valid || !got[0].Price.Decimal.Equal(decimal.NewFromFloat(1750.0)) {
		t.Errorf("Price = %+v, want 1750.0 (overwrite should use latest)", got[0].Price)
	}
}

func TestZtPool_GetByDate_ReturnsOrderedRows(t *testing.T) {
	db := newZtPoolTestDB(t)
	svc := NewZtPoolService(db, nil)
	ctx := context.Background()

	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	rows := []model.ZtPool{
		newZtRow("000001.SZ", date, 10, 10),
		newZtRow("600519.SH", date, 1700, 10),
	}
	if err := svc.SyncDaily(ctx, date, rows); err != nil {
		t.Fatalf("SyncDaily: %v", err)
	}
	got, err := svc.GetByDate(ctx, date)
	if err != nil {
		t.Fatalf("GetByDate: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d, want 2", len(got))
	}
	if got[0].TSCode != "000001.SZ" || got[1].TSCode != "600519.SH" {
		t.Errorf("ordering wrong: %s then %s", got[0].TSCode, got[1].TSCode)
	}
}

func TestZtPool_GetByDate_EmptyReturnsEmptySlice(t *testing.T) {
	db := newZtPoolTestDB(t)
	svc := NewZtPoolService(db, nil)
	got, err := svc.GetByDate(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("GetByDate: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %d, want 0", len(got))
	}
}

func TestZtPool_GetByCode_FiltersByCodeAndDays(t *testing.T) {
	db := newZtPoolTestDB(t)
	svc := NewZtPoolService(db, nil)
	ctx := context.Background()

	d0 := time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)
	d1 := time.Date(2026, 7, 21, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	if err := svc.SyncDaily(ctx, d0, []model.ZtPool{newZtRow("600519.SH", d0, 1700, 10)}); err != nil {
		t.Fatalf("d0: %v", err)
	}
	if err := svc.SyncDaily(ctx, d1, []model.ZtPool{newZtRow("600519.SH", d1, 1700, 10), newZtRow("000001.SZ", d1, 10, 10)}); err != nil {
		t.Fatalf("d1: %v", err)
	}
	if err := svc.SyncDaily(ctx, d2, []model.ZtPool{newZtRow("600519.SH", d2, 1700, 10)}); err != nil {
		t.Fatalf("d2: %v", err)
	}
	got, err := svc.GetByCode(ctx, "600519.SH", 2)
	if err != nil {
		t.Fatalf("GetByCode: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("got %d, want 2 (last 2 days for 600519.SH)", len(got))
	}
}

func TestZtPool_GetByCode_DoesNotUseLimitedInSubquery(t *testing.T) {
	db := newZtPoolTestDB(t)
	var sqlLog bytes.Buffer
	dryDB := db.Session(&gorm.Session{
		DryRun: true,
		Logger: logger.New(log.New(&sqlLog, "", 0), logger.Config{LogLevel: logger.Info}),
	})
	svc := NewZtPoolService(dryDB, nil)
	if _, err := svc.GetByCode(context.Background(), "600519.SH", 30); err != nil {
		t.Fatalf("GetByCode dry run: %v", err)
	}
	if strings.Contains(strings.ToUpper(sqlLog.String()), "IN (SELECT") {
		t.Fatalf("GetByCode must avoid MySQL-incompatible limited IN subquery, SQL: %s", sqlLog.String())
	}
}

func TestZtPool_ZeroDateReturnsErrBadRequest(t *testing.T) {
	db := newZtPoolTestDB(t)
	svc := NewZtPoolService(db, nil)
	if err := svc.SyncDaily(context.Background(), time.Time{}, nil); !IsBadRequest(err) {
		t.Errorf("SyncDaily(zero): err = %v, want ErrBadRequest", err)
	}
	if _, err := svc.GetByDate(context.Background(), time.Time{}); !IsBadRequest(err) {
		t.Errorf("GetByDate(zero): err = %v, want ErrBadRequest", err)
	}
}

func TestZtPool_GetByCode_NormalizesLowercase(t *testing.T) {
	db := newZtPoolTestDB(t)
	svc := NewZtPoolService(db, nil)
	ctx := context.Background()
	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	if err := svc.SyncDaily(ctx, date, []model.ZtPool{newZtRow("ABCDEF.SH", date, 10, 10)}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	got, err := svc.GetByCode(ctx, " abcdef.sh ", 30)
	if err != nil {
		t.Fatalf("GetByCode: %v", err)
	}
	if len(got) != 1 || got[0].TSCode != "ABCDEF.SH" {
		t.Errorf("got %+v, want 1 row ABCDEF.SH", got)
	}
}
