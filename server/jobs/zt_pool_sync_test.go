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

// fakeZtPoolSource mirrors fakeTopListSource for the zt_pool job.
type fakeZtPoolSource struct {
	rows []model.ZtPool
	err  error
}

func (f *fakeZtPoolSource) Name() string                      { return "fake-zt-pool" }
func (f *fakeZtPoolSource) HealthCheck(context.Context) error { return nil }
func (f *fakeZtPoolSource) FetchStockList(context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchIndexList(context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchIndustryList(context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchKlineDaily(context.Context, string, time.Time, time.Time) ([]model.KlineDaily, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchKline30M(context.Context, string, time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchQuoteRealtime(context.Context, []string) ([]model.QuoteRealtime, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchFinancialBalance(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchFinancialCashflow(context.Context, string, time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchFinancialIncome(context.Context, string, time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchFinancialIndicator(context.Context, string, time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchTopList(context.Context, time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchZtPool(_ context.Context, _ time.Time) ([]model.ZtPool, error) {
	return f.rows, f.err
}
func (f *fakeZtPoolSource) FetchDepth(context.Context, string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchLargeOrder(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (f *fakeZtPoolSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

func (f fakeZtPoolSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

var _ source.Source = (*fakeZtPoolSource)(nil)

func newZtPoolTestEnv(t *testing.T, src source.Source) (*gorm.DB, *service.ZtPoolService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.ZtPool{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	svc := service.NewZtPoolService(db, zap.NewNop())
	return db, svc
}

func TestZtPoolSync_WritesRowsFromSource(t *testing.T) {
	src := &fakeZtPoolSource{rows: []model.ZtPool{
		{TSCode: "600519.SH", TradeDate: time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC),
			Price:     decimal.NullDecimal{Decimal: decimal.NewFromFloat(1700.5), Valid: true},
			PctChange: decimal.NullDecimal{Decimal: decimal.NewFromFloat(10.01), Valid: true},
			ZtDays:    1},
	}}
	_, svc := newZtPoolTestEnv(t, src)
	records, err := jobs.ZtPoolSync(svc, src, nil, zap.NewNop())()
	if err != nil {
		t.Fatalf("ZtPoolSync: %v", err)
	}
	if records != 1 {
		t.Errorf("records = %d, want 1", records)
	}
}

func TestZtPoolSync_NoDataIsZeroRowsNotError(t *testing.T) {
	src := &fakeZtPoolSource{err: source.ErrNoData}
	_, svc := newZtPoolTestEnv(t, src)
	records, err := jobs.ZtPoolSync(svc, src, nil, zap.NewNop())()
	if err != nil {
		t.Errorf("ErrNoData should be a no-op, got error: %v", err)
	}
	if records != 0 {
		t.Errorf("records = %d, want 0 (no data)", records)
	}
}

func TestZtPoolSync_NilServiceReturnsError(t *testing.T) {
	src := &fakeZtPoolSource{}
	records, err := jobs.ZtPoolSync(nil, src, nil, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error when service is nil")
	}
	if records != 0 {
		t.Errorf("records = %d, want 0", records)
	}
}

func TestZtPoolSync_NilSourceReturnsError(t *testing.T) {
	_, svc := newZtPoolTestEnv(t, nil)
	records, err := jobs.ZtPoolSync(svc, nil, nil, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error when source is nil")
	}
	if records != 0 {
		t.Errorf("records = %d, want 0", records)
	}
}
