package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/jobs"
	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source"
)

// fakeTopListSource satisfies source.Source with a fixed FetchTopList
// result. The other methods return source.ErrNotImplemented — the
// top_list job only calls FetchTopList, but Go's interface check
// requires the whole contract.
type fakeTopListSource struct {
	rows []model.TopList
	err  error
}

func (f *fakeTopListSource) Name() string                      { return "fake-top-list" }
func (f *fakeTopListSource) HealthCheck(context.Context) error { return nil }
func (f *fakeTopListSource) FetchStockList(context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchIndexList(context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchIndustryList(context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchKlineDaily(context.Context, string, time.Time, time.Time) ([]model.KlineDaily, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchKline30M(context.Context, string, time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchQuoteRealtime(context.Context, []string) ([]model.QuoteRealtime, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchFinancialBalance(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchFinancialCashflow(context.Context, string, time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchFinancialIncome(context.Context, string, time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchFinancialIndicator(context.Context, string, time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchTopList(_ context.Context, _ time.Time) ([]model.TopList, error) {
	return f.rows, f.err
}
func (f *fakeTopListSource) FetchZtPool(context.Context, time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchDepth(context.Context, string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchLargeOrder(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeTopListSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

func (f fakeTopListSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

// Compile-time check.
var _ source.Source = (*fakeTopListSource)(nil)

func newTopListTestEnv(t *testing.T, src source.Source) (*gorm.DB, *service.TopListService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.TopList{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	svc := service.NewTopListService(db, zap.NewNop())
	return db, svc
}

func TestTopListSync_WritesRowsFromSource(t *testing.T) {
	src := &fakeTopListSource{rows: []model.TopList{
		{TSCode: "600519.SH", TradeDate: time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC),
			NetAmount: decimal.NullDecimal{Decimal: decimal.NewFromFloat(1000), Valid: true}},
		{TSCode: "000001.SZ", TradeDate: time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC),
			NetAmount: decimal.NullDecimal{Decimal: decimal.NewFromFloat(500), Valid: true}},
	}}
	_, svc := newTopListTestEnv(t, src)

	records, err := jobs.TopListSync(svc, src, nil, zap.NewNop())()
	if err != nil {
		t.Fatalf("TopListSync: %v", err)
	}
	if records != 2 {
		t.Errorf("records = %d, want 2", records)
	}
}

func TestTopListSync_NoDataIsZeroRowsNotError(t *testing.T) {
	src := &fakeTopListSource{err: source.ErrNoData}
	_, svc := newTopListTestEnv(t, src)

	records, err := jobs.TopListSync(svc, src, nil, zap.NewNop())()
	if err != nil {
		t.Errorf("ErrNoData should be a no-op, got error: %v", err)
	}
	if records != 0 {
		t.Errorf("records = %d, want 0 (no data)", records)
	}
}

func TestTopListSync_NilServiceReturnsError(t *testing.T) {
	src := &fakeTopListSource{}
	records, err := jobs.TopListSync(nil, src, nil, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error when service is nil")
	}
	if records != 0 {
		t.Errorf("records = %d, want 0", records)
	}
}

func TestTopListSync_NilSourceReturnsError(t *testing.T) {
	_, svc := newTopListTestEnv(t, nil)
	records, err := jobs.TopListSync(svc, nil, nil, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error when source is nil")
	}
	if records != 0 {
		t.Errorf("records = %d, want 0", records)
	}
}
