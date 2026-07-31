package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source"
)

// largeOrderPollTestDB sets up stock + watchlist + large_order.
func largeOrderPollTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:lo_poll_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := db.AutoMigrate(&model.Stock{}, &model.Watchlist{}, &model.LargeOrder{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// fakeLargeOrderSource mirrors fakeDepthSource but for
// FetchLargeOrder + FetchPerFill (G22.1). Stubs the rest of
// Source. rowsByCode feeds FetchLargeOrder; perFillRowsByCode
// feeds FetchPerFill; errByCode / perFillErrByCode inject
// per-method errors.
type fakeLargeOrderSource struct {
	rowsByCode        map[string][]model.LargeOrder
	perFillRowsByCode map[string][]model.LargeOrder
	errByCode         map[string]error
	perFillErrByCode  map[string]error
}

func (f *fakeLargeOrderSource) FetchLargeOrder(_ context.Context, tsCode string, _ time.Time) ([]model.LargeOrder, error) {
	if err, ok := f.errByCode[tsCode]; ok {
		return nil, err
	}
	return f.rowsByCode[tsCode], nil
}
func (f *fakeLargeOrderSource) FetchPerFill(_ context.Context, tsCode string, _ time.Time) ([]model.LargeOrder, error) {
	if err, ok := f.perFillErrByCode[tsCode]; ok {
		return nil, err
	}
	return f.perFillRowsByCode[tsCode], nil
}
func (f *fakeLargeOrderSource) FetchPerTick(_ context.Context, tsCode string, _ time.Time) ([]model.LargeOrder, error) {
	// G22.10.a is source-only; large_order_poll hasn't been
	// wired to per-tick yet (G22.10.b). Tests for per-tick
	// live in source/akshare/pertick_test.go.
	return nil, source.ErrNotImplemented
}

func (f *fakeLargeOrderSource) Name() string                      { return "fake-large-order" }
func (f *fakeLargeOrderSource) HealthCheck(context.Context) error { return nil }
func (f *fakeLargeOrderSource) FetchStockList(context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchIndexList(context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchIndustryList(context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchKlineDaily(context.Context, string, time.Time, time.Time) ([]model.KlineDaily, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchKline30M(context.Context, string, time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchQuoteRealtime(context.Context, []string) ([]model.QuoteRealtime, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchFinancialBalance(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchFinancialCashflow(context.Context, string, time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchFinancialIncome(context.Context, string, time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchFinancialIndicator(context.Context, string, time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchTopList(context.Context, time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchZtPool(context.Context, time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeLargeOrderSource) FetchDepth(context.Context, string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}

var _ source.Source = (*fakeLargeOrderSource)(nil)

func largeOrderRow(tsCode string, tradeTime time.Time, tier, side, amount string) model.LargeOrder {
	a, _ := decimal.NewFromString(amount)
	return model.LargeOrder{
		TSCode: tsCode, TradeTime: tradeTime, Tier: tier,
		Side: side, Amount: a, OrderType: "主力",
	}
}

func TestLargeOrderPollHot_NilSvcErrors(t *testing.T) {
	job := LargeOrderPollHot(nil, nil, nil, nil, PankouPollerTimeouts{}, "perfill")
	if _, err := job(); err == nil {
		t.Fatal("expected error when svc nil")
	}
}

func TestLargeOrderPollHot_EmptyHotListSkips(t *testing.T) {
	db := largeOrderPollTestDB(t)
	svc := service.NewLargeOrderService(db, zap.NewNop())
	src := &fakeLargeOrderSource{}
	job := LargeOrderPollHot(svc, src, db, zap.NewNop(), PankouPollerTimeouts{}, "perfill")
	rows, err := job()
	if err != nil {
		t.Errorf("empty hot list: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0", rows)
	}
}

func TestLargeOrderPollHot_InsertsRows_Daily(t *testing.T) {
	db := largeOrderPollTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewLargeOrderService(db, zap.NewNop())
	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	src := &fakeLargeOrderSource{
		rowsByCode: map[string][]model.LargeOrder{
			"600519.SH": {
				largeOrderRow("600519.SH", date, "5m", "buy", "10000000"),
				largeOrderRow("600519.SH", date, "1m", "sell", "3000000"),
			},
		},
	}
	job := LargeOrderPollHot(svc, src, db, zap.NewNop(), PankouPollerTimeouts{}, "daily")
	rows, err := job()
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if rows != 2 {
		t.Errorf("rows = %d, want 2", rows)
	}
}

func TestLargeOrderPollHot_InsertsRows_PerFill(t *testing.T) {
	// G22.1: sourceKind="perfill" routes through FetchPerFill
	// (1-min kline path). The fake's perFillRowsByCode feeds
	// the data; rowsByCode (FetchLargeOrder) is left empty.
	db := largeOrderPollTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewLargeOrderService(db, zap.NewNop())
	now := time.Now()
	src := &fakeLargeOrderSource{
		perFillRowsByCode: map[string][]model.LargeOrder{
			"600519.SH": {
				largeOrderRow("600519.SH", now.Add(-1*time.Minute), "1m", "buy", "1500000"),
				largeOrderRow("600519.SH", now.Add(-1*time.Minute).Truncate(time.Minute), "500k", "buy", "600000"),
			},
		},
	}
	job := LargeOrderPollHot(svc, src, db, zap.NewNop(), PankouPollerTimeouts{}, "perfill")
	rows, err := job()
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if rows != 2 {
		t.Errorf("rows = %d, want 2 (per-fill path)", rows)
	}
	// Both rows should have order_type="1min_kline" (G22.1 default
	// in the fake); the poller doesn't override order_type, so
	// the test just confirms 2 rows landed (the perFillRowsByCode
	// entries already have order_type="主力" from largeOrderRow —
	// which is the G18.1 default but the poller doesn't care).
}

func TestLargeOrderPollHot_HybridRunsBoth(t *testing.T) {
	// G22.1: "hybrid" calls both FetchLargeOrder AND FetchPerFill
	// per code. Both paths upsert via the same composite key
	// (ts_code, trade_time, tier) without conflict (different
	// trade_time granularities).
	db := largeOrderPollTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewLargeOrderService(db, zap.NewNop())
	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	now := time.Now()
	src := &fakeLargeOrderSource{
		rowsByCode: map[string][]model.LargeOrder{
			"600519.SH": {largeOrderRow("600519.SH", date, "5m", "buy", "10000000")},
		},
		perFillRowsByCode: map[string][]model.LargeOrder{
			"600519.SH": {largeOrderRow("600519.SH", now, "1m", "sell", "3000000")},
		},
	}
	job := LargeOrderPollHot(svc, src, db, zap.NewNop(), PankouPollerTimeouts{}, "hybrid")
	rows, err := job()
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if rows != 2 {
		t.Errorf("rows = %d, want 2 (1 daily + 1 per-fill)", rows)
	}
}

func TestLargeOrderPollHot_EmptySourceKindFallsBackToPerFill(t *testing.T) {
	// G22.8 0-or-explicit rule: empty / unknown sourceKind
	// falls back to "perfill". Verify by passing "" and
	// confirming the perFillRowsByCode is the path that fires.
	db := largeOrderPollTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewLargeOrderService(db, zap.NewNop())
	now := time.Now()
	src := &fakeLargeOrderSource{
		rowsByCode: map[string][]model.LargeOrder{
			"600519.SH": {largeOrderRow("600519.SH", now, "5m", "buy", "10000000")},
		},
		perFillRowsByCode: map[string][]model.LargeOrder{
			"600519.SH": {largeOrderRow("600519.SH", now, "1m", "buy", "3000000")},
		},
	}
	// sourceKind="" → resolveLargeOrderSource → "perfill" default
	job := LargeOrderPollHot(svc, src, db, zap.NewNop(), PankouPollerTimeouts{}, "")
	rows, err := job()
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if rows != 1 {
		t.Errorf("rows = %d, want 1 (only perfill path runs)", rows)
	}
}

func TestLargeOrderPollHot_PerFillErrIsLogged(t *testing.T) {
	// G22.1: per-fill error (non-ErrNoData) is logged + continue,
	// not fail-the-tick. The hot tier skips the code and moves on.
	db := largeOrderPollTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewLargeOrderService(db, zap.NewNop())
	src := &fakeLargeOrderSource{
		perFillErrByCode: map[string]error{
			"600519.SH": source.ErrSourceUnavailable,
		},
	}
	job := LargeOrderPollHot(svc, src, db, zap.NewNop(), PankouPollerTimeouts{}, "perfill")
	rows, err := job()
	if err != nil {
		t.Fatalf("expected silent skip, got err: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0 (per-fill err → skip)", rows)
	}
}

func TestLargeOrderPollCold_SkipsHotCodes(t *testing.T) {
	db := largeOrderPollTestDB(t)
	seedStock(t, db, "A.SH")
	seedStock(t, db, "B.SH")
	seedWatchlist(t, db, 1, "A.SH") // A is hot
	svc := service.NewLargeOrderService(db, zap.NewNop())
	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	src := &fakeLargeOrderSource{
		rowsByCode: map[string][]model.LargeOrder{
			"A.SH": {largeOrderRow("A.SH", date, "5m", "buy", "1000")},
			"B.SH": {largeOrderRow("B.SH", date, "5m", "buy", "2000")},
		},
	}
	job := LargeOrderPollCold(svc, src, db, zap.NewNop(), PankouPollerTimeouts{}, "daily")
	if _, err := job(); err != nil {
		t.Fatalf("poll: %v", err)
	}
	// Only B.SH should have a row (A.SH skipped as hot).
	var count int64
	db.Model(&model.LargeOrder{}).Where("ts_code = ?", "A.SH").Count(&count)
	if count != 0 {
		t.Errorf("A.SH rows = %d, want 0 (hot, skipped by cold)", count)
	}
	db.Model(&model.LargeOrder{}).Where("ts_code = ?", "B.SH").Count(&count)
	if count != 1 {
		t.Errorf("B.SH rows = %d, want 1", count)
	}
}

// G22.1: resolveLargeOrderSource unit tests
func TestResolveLargeOrderSource(t *testing.T) {
	cases := []struct {
		in   string
		want LargeOrderSourceKind
	}{
		{"daily", LargeOrderSourceDaily},
		{"perfill", LargeOrderSourcePerFill},
		{"hybrid", LargeOrderSourceHybrid},
		{"", LargeOrderSourcePerFill},        // G22.8 default
		{"unknown", LargeOrderSourcePerFill}, // G22.8 fallback
		{"DAILY", LargeOrderSourcePerFill},   // case-sensitive (perfill default)
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got := resolveLargeOrderSource(c.in)
			if got != c.want {
				t.Errorf("resolveLargeOrderSource(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// G22.8: same defaulting rule for the large_order poller.
func TestResolvedLargeOrderTimeouts_Defaults(t *testing.T) {
	hot, cold, request := resolvedLargeOrderTimeouts(PankouPollerTimeouts{})
	if hot != defaultLargeOrderHotTimeout {
		t.Errorf("hot = %s, want %s", hot, defaultLargeOrderHotTimeout)
	}
	if cold != defaultLargeOrderColdTimeout {
		t.Errorf("cold = %s, want %s", cold, defaultLargeOrderColdTimeout)
	}
	if request != defaultLargeOrderRequestTimeout {
		t.Errorf("request = %s, want %s", request, defaultLargeOrderRequestTimeout)
	}
}

func TestResolvedLargeOrderTimeouts_Explicit(t *testing.T) {
	hot, cold, request := resolvedLargeOrderTimeouts(PankouPollerTimeouts{
		LargeOrderHotTimeout:     90_000_000_000,
		LargeOrderColdTimeout:    60 * 60_000_000_000,
		LargeOrderRequestTimeout: 10_000_000_000,
	})
	if hot.Seconds() != 90 {
		t.Errorf("hot = %s, want 90s", hot)
	}
	if cold.Minutes() != 60 {
		t.Errorf("cold = %s, want 60m", cold)
	}
	if request.Seconds() != 10 {
		t.Errorf("request = %s, want 10s", request)
	}
}
