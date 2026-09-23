package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
)

// Per-fill (1-min kline) source metrics (G22.5.a, complements
// the G22.1 per-fill path).
//
// These track the per-bar outcome of a FetchPerFill call:
//   - how many 1-min kline bars the upstream returned
//   - how many were dropped by the since filter (caller's
//     cutoff was too recent)
//   - how many were dropped by the perFillMinAmount threshold
//     filter (50 万 by default)
//   - how many were emitted as LargeOrder rows
//
// Useful for: monitoring "is per-fill still emitting?" (data
// liveness), tuning perFillMinAmount (too high → too few
// rows / too low → too many noise rows), and the
// "is eastmoney kline/get reachable from the operator's
// network" health check.
//
// Cardinality:
//   - "source"     — 3 values (akshare / baostock / tencent).
//                    baostock + tencent return ErrNotImplemented
//                    for FetchPerFill, so they'll never emit
//                    any of these; kept as a label for uniform
//                    panel queries.
//   - "outcome"    — 5 values: emitted, filtered_below_threshold,
//                    filtered_since, empty, parse_error
//
// Max series: 3 × 5 = 15 for PerFillBarsTotal. Tiny.

// PerFillBarsTotal counts the per-bar outcome of every
// FetchPerFill call. outcome="emitted" means the bar passed
// both filters and was returned to the poller as a
// LargeOrder row. "filtered_below_threshold" means amount <
// perFillMinAmount (the 50 万 default). "filtered_since" means
// trade_time < caller's since cutoff. "empty" means the
// upstream returned a valid response but no bars at all (cold
// start, market closed, or pre-open). "parse_error" means
// at least one CSV row was malformed (silent skip).
var PerFillBarsTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "perfill_bars_total",
		Help: "Per-bar outcomes of FetchPerFill calls (1-min kline source), partitioned by source / outcome (emitted / filtered_below_threshold / filtered_since / empty / parse_error).",
	},
	[]string{"source", "outcome"},
)

// PerFillCallsTotal counts FetchPerFill invocations (1 per
// cron tick per code). Separate from SourceFetchTotal
// because we want a dedicated "is the per-fill poller still
// running" gauge independent of the broader source activity.
var PerFillCallsTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "perfill_calls_total",
		Help: "FetchPerFill call count, partitioned by source / status (ok / error).",
	},
	[]string{"source", "status"},
)

// PerFillLastBarTimestamp records the most recent bar's
// trade_time across all FetchPerFill calls. If this gauge
// is stale (e.g. unchanged for > 5min during trading hours)
// the per-fill poller is stuck or eastmoney kline/get is
// unreachable. Alert on time() - perfill_last_bar_timestamp
// > 300.
var PerFillLastBarTimestamp = prometheus.NewGaugeVec(
	prometheus.GaugeOpts{
		Name: "perfill_last_bar_timestamp_seconds",
		Help: "Unix timestamp of the most recent 1-min kline bar emitted by FetchPerFill, per source. Stale (> 5min during market hours) → data liveness alert.",
	},
	[]string{"source"},
)

func init() {
	Registry.MustRegister(
		PerFillBarsTotal,
		PerFillCallsTotal,
		PerFillLastBarTimestamp,
	)
}
