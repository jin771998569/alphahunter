package tencent

import (
	"context"
	"time"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// Source implements source.Source for Tencent public market endpoints.
type Source struct {
	client *Client
	log    *zap.Logger
}

var _ source.Source = (*Source)(nil)

// New builds a Tencent source. Empty config fields receive defaults.
func New(cfg ClientConfig, log *zap.Logger) *Source {
	if log == nil {
		log = zap.NewNop()
	}
	return &Source{client: NewClient(cfg, log), log: log}
}

func (s *Source) Name() string { return "tencent" }

// HealthCheck performs one lightweight quote request.
func (s *Source) HealthCheck(ctx context.Context) error {
	_, err := s.client.getQuote(ctx, "/q=sz000001")
	return err
}

func (s *Source) FetchStockList(context.Context) ([]model.Stock, error) {
	return nil, source.Wrap("FetchStockList", source.ErrNotImplemented)
}

func (s *Source) FetchIndexList(context.Context) ([]model.IndexBasic, error) {
	return nil, source.Wrap("FetchIndexList", source.ErrNotImplemented)
}

func (s *Source) FetchIndustryList(context.Context) ([]model.Industry, error) {
	return nil, source.Wrap("FetchIndustryList", source.ErrNotImplemented)
}

func (s *Source) FetchKline30M(context.Context, string, time.Time) ([]model.Kline30M, error) {
	return nil, source.Wrap("FetchKline30M", source.ErrNotImplemented)
}

func (s *Source) FetchFinancialBalance(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
	return nil, source.Wrap("FetchFinancialBalance", source.ErrNotImplemented)
}

func (s *Source) FetchFinancialCashflow(context.Context, string, time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.Wrap("FetchFinancialCashflow", source.ErrNotImplemented)
}

func (s *Source) FetchFinancialIncome(context.Context, string, time.Time) ([]model.FinancialIncome, error) {
	return nil, source.Wrap("FetchFinancialIncome", source.ErrNotImplemented)
}

func (s *Source) FetchFinancialIndicator(context.Context, string, time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.Wrap("FetchFinancialIndicator", source.ErrNotImplemented)
}

func (s *Source) FetchTopList(context.Context, time.Time) ([]model.TopList, error) {
	return nil, source.Wrap("FetchTopList", source.ErrNotImplemented)
}

func (s *Source) FetchZtPool(context.Context, time.Time) ([]model.ZtPool, error) {
	return nil, source.Wrap("FetchZtPool", source.ErrNotImplemented)
}

func (s *Source) FetchDepth(context.Context, string) ([]model.DepthSnapshot, error) {
	return nil, source.Wrap("FetchDepth", source.ErrNotImplemented)
}

func (s *Source) FetchLargeOrder(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.Wrap("FetchLargeOrder", source.ErrNotImplemented)
}

func (s *Source) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
}

func (s *Source) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.Wrap("FetchPerTick", source.ErrNotImplemented)
}
