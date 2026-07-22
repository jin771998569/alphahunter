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
// Coverage in G4.1:
//   - FetchStockList    (stock.go)      — full A-share catalog
//   - FetchKlineDaily   (kline.go)      — EOD bars, fwd-adjusted
//   - FetchKline30M     (kline.go)      — 30-min intraday bars
//   - FetchQuoteRealtime(quote.go)      — batch live snapshots
//   - FetchIndexList    (index.go)      — SH+SZ index catalog
//   - FetchIndustryList (industry.go)   — 申万一级 industries
//
// Coverage in G17.1:
//   - FetchTopList      (stock_lhb.go)   — 龙虎榜 daily snapshot
//   - FetchZtPool       (stock_zt_pool.go) — 涨停板 daily snapshot
//
// FetchFinancial* (balance / cashflow / income / indicator) still
// return source.ErrNotImplemented — they're Phase G5's concern and
// akshare's free HTTP endpoints don't have all four; tushare will
// fill the gap.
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

// ---- market Fetch* (implemented in per-domain files) ----

// FetchStockList     is implemented in stock.go
// FetchKlineDaily    is implemented in kline.go
// FetchKline30M      is implemented in kline.go
// FetchQuoteRealtime is implemented in quote.go
// FetchIndexList     is implemented in index.go
// FetchIndustryList  is implemented in industry.go

// ---- financial Fetch* (Phase G5+; not yet implemented) ----
//
// akshare's free HTTP endpoints don't reliably cover all 4
// financial statements; tushare (via Manager fallback) is the
// expected source for these in G5.

// FetchFinancialBalance is not yet implemented in the Go akshare client.
func (s *Source) FetchFinancialBalance(ctx context.Context, tsCode string, period time.Time) (out []model.FinancialBalance, err error) {
	return nil, source.Wrap("FetchFinancialBalance", source.ErrNotImplemented)
}

// FetchFinancialCashflow is not yet implemented in the Go akshare client.
func (s *Source) FetchFinancialCashflow(ctx context.Context, tsCode string, period time.Time) (out []model.FinancialCashflow, err error) {
	return nil, source.Wrap("FetchFinancialCashflow", source.ErrNotImplemented)
}

// FetchFinancialIncome is not yet implemented in the Go akshare client.
func (s *Source) FetchFinancialIncome(ctx context.Context, tsCode string, period time.Time) (out []model.FinancialIncome, err error) {
	return nil, source.Wrap("FetchFinancialIncome", source.ErrNotImplemented)
}

// FetchFinancialIndicator is not yet implemented in the Go akshare client.
func (s *Source) FetchFinancialIndicator(ctx context.Context, tsCode string, period time.Time) (out []model.FinancialIndicator, err error) {
	return nil, source.Wrap("FetchFinancialIndicator", source.ErrNotImplemented)
}

// ---- G17.1: 短线快讯 ----

// FetchTopList is implemented in stock_lhb.go (G17.1). The method
// declaration itself lives there to keep the endpoint + parser in
// one file.

// FetchZtPool is not yet implemented in the Go akshare client.
// G17.2 will land the eastmoney clist + detail endpoint wiring
// (first/last ZT time, ZtDays, ZtReason, limit queue fields).
// Until then, callers see ErrNotImplemented and the dispatcher
// falls back to any other source that implements the method.
func (s *Source) FetchZtPool(ctx context.Context, tradeDate time.Time) ([]model.ZtPool, error) {
	return nil, source.Wrap("FetchZtPool", source.ErrNotImplemented)
}
