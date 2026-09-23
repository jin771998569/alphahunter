package source

import (
	"context"
	"testing"
	"time"

	"alphahunter/model"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

type financialRoutingSource struct {
	name      string
	financial func(context.Context, string, time.Time) ([]model.FinancialBalance, []model.FinancialCashflow, []model.FinancialIncome, []model.FinancialIndicator, error)
}

func (s *financialRoutingSource) Name() string                      { return s.name }
func (s *financialRoutingSource) HealthCheck(context.Context) error { return nil }
func (s *financialRoutingSource) FetchStockList(context.Context) ([]model.Stock, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchIndexList(context.Context) ([]model.IndexBasic, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchIndustryList(context.Context) ([]model.Industry, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchKlineDaily(context.Context, string, time.Time, time.Time) ([]model.KlineDaily, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchKline30M(context.Context, string, time.Time) ([]model.Kline30M, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchQuoteRealtime(context.Context, []string) ([]model.QuoteRealtime, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchFinancialBalance(ctx context.Context, code string, period time.Time) ([]model.FinancialBalance, error) {
	balance, _, _, _, err := s.financial(ctx, code, period)
	return balance, err
}
func (s *financialRoutingSource) FetchFinancialCashflow(ctx context.Context, code string, period time.Time) ([]model.FinancialCashflow, error) {
	_, cashflow, _, _, err := s.financial(ctx, code, period)
	return cashflow, err
}
func (s *financialRoutingSource) FetchFinancialIncome(ctx context.Context, code string, period time.Time) ([]model.FinancialIncome, error) {
	_, _, income, _, err := s.financial(ctx, code, period)
	return income, err
}
func (s *financialRoutingSource) FetchFinancialIndicator(ctx context.Context, code string, period time.Time) ([]model.FinancialIndicator, error) {
	_, _, _, indicator, err := s.financial(ctx, code, period)
	return indicator, err
}
func (s *financialRoutingSource) FetchTopList(context.Context, time.Time) ([]model.TopList, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchZtPool(context.Context, time.Time) ([]model.ZtPool, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchDepth(context.Context, string) ([]model.DepthSnapshot, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchLargeOrder(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, ErrNotImplemented
}
func (s *financialRoutingSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, ErrNotImplemented
}

func TestManagerRoutesFinancialStatementsToFallback(t *testing.T) {
	period := time.Date(2025, 6, 30, 0, 0, 0, 0, time.UTC)
	primary := &financialRoutingSource{
		name: "primary",
		financial: func(context.Context, string, time.Time) ([]model.FinancialBalance, []model.FinancialCashflow, []model.FinancialIncome, []model.FinancialIndicator, error) {
			return nil, nil, nil, nil, ErrNotImplemented
		},
	}
	fallback := &financialRoutingSource{
		name: "akshare",
		financial: func(_ context.Context, code string, period time.Time) ([]model.FinancialBalance, []model.FinancialCashflow, []model.FinancialIncome, []model.FinancialIndicator, error) {
			return []model.FinancialBalance{{TSCode: code, ReportDate: period, TotalAssets: decimal.NewNullDecimal(decimal.NewFromInt(100))}},
				[]model.FinancialCashflow{{TSCode: code, ReportDate: period}},
				[]model.FinancialIncome{{TSCode: code, ReportDate: period}},
				nil,
				nil
		},
	}
	mgr := NewManager(primary, []Source{fallback}, zap.NewNop())

	rows, err := mgr.FetchFinancialBalance(context.Background(), "600519.SH", period)
	if err != nil || len(rows) != 1 || rows[0].TotalAssets.Decimal.String() != "100" {
		t.Fatalf("statement fallback failed: rows=%#v err=%v", rows, err)
	}
}

func TestManagerRoutesFinancialIndicatorToBaoStockFallback(t *testing.T) {
	period := time.Date(2025, 6, 30, 0, 0, 0, 0, time.UTC)
	stub := func(context.Context, string, time.Time) ([]model.FinancialBalance, []model.FinancialCashflow, []model.FinancialIncome, []model.FinancialIndicator, error) {
		return nil, nil, nil, nil, ErrNotImplemented
	}
	primary := &financialRoutingSource{name: "tencent", financial: stub}
	baostock := &financialRoutingSource{
		name: "baostock",
		financial: func(_ context.Context, code string, period time.Time) ([]model.FinancialBalance, []model.FinancialCashflow, []model.FinancialIncome, []model.FinancialIndicator, error) {
			return nil, nil, nil, []model.FinancialIndicator{{TSCode: code, ReportDate: period, ROE: decimal.NewNullDecimal(decimal.NewFromInt(18))}}, nil
		},
	}
	mgr := NewManager(primary, []Source{baostock}, zap.NewNop())
	rows, err := mgr.FetchFinancialIndicator(context.Background(), "600519.SH", period)
	if err != nil || len(rows) != 1 || rows[0].ROE.Decimal.String() != "18" {
		t.Fatalf("indicator fallback failed: rows=%#v err=%v", rows, err)
	}
}
