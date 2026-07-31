// Package source defines the data-source abstraction for alphahunter.
//
// A Source is anything that can serve market + financial data for A 股:
// akshare (HTTP scraping of eastmoney / sina), tushare (paid REST API),
// or a deterministic mock for tests. All implementations live under
// subpackages (source/akshare, source/tushare, source/mock).
//
// Higher layers (service/, jobs/, api/) depend on this interface, never
// on a concrete source — that lets us swap providers without touching
// business logic.
package source

import (
	"context"
	"time"

	"alphahunter/model"
)

// Source is the contract every market-data provider must satisfy.
//
// All Fetch* methods take a context.Context for cancellation / timeout,
// return slices of the corresponding model.* entity, and wrap errors
// with the typed sentinels in this package (ErrUnavailable, ErrRateLimited,
// ErrNoData, ErrInvalidResponse).
//
// Implementations should be safe for concurrent use — a single Source
// may be called from many API handlers and cron jobs in parallel.
type Source interface {
	// Name returns a short identifier (e.g. "akshare", "tushare", "mock").
	Name() string

	// HealthCheck pings the upstream and returns nil if reachable.
	// Cheap; should not perform any heavy data fetch.
	HealthCheck(ctx context.Context) error

	// ---- market domain ----

	// FetchStockList returns the full A-share stock catalog (~5400 rows).
	// Implementations may page internally and aggregate.
	FetchStockList(ctx context.Context) ([]model.Stock, error)

	// FetchIndexList returns the index catalog (沪深300 / 中证500 / etc.).
	FetchIndexList(ctx context.Context) ([]model.IndexBasic, error)

	// FetchIndustryList returns the industry classification tree
	// (typically 申万 levels 1-3).
	FetchIndustryList(ctx context.Context) ([]model.Industry, error)

	// FetchKlineDaily returns end-of-day bars for ts_code in [start, end].
	// start / end are inclusive. If end is zero, returns up to today.
	FetchKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error)

	// FetchKline30M returns 30-minute intraday bars for ts_code on tradeDate.
	// tradeDate is treated as a calendar date in Asia/Shanghai.
	FetchKline30M(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error)

	// FetchQuoteRealtime returns the latest snapshots for the given codes.
	// Implementations should batch (chunk size ~50) to avoid upstream limits.
	FetchQuoteRealtime(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error)

	// ---- financial domain ----

	// FetchFinancialBalance returns balance sheets for ts_code at the
	// given period end. period is the report_date (e.g. 2025-03-31).
	FetchFinancialBalance(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialBalance, error)

	// FetchFinancialCashflow returns cashflow statements.
	FetchFinancialCashflow(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialCashflow, error)

	// FetchFinancialIncome returns income statements.
	FetchFinancialIncome(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIncome, error)

	// FetchFinancialIndicator returns pre-computed ratios (roe / pe / etc.).
	FetchFinancialIndicator(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIndicator, error)

	// ---- G17: 短线快讯 ----

	// FetchTopList returns 龙虎榜 (top-list) records for tradeDate.
	// One row per (ts_code, trade_date, net_buy_actor): a stock can
	// appear multiple times if it hit the top list under multiple
	// seats (机构 / 营业部 / 沪股通 / 深股通).
	FetchTopList(ctx context.Context, tradeDate time.Time) ([]model.TopList, error)

	// FetchZtPool returns 涨停板 (limit-up pool) snapshots for
	// tradeDate. One row per (ts_code, trade_date), the closing state
	// of the day — 开板回封 not preserved.
	FetchZtPool(ctx context.Context, tradeDate time.Time) ([]model.ZtPool, error)

	// ---- G18: 盘口 (market depth) ----

	// FetchDepth returns the current 5/10-level bid/ask ladder for
	// ts_code. ~20 rows per call (2 side × 10 level). Implementations
	// should call a single upstream endpoint per code (no batching
	// since most公开源 are per-code only).
	FetchDepth(ctx context.Context, tsCode string) ([]model.DepthSnapshot, error)

	// FetchLargeOrder returns large-transaction flow records for
	// tsCode, since the given cutoff. If since is zero, returns the
	// upstream's default recent window (typically the last few
	// minutes for realtime, the last day for daily). Volume in 手;
	// amount in 元; tier / order_type come from upstream classification.
	FetchLargeOrder(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error)

	// FetchPerFill returns 1-minute-kline-derived large-transaction
	// flow records for tsCode since the given cutoff. G22.1 adds this
	// as a 240x-finer upgrade to FetchLargeOrder (which is daily-
	// aggregated). Each 1-min bar with amount >= the operator-tuned
	// threshold becomes one row; tier is classified from the bar's
	// amount; order_type is "1min_kline". since=zero returns the
	// upstream's default recent window (typically the last 30 min).
	// If the underlying provider has no per-fill (1-min) source,
	// implementations return source.ErrNotImplemented.
	FetchPerFill(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error)

	// FetchPerTick returns realtime per-tick transaction records
	// for tsCode since the given cutoff. G22.10 adds this as a
	// 1-N-tick (vs 1-min-bar)-granularity upgrade to FetchPerFill
	// (which is 1-min-bucket-aggregated). Each tick with amount >=
	// the per-tick threshold (G22.10.a uses 10万 as a conservative
	// default — finer than per-fill 50万 because per-tick rows are
	// 100x+ more frequent) becomes one row; tier is classified from
	// the tick's amount using the same 5m/1m/500k/200k staircase
	// as daily/per-fill; order_type is "per_tick". since=zero
	// returns the upstream's default recent window (typically the
	// latest N ticks; cap by perTickMaxTicks).
	//
	// Per-tick is market-hours-only (eastmoney's `details/get`
	// returns an empty list outside 09:30-11:30 / 13:00-15:00 with
	// the lunch break excluded). Implementations return
	// source.ErrNoData for the empty-after-hours case so the poller
	// can distinguish "no data" from "transport failure".
	//
	// If the underlying provider has no per-tick source, return
	// source.ErrNotImplemented. akshare's eastmoney adapter is the
	// only one with a public per-tick endpoint today; tushare
	// requires a paid tier and tencent only exposes daily.
	FetchPerTick(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error)
}
