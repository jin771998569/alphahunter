package akshare

import (
	"context"
	"time"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// Source implements the alphahunter/source.Source interface by calling
// eastmoney / sina / cls HTTP endpoints directly (the same ones the
// Python akshare SDK wraps).
//
// In G2.2 only FetchStockList is wired up; all other Fetch* methods
// return source.ErrNotImplemented so callers can fall back to another
// source (e.g. tushare) when akshare is missing a method.
type Source struct {
	client *Client
	log    *zap.Logger
}

// Compile-time check that Source implements source.Source.
var _ source.Source = (*Source)(nil)

// New builds an akshare source. log may be nil (noop).
func New(cfg ClientConfig, log *zap.Logger) *Source {
	return &Source{
		client: NewClient(cfg, log),
		log:    log,
	}
}

// Name returns "akshare" for the Source interface.
func (s *Source) Name() string { return "akshare" }

// HealthCheck does a cheap ping (small page size stock list).
func (s *Source) HealthCheck(ctx context.Context) error {
	_, err := s.client.Get(ctx, stockListPath(1, 1))
	return err
}

// FetchStockList is implemented in stock.go.

// ---- stubs (G2.3+ will fill these in) ----

// FetchIndexList is not yet implemented in the Go akshare client.
func (s *Source) FetchIndexList(ctx context.Context) ([]model.IndexBasic, error) {
	return nil, source.Wrap("FetchIndexList", source.ErrNotImplemented)
}

// FetchIndustryList is not yet implemented in the Go akshare client.
func (s *Source) FetchIndustryList(ctx context.Context) ([]model.Industry, error) {
	return nil, source.Wrap("FetchIndustryList", source.ErrNotImplemented)
}

// FetchKlineDaily is not yet implemented in the Go akshare client.
func (s *Source) FetchKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
	return nil, source.Wrap("FetchKlineDaily", source.ErrNotImplemented)
}

// FetchKline30M is not yet implemented in the Go akshare client.
func (s *Source) FetchKline30M(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error) {
	return nil, source.Wrap("FetchKline30M", source.ErrNotImplemented)
}

// FetchQuoteRealtime is not yet implemented in the Go akshare client.
func (s *Source) FetchQuoteRealtime(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
	return nil, source.Wrap("FetchQuoteRealtime", source.ErrNotImplemented)
}

// FetchFinancialBalance is not yet implemented (use tushare fallback).
func (s *Source) FetchFinancialBalance(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialBalance, error) {
	return nil, source.Wrap("FetchFinancialBalance", source.ErrNotImplemented)
}

// FetchFinancialCashflow is not yet implemented (use tushare fallback).
func (s *Source) FetchFinancialCashflow(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.Wrap("FetchFinancialCashflow", source.ErrNotImplemented)
}

// FetchFinancialIncome is not yet implemented (use tushare fallback).
func (s *Source) FetchFinancialIncome(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIncome, error) {
	return nil, source.Wrap("FetchFinancialIncome", source.ErrNotImplemented)
}

// FetchFinancialIndicator is not yet implemented (use tushare fallback).
func (s *Source) FetchFinancialIndicator(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.Wrap("FetchFinancialIndicator", source.ErrNotImplemented)
}