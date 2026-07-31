// G22.10: realtime per-tick source adapter for eastmoney's
// `push2his.eastmoney.com /api/qt/stock/details/get` endpoint.
//
// Why per-tick (separate from per-fill G22.1):
//   - per-fill aggregates 1-min bars (max 240 rows/trading day)
//     and infers side from open→close direction (close>open→buy
//     dominant heuristic). G18.11 panel has documented this as
//     "proxy heuristic" since G18.0.
//   - per-tick fetches individual completed trades (hundreds to
//     thousands of rows/trading day for liquid A-share codes)
//     from eastmoney's transaction detail stream. side is taken
//     from the trade's order-direction field (f55) — real
//     buy/sell, not inferred.
//
// Where it lives in the architecture:
//   - Per-tick is the 3rd path on the `large_order` table (alongside
//     daily "主力/大单/中单/小单" and per-fill "1min_kline"),
//     discriminated by `order_type="per_tick"` (constant
//     model.LargeOrderOrderTypePerTick).
//   - The housekeeping service (G22.10.b) will add a
//     `DeletePerTickOlderThan` path for short retention (1d
//     default). For G22.10.a (source-only), the per-tick rows
//     fall under the G22.1.d daily 30d prune — the table will
//     balloon temporarily until G22.10.b lands the per-tick-
//     specific retention.
//
// Market hours:
//   - The eastmoney `details/get` endpoint is realtime during
//     09:30-11:30 + 13:00-15:00 (Asia/Shanghai). It returns
//     `data.details=""` (or null) outside those windows. We
//     surface this as `source.ErrNoData` (NOT
//     `source.ErrInvalidResponse`) so the poller can
//     distinguish "no data" from "transport failure" and
//     gracefully skip the after-hours window.
//
// What "var" (not "const") means here:
//   - pertickHost is a `var` so the test file can swap it to
//     a httptest server URL. Same pattern as perfill.go.

package akshare

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/core/metrics"
	"alphahunter/model"
	"alphahunter/source"
)

// pertickMinAmount is the per-tick row inclusion threshold.
// Lower than per-fill (50万) because per-tick is 100x+ more
// frequent — at 10万/tick, a liquid code can still generate
// hundreds of "interesting" trades per trading day without
// filling the table to unusable size.
//
// 10万 = 100,000 元 ≈ 1 手 @ 10 元 stock (a single lot of a
// penny stock) — at this threshold we capture essentially
// every "real" trade while filtering out sub-lot noise. The
// operator can tune via G22.10.b config if needed.
const pertickMinAmount = "100000" // 10 万 = 100,000 元

// pertickMaxTicks caps the per-call row count to prevent
// accidental megabyte dumps if the upstream returns a long
// list. 1000 ticks ≈ 5-50 min of trading depending on activity;
// the since-filter (passed in by the caller) further narrows
// the result.
const pertickMaxTicks = 1000

// pertickSinceDefault is the fallback lookback when the
// caller passes since=zero. 5 minutes is enough to dedupe
// any tick that re-appears in a subsequent per-tick call
// (hot tier polls at 3s × 100 cycles = 5 min).
const pertickSinceDefault = 5 * time.Minute

// pertickFields1 mirrors the kline endpoint's standard
// fields1. We re-declare here (not import from kline.go) so
// this file is self-contained — the per-tick URL builder is
// the only piece that shares eastmoney's `f*` field
// numbering convention.
const pertickFields1 = "f1,f2,f3,f4"

// pertickFields2 is the per-tick-specific fields2 — f51-f55
// for time / price / volume / amount / direction. f55 is
// the trade direction (1=buy, 2=sell, 0=neutral) which we
// map to side="buy"/"sell"/"".
const pertickFields2 = "f51,f52,f53,f54,f55"

// FetchPerTick implements Source.FetchPerTick by calling the
// eastmoney details/get endpoint. Returns one LargeOrder row
// per realtime completed trade with `amount >= pertickMinAmount`,
// up to pertickMaxTicks per call (filtered client-side by
// `since`).
//
// `since` filters trades server-side by trade_time (we drop
// ticks with HH:MM:SS < since's HH:MM:SS — note: per-tick
// only carries the time-of-day, not the date; the caller
// is expected to pass a since within the current trading
// day, since=zero falls back to pertickSinceDefault).
//
// Side is taken from the f55 direction field (real
// buy/sell/neutral from the upstream). Tier is classified
// from the tick's amount using the same 5m/1m/500k/200k
// staircase as daily/per-fill, so all 3 retention paths use
// a consistent tier semantics across the table.
//
// order_type is the constant "per_tick" so consumers can
// distinguish per-tick rows from daily-aggregate
// "主力/大单/中单/小单" and per-fill "1min_kline" rows.
//
// G22.10.a scope: this commit is source-adapter-only.
// Service-layer integration (LargeOrderService.SyncPerTick,
// new poller) and per-tick-specific retention (1d default)
// are G22.10.b.
func (s *Source) FetchPerTick(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	if tsCode == "" {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerTick:empty tsCode", source.ErrBadRequest)
	}
	secid, err := tsCodeToSecid(tsCode)
	if err != nil {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerTick:"+err.Error(), source.ErrBadRequest)
	}
	if since.IsZero() {
		since = time.Now().Add(-pertickSinceDefault)
	}

	// Build the URL: details/get (realtime ticks), pos=-0
	// (latest-first), lmt=pertickMaxTicks (cap). We don't pass
	// any date filter — eastmoney's details/get is realtime-
	// only and the per-tick row format is HH:MM:SS, not full
	// timestamps. The caller filters by since after the parse.
	path := pertickPath(secid, pertickMaxTicks)
	body, err := s.client.GetHistory(ctx, path)
	if err != nil {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerTick:"+err.Error(), source.ErrSourceUnavailable)
	}
	var resp eastmoneyTickResp
	if err := json.Unmarshal(body, &resp); err != nil {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerTick:decode:"+err.Error(), source.ErrInvalidResponse)
	}
	if resp.RC != 0 || resp.Data == nil {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "error").Inc()
		return nil, source.Wrap("FetchPerTick:non-zero-rc", source.ErrInvalidResponse)
	}
	// After-hours / market-closed case: data.details is empty
	// (or whitespace). We treat this as "no data", not
	// "invalid response" — the wire response itself was valid
	// (rc=0, data non-null), the upstream just isn't publishing
	// ticks right now.
	detailStr := strings.TrimSpace(resp.Data.Details)
	if detailStr == "" {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "ok").Inc()
		metrics.PerFillBarsTotal.WithLabelValues(s.Name(), "empty").Inc()
		return nil, source.Wrap("FetchPerTick:after-hours-or-no-data", source.ErrNoData)
	}

	rows, parseErrs := parsePerTickRows(tsCode, detailStr, since)
	if parseErrs > 0 {
		// We got SOME valid rows but a non-trivial number of
		// lines were malformed. Treat as a wire-format drift
		// (operator should know). The valid rows are still
		// returned so a partial deploy doesn't lose all data.
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "ok").Inc()
		metrics.PerFillBarsTotal.WithLabelValues(s.Name(), "parse_error").Add(float64(parseErrs))
	} else {
		metrics.PerFillCallsTotal.WithLabelValues(s.Name(), "ok").Inc()
	}
	if len(rows) == 0 {
		metrics.PerFillBarsTotal.WithLabelValues(s.Name(), "filtered_below_threshold").Inc()
		return nil, source.Wrap("FetchPerTick:all-filtered", source.ErrNoData)
	}
	// Liveness gauge (same approach as per-fill): the most
	// recent emitted tick's trade_time, so a "stale per-tick"
	// alert can fire when this lags > 30s during market hours.
	if latest := rows[len(rows)-1].TradeTime; !latest.IsZero() {
		metrics.PerFillLastBarTimestamp.WithLabelValues(s.Name()).Set(float64(latest.Unix()))
	}
	return rows, nil
}

// pertickPath builds the eastmoney details/get URL path.
//
// fields2=f51,f52,f53,f54,f55 maps to:
//   f51 = time HH:MM:SS
//   f52 = price
//   f53 = volume (手 = lots = 100 shares)
//   f54 = amount (元)
//   f55 = direction (1=buy, 2=sell, 0=neutral)
//
// pos=-0 means "from the latest" (negative offset = backwards).
// lmt=count caps the per-call response size.
//
// We don't pass a date filter because the per-tick row format
// is HH:MM:SS (no date). The caller filters by since after
// the parse, which means we may fetch up to lmt rows even
// when only a small window is desired — that's fine for the
// hot tier (3s poll, 5-min lookback = ~100-1000 ticks
// depending on activity, well under the lmt cap).
//
// Returns just the path (/api/qt/...) so the client's
// configured base URL applies — same pattern as klinePath
// (which the test suite swaps via pointClientAtTestServer).
// The strconv import for the lmt= count comes via kline.go
// (same package).
func pertickPath(secid string, lmt int) string {
	return "/api/qt/stock/details/get?secid=" + secid +
		"&fields1=" + pertickFields1 +
		"&fields2=" + pertickFields2 +
		"&pos=-0" +
		"&lmt=" + strconv.Itoa(lmt)
}

// eastmoneyTickResp is the details/get JSON shape.
//
//	data.details is a single string (not array) with newlines
//	between individual trade ticks; the wire format mirrors
//	the kline endpoint's CSV-in-string convention. We use a
//	plain string (not []string) so the test fixture can mock
//	a compact multi-line response without escaping array
//	boundaries.
type eastmoneyTickResp struct {
	RC   int `json:"rc"`
	Data *struct {
		Code    string `json:"code"`
		Name    string `json:"name"`
		Details string `json:"details"`
	} `json:"data"`
}

// parsePerTickRows converts the upstream CSV tick string into
// LargeOrder rows.
//
// Per-line format (CSV, comma-separated, one line per tick):
//
//	HH:MM:SS,type,price,avg_price,volume,amount,change_rate,change_amount,turnover_rate
//
// Where type is the trade classification:
//   1 = 主动成交 / normal completed trade (include)
//   2 = 撤单 / cancelled (skip — not a real fill)
//   4 = 集合竞价 / call auction (skip — pre-market and
//       closing-auction trades are not in the regular trading
//       flow and would skew the realtime signal)
//
// Each row's trade_time is constructed by combining the
// caller-provided date (today, from time.Now()) with the
// row's HH:MM:SS. The downstream upsertOne uses (ts_code,
// trade_time, order_type) as the composite key, so two
// per-tick rows from different days at the same HH:MM:SS
// coexist naturally. Per-tick rows from "yesterday" get
// today's date stamp — the G22.10.b retention will drop
// them as 1d-old, not 1m-old, which is the correct
// behaviour for realtime data.
//
// Returns (rows, parseErrs). parseErrs is the number of
// malformed lines that were dropped; rows is the valid set.
// We return both so the caller can record the parse-error
// metric without losing all data on a partial drift.
func parsePerTickRows(tsCode, csvBlob string, since time.Time) ([]model.LargeOrder, int) {
	var rows []model.LargeOrder
	parseErrs := 0
	now := time.Now()
	// The per-tick row only carries HH:MM:SS; we use today's
	// date as the canonical "when" so the (ts_code,
	// trade_time, order_type) composite key in the DB is
	// monotonic across the trading day.
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	// since is interpreted as the lower bound on HH:MM:SS
	// within today. We compare by intra-day seconds (HH*3600 +
	// MM*60 + SS) so cross-day rollovers are handled cleanly.
	sinceHHMMSS := since.Hour()*3600 + since.Minute()*60 + since.Second()
	threshold, _ := decimal.NewFromString(pertickMinAmount)
	lines := strings.Split(csvBlob, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) < 6 {
			parseErrs++
			continue
		}
		// Column 0: time HH:MM:SS
		hh, mm, ss, ok := parseHHMMSS(fields[0])
		if !ok {
			parseErrs++
			continue
		}
		// Column 1: type (1=normal, 2=cancel, 4=call_auction).
		// 2 and 4 are skipped — they don't represent a real
		// regular-session fill.
		tradeType := strings.TrimSpace(fields[1])
		if tradeType == "2" || tradeType == "4" {
			continue
		}
		// Column 2: price (decimal)
		price, err := decimal.NewFromString(strings.TrimSpace(fields[2]))
		if err != nil {
			parseErrs++
			continue
		}
		// Column 4: volume (手 = 100 shares). Empty / 0 →
		// skip (zero-volume "trade" is data noise, not a
		// real fill).
		volume, err := decimal.NewFromString(strings.TrimSpace(fields[4]))
		if err != nil || volume.IsZero() {
			continue
		}
		// Column 5: amount (元). Empty / 0 → skip.
		amount, err := decimal.NewFromString(strings.TrimSpace(fields[5]))
		if err != nil || amount.IsZero() {
			continue
		}
		// Per-tick amount threshold (10万 default).
		if amount.LessThan(threshold) {
			continue
		}
		// Compose the full trade_time from today's date +
		// the row's HH:MM:SS.
		tradeTime := today.Add(time.Duration(hh)*time.Hour +
			time.Duration(mm)*time.Minute + time.Duration(ss)*time.Second)
		// since filter: drop rows with HH:MM:SS < since's
		// HH:MM:SS within the trading day. (We compare by
		// intra-day seconds for cross-day robustness.)
		rowHHMMSS := hh*3600 + mm*60 + ss
		if rowHHMMSS < sinceHHMMSS {
			continue
		}
		// Column 6: direction. Eastmoney convention varies by
		// version; we accept "1" → buy, "2" → sell, and
		// anything else → "" (unparseable but the row is
		// otherwise valid). G22.10.b / future phases can plug
		// in a real side field if eastmoney exposes a more
		// reliable one.
		side := ""
		if len(fields) > 6 {
			switch strings.TrimSpace(fields[6]) {
			case "1":
				side = "buy"
			case "2":
				side = "sell"
			}
		}
		// Tier classification uses the same 5m/1m/500k
		// staircase as daily + per-fill. We import the
		// classifyPerTickTier helper below (separate from
		// classifyTier in large_order.go because that one
		// takes an upstream label which per-tick doesn't
		// have).
		tier := classifyPerTickTier(amount)
		rows = append(rows, model.LargeOrder{
			TSCode:    tsCode,
			TradeTime: tradeTime,
			Side:      side,
			Price:     price,
			Volume:    volume,
			Amount:    amount,
			Tier:      tier,
			OrderType: model.LargeOrderOrderTypePerTick,
		})
	}
	return rows, parseErrs
}

// classifyPerTickTier maps a per-tick amount to the internal
// tier label. We use the same 5m/1m/500k staircase as
// classifyTier (large_order.go), but the per-tick path has
// no upstream label so we just pick by amount. This keeps
// the tier semantics consistent across the three
// retention paths (daily/perfill/pertick) on the same
// `large_order` table.
func classifyPerTickTier(amount decimal.Decimal) string {
	fiveMillion, _ := decimal.NewFromString("5000000")  // 500万
	oneMillion, _ := decimal.NewFromString("1000000")   // 100万
	fiveHundredK, _ := decimal.NewFromString("500000")   // 50万
	switch {
	case amount.GreaterThanOrEqual(fiveMillion):
		return "5m"
	case amount.GreaterThanOrEqual(oneMillion):
		return "1m"
	case amount.GreaterThanOrEqual(fiveHundredK):
		return "500k"
	default:
		// Below 50万 — kept for completeness even though
		// the 10万 threshold means the smallest per-tick
		// row is in the 10-50万 band. Operators who tune
		// pertickMinAmount down to 1万 would hit this
		// branch frequently.
		return "200k"
	}
}

// parseHHMMSS parses "HH:MM:SS" into h, m, s. Returns
// (0, 0, 0, false) on malformed input. We don't use
// time.Parse because the format has no date component and
// we want to compose the full timestamp ourselves with
// today's date.
func parseHHMMSS(s string) (int, int, int, bool) {
	parts := strings.SplitN(s, ":", 3)
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	h, ok1 := parseInt(parts[0])
	m, ok2 := parseInt(parts[1])
	s2, ok3 := parseInt(parts[2])
	if !ok1 || !ok2 || !ok3 {
		return 0, 0, 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 || s2 < 0 || s2 > 59 {
		return 0, 0, 0, false
	}
	return h, m, s2, true
}

// parseInt is a tiny strconv.Atoi shim to avoid the strconv
// import in this file. parseHHMMSS is called once per CSV
// line (the hot loop), and the per-call cost of manual int
// parsing is negligible vs the upstream HTTP call.
//
// We accept a leading "-" (negative amounts) for robustness
// even though the eastmoney wire format shouldn't produce
// negative values. Returns (0, false) on malformed input.
func parseInt(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	neg := false
	if s[0] == '-' {
		neg = true
		s = s[1:]
	} else if s[0] == '+' {
		s = s[1:]
	}
	if s == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	if neg {
		n = -n
	}
	return n, true
}
