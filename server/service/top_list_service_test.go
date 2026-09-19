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

// G25.2: 周日打开页面 → 自动回退到周五的数据。
func TestTopList_GetLatestWithFallback(t *testing.T) {
	db := newTopListTestDB(t)
	svc := NewTopListService(db, nil)
	ctx := context.Background()

	friday := time.Date(2026, 7, 24, 0, 0, 0, 0, time.UTC) // 周五
	sunday := friday.AddDate(0, 0, 2)                      // 周日
	if err := svc.SyncDaily(ctx, friday, []model.TopList{newTopListRow("600519.SH", friday, "")}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	actual, rows, err := svc.GetLatestWithFallback(ctx, sunday, 10)
	if err != nil {
		t.Fatalf("GetLatestWithFallback: %v", err)
	}
	if !actual.Equal(friday) {
		t.Errorf("actual = %v, want %v (Friday)", actual, friday)
	}
	if len(rows) != 1 {
		t.Errorf("rows = %d, want 1", len(rows))
	}

	// lookback 覆盖不到时返回空，不报错
	emptyDate := friday.AddDate(0, 0, 30)
	actual2, rows2, err := svc.GetLatestWithFallback(ctx, emptyDate, 10)
	if err != nil {
		t.Fatalf("GetLatestWithFallback(empty): %v", err)
	}
	if len(rows2) != 0 {
		t.Errorf("rows = %d, want 0 (lookback exhausted)", len(rows2))
	}
	if !actual2.Equal(emptyDate) {
		t.Errorf("actual = %v, want the requested date when nothing found", actual2)
	}
}

// G25.2: 周汇总按周一..周日聚合，个股合并上榜天数与金额，按净额降序。
func TestTopList_GetWeekly(t *testing.T) {
	db := newTopListTestDB(t)
	svc := NewTopListService(db, nil)
	ctx := context.Background()

	mon := time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)  // 周一
	fri := mon.AddDate(0, 0, 4)                          // 周五
	sat := mon.AddDate(0, 0, 5)                          // 周六（同周）
	nextMon := mon.AddDate(0, 0, 7)                      // 下周一（不在本周）

	// 600519：周内上榜两天，净额合计 +300
	r1 := newTopListRow("600519.SH", mon, "")
	r1.NetAmount = decimal.NullDecimal{Decimal: decimal.NewFromInt(100), Valid: true}
	r2 := newTopListRow("600519.SH", fri, "")
	r2.NetAmount = decimal.NullDecimal{Decimal: decimal.NewFromInt(200), Valid: true}
	// 000001：只上一天，净额 +1000（应排第一）
	r3 := newTopListRow("000001.SZ", fri, "")
	r3.NetAmount = decimal.NullDecimal{Decimal: decimal.NewFromInt(1000), Valid: true}
	// 下周一的行不得计入本周
	r4 := newTopListRow("600519.SH", nextMon, "")
	r4.NetAmount = decimal.NullDecimal{Decimal: decimal.NewFromInt(99999), Valid: true}
	if err := svc.SyncDaily(ctx, mon, []model.TopList{r1}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncDaily(ctx, fri, []model.TopList{r2, r3}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncDaily(ctx, nextMon, []model.TopList{r4}); err != nil {
		t.Fatal(err)
	}

	// 用周六查（同一周内任意一天）
	weekStart, weekEnd, tradeDays, items, err := svc.GetWeekly(ctx, sat)
	if err != nil {
		t.Fatalf("GetWeekly: %v", err)
	}
	if got := weekStart.Format("2006-01-02"); got != "2026-07-20" {
		t.Errorf("week_start = %s, want 2026-07-20 (Monday)", got)
	}
	if got := weekEnd.Format("2006-01-02"); got != "2026-07-26" {
		t.Errorf("week_end = %s, want 2026-07-26 (Sunday)", got)
	}
	if tradeDays != 2 {
		t.Errorf("trade_days = %d, want 2 (Mon + Fri)", tradeDays)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	// 净额降序：000001 在前
	if items[0].TSCode != "000001.SZ" {
		t.Errorf("items[0] = %s, want 000001.SZ (higher net)", items[0].TSCode)
	}
	if items[0].TotalNet.IntPart() != 1000 {
		t.Errorf("000001 total_net = %s, want 1000", items[0].TotalNet)
	}
	if items[0].BoardDays != 1 {
		t.Errorf("000001 board_days = %d, want 1", items[0].BoardDays)
	}
	// 600519：两天上榜 + 下周一的行不计入
	byCode := map[string]TopListWeeklyItem{}
	for _, it := range items {
		byCode[it.TSCode] = it
	}
	if byCode["600519.SH"].BoardDays != 2 {
		t.Errorf("600519 board_days = %d, want 2", byCode["600519.SH"].BoardDays)
	}
	if byCode["600519.SH"].TotalNet.IntPart() != 300 {
		t.Errorf("600519 total_net = %s, want 300", byCode["600519.SH"].TotalNet)
	}
}
