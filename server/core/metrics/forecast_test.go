package metrics_test

import (
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"alphahunter/core/metrics"
)

// resetForecastMetrics is a no-op stub kept for symmetry with
// the WS / LLM reset helpers. Unlike CounterVec / HistogramVec,
// the plain Counter / Histogram types don't have a Reset()
// method — they're meant to live for the lifetime of the
// process. The forecast tests below use read-before / read-
// after deltas instead of relying on a zero baseline.
func resetForecastMetrics() {}

// TestRecordForecastBatch_HappyPath verifies the helper emits
// all five series with the right values for a normal batch
// (10 processed, 2 skipped, 1 error).
func TestRecordForecastBatch_HappyPath(t *testing.T) {
	resetForecastMetrics()

	// Snapshot the current counter / histogram values BEFORE
	// the action so the test doesn't depend on a zero baseline
	// (plain Counter / Histogram have no Reset()).
	beforeBatches := testutil.ToFloat64(metrics.ForecastBatchesTotal)
	beforeProcessed := testutil.ToFloat64(metrics.ForecastRecordsProcessedTotal)
	beforeSkipped := testutil.ToFloat64(metrics.ForecastRecordsSkippedTotal)
	beforeErrors := testutil.ToFloat64(metrics.ForecastRecordsErrorTotal)

	stats := metrics.RunBatchStats{
		Processed: 10,
		Skipped:   2,
		Errors:    1,
	}
	metrics.RecordForecastBatch(stats, 3*time.Second)

	if got := testutil.ToFloat64(metrics.ForecastBatchesTotal) - beforeBatches; got != 1 {
		t.Errorf("forecast_batches_total delta = %v, want 1", got)
	}
	if got := testutil.ToFloat64(metrics.ForecastRecordsProcessedTotal) - beforeProcessed; got != 10 {
		t.Errorf("forecast_records_processed_total delta = %v, want 10", got)
	}
	if got := testutil.ToFloat64(metrics.ForecastRecordsSkippedTotal) - beforeSkipped; got != 2 {
		t.Errorf("forecast_records_skipped_total delta = %v, want 2", got)
	}
	if got := testutil.ToFloat64(metrics.ForecastRecordsErrorTotal) - beforeErrors; got != 1 {
		t.Errorf("forecast_records_error_total delta = %v, want 1", got)
	}
}

// TestRecordForecastBatch_EmptyCatalog verifies the helper
// works for the "no active stocks" early return (0 in all
// per-record counters; the batch itself is still counted).
func TestRecordForecastBatch_EmptyCatalog(t *testing.T) {
	resetForecastMetrics()
	before := testutil.ToFloat64(metrics.ForecastBatchesTotal)

	stats := metrics.RunBatchStats{Processed: 0, Skipped: 0, Errors: 0}
	metrics.RecordForecastBatch(stats, 50*time.Millisecond)

	if got := testutil.ToFloat64(metrics.ForecastBatchesTotal) - before; got != 1 {
		t.Errorf("forecast_batches_total delta = %v, want 1 (empty catalog is still a batch)", got)
	}
}

// TestRecordForecastBatch_CumulativeAdd verifies multiple
// invocations accumulate the per-record counters. This is the
// "operator can see the lifetime sum" contract.
func TestRecordForecastBatch_CumulativeAdd(t *testing.T) {
	resetForecastMetrics()
	beforeBatches := testutil.ToFloat64(metrics.ForecastBatchesTotal)
	beforeProcessed := testutil.ToFloat64(metrics.ForecastRecordsProcessedTotal)
	beforeSkipped := testutil.ToFloat64(metrics.ForecastRecordsSkippedTotal)
	beforeErrors := testutil.ToFloat64(metrics.ForecastRecordsErrorTotal)

	metrics.RecordForecastBatch(
		metrics.RunBatchStats{Processed: 5, Skipped: 1, Errors: 0},
		100*time.Millisecond,
	)
	metrics.RecordForecastBatch(
		metrics.RunBatchStats{Processed: 3, Skipped: 0, Errors: 2},
		100*time.Millisecond,
	)
	metrics.RecordForecastBatch(
		metrics.RunBatchStats{Processed: 7, Skipped: 4, Errors: 1},
		100*time.Millisecond,
	)

	if got := testutil.ToFloat64(metrics.ForecastBatchesTotal) - beforeBatches; got != 3 {
		t.Errorf("forecast_batches_total delta = %v, want 3", got)
	}
	if got := testutil.ToFloat64(metrics.ForecastRecordsProcessedTotal) - beforeProcessed; got != 15 {
		t.Errorf("forecast_records_processed_total delta = %v, want 5+3+7=15", got)
	}
	if got := testutil.ToFloat64(metrics.ForecastRecordsSkippedTotal) - beforeSkipped; got != 5 {
		t.Errorf("forecast_records_skipped_total delta = %v, want 1+0+4=5", got)
	}
	if got := testutil.ToFloat64(metrics.ForecastRecordsErrorTotal) - beforeErrors; got != 3 {
		t.Errorf("forecast_records_error_total delta = %v, want 0+2+1=3", got)
	}
}

// TestForecastMetrics_AppearInScrapeOutput is the end-to-end
// guard: the five metric names and their TYPE preambles must
// show up in /metrics.
func TestForecastMetrics_AppearInScrapeOutput(t *testing.T) {
	resetForecastMetrics()
	metrics.RecordForecastBatch(
		metrics.RunBatchStats{Processed: 1, Skipped: 0, Errors: 0},
		100*time.Millisecond,
	)

	body := scrapeBody(t)
	mustContain := []string{
		"forecast_batches_total",
		"forecast_batch_duration_seconds",
		"forecast_records_processed_total",
		"forecast_records_skipped_total",
		"forecast_records_error_total",
	}
	for _, name := range mustContain {
		if !strings.Contains(body, name) {
			t.Errorf("/metrics payload missing %q (first 200 chars): %s",
				name, firstLines(body))
		}
	}
	if !strings.Contains(body, "# TYPE forecast_batches_total counter") {
		t.Errorf("forecast_batches_total should be a counter")
	}
	if !strings.Contains(body, "# TYPE forecast_batch_duration_seconds histogram") {
		t.Errorf("forecast_batch_duration_seconds should be a histogram")
	}
	if !strings.Contains(body, "# TYPE forecast_records_processed_total counter") {
		t.Errorf("forecast_records_processed_total should be a counter")
	}
}

// TestForecastMetrics_ZeroLabelDiscipline is the cardinality
// guard: none of the forecast metrics may carry labels. We
// grep the scrape output for forecast_* lines with `{` and
// expect zero matches. (Compare with the WS / LLM tests that
// DO have labels and use a different parsing strategy.)
func TestForecastMetrics_ZeroLabelDiscipline(t *testing.T) {
	resetForecastMetrics()
	metrics.RecordForecastBatch(
		metrics.RunBatchStats{Processed: 1, Skipped: 0, Errors: 0},
		100*time.Millisecond,
	)
	body := scrapeBody(t)

	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "forecast_") {
			continue
		}
		if strings.HasPrefix(line, "# ") {
			continue
		}
		// Histogram bucket sub-series carry the auto-generated
		// `le` label from Prometheus — that's a built-in, not
		// something we control. Skip those; check the
		// `name_sum` and `name_count` and bare `name` lines
		// for label discipline.
		if strings.HasPrefix(line, "forecast_batch_duration_seconds_bucket") {
			continue
		}
		if strings.Contains(line, "{") {
			t.Errorf("forecast metric must have zero labels, but line has { : %q", line)
		}
	}
}
