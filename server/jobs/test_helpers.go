package jobs

import (
	"testing"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
)

// openSQLite opens an in-memory sqlite DSN. Per-test isolation
// via the unique DSN passed in (tests should include the
// test name in the DSN to avoid cross-test sharing — see
// existing G17/G18 test patterns).
func openSQLite(dsn string) (*gorm.DB, error) {
	return gorm.Open(sqlite.Open(dsn), &gorm.Config{})
}

// seedStock creates one active Stock row for the given ts_code.
// Used by the G18.3 poller tests.
func seedStock(t *testing.T, db *gorm.DB, tsCode string) {
	t.Helper()
	if err := db.Create(&model.Stock{
		TSCode:   tsCode,
		Symbol:   tsCode[:min(6, len(tsCode))],
		Name:     tsCode,
		Market:   "SH",
		IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed stock %s: %v", tsCode, err)
	}
}

// seedStockLO is an alias for seedStock in the large_order
// poll test file. Same function — kept as a separate name so
// each test file is self-documenting about which fixture
// category it's setting up.
func seedStockLO(t *testing.T, db *gorm.DB, tsCode string) {
	seedStock(t, db, tsCode)
}

// seedWatchlist creates one Watchlist row for the given user
// and code. Used by the G18.3 poller tests.
func seedWatchlist(t *testing.T, db *gorm.DB, userID int64, tsCode string) {
	t.Helper()
	if err := db.Create(&model.Watchlist{
		UserID: userID,
		TSCode: tsCode,
	}).Error; err != nil {
		t.Fatalf("seed watchlist %s/%d: %v", tsCode, userID, err)
	}
}

// seedWatchlistLO is the large_order test alias.
func seedWatchlistLO(t *testing.T, db *gorm.DB, userID int64, tsCode string) {
	seedWatchlist(t, db, userID, tsCode)
}

// min is a tiny int-min helper so the seedStock name slicing
// compiles without importing slices (Go 1.21+). Local to this
// test helper file.
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// nopLog is a convenience constructor for tests that don't
// care about log output.
func nopLog() *zap.Logger { return zap.NewNop() }
