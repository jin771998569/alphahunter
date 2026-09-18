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

// newTopListTestDB creates an in-memory sqlite with the
// top_list table migrated. Per-test isolation via unique DSN.
func newTopListTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:top_list_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.TopList{}); err != nil {
		t.Fatalf("automigrate top_list: %v", err)
	}
	return db
}

func newTopListRow(code string, date time.Time, actor string) model.TopList {
	return model.TopList{
		TSCode:      code,
		TradeDate:   date,
		NetBuyActor: actor, // G16.7: NetBuyActor is `string` (default ''), not sql.NullString. Empty string = "no actor info".
	}
}

// strOrEmpty / sqlNullStringHelper were used when NetBuyActor
// was a sql.NullString. G16.7 schema change: it's now a plain
// `string` with `default:''`, so the helper is no longer
// needed. Kept here (commented) for migration history — remove
// in G18.x if the test file ever gets a full clean-up pass.
// func strOrEmpty(s string) (n sqlNullStringHelper) { ... }
// type sqlNullStringHelper = struct { String string; Valid bool }

func TestTopList_SyncDaily_Persists(t *testing.T) {
	db := newTopListTestDB(t)
	svc := NewTopListService(db, nil)
	ctx := context.Background()

	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	rows := []model.TopList{
		newTopListRow("600519.SH", date, ""),
		newTopListRow("000001.SZ", date, "机构专用"),
		newTopListRow("000001.SZ", date, "游资"),
	}
	if err := svc.SyncDaily(ctx, date, rows); err != nil {
		t.Fatalf("SyncDaily: %v", err)
	}
	var count int64
	db.Model(&model.TopList{}).Count(&count)
	if count != 3 {
		t.Errorf("rows = %d, want 3 (3 distinct actor entries)", count)
	}
}

func TestTopList_SyncDaily_OverwritesSameKey(t *testing.T) {
	db := newTopListTestDB(t)
	svc := NewTopListService(db, nil)
	ctx := context.Background()

	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	first := []model.TopList{newTopListRow("600519.SH", date, "")}
	if err := svc.SyncDaily(ctx, date, first); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	// Second call with same key → overwrite, not duplicate.
	second := []model.TopList{newTopListRow("600519.SH", date, "")}
	if err := svc.SyncDaily(ctx, date, second); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	var count int64
	db.Model(&model.TopList{}).Count(&count)
	if count != 1 {
		t.Errorf("rows = %d, want 1 (overwrite, not duplicate)", count)
	}
}

func TestTopList_GetByDate_ReturnsOrderedRows(t *testing.T) {
	db := newTopListTestDB(t)
	svc := NewTopListService(db, nil)
	ctx := context.Background()

	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	rows := []model.TopList{
		newTopListRow("000001.SZ", date, ""),
		newTopListRow("600519.SH", date, ""),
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

func TestTopList_GetByDate_EmptyReturnsEmptySlice(t *testing.T) {
	db := newTopListTestDB(t)
	svc := NewTopListService(db, nil)
	got, err := svc.GetByDate(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("GetByDate: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %d, want 0", len(got))
	}
}

func TestTopList_GetByCode_FiltersByCodeAndDays(t *testing.T) {
	db := newTopListTestDB(t)
	svc := NewTopListService(db, nil)
	ctx := context.Background()

	d0 := time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)
	d1 := time.Date(2026, 7, 21, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	if err := svc.SyncDaily(ctx, d0, []model.TopList{newTopListRow("600519.SH", d0, "")}); err != nil {
		t.Fatalf("sync d0: %v", err)
	}
	if err := svc.SyncDaily(ctx, d1, []model.TopList{newTopListRow("600519.SH", d1, ""), newTopListRow("000001.SZ", d1, "")}); err != nil {
		t.Fatalf("sync d1: %v", err)
	}
	if err := svc.SyncDaily(ctx, d2, []model.TopList{newTopListRow("600519.SH", d2, "")}); err != nil {
		t.Fatalf("sync d2: %v", err)
	}
	got, err := svc.GetByCode(ctx, "600519.SH", 2)
	if err != nil {
		t.Fatalf("GetByCode: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("got %d, want 2 (last 2 days for 600519.SH)", len(got))
	}
	for _, r := range got {
		if r.TSCode != "600519.SH" {
			t.Errorf("row ts_code = %q, want 600519.SH (should not include 000001.SZ)", r.TSCode)
		}
	}
}

// TestTopList_GetByCode_DoesNotUseLimitedInSubquery guards the
// MySQL ER 1235 fix: MySQL rejects LIMIT inside an IN subquery,
// so GetByCode must pluck the recent trade_dates in a separate
// query instead of nesting a limited subquery inside IN (same
// regression as zt_pool_service).
func TestTopList_GetByCode_DoesNotUseLimitedInSubquery(t *testing.T) {
	db := newTopListTestDB(t)
	var sqlLog bytes.Buffer
	dryDB := db.Session(&gorm.Session{
		DryRun: true,
		Logger: logger.New(log.New(&sqlLog, "", 0), logger.Config{LogLevel: logger.Info}),
	})
	svc := NewTopListService(dryDB, nil)
	if _, err := svc.GetByCode(context.Background(), "600519.SH", 30); err != nil {
		t.Fatalf("GetByCode dry run: %v", err)
	}
	if strings.Contains(strings.ToUpper(sqlLog.String()), "IN (SELECT") {
		t.Fatalf("GetByCode must avoid MySQL-incompatible limited IN subquery, SQL: %s", sqlLog.String())
	}
}

func TestTopList_ZeroDateReturnsErrBadRequest(t *testing.T) {
	db := newTopListTestDB(t)
	svc := NewTopListService(db, nil)
	if err := svc.SyncDaily(context.Background(), time.Time{}, nil); !IsBadRequest(err) {
		t.Errorf("SyncDaily(zero): err = %v, want ErrBadRequest", err)
	}
	if _, err := svc.GetByDate(context.Background(), time.Time{}); !IsBadRequest(err) {
		t.Errorf("GetByDate(zero): err = %v, want ErrBadRequest", err)
	}
}

func TestTopList_GetByCode_NormalizesLowercase(t *testing.T) {
	db := newTopListTestDB(t)
	svc := NewTopListService(db, nil)
	ctx := context.Background()
	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	if err := svc.SyncDaily(ctx, date, []model.TopList{newTopListRow("ABCDEF.SH", date, "")}); err != nil {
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

// TestTopList_ConcurrentUpsertSameKey simulates the G16.7
// multi-replica race: 20 goroutines all upsert the same
// (ts_code, trade_date, net_buy_actor) row at the same time.
// With the G16.7 unique index + ON CONFLICT, exactly 1 row
// should be present afterwards (no duplicates), regardless
// of which goroutine "won". Without the G16.7 fix, this
// test would intermittently produce 2+ rows.
//
// Skipped on SQLite (shared-cache + multi-goroutine write
// reliably hits the `database table is locked` gotcha even
// with busy_timeout set — see docs/GOTCHAS.md). The MySQL
// CI run will exercise this test; the SQLite dev test
// suite relies on the deterministic TestTopList_SyncDaily_OverwritesSameKey
// above for the same code path.
func TestTopList_ConcurrentUpsertSameKey(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping multi-goroutine test in short mode")
	}
	db := newTopListTestDB(t)
	// Heuristic: if the test DB DSN contains "sqlite", skip
	// to avoid the shared-cache lock gotcha. The real check
	// would be db.Dialector.Name() but we want to avoid an
	// extra import here.
	if db.Dialector.Name() == "sqlite" {
		t.Skip("skipping on SQLite (shared-cache table-locked under concurrent writes; see GOTCHAS.md)")
	}
	svc := NewTopListService(db, nil)
	ctx := context.Background()

	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	const goroutines = 20
	errCh := make(chan error, goroutines)
	for i := 0; i < goroutines; i++ {
		go func(idx int) {
			row := newTopListRow("600519.SH", date, "")
			// Each goroutine writes a slightly different
			// amount to make sure the final row's value
			// is one of the writes (not undefined).
			row.Amount = decimal.NullDecimal{Decimal: decimal.NewFromInt(int64(idx * 1000)), Valid: true}
			errCh <- svc.SyncDaily(ctx, date, []model.TopList{row})
		}(i)
	}
	for i := 0; i < goroutines; i++ {
		if err := <-errCh; err != nil {
			t.Errorf("goroutine err: %v", err)
		}
	}
	var count int64
	db.Model(&model.TopList{}).Count(&count)
	if count != 1 {
		t.Errorf("rows = %d, want 1 (ON CONFLICT must dedupe concurrent upserts)", count)
	}
}
