package jobs_test

import (
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/model"
)

// newTestDB returns an in-memory SQLite GORM handle with all market-
// catalog tables AutoMigr'd. Used by the per-job tests in this package
// so we don't need a live MySQL connection.
//
// Why SQLite:
//   - isolates each test (no cross-test pollution)
//   - runs anywhere without external deps
//   - ON CONFLICT clauses work the same way as Postgres
//
// We also explicitly create a UNIQUE index on kline_daily (ts_code,
// trade_date) to mirror the alembic migration's UniqueConstraint from
// the legacy Python schema. Without it, clause.OnConflict{Columns:
// [ts_code, trade_date]} would fail in SQLite (and ON DUPLICATE KEY
// UPDATE in MySQL).
//
// index_basic.uniqueIndex + industry.uniqueIndex are honored by GORM
// AutoMigrate because the Go model tags already mark them `uniqueIndex`
// — no extra index DDL needed for those.
func newTestDB(t testingT) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite in-memory: %v", err)
	}

	if err := db.AutoMigrate(
		&model.Stock{},
		&model.KlineDaily{},
		&model.QuoteRealtime{},
		&model.IndexBasic{},
		&model.Industry{},
		&model.JobLog{},
		&model.Prediction{},
		&model.FinancialBalance{},
		&model.FinancialCashflow{},
		&model.FinancialIncome{},
		&model.FinancialIndicator{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	// Mirror the legacy Python UniqueConstraint("ts_code", "trade_date")
	// on kline_daily (the Go model tag only declares a non-unique
	// composite index, but the production MySQL schema has UNIQUE).
	if err := db.Exec(
		`CREATE UNIQUE INDEX IF NOT EXISTS uk_kline_daily_code_date
		 ON kline_daily(ts_code, trade_date)`,
	).Error; err != nil {
		t.Fatalf("create unique index kline_daily: %v", err)
	}

	return db
}

// testingT is a minimal interface satisfied by *testing.T and
// *testing.B. Lets us pass either in newTestDB without pulling the
// testing package into helper signatures.
type testingT interface {
	Helper()
	Fatalf(format string, args ...any)
}
