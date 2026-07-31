package tushare

import (
	"context"
	"time"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// Source implements alphahunter/source.Source against tushare.pro.
//
// In G2.3 only the four FetchFinancial* methods are wired. Market
// methods (FetchStockList, FetchKline*, FetchQuoteRealtime) return
// source.ErrNotImplemented because akshare already handles those.
//
// Use Manager to combine: primary = akshare (market), fallbacks =
// [tushare] — tushare only takes over when akshare's market method
// returns ErrNotImplemented (which it does, by design, for financial
// methods) and vice versa.
type Source struct {
	client *Client
	log    *zap.Logger
}

var _ source.Source = (*Source)(nil)

// New builds a tushare source. token must be non-empty (callers should
// read from config.AH_CONFIG.DataSource.TushareToken).
func New(token string, log *zap.Logger) *Source {
	return &Source{
		client: NewClient(DefaultClientConfig(token), log),
		log:    log,
	}
}

// NewWithConfig allows custom base URL / timeout (mainly for tests).
func NewWithConfig(cfg ClientConfig, log *zap.Logger) *Source {
	return &Source{
		client: NewClient(cfg, log),
		log:    log,
	}
}

// Name returns "tushare".
func (s *Source) Name() string { return "tushare" }

// HealthCheck pings tushare by calling stock_basic with limit=1.
// Empty token surfaces as ErrBadRequest immediately.
func (s *Source) HealthCheck(ctx context.Context) error {
	_, err := s.client.Call(ctx, "stock_basic", map[string]any{"limit": 1}, "")
	return err
}

// ---- stubs (akshare handles these) ----

func (s *Source) FetchStockList(ctx context.Context) ([]model.Stock, error) {
	return nil, source.Wrap("FetchStockList", source.ErrNotImplemented)
}

func (s *Source) FetchIndexList(ctx context.Context) ([]model.IndexBasic, error) {
	return nil, source.Wrap("FetchIndexList", source.ErrNotImplemented)
}

func (s *Source) FetchIndustryList(ctx context.Context) ([]model.Industry, error) {
	return nil, source.Wrap("FetchIndustryList", source.ErrNotImplemented)
}

func (s *Source) FetchKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
	return nil, source.Wrap("FetchKlineDaily", source.ErrNotImplemented)
}

func (s *Source) FetchKline30M(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error) {
	return nil, source.Wrap("FetchKline30M", source.ErrNotImplemented)
}

func (s *Source) FetchQuoteRealtime(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
	return nil, source.Wrap("FetchQuoteRealtime", source.ErrNotImplemented)
}

// FetchTopList is not implemented in the Go tushare client.
// akshare (eastmoney + sina + cls endpoints) is the expected
// source for top-list data. Tracked for follow-up: a tushare
// pro top_list API exists but needs separate auth and quota
// budgeting; G17.x may add it as a fallback if akshare's
// scraping path is rate-limited in production.
func (s *Source) FetchTopList(ctx context.Context, tradeDate time.Time) ([]model.TopList, error) {
	return nil, source.Wrap("FetchTopList", source.ErrNotImplemented)
}

// FetchZtPool is not implemented in the Go tushare client. Same
// rationale as FetchTopList — eastmoney's /api/qt/clist endpoint
// (akshare wrapper) is the primary source.
func (s *Source) FetchZtPool(ctx context.Context, tradeDate time.Time) ([]model.ZtPool, error) {
	return nil, source.Wrap("FetchZtPool", source.ErrNotImplemented)
}

// FetchDepth is not implemented in the Go tushare client. akshare
// (eastmoney's stock_bid_ask_em endpoint) is the primary source
// for Level-2 / 十档 depth snapshots.
func (s *Source) FetchDepth(ctx context.Context, tsCode string) ([]model.DepthSnapshot, error) {
	return nil, source.Wrap("FetchDepth", source.ErrNotImplemented)
}

// FetchLargeOrder is not implemented in the Go tushare client.
// eastmoney 主力资金流 / 腾讯大单 (akshare wrappers) are the
// primary source.
func (s *Source) FetchLargeOrder(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	return nil, source.Wrap("FetchLargeOrder", source.ErrNotImplemented)
}

// FetchPerFill is not implemented in the Go tushare client. G22.1's
// 1-min kline per-fill source lives in akshare/perfill.go — tushare
// 资金明细 is a paid endpoint not yet wired.
func (s *Source) FetchPerFill(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
}

// FetchPerTick is not implemented in the Go tushare client. G22.10's
// realtime per-tick path lives in akshare/pertick.go — tushare's
// 逐笔成交 (per-tick) endpoint is a paid tier not yet wired.
func (s *Source) FetchPerTick(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	return nil, source.Wrap("FetchPerTick", source.ErrNotImplemented)
}
