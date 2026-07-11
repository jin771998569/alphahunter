package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Forecast batch metrics (Phase G13.6.4c).
//
// Exposed series:
//
//	forecast_batches_total             counter
//	forecast_batch_duration_seconds    histogram
//	forecast_records_processed_total   counter
//	forecast_records_skipped_total     counter
//	forecast_records_error_total       counter
//
// Why forecast-specific metrics when jobs/ already exposes
// job_runs_total / job_records_processed_total? The per-job
// counters track *processed* count and *last duration* only —
// they don't distinguish between "we wrote a prediction" and
// "we skipped because this code doesn't have 6+ kline rows" or
// "the engine errored on this one". Those three outcomes have
// very different operational meanings:
//
//   - processed means the model is actually producing output
//   - skipped means upstream data shape changed (caller
//     usually wants to know if this is climbing — the catalog
//     is shrinking, etc.)
//   - error means the model runtime is unhealthy on a specific
//     input — usually upstream feature drift
//
// A flat processed-count metric loses all three signals.
// Hence the per-outcome counters.
//
// Cardinality: no labels. All five series are scalars; the
// "labels" (model_name, horizon, predict_date) are pinned per
// process via the engine config, so they don't need to be in
// the metric name. If we ever run multiple models in the same
// process (currently not the case — single Engine per
// ForecastService), we'd add a `model` label then. For now,
// zero-label keeps dashboards trivial.
var (
	// ForecastBatchesTotal counts RunOnce invocations (both
	// the "completed" path and the "catalog read failed" path).
	// A success-vs-failed label was considered and dropped: the
	// only failure is the catalog read at the top, and the
	// job_runs_total{status=failed} counter at the cron layer
	// already covers it. Don't double-track.
	ForecastBatchesTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "forecast_batches_total",
			Help: "Total RunOnce invocations of the forecast batch job.",
		},
	)

	// ForecastBatchDurationSeconds is the wall time of each
	// RunOnce call. The default Prometheus buckets (5ms–10s)
	// are NOT appropriate for batch runs that touch thousands
	// of rows — we use a custom bucket layout that spans
	// 100ms–10min, the realistic range for 1k–10k candidates.
	ForecastBatchDurationSeconds = prometheus.NewHistogram(
		prometheus.HistogramOpts{
			Name: "forecast_batch_duration_seconds",
			Help: "RunOnce wall time in seconds, end-to-end (catalog read + per-record predict + DB writes).",
			Buckets: []float64{
				0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600,
			},
		},
	)

	// ForecastRecordsProcessedTotal counts successful
	// prediction rows written across all batches.
	ForecastRecordsProcessedTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "forecast_records_processed_total",
			Help: "Cumulative successful prediction rows written across all RunOnce invocations.",
		},
	)

	// ForecastRecordsSkippedTotal counts per-record skips
	// (insufficient kline history, bad horizon, bad ts_code).
	// A rising skipped rate means upstream data shape is
	// changing — typically a sign of new listings or a kline
	// sync regression.
	ForecastRecordsSkippedTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "forecast_records_skipped_total",
			Help: "Cumulative per-record skips (insufficient kline / bad input).",
		},
	)

	// ForecastRecordsErrorTotal counts per-record engine
	// errors that didn't stop the batch. A rising error rate
	// while processed count is flat is the canonical signal
	// of model runtime degradation.
	ForecastRecordsErrorTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "forecast_records_error_total",
			Help: "Cumulative per-record forecast engine errors that did not stop the batch.",
		},
	)
)

func init() {
	Registry.MustRegister(
		ForecastBatchesTotal,
		ForecastBatchDurationSeconds,
		ForecastRecordsProcessedTotal,
		ForecastRecordsSkippedTotal,
		ForecastRecordsErrorTotal,
	)
}

// RecordForecastBatch is the entry point for a completed
// RunOnce invocation. stats provides the per-outcome counts
// (Total / Processed / Skipped / Errors); elapsed is the wall
// time. stats.Total is intentionally NOT emitted as its own
// metric — it's the sum of Processed + Skipped + Errors and
// derivable in PromQL.
//
// Wire site: service/forecast_service.go RunOnce, at every
// return point.
func RecordForecastBatch(stats RunBatchStats, elapsed time.Duration) {
	ForecastBatchesTotal.Inc()
	ForecastBatchDurationSeconds.Observe(elapsed.Seconds())
	ForecastRecordsProcessedTotal.Add(float64(stats.Processed))
	ForecastRecordsSkippedTotal.Add(float64(stats.Skipped))
	ForecastRecordsErrorTotal.Add(float64(stats.Errors))
}

// RunBatchStats mirrors the per-outcome counts from
// service.RunStats but lives in core/metrics to keep the
// metrics package free of service-package imports. We could
// just import service.RunStats, but that would create a
// service → metrics → service cycle (metrics is already
// imported by service for the wire call).
//
// Keeping the shape identical means the wire site is a
// one-liner: metrics.RecordForecastBatch(metrics.RunBatchStats{...},
// elapsed).
type RunBatchStats struct {
	Processed int
	Skipped   int
	Errors    int
}
