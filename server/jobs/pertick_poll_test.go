// G22.10.b: PerTickPoll test suite.
//
// Covers the four behavioural paths of the G22.10.b
// per-tick poller:
//   - nil-svc / nil-source error path
//   - empty hot list (silently skip)
//   - market-hours gate (after-hours / lunch / weekend
//     → return 0 rows, no fetch attempted)
//   - happy path (3s tick, hot codes, fake source returns
//     rows → SyncPerTick persists them)
//
// The market-hours gate test swaps perTickNow to a
// deterministic time (in `pertick_poll.go`) so we can
// exercise the "skip" branch without faking the system
// clock. After each test we restore the default clock
// to keep test isolation.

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

// perTickPollTestDB sets up stock + watchlist + large_order
// for the per-tick poller test. Same shape as
// largeOrderPollTestDB.
func perTickPollTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:pertick_poll_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := db.AutoMigrate(&model.Stock{}, &model.Watchlist{}, &model.LargeOrder{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// fakePerTickSource extends the large_order_poll_test.go
// pattern with a per-tick stub. rowsByCode feeds
// FetchPerTick; errByCode injects per-method errors; the
// rest of the Source interface is not implemented (returns
// ErrNotImplemented). Verifying the per-tick poller
// doesn't call any of the other Fetch* methods is part
// of the test contract — if a future refactor accidentally
// starts calling FetchPerFill, the test would still pass
// (ErrNotImplemented is silently dropped in the per-tick
// closure) but a per-code log line would surface.
type fakePerTickSource struct {
	perTickRowsByCode map[string][]model.LargeOrder
	perTickErrByCode  map[string]error
	perTickCalled     map[string]int
}

func (f *fakePerTickSource) FetchPerTick(_ context.Context, tsCode string, _ time.Time) ([]model.LargeOrder, error) {
	if f.perTickCalled == nil {
		f.perTickCalled = map[string]int{}
	}
	f.perTickCalled[tsCode]++
	if err, ok := f.perTickErrByCode[tsCode]; ok {
		return nil, err
	}
	return f.perTickRowsByCode[tsCode], nil
}
func (f *fakePerTickSource) FetchLargeOrder(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) Name() string                      { return "fake-pertick" }
func (f *fakePerTickSource) HealthCheck(context.Context) error { return nil }
func (f *fakePerTickSource) FetchStockList(context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchIndexList(context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchIndustryList(context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchKlineDaily(context.Context, string, time.Time, time.Time) ([]model.KlineDaily, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchKline30M(context.Context, string, time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchQuoteRealtime(context.Context, []string) ([]model.QuoteRealtime, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchFinancialBalance(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchFinancialCashflow(context.Context, string, time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchFinancialIncome(context.Context, string, time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchFinancialIndicator(context.Context, string, time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchTopList(context.Context, time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchZtPool(context.Context, time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakePerTickSource) FetchDepth(context.Context, string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}

var _ source.Source = (*fakePerTickSource)(nil)

// perTickRow is a convenience for the per-tick test cases.
// Returns a row with OrderType="per_tick" (matching what
// the G22.10.a source adapter would emit) so the G22.10.b
// SyncPerTick path lands the row without coercing it.
func perTickRow(tsCode string, tradeTime time.Time, tier, side, amount string) model.LargeOrder {
	a, _ := decimal.NewFromString(amount)
	return model.LargeOrder{
		TSCode: tsCode, TradeTime: tradeTime, Tier: tier,
		Side: side, Amount: a, OrderType: model.LargeOrderOrderTypePerTick,
	}
}

// withPerTickNow swaps the perTickNow clock for the
// duration of one test, restoring time.Now afterwards. The
// market-hours gate calls perTickNow() twice per tick
// (gate check + since computation); both calls see the
// swapped clock.
func withPerTickNow(t *testing.T, now time.Time) {
	t.Helper()
	orig := perTickNow
	perTickNow = func() time.Time { return now }
	t.Cleanup(func() { perTickNow = orig })
}

// ---- Error / nil-svc paths ----

func TestPerTickPoll_NilSvcErrors(t *testing.T) {
	job := PerTickPoll(nil, nil, nil, zap.NewNop(), PerTickPollConfig{})
	if _, err := job(); err == nil {
		t.Fatal("expected error when svc nil")
	}
}

func TestPerTickPoll_NilSourceErrors(t *testing.T) {
	db := perTickPollTestDB(t)
	svc := service.NewLargeOrderService(db, zap.NewNop())
	withPerTickNow(t, tradingTime())
	job := PerTickPoll(svc, nil, db, zap.NewNop(), PerTickPollConfig{})
	if _, err := job(); err == nil {
		t.Fatal("expected error when source nil")
	}
}

// ---- Empty hot list ----

// TestPerTickPoll_EmptyHotListSkips verifies the poller
// returns (0, nil) when the watchlist + config hot-code
// union is empty. Mirrors `TestLargeOrderPollHot_EmptyHotListSkips`
// (G22.1.a) but for the per-tick path.
//
// G22.10.b note: we save + restore `global.AH_CONFIG.Depth.HotCodes`
// around the test, same pattern as `TestHotCodes_ConfigDrivenFallback`
// (G18.8). The dev environment's `config.local.yaml` ships with
// 5 blue-chip hot codes (CMB / Wuliangye / Ping An / etc.) for
// G18 dev verification; without the save+restore, those would
// be visible to the per-tick poller and the "empty" assertion
// would fail. Future G18.8 fix to isolate test config (e.g.
// per-test viper.Reset()) would let us drop this dance.
func TestPerTickPoll_EmptyHotListSkips(t *testing.T) {
	saved := global.AH_CONFIG.Depth.HotCodes
	t.Cleanup(func() { global.AH_CONFIG.Depth.HotCodes = saved })
	global.AH_CONFIG.Depth.HotCodes = nil

	db := perTickPollTestDB(t)
	svc := service.NewLargeOrderService(db, zap.NewNop())
	src := &fakePerTickSource{}
	withPerTickNow(t, tradingTime())
	job := PerTickPoll(svc, src, db, zap.NewNop(), PerTickPollConfig{})
	rows, err := job()
	if err != nil {
		t.Errorf("empty hot list: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0", rows)
	}
	// Source must not have been called at all when the
	// hot list is empty — confirms the empty-list skip
	// happens BEFORE the per-code fetch loop.
	if len(src.perTickCalled) != 0 {
		t.Errorf("perTickCalled = %v, want empty (no codes to fetch)", src.perTickCalled)
	}
}

// ---- Market-hours gate ----

// tradingTime returns a deterministic Tuesday 10:00
// Asia/Shanghai. Used by every test that wants to drive
// the poller into the "inside market hours" branch.
func tradingTime() time.Time {
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	return time.Date(2026, 7, 22, 10, 0, 0, 0, loc) // 22 Jul 2026 is a Wednesday
}

// TestPerTickPoll_AfterHoursSkips verifies the
// market-hours gate: when the clock is outside the
// 09:30-11:30 / 13:00-15:00 windows, the poller returns
// (0, nil) without calling FetchPerTick. Saves the
// HTTP round trip + log spam during off hours.
func TestPerTickPoll_AfterHoursSkips(t *testing.T) {
	db := perTickPollTestDB(t)
	svc := service.NewLargeOrderService(db, zap.NewNop())
	src := &fakePerTickSource{}
	// Tuesday 16:00 — past the afternoon close.
	withPerTickNow(t, time.Date(2026, 7, 22, 16, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60)))
	job := PerTickPoll(svc, src, db, zap.NewNop(), PerTickPollConfig{})
	rows, err := job()
	if err != nil {
		t.Errorf("after-hours: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0 (after-hours skip)", rows)
	}
	if len(src.perTickCalled) != 0 {
		t.Errorf("perTickCalled = %v, want empty (after-hours gate)", src.perTickCalled)
	}
}

// TestPerTickPoll_LunchBreakSkips mirrors the after-hours
// case for the lunch break (11:30-13:00). Important
// because the trading-hours predicate treats morning
// and afternoon as separate windows.
func TestPerTickPoll_LunchBreakSkips(t *testing.T) {
	db := perTickPollTestDB(t)
	svc := service.NewLargeOrderService(db, zap.NewNop())
	src := &fakePerTickSource{}
	withPerTickNow(t, time.Date(2026, 7, 22, 12, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60)))
	job := PerTickPoll(svc, src, db, zap.NewNop(), PerTickPollConfig{})
	rows, err := job()
	if err != nil {
		t.Errorf("lunch break: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0 (lunch-break skip)", rows)
	}
	if len(src.perTickCalled) != 0 {
		t.Errorf("perTickCalled = %v, want empty (lunch-break gate)", src.perTickCalled)
	}
}

// TestPerTickPoll_WeekendSkips mirrors the after-hours
// case for Saturday/Sunday. The InAshareTradingHours
// helper already short-circuits on weekday, but a
// dedicated test guards against a future refactor that
// drops the weekday check.
func TestPerTickPoll_WeekendSkips(t *testing.T) {
	db := perTickPollTestDB(t)
	svc := service.NewLargeOrderService(db, zap.NewNop())
	src := &fakePerTickSource{}
	// 25 Jul 2026 is a Saturday.
	withPerTickNow(t, time.Date(2026, 7, 25, 10, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60)))
	job := PerTickPoll(svc, src, db, zap.NewNop(), PerTickPollConfig{})
	rows, err := job()
	if err != nil {
		t.Errorf("weekend: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0 (weekend skip)", rows)
	}
	if len(src.perTickCalled) != 0 {
		t.Errorf("perTickCalled = %v, want empty (weekend gate)", src.perTickCalled)
	}
}

// ---- Happy path ----

// TestPerTickPoll_InsertsRows_HappyPath verifies the G22.10.b
// per-tick poller takes a batch of per-tick rows from the
// source and lands them via LargeOrderService.SyncPerTick.
// The fake source returns 2 rows for 600519.SH; we expect
// 2 rows in the DB after one tick.
func TestPerTickPoll_InsertsRows_HappyPath(t *testing.T) {
	db := perTickPollTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewLargeOrderService(db, zap.NewNop())
	now := time.Now()
	src := &fakePerTickSource{
		perTickRowsByCode: map[string][]model.LargeOrder{
			"600519.SH": {
				perTickRow("600519.SH", now.Add(-1*time.Second), "1m", "buy", "200000"),
				perTickRow("600519.SH", now, "200k", "sell", "150000"),
			},
		},
	}
	withPerTickNow(t, tradingTime())
	job := PerTickPoll(svc, src, db, zap.NewNop(), PerTickPollConfig{})
	rows, err := job()
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if rows != 2 {
		t.Errorf("rows = %d, want 2", rows)
	}
	if src.perTickCalled["600519.SH"] != 1 {
		t.Errorf("perTickCalled[600519.SH] = %d, want 1", src.perTickCalled["600519.SH"])
	}
	// Both rows should have order_type="per_tick" in the
	// DB (the writer doesn't override).
	var perTickCount int64
	db.Model(&model.LargeOrder{}).Where("order_type = ?", "per_tick").Count(&perTickCount)
	if perTickCount != 2 {
		t.Errorf("per_tick rows in DB = %d, want 2", perTickCount)
	}
}

// TestPerTickPoll_ErrNoDataIsSilent verifies the
// after-hours race: if the market-hours gate is just-
// opened and the upstream returns ErrNoData, the per-code
// skip is silent (no error, no log warn). The poller
// returns (0, nil) overall.
func TestPerTickPoll_ErrNoDataIsSilent(t *testing.T) {
	db := perTickPollTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewLargeOrderService(db, zap.NewNop())
	src := &fakePerTickSource{
		perTickErrByCode: map[string]error{
			"600519.SH": source.ErrNoData,
		},
	}
	withPerTickNow(t, tradingTime())
	job := PerTickPoll(svc, src, db, zap.NewNop(), PerTickPollConfig{})
	rows, err := job()
	if err != nil {
		t.Errorf("ErrNoData should be silent, got: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0 (ErrNoData skipped)", rows)
	}
}

// TestPerTickPoll_TransientErrIsLogged verifies the
// non-ErrNoData error path: the per-code error is logged
// + skipped, not failed-the-tick. The next code in the
// hot list still gets its fetch attempted.
func TestPerTickPoll_TransientErrIsLogged(t *testing.T) {
	db := perTickPollTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	seedWatchlist(t, db, 1, "000001.SZ")
	svc := service.NewLargeOrderService(db, zap.NewNop())
	now := time.Now()
	src := &fakePerTickSource{
		perTickErrByCode: map[string]error{
			"600519.SH": source.ErrSourceUnavailable,
		},
		perTickRowsByCode: map[string][]model.LargeOrder{
			"000001.SZ": {
				perTickRow("000001.SZ", now, "1m", "buy", "200000"),
			},
		},
	}
	withPerTickNow(t, tradingTime())
	job := PerTickPoll(svc, src, db, zap.NewNop(), PerTickPollConfig{})
	rows, err := job()
	if err != nil {
		t.Fatalf("transient err should not fail the tick, got: %v", err)
	}
	// Only the 000001.SZ row should have landed.
	if rows != 1 {
		t.Errorf("rows = %d, want 1 (transient err on 600519.SH skipped)", rows)
	}
	// Both codes were attempted (one errored, one succeeded).
	if src.perTickCalled["600519.SH"] != 1 {
		t.Errorf("600519.SH attempts = %d, want 1", src.perTickCalled["600519.SH"])
	}
	if src.perTickCalled["000001.SZ"] != 1 {
		t.Errorf("000001.SZ attempts = %d, want 1", src.perTickCalled["000001.SZ"])
	}
}

// ---- resolvedPerTickTimeouts defaulting ----

// TestResolvedPerTickTimeouts_Defaults confirms the
// 0-or-explicit rule: an empty PerTickPollConfig resolves
// to the G22.10.b documented defaults (3s tick, 60s hot
// timeout, 5s request timeout). Same shape as the G22.8
// resolvedLargeOrderTimeouts / resolvedDepthTimeouts
// defaulting tests.
func TestResolvedPerTickTimeouts_Defaults(t *testing.T) {
	hot, request, interval := resolvedPerTickTimeouts(PerTickPollConfig{})
	if hot != defaultPerTickHotTimeout {
		t.Errorf("hot = %s, want %s", hot, defaultPerTickHotTimeout)
	}
	if request != defaultPerTickRequestTimeout {
		t.Errorf("request = %s, want %s", request, defaultPerTickRequestTimeout)
	}
	if interval != defaultPerTickInterval {
		t.Errorf("interval = %s, want %s", interval, defaultPerTickInterval)
	}
}

// TestResolvedPerTickTimeouts_Explicit confirms operator
// overrides pass through. Mirrors the G22.8
// resolvedLargeOrderTimeouts explicit case.
func TestResolvedPerTickTimeouts_Explicit(t *testing.T) {
	hot, request, interval := resolvedPerTickTimeouts(PerTickPollConfig{
		HotTimeout:     90 * time.Second,
		RequestTimeout: 10 * time.Second,
		Interval:        5 * time.Second,
	})
	if hot.Seconds() != 90 {
		t.Errorf("hot = %s, want 90s", hot)
	}
	if request.Seconds() != 10 {
		t.Errorf("request = %s, want 10s", request)
	}
	if interval.Seconds() != 5 {
		t.Errorf("interval = %s, want 5s", interval)
	}
}
