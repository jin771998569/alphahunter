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
// FetchLargeOrder. Stubs the rest of Source.
type fakeLargeOrderSource struct {
	rowsByCode map[string][]model.LargeOrder
	errByCode  map[string]error
}

func (f *fakeLargeOrderSource) FetchLargeOrder(_ context.Context, tsCode string, _ time.Time) ([]model.LargeOrder, error) {
	if err, ok := f.errByCode[tsCode]; ok {
		return nil, err
	}
	return f.rowsByCode[tsCode], nil
}
func (f *fakeLargeOrderSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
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
	job := LargeOrderPollHot(nil, nil, nil, nil, PankouPollerTimeouts{})
	if _, err := job(); err == nil {
		t.Fatal("expected error when svc nil")
	}
}

func TestLargeOrderPollHot_EmptyHotListSkips(t *testing.T) {
	db := largeOrderPollTestDB(t)
	svc := service.NewLargeOrderService(db, zap.NewNop())
	src := &fakeLargeOrderSource{}
	job := LargeOrderPollHot(svc, src, db, zap.NewNop(), PankouPollerTimeouts{})
	rows, err := job()
	if err != nil {
		t.Errorf("empty hot list: %v", err)
	}
	if rows != 0 {
		t.Errorf("rows = %d, want 0", rows)
	}
}

func TestLargeOrderPollHot_InsertsRows(t *testing.T) {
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
	job := LargeOrderPollHot(svc, src, db, zap.NewNop(), PankouPollerTimeouts{})
	rows, err := job()
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if rows != 2 {
		t.Errorf("rows = %d, want 2", rows)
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
	job := LargeOrderPollCold(svc, src, db, zap.NewNop(), PankouPollerTimeouts{})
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
