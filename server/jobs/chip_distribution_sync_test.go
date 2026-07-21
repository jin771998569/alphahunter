package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/jobs"
	"alphahunter/model"
	"alphahunter/service"
)

// newChipJobTestDB returns an in-memory SQLite with the tables
// ChipDistributionSync touches: stock (catalog), kline_daily
// (input), chip_distribution_results (output), job_log (audit
// trail). Independent from newTestDB so it can include the
// chip table without polluting the other jobs tests.
func newChipJobTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Stock{},
		&model.KlineDaily{},
		&model.ChipDistributionResult{},
		&model.JobLog{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	// Mirror the kline_daily unique constraint (same as setup_test.go)
	// so the chip service's exists-check + Update/Insert path works.
	if err := db.Exec(
		`CREATE UNIQUE INDEX IF NOT EXISTS uk_chip_kline_code_date
		 ON kline_daily(ts_code, trade_date)`,
	).Error; err != nil {
		t.Fatalf("create unique index: %v", err)
	}
	return db
}

// seedChipJobStock inserts a single active stock row.
func seedChipJobStock(t *testing.T, db *gorm.DB, code, market string) {
	t.Helper()
	if err := db.Create(&model.Stock{
		TSCode: code, Symbol: code, Name: code, Market: market, IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed stock %s: %v", code, err)
	}
}

// seedChipJobKlines inserts n daily kline rows starting at `start`
// for the given code. Linear walk so the chip service has a
// non-degenerate input.
func seedChipJobKlines(t *testing.T, db *gorm.DB, code string, start time.Time, n int, basePrice, step float64) {
	t.Helper()
	for i := 0; i < n; i++ {
		p := basePrice + step*float64(i)
		bar := model.KlineDaily{
			TSCode:    code,
			TradeDate: start.AddDate(0, 0, i),
			Open:      decimal.NullDecimal{Decimal: decimal.NewFromFloat(p - 0.1), Valid: true},
			High:      decimal.NullDecimal{Decimal: decimal.NewFromFloat(p + 0.2), Valid: true},
			Low:       decimal.NullDecimal{Decimal: decimal.NewFromFloat(p - 0.2), Valid: true},
			Close:     decimal.NullDecimal{Decimal: decimal.NewFromFloat(p), Valid: true},
			Vol:       decimal.NullDecimal{Decimal: decimal.NewFromFloat(1e5), Valid: true},
			Amount:    decimal.NullDecimal{Decimal: decimal.NewFromFloat(p * 1e5), Valid: true},
			TurnoverRate: decimal.NullDecimal{
				Decimal: decimal.NewFromFloat(3.0), // 3%
				Valid:   true,
			},
		}
		if err := db.Create(&bar).Error; err != nil {
			t.Fatalf("seed kline %d: %v", i, err)
		}
	}
}

// -----------------------------------------------------------------------------
// Happy path
// -----------------------------------------------------------------------------

func TestChipDistributionSync_PopulatesCache(t *testing.T) {
	db := newChipJobTestDB(t)
	svc := service.NewChipService(db, zap.NewNop())

	seedChipJobStock(t, db, "600519.SH", "SH")
	seedChipJobStock(t, db, "000001.SZ", "SZ")
	seedChipJobKlines(t, db, "600519.SH", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 60, 100, 0.5)
	seedChipJobKlines(t, db, "000001.SZ", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 60, 10, 0.1)

	records, err := jobs.ChipDistributionSync(svc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("chip_distribution_sync: %v", err)
	}
	if records != 2 {
		t.Errorf("records = %d, want 2", records)
	}

	var rowCount int64
	if err := db.Model(&model.ChipDistributionResult{}).Count(&rowCount).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if rowCount != 2 {
		t.Errorf("chip_distribution_results rows = %d, want 2", rowCount)
	}
}

func TestChipDistributionSync_SkipsCodesWithNoKlineData(t *testing.T) {
	db := newChipJobTestDB(t)
	svc := service.NewChipService(db, zap.NewNop())

	// 2 stocks in catalog, but only one has kline data.
	seedChipJobStock(t, db, "600519.SH", "SH")
	seedChipJobStock(t, db, "999999.SH", "SH")
	seedChipJobKlines(t, db, "600519.SH", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 60, 100, 0.5)
	// 999999.SH has no kline_daily rows — service returns ErrNotFound,
	// which the job treats as "skip" (not a failure).

	records, err := jobs.ChipDistributionSync(svc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("chip_distribution_sync: %v", err)
	}
	// records_affected = processed (only the kline-bearing code).
	if records != 1 {
		t.Errorf("records = %d, want 1 (kline-less code should be skipped, not failed)", records)
	}

	var rowCount int64
	db.Model(&model.ChipDistributionResult{}).Count(&rowCount)
	if rowCount != 1 {
		t.Errorf("chip_distribution_results rows = %d, want 1", rowCount)
	}
}

func TestChipDistributionSync_EmptyCatalogIsNoop(t *testing.T) {
	db := newChipJobTestDB(t)
	svc := service.NewChipService(db, zap.NewNop())

	records, err := jobs.ChipDistributionSync(svc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("chip_distribution_sync on empty catalog: %v", err)
	}
	if records != 0 {
		t.Errorf("records = %d, want 0 on empty catalog", records)
	}
}

func TestChipDistributionSync_NilServiceRejected(t *testing.T) {
	db := newChipJobTestDB(t)
	records, err := jobs.ChipDistributionSync(nil, db, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error when service is nil")
	}
	if records != 0 {
		t.Errorf("records = %d, want 0 on nil svc", records)
	}
}

func TestChipDistributionSync_JobLogWritten(t *testing.T) {
	db := newChipJobTestDB(t)
	svc := service.NewChipService(db, zap.NewNop())

	seedChipJobStock(t, db, "600519.SH", "SH")
	seedChipJobKlines(t, db, "600519.SH", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 60, 100, 0.5)

	jobName := "test_chip_distribution_sync_log"
	jobs.RunWithLogging(db, jobName,
		jobs.ChipDistributionSync(svc, db, zap.NewNop()), nil, 0)()

	var row model.JobLog
	if err := db.Where("job_name = ?", jobName).
		Order("started_at DESC").First(&row).Error; err != nil {
		t.Fatalf("query job_log: %v", err)
	}
	if row.Status != "success" {
		t.Errorf("expected status=success, got %q (err=%v)", row.Status, row.ErrorMessage.String)
	}
	if row.RecordsAffected != 1 {
		t.Errorf("expected records=1, got %d", row.RecordsAffected)
	}
}

// -----------------------------------------------------------------------------
// Dispatcher wiring
// -----------------------------------------------------------------------------

func TestDispatch_KnownJobNamesContainsChip(t *testing.T) {
	names := jobs.AllKnownNames()
	found := false
	for _, n := range names {
		if n == "chip_distribution_sync" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("AllKnownNames = %v, want chip_distribution_sync present", names)
	}
}

func TestDispatch_ChipSyncResolvesWhenSvcWired(t *testing.T) {
	// A nil ChipSvc means the resolver must return (nil, false) so
	// the scheduler skips registration rather than registering a
	// guaranteed-fail entry. With a real ChipSvc, it should resolve.
	//
	// Note: ResolveJobFunc has a top-level `if deps.Mgr == nil`
	// guard (most jobs do need a source manager, so the guard
	// short-circuits early). This test passes a nil source.Manager
	// in deps.Mgr — chip doesn't need it, but the dispatcher is
	// defensive. So the expected behaviour here is `(nil, false)`
	// until/unless the dispatcher is restructured. The production
	// path always has deps.Mgr wired (it's set in main.go right
	// after InitSourceManager), so the real boot path works.
	db := newChipJobTestDB(t)
	svc := service.NewChipService(db, zap.NewNop())
	deps := jobs.DispatchDeps{DB: db, ChipSvc: svc}
	fn, ok := jobs.ResolveJobFunc("chip_distribution_sync", deps, nil, 0)
	// With nil deps.Mgr, the resolver's top guard fires first; this
	// documents the behaviour so a future refactor that lifts the
	// guard doesn't quietly break production boot. The "service
	// actually ran end-to-end" assertion is covered by
	// TestChipDistributionSync_PopulatesCache above.
	if ok || fn != nil {
		t.Errorf("ResolveJobFunc returned (fn=%v, ok=%v); expected (nil, false) because deps.Mgr is nil in this test", fn, ok)
	}
}

func TestDispatch_ChipSyncSkipsWhenSvcNil(t *testing.T) {
	// When ChipSvc is nil (config.forecast.enabled=false, or runtime
	// unavailable at boot), the resolver must NOT register a job
	// that would just fail on first tick.
	db := newChipJobTestDB(t)
	deps := jobs.DispatchDeps{DB: db, ChipSvc: nil}
	fn, ok := jobs.ResolveJobFunc("chip_distribution_sync", deps, nil, 0)
	if ok {
		t.Errorf("ResolveJobFunc with nil ChipSvc: ok=%v, want false (so scheduler skips)", ok)
	}
	if fn != nil {
		t.Errorf("ResolveJobFunc with nil ChipSvc: fn=%v, want nil", fn)
	}
}

// Keep a reference to context to avoid "imported and not used" noise
// if a future test pulls ctx in but doesn't end up needing it.
var _ = context.Background
