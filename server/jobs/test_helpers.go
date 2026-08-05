package jobs

import (
	"testing"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/global"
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

// withEmptyHotCodes saves + clears + restores
// `global.AH_CONFIG.Depth.HotCodes` for the duration of the
// test. Use in any test that asserts a specific hot-set
// cardinality (e.g. "watchlist has 2 entries → hot list has
// 2 entries") so the dev `config.local.yaml` blue-chip
// hot codes don't leak in.
//
// Why this exists: the dev environment ships
// `config.local.yaml` with 5 hot codes (CMB / Wuliangye /
// Ping An / etc.) for G18 dev verification. Viper merges
// config.local.yaml on top of config.yaml, so
// `global.AH_CONFIG.Depth.HotCodes` is non-empty in the
// main repo's test env. Tests that want to assert a
// watchlist-only hot set need to clear the config-driven
// codes first; the 3-line save+nil+cleanup dance is
// repeated across 9 tests, so it's factored out here.
//
// Long-term fix: refactor test bootstrap to use a per-test
// `viper.Reset()` + a default empty config (so the dev
// hot codes never reach the global). Out of scope until
// a proper G18.8 test-isolation cleanup lands.
//
// Tests that want to test specific config-driven hot
// codes (e.g. `TestHotCodes_ConfigDrivenFallback` in
// depth_poll_test.go) should NOT use this helper — they
// need the full save + mutate + restore pattern.
func withEmptyHotCodes(t *testing.T) {
	t.Helper()
	saved := global.AH_CONFIG.Depth.HotCodes
	t.Cleanup(func() { global.AH_CONFIG.Depth.HotCodes = saved })
	global.AH_CONFIG.Depth.HotCodes = nil
}
