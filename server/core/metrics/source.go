package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
)

// Source-level metrics (G22.5.a).
//
// Every Source.Fetch* call (akshare / baostock / tencent) goes
// through source.Manager.trySources which is the single
// interception point. We wrap each attempt (primary + each
// fallback) with metrics so one wire point covers all 12
// Fetch* methods.
//
// Cardinality:
//   - "source"  — 3 values: akshare, baostock, tencent
//   - "method"  — ~12 values: FetchStockList, FetchKlineDaily,
//                 FetchDepth, FetchLargeOrder, FetchPerFill (G22.1),
//                 FetchTopList, FetchZtPool, ... (one per Source
//                 interface method)
//   - "status"  — 5 values: ok, error_transient, error_permanent,
//                 error_not_implemented, error_exhausted
//   - "kind"    — sub-status for source_errors_total only:
//                 transient, permanent, not_implemented, exhausted
//
// Max series: 3 × 12 × 5 = 180 for fetch_total; 3 × 12 × 4 = 144
// for errors_total; 3 × 12 = 36 for duration histogram.
//
// What's NOT labelled: the per-call args (ts_code, since, etc).
// A hot-tier call for 600519.SH vs 000001.SZ would otherwise
// blow up the cardinality to (3 × 12 × 5 × 100 codes) = 18k
// series. Per-code error rates are accessible via the
// job_logs / SQL route, not the metrics path.

// SourceFetchTotal counts every Source.Fetch* attempt at the
// Manager.trySources layer. `status="ok"` means the call
// returned data (rows or nil rows). Other status values
// distinguish transient (network/5xx → fallback tries next),
// permanent (4xx/parse → no fallback), not_implemented
// (provider doesn't support this method → fallback), and
// exhausted (all sources tried, all failed).
//
// Use this for: per-source fetch success rate, per-method
// volume, alert on error rate spike.
var SourceFetchTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "source_fetch_total",
		Help: "Source Fetch* call attempts, partitioned by source / method / status (ok / error_transient / error_permanent / error_not_implemented / error_exhausted).",
	},
	[]string{"source", "method", "status"},
)

// SourceErrorsTotal is the same events but tagged only with
// the error sub-status (no "ok"). Useful for alert rules
// `rate(source_errors_total[5m]) > 0.1` without having to
// filter out the ok count.
var SourceErrorsTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "source_errors_total",
		Help: "Source Fetch* call errors, partitioned by source / method / kind (transient / permanent / not_implemented / exhausted).",
	},
	[]string{"source", "method", "kind"},
)

// SourceFetchDurationSeconds observes per-source call latency.
// Includes all attempts (primary + fallbacks) so the histogram
// naturally captures fallback-slow scenarios. The default
// DefBuckets (5ms - 10s) match the existing
// HTTPRequestDurationSeconds; akshare eastmoney calls are
// typically 200-800ms, tushare 100-400ms.
var SourceFetchDurationSeconds = prometheus.NewHistogramVec(
	prometheus.HistogramOpts{
		Name:    "source_fetch_duration_seconds",
		Help:    "Source Fetch* call latency in seconds, partitioned by source / method. Includes all attempts (primary + fallbacks).",
		Buckets: prometheus.DefBuckets,
	},
	[]string{"source", "method"},
)

// SourceFallbackUsedTotal counts the number of times a
// fallback source returned the result (i.e. primary failed
// with a transient error AND fallback succeeded). High values
// = primary is degraded, fallback is carrying load.
var SourceFallbackUsedTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "source_fallback_used_total",
		Help: "Source Fetch* calls where primary failed transient and a fallback succeeded. Partitioned by method / fallback_source (the fallback that actually returned).",
	},
	[]string{"method", "fallback_source"},
)

func init() {
	Registry.MustRegister(
		SourceFetchTotal,
		SourceErrorsTotal,
		SourceFetchDurationSeconds,
		SourceFallbackUsedTotal,
	)
}
