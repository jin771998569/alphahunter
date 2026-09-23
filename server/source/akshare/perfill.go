package akshare

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/core/metrics"
	"alphahunter/model"
	"alphahunter/source"
)

// Per-fill (1-min kline) large-order source — G22.1.
//
// G18.0~G18.7's `FetchLargeOrder` (in large_order.go) hits eastmoney's
// `fflow/daykline/get` endpoint which returns DAILY-aggregated flow
// (4 rows per code per day: 主力/大单/中单/小单). That's enough for
// "this code saw 5 亿 主力 net today" but tells you nothing about
// WHEN during the day the flow happened.
//
// G22.1 upgrades to 1-minute kline granularity via the same eastmoney
// `kline/get` endpoint that FetchKlineDaily / FetchKline30M use,
// but with klt=1 (1-min) instead of 101 / 30. Each 1-min bar with
// `amount >= perFillMinAmount` becomes one `LargeOrder` row. The
// composite unique key (ts_code, trade_time, tier) stays the same —
// 1 minute is unique per code per minute, so 240 rows per trading
// day (vs 4 daily rows) is the only fan-out change.
//
// 公开 endpoint caveat: `push2his.eastmoney.com` rate-limits at
// ~30 req/s host-wide (G18.7 dispatch comment). 1-min kline per code
// is one HTTP call, so 100 hot codes × 1 call per 10s tick = 10 req/s
// — well under the cap. The kline endpoint is also stable across
// trading sessions, unlike `details/get` (realtime per-tick) which
// returns empty outside market hours.
//
// 1-min kline CSV format (per `klineFields2` = f51..f61):
//
//	date, open, close, high, low, vol, amount, amplitude, pct, change, turnover
//	2026-07-28 09:30, 1290.00, 1291.50, 1292.00, 1289.00, 1000, 1290000.00, ...
//
// We only need `date` (for trade_time) and `amount` (for threshold +
// tier classification).

// perFillMinAmount is the lower bound for emitting a LargeOrder row
// from a 1-min kline bar. Set to 50 万 (500,000 元) which is the
// G18.1 daily-aggregate "中单" boundary — every bar above this can
// map to one of the 4 existing tiers (5m / 1m / 500k / 200k).
//
// Why not 100 万 (大单): the G18.1 daily path emits 4 tiers
// (主力/大单/中单/小单) for the full day; truncating the per-fill
// view to only 1m+ tiers would lose the 500k signal that the
// G18.11 panel uses to flag "active but not heavy" minutes.
// 50 万 / 1-min = ~50 手 at 100 元 = 1 trade/sec at avg lot size —
// still meaningfully active.
//
// Why not 20 万 (200k tier): a 1-min bar of 200k is normal-volume
// for liquid A-share codes (60+ 分钟 of 200k+ per code per day).
// Including it would ~5x the row count without adding signal.
const perFillMinAmount = "500000" // 50 万 = 500,000 元

// perFillMaxBars caps the per-call row count to prevent accidental
// 100k-row dumps if the operator sets a 0 since/very wide window.
// 240 = one A-share trading day in 1-min bars (4h × 60min).
const perFillMaxBars = 240

// perFillSinceDefault is the fallback lookback when the caller
// passes since=zero. 30 minutes gives the hot tier (10s tick) ~180
// opportunities to dedupe any 1-min bar that re-appears in a
// subsequent kline call.
const perFillSinceDefault = 30 * time.Minute

// FetchPerFill implements Source.FetchPerFill by calling the
// eastmoney kline endpoint with klt=1 (1-minute bars). Returns
// one LargeOrder row per 1-min bar with `amount >= perFillMinAmount`,
// up to perFillMaxBars per call (one trading day).
//
// `since` filters the bar list server-side (we drop bars with
// trade_time < since). since=zero falls back to perFillSinceDefault
// (30 min lookback). Each row's tier is the highest tier the bar
// qualifies for, classified from the bar's amount using the same
// thresholds as G18.1's daily-aggregate classifyTier (5m/1m/500k/200k).
//
// Side is inferred from the bar's open→close direction (close > open
// → buy dominant; close < open → sell dominant; close == open → "").
// The 1-min kline doesn't break out buy/sell volume separately, so
// this is a heuristic, not authoritative — but it matches the
// "if the bar pushed price up, call it a buy bar" intuition the
// G18.11 panel already uses.
//
// order_type is the constant "1min_kline" so consumers can
// distinguish 1-min-kline-derived rows from daily-aggregate
// "主力/大单/中单/小单" rows if both are present in the table.
//
// `var` (not `const`) so tests can swap it for a httptest server URL.
var perfillHost = "https://push2his.eastmoney.com"

// perfillFields1 mirrors the kline endpoint's standard fields1.
// We re-declare here (not import from kline.go) so this file is
// self-contained — the kline URL builder is the only shared piece.
const perfillFields1 = "f1,f2,f3,f4,f5,f6"

// FetchPerFill implements Source.FetchPerFill. The `since` parameter
// is interpreted as the lower bound on `trade_time`: bars with
// trade_time < since are dropped from the response.
//
// G22.5.a: per-bar outcomes are recorded into core/metrics
// (PerFillBarsTotal{outcome=...}) so dashboards can monitor
// per-fill health independent of the broader source activity.
// PerFillCallsTotal{status} tracks call-level success/failure
// for SLOs. PerFillLastBarTimestamp records the most recent
// bar's trade_time — a "stale" alert fires when this is
// > 5min old during market hours (operator-side data
// liveness check).
func (s *Source) FetchPerFill(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	if tsCode == "" {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerFill:empty tsCode", source.ErrBadRequest)
	}
	secid, err := tsCodeToSecid(tsCode)
	if err != nil {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerFill:"+err.Error(), source.ErrBadRequest)
	}
	// Default to a 30-min lookback if the caller doesn't pass `since`
	// — this matches the hot tier's 10s tick × 180 cycles window.
	if since.IsZero() {
		since = time.Now().Add(-perFillSinceDefault)
	}

	// Build the URL: 1-min kline (klt=1), forward-adjusted (fqt=1),
	// capped at perFillMaxBars rows. We don't pass beg/end — the
	// upstream returns the most recent N bars regardless of date.
	// lmt=240 is a 1-trading-day ceiling; combined with the since
	// filter, we never dump the entire history.
	path := klinePath(secid, 1, 1, time.Time{}, time.Time{}, perFillMaxBars)
	_ = perfillFields1 // reserved for future fields1 override
	_ = perfillHost    // reserved for future host override (tests swap klinePath)
	body, err := s.client.GetHistory(ctx, path)
	if err != nil {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerFill:"+err.Error(), source.ErrSourceUnavailable)
	}
	var resp eastmoneyKlineResp
	if err := json.Unmarshal(body, &resp); err != nil {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerFill:decode:"+err.Error(), source.ErrInvalidResponse)
	}
	if resp.RC != 0 || resp.Data == nil {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerFill:non-zero-rc", source.ErrInvalidResponse)
	}
	if len(resp.Data.Klines) == 0 {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "ok").Inc()
		metrics.PerFillBarsTotal.WithLabelValues(s.Name(), "empty").Inc()
		return nil, source.Wrap("FetchPerFill:empty", source.ErrNoData)
	}

	rows, err := parsePerFillRows(tsCode, s.Name(), resp.Data.Klines, since)
	if err != nil {
		// parsePerFillRows returns an error only when the parser
		// itself failed (e.g. malformed CSV). A clean parser pass
		// that drops every bar via the threshold filter returns
		// (nil, nil) so the caller can distinguish "no data"
		// (ErrNoData) from "invalid" (ErrInvalidResponse).
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerFill:parse:"+err.Error(), source.ErrInvalidResponse)
	}
	// G22.5.a: mark the call successful (got past parse stage)
	// regardless of whether bars passed the threshold filter —
	// the filter is a normal outcome (perFillMinAmount too high
	// for this code, or since too recent), not a failure.
	metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "ok").Inc()
	if len(rows) == 0 {
		// Filter dropped everything (since too recent, or all bars
		// below threshold). The wire response itself was valid;
		// no usable rows is a "no data" condition, not an "invalid
		// response" condition. Per-fill call still counts as ok
		// (we got data; we just filtered it all out).
		metrics.PerFillBarsTotal.WithLabelValues(s.Name(), "filtered_below_threshold").Inc()
		return nil, source.Wrap("FetchPerFill:all-filtered", source.ErrNoData)
	}
	// G22.5.a: record the most recent bar's trade_time for
	// the "is the per-fill poller still alive" liveness
	// alert. We pick the latest bar (rows are in upstream
	// order, which is oldest-first → newest-last for the
	// kline endpoint) and update the gauge to its unix
	// timestamp. Alert fires when time() - perfill_last_bar
	// > 300s during market hours.
	if latest := rows[len(rows)-1].TradeTime; !latest.IsZero() {
		metrics.PerFillLastBarTimestamp.WithLabelValues(s.Name()).Set(float64(latest.Unix()))
	}
	return rows, nil
}

// parsePerFillRows converts the upstream CSV klines into LargeOrder
// rows. The CSV format is identical to FetchKlineDaily (fields2=
// f51..f61) but the date is `YYYY-MM-DD HH:MM` (1-min granularity)
// rather than `YYYY-MM-DD`. We parse it with a custom layout below.
//
// Filtering rules (in order):
//  1. Drop rows with trade_time < since (caller's cutoff).
//  2. Drop rows with amount < perFillMinAmount (operator's noise
//     filter — see G18.11 panel which already uses 100万 threshold).
//  3. Classify tier from amount using G18.1's classifyTier (5m /
//     1m / 500k / 200k). Single tier per bar (highest qualifying).
//  4. Side is inferred from open→close direction (heuristic).
//
// G22.5.a: per-bar outcomes are recorded into
// core/metrics.PerFillBarsTotal so dashboards can break down
// "what happened to the kline bars from this call":
//   - emitted                 : passed both filters, returned
//     to caller as a LargeOrder row
//   - filtered_below_threshold: amount < perFillMinAmount
//   - filtered_since          : trade_time < caller's since
//   - parse_error             : malformed CSV row (truncated
//     or unparseable date)
//
// `sourceName` is the upstream's display name (akshare /
// baostock / tencent) used as the `source` label on the
// counter; baostock/tencent return ErrNotImplemented before
// reaching this function so they never emit any of these.
//
// Returns (nil, nil) if the input has zero usable rows (caller
// surfaces ErrNoData so the poller can short-circuit).
func parsePerFillRows(tsCode, sourceName string, klines []string, since time.Time) ([]model.LargeOrder, error) {
	threshold, _ := decimal.NewFromString(perFillMinAmount)
	rows := make([]model.LargeOrder, 0, len(klines))
	for _, line := range klines {
		parts := strings.Split(line, ",")
		if len(parts) < 7 {
			// malformed row (truncated CSV) — skip
			metrics.PerFillBarsTotal.WithLabelValues(sourceName, "parse_error").Inc()
			continue
		}
		// date format: "2026-07-28 09:30" (1-min bar)
		barTime, err := time.ParseInLocation("2006-01-02 15:04", parts[0], time.Local)
		if err != nil {
			metrics.PerFillBarsTotal.WithLabelValues(sourceName, "parse_error").Inc()
			continue
		}
		if !since.IsZero() && barTime.Before(since) {
			metrics.PerFillBarsTotal.WithLabelValues(sourceName, "filtered_since").Inc()
			continue
		}
		openPrice, _ := decimal.NewFromString(parts[1])
		closePrice, _ := decimal.NewFromString(parts[2])
		// vol at index 5, amount at index 6 (per klineFields2)
		volume, _ := decimal.NewFromString(parts[5])
		amount, _ := decimal.NewFromString(parts[6])
		if amount.IsZero() || amount.LessThan(threshold) {
			metrics.PerFillBarsTotal.WithLabelValues(sourceName, "filtered_below_threshold").Inc()
			continue
		}
		// Classify tier from amount. The G18.1 classifyTier expects
		// an eastmoney label ("主力" / "大单" / "中单" / "小单") and
		// amount; we sidestep the label path by calling the same
		// threshold ladder directly here. Highest qualifying tier
		// wins (5m > 1m > 500k > 200k).
		tier := classifyPerFillTier(amount)
		side := inferPerFillSide(openPrice, closePrice)
		metrics.PerFillBarsTotal.WithLabelValues(sourceName, "emitted").Inc()

		rows = append(rows, model.LargeOrder{
			TSCode:    tsCode,
			TradeTime: barTime,
			Side:      side,
			Price:     closePrice,
			Volume:    volume,
			Amount:    amount,
			Tier:      tier,
			OrderType: "1min_kline",
		})
	}
	if len(rows) == 0 {
		// All bars were dropped by the threshold / since filter.
		// The parser itself didn't fail — return (nil, nil) so
		// the caller can surface this as ErrNoData, not as a
		// parse error.
		return nil, nil
	}
	return rows, nil
}

// classifyPerFillTier picks the highest tier label the amount
// qualifies for. Thresholds match G18.1's daily-aggregate
// classifyTier but skip the label-dispatch path (no eastmoney
// 主力/大单/中单/小单 labels in 1-min kline data).
func classifyPerFillTier(amount decimal.Decimal) string {
	const (
		_5m   = "5000000" // 500 万
		_1m   = "1000000" // 100 万
		_500k = "500000"  // 50 万
	)
	fiveMillion, _ := decimal.NewFromString(_5m)
	oneMillion, _ := decimal.NewFromString(_1m)
	fiveHundredK, _ := decimal.NewFromString(_500k)
	switch {
	case amount.GreaterThanOrEqual(fiveMillion):
		return "5m"
	case amount.GreaterThanOrEqual(oneMillion):
		return "1m"
	case amount.GreaterThanOrEqual(fiveHundredK):
		return "500k"
	default:
		return "200k"
	}
}

// inferPerFillSide picks buy/sell from the bar's open→close
// direction. The 1-min kline doesn't break out buy/sell volume
// separately (the realtime `details/get` does but it's market-
// hours-only and rate-limited), so this is a price-derived
// heuristic: close > open → buy dominant, close < open → sell
// dominant. Equal → "" (caller decides default).
func inferPerFillSide(open, close decimal.Decimal) string {
	if close.IsZero() && open.IsZero() {
		return ""
	}
	if close.GreaterThan(open) {
		return "buy"
	}
	if close.LessThan(open) {
		return "sell"
	}
	return ""
}
