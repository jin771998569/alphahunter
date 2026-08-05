package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source"
)

// depthPollTestDB creates an in-memory sqlite with stock +
// watchlist + depth + cancel tables migrated. Per-test
// isolation via unique DSN.
func depthPollTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:depth_poll_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Stock{},
		&model.Watchlist{},
		&model.DepthSnapshot{},
		&model.CancelSignal{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// fakeDepthSource implements source.Source with a fixed
// FetchDepth response. Other methods return ErrNotImplemented.
type fakeDepthSource struct {
	rowsByCode map[string][]model.DepthSnapshot
	errByCode  map[string]error
}

func (f *fakeDepthSource) FetchDepth(_ context.Context, tsCode string) ([]model.DepthSnapshot, error) {
	if err, ok := f.errByCode[tsCode]; ok {
		return nil, err
	}
	return f.rowsByCode[tsCode], nil
}

// Stub the other Source methods to keep the interface check happy.
func (f *fakeDepthSource) Name() string                      { return "fake-depth" }
func (f *fakeDepthSource) HealthCheck(context.Context) error { return nil }
func (f *fakeDepthSource) FetchStockList(context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchIndexList(context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchIndustryList(context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchKlineDaily(context.Context, string, time.Time, time.Time) ([]model.KlineDaily, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchKline30M(context.Context, string, time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchQuoteRealtime(context.Context, []string) ([]model.QuoteRealtime, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchFinancialBalance(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchFinancialCashflow(context.Context, string, time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchFinancialIncome(context.Context, string, time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchFinancialIndicator(context.Context, string, time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchTopList(context.Context, time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchZtPool(context.Context, time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchLargeOrder(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeDepthSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

var _ source.Source = (*fakeDepthSource)(nil)

func depthRow(tsCode string, snapshotTime time.Time, side string, level int, price, vol string) model.DepthSnapshot {
	p, _ := decimal.NewFromString(price)
	v, _ := decimal.NewFromString(vol)
	return model.DepthSnapshot{
		TSCode: tsCode, SnapshotTime: snapshotTime, Side: side, Level: level,
		Price: p, Volume: v,
	}
}

func TestDepthPollHot_NilSvcErrors(t *testing.T) {
	job := DepthPollHot(nil, nil, nil, nil, nil, PankouPollerTimeouts{})
	if _, err := job(); err == nil {
		t.Fatal("expected error when svc nil")
	}
}

func TestDepthPollHot_EmptyHotListSkips(t *testing.T) {
	db := depthPollTestDB(t)
	svc := service.NewDepthService(db, nil)
	src := &fakeDepthSource{}
	job := DepthPollHot(svc, nil, src, db, zap.NewNop(), PankouPollerTimeouts{})
	rows, err := job()
	if err != nil {
		t.Fatalf("hot list empty: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0", rows)
	}
}

func TestDepthPollHot_InsertsAndComputesSignals(t *testing.T) {
	db := depthPollTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	depthSvc := service.NewDepthService(db, zap.NewNop())
	cancelSvc := service.NewCancelSignalService(db, zap.NewNop())

	// Two consecutive snapshots: snapshot 1 has vol=100, snapshot 2
	// has vol=50 → 50% drop → rapid_drop signal.
	t1 := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 22, 10, 0, 10, 0, time.UTC) // 10s later
	rows1 := []model.DepthSnapshot{
		depthRow("600519.SH", t1, "buy", 1, "1700.50", "100"),
	}
	rows2 := []model.DepthSnapshot{
		depthRow("600519.SH", t2, "buy", 1, "1700.50", "50"),
	}
	src := &fakeDepthSource{
		rowsByCode: map[string][]model.DepthSnapshot{
			"600519.SH": rows2, // most recent call returns rows2
		},
	}
	// Pre-insert snapshot 1 so the poller's "get prev" works.
	if err := depthSvc.InsertBatch(context.Background(), rows1); err != nil {
		t.Fatalf("pre-insert: %v", err)
	}

	job := DepthPollHot(depthSvc, cancelSvc, src, db, zap.NewNop(), PankouPollerTimeouts{})
	if _, err := job(); err != nil {
		t.Fatalf("poll: %v", err)
	}

	// 2 rows for "600519.SH" in the latest snapshot
	var depthCount int64
	db.Model(&model.DepthSnapshot{}).Where("ts_code = ?", "600519.SH").Count(&depthCount)
	if depthCount != 2 {
		t.Errorf("depth rows = %d, want 2 (rows1 + rows2)", depthCount)
	}
	// 1 cancel signal
	var signalCount int64
	db.Model(&model.CancelSignal{}).Where("ts_code = ?", "600519.SH").Count(&signalCount)
	if signalCount != 1 {
		t.Errorf("cancel signals = %d, want 1 (rapid_drop on buy L1)", signalCount)
	}
}

func TestDepthPollHot_SkipsErrNoData(t *testing.T) {
	db := depthPollTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewDepthService(db, zap.NewNop())
	src := &fakeDepthSource{errByCode: map[string]error{
		"600519.SH": source.ErrNoData,
	}}
	job := DepthPollHot(svc, nil, src, db, zap.NewNop(), PankouPollerTimeouts{})
	rows, err := job()
	if err != nil {
		t.Errorf("ErrNoData should be silent, got err: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0", rows)
	}
}

func TestDepthPollCold_SkipsHotCodes(t *testing.T) {
	// G22.10.b: dev `config.local.yaml` ships 5 blue-chip hot
	// codes; nil them for the duration of the test so the
	// hot set is just the watchlist (600519.SH) and the cold
	// tier's "exclude hot" logic is testable in isolation.
	saved := global.AH_CONFIG.Depth.HotCodes
	t.Cleanup(func() { global.AH_CONFIG.Depth.HotCodes = saved })
	global.AH_CONFIG.Depth.HotCodes = nil

	db := depthPollTestDB(t)
	seedStock(t, db, "600519.SH")        // active, not on watchlist
	seedStock(t, db, "000001.SZ")        // active, not on watchlist
	seedWatchlist(t, db, 1, "000002.SZ") // on watchlist, but not in stock table → not in active list anyway
	depthSvc := service.NewDepthService(db, zap.NewNop())

	src := &fakeDepthSource{
		rowsByCode: map[string][]model.DepthSnapshot{
			"600519.SH": {depthRow("600519.SH", time.Now(), "buy", 1, "1.00", "100")},
			"000001.SZ": {depthRow("000001.SZ", time.Now(), "buy", 1, "1.00", "100")},
			// 000002.SZ is on watchlist so should be skipped by cold tier.
		},
	}
	// Pre-mark 000002.SZ as also being in watchlist (to test exclusion)
	// Already done above. Make sure cold tier doesn't see it.
	// We need the watchlist to include at least one of the active codes
	// to test the "exclude hot from cold" logic. Adjust: add 600519.SH
	// to the watchlist via a second user.
	seedWatchlist(t, db, 2, "600519.SH")

	job := DepthPollCold(depthSvc, src, db, zap.NewNop(), PankouPollerTimeouts{})
	if _, err := job(); err != nil {
		t.Fatalf("poll: %v", err)
	}
	// 600519.SH is in the hot set, so cold tier skips it. Only
	// 000001.SZ gets a row.
	var codes []string
	if err := db.Model(&model.DepthSnapshot{}).Distinct("ts_code").Pluck("ts_code", &codes).Error; err != nil {
		t.Fatalf("pluck: %v", err)
	}
	if len(codes) != 1 || codes[0] != "000001.SZ" {
		t.Errorf("cold-tier codes = %v, want [000001.SZ] (600519.SH should be excluded as hot)", codes)
	}
}

func TestDepthPollCold_NoActiveCodesSkips(t *testing.T) {
	db := depthPollTestDB(t)
	// No stocks seeded.
	svc := service.NewDepthService(db, zap.NewNop())
	src := &fakeDepthSource{}
	job := DepthPollCold(svc, src, db, zap.NewNop(), PankouPollerTimeouts{})
	rows, err := job()
	if err != nil {
		t.Errorf("no active codes: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0", rows)
	}
}

func TestHotCodes_DistinctAcrossUsers(t *testing.T) {
	// G22.10.b: same dev-config rationale as
	// TestDepthPollCold_SkipsHotCodes — nil the global
	// hot codes so the watchlist alone drives the union.
	saved := global.AH_CONFIG.Depth.HotCodes
	t.Cleanup(func() { global.AH_CONFIG.Depth.HotCodes = saved })
	global.AH_CONFIG.Depth.HotCodes = nil

	db := depthPollTestDB(t)
	// Same code, two users → hot list should still be DISTINCT.
	seedWatchlist(t, db, 1, "600519.SH")
	seedWatchlist(t, db, 2, "600519.SH")
	seedWatchlist(t, db, 1, "000001.SZ")

	codes, err := hotCodes(db)
	if err != nil {
		t.Fatalf("hotCodes: %v", err)
	}
	if len(codes) != 2 {
		t.Errorf("codes = %v, want 2 distinct (DISTINCT ts_code across users)", codes)
	}
}

// TestHotCodes_ConfigDrivenFallback — G18.8 fix: hotCodes must
// also read global.AH_CONFIG.Depth.HotCodes. Operators who
// haven't populated the watchlist table yet (fresh deploy,
// no admin UI access) need a way to declare hot codes
// purely from config — this test guards that path.
//
// Three sub-cases:
//
//	(a) watchlist empty + config empty → empty list
//	(b) watchlist empty + config populated → config entries
//	(c) watchlist + config both populated → union, deduped
//
// Saves and restores global.AH_CONFIG.Depth.HotCodes so the
// test doesn't pollute the global config for sibling tests.
func TestHotCodes_ConfigDrivenFallback(t *testing.T) {
	// Save + restore around each sub-test so the test
	// sequence doesn't matter.
	saved := global.AH_CONFIG.Depth.HotCodes
	t.Cleanup(func() { global.AH_CONFIG.Depth.HotCodes = saved })

	t.Run("both_empty", func(t *testing.T) {
		db := depthPollTestDB(t)
		global.AH_CONFIG.Depth.HotCodes = nil
		codes, err := hotCodes(db)
		if err != nil {
			t.Fatalf("hotCodes: %v", err)
		}
		if len(codes) != 0 {
			t.Errorf("codes = %v, want 0 (both empty)", codes)
		}
	})

	t.Run("config_only", func(t *testing.T) {
		db := depthPollTestDB(t)
		global.AH_CONFIG.Depth.HotCodes = []string{"600519.SH", "000001.SZ"}
		codes, err := hotCodes(db)
		if err != nil {
			t.Fatalf("hotCodes: %v", err)
		}
		if len(codes) != 2 {
			t.Errorf("codes = %v, want 2 (config-only)", codes)
		}
	})

	t.Run("watchlist_plus_config_union_dedup", func(t *testing.T) {
		db := depthPollTestDB(t)
		seedWatchlist(t, db, 1, "600519.SH")
		seedWatchlist(t, db, 1, "000001.SZ")
		// 600519.SH appears in both — should dedupe to 1
		global.AH_CONFIG.Depth.HotCodes = []string{"600519.SH", "601318.SH"}
		codes, err := hotCodes(db)
		if err != nil {
			t.Fatalf("hotCodes: %v", err)
		}
		if len(codes) != 3 {
			t.Errorf("codes = %v, want 3 (union of 2 watchlist + 1 config-only entry, 600519 deduped)", codes)
		}
		// verify the dedup actually happened
		count600519 := 0
		for _, c := range codes {
			if c == "600519.SH" {
				count600519++
			}
		}
		if count600519 != 1 {
			t.Errorf("600519.SH appears %d times, want 1 (deduped)", count600519)
		}
	})

	t.Run("config_with_whitespace_and_blanks", func(t *testing.T) {
		db := depthPollTestDB(t)
		// Config might have trailing commas / spaces if the
		// operator hand-edited yaml. hotCodes should be
		// robust to that and not include "" entries.
		global.AH_CONFIG.Depth.HotCodes = []string{" 600519.SH ", "", "  ", "000001.SZ"}
		codes, err := hotCodes(db)
		if err != nil {
			t.Fatalf("hotCodes: %v", err)
		}
		if len(codes) != 2 {
			t.Errorf("codes = %v, want 2 (whitespace trimmed, blanks skipped)", codes)
		}
	})
}

func TestActiveCodes_ExcludesHotSet(t *testing.T) {
	db := depthPollTestDB(t)
	seedStock(t, db, "A.SH")
	seedStock(t, db, "B.SH")
	seedStock(t, db, "C.SH")
	hot := map[string]struct{}{"B.SH": {}}
	codes, err := activeCodes(db, hot)
	if err != nil {
		t.Fatalf("activeCodes: %v", err)
	}
	if len(codes) != 2 {
		t.Errorf("codes = %v, want 2 (A.SH + C.SH, B.SH excluded)", codes)
	}
}

// G22.8: PankouPollerTimeouts defaulting helpers. Verify
// 0-or-explicit rule: a zero field on the operator's
// config falls back to the G18.5 hardcoded default, an
// explicit non-zero value passes through.
func TestResolvedDepthTimeouts_Defaults(t *testing.T) {
	hot, cold, request := resolvedDepthTimeouts(PankouPollerTimeouts{})
	if hot != defaultDepthHotTimeout {
		t.Errorf("hot = %s, want %s", hot, defaultDepthHotTimeout)
	}
	if cold != defaultDepthColdTimeout {
		t.Errorf("cold = %s, want %s", cold, defaultDepthColdTimeout)
	}
	if request != defaultDepthRequestTimeout {
		t.Errorf("request = %s, want %s", request, defaultDepthRequestTimeout)
	}
}

func TestResolvedDepthTimeouts_Explicit(t *testing.T) {
	hot, cold, request := resolvedDepthTimeouts(PankouPollerTimeouts{
		DepthHotTimeout:     120_000_000_000,     // 120s
		DepthColdTimeout:    60 * 60_000_000_000, // 60m
		DepthRequestTimeout: 10_000_000_000,      // 10s
	})
	if hot.Seconds() != 120 {
		t.Errorf("hot = %s, want 120s", hot)
	}
	if cold.Minutes() != 60 {
		t.Errorf("cold = %s, want 60m", cold)
	}
	if request.Seconds() != 10 {
		t.Errorf("request = %s, want 10s", request)
	}
}

func TestResolvedDepthTimeouts_PartialOverride(t *testing.T) {
	// Operator only sets hot timeout; cold + request
	// stay at 0 → fall back to defaults.
	hot, cold, request := resolvedDepthTimeouts(PankouPollerTimeouts{
		DepthHotTimeout: 45_000_000_000, // 45s
	})
	if hot.Seconds() != 45 {
		t.Errorf("hot = %s, want 45s (operator override)", hot)
	}
	if cold != defaultDepthColdTimeout {
		t.Errorf("cold = %s, want %s (default)", cold, defaultDepthColdTimeout)
	}
	if request != defaultDepthRequestTimeout {
		t.Errorf("request = %s, want %s (default)", request, defaultDepthRequestTimeout)
	}
}
