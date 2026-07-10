package metrics_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"alphahunter/core/metrics"
)

// uniqueJobName returns a job name that won't collide across
// tests. We suffix the current nanosecond so re-runs of the
// suite don't see each other's counter increments.
func uniqueJobName(prefix string) string {
	return prefix + "_" + time.Now().Format("150405.000000000")
}

// scrapeBody returns the /metrics body for the package-level
// Registry — a thin wrapper around the existing newScrapeRouter.
func scrapeBody(t *testing.T) string {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/metrics", gin.WrapH(metrics.Handler()))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("scrape returned %d, body=%q", w.Code, w.Body.String())
	}
	body, _ := io.ReadAll(w.Body)
	return string(body)
}

// resetJobMetrics clears all per-job counter / gauge state so a
// test starts from a known zero. Mirrors the
// metrics.HTTPRequestsTotal.Reset() pattern in metrics_test.go.
func resetJobMetrics() {
	metrics.JobRunsTotal.Reset()
	metrics.JobDurationSeconds.Reset()
	metrics.JobLastRunTimestamp.Reset()
	metrics.JobRecordsTotal.Reset()
	metrics.JobConsecutiveFailures.Reset()
}

// TestRecordJobExecution_Success verifies the success path emits
// all five metrics with the right labels and the expected values.
func TestRecordJobExecution_Success(t *testing.T) {
	resetJobMetrics()
	job := uniqueJobName("success_path")

	metrics.RecordJobExecution(job, true, 7, 250*time.Millisecond)

	if got := testutil.ToFloat64(
		metrics.JobRunsTotal.WithLabelValues(job, "success"),
	); got != 1 {
		t.Errorf("job_runs_total{status=success} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.JobRunsTotal.WithLabelValues(job, "failed"),
	); got != 0 {
		t.Errorf("job_runs_total{status=failed} = %v, want 0 (absent)", got)
	}
	if got := testutil.ToFloat64(
		metrics.JobRecordsTotal.WithLabelValues(job),
	); got != 7 {
		t.Errorf("job_records_processed_total = %v, want 7", got)
	}

	// Gauges: duration is in the 0.25s ballpark; timestamp is
	// within a few seconds of now. Loose tolerances to keep the
	// test stable across slow CI.
	if got := testutil.ToFloat64(
		metrics.JobDurationSeconds.WithLabelValues(job),
	); got < 0.20 || got > 0.40 {
		t.Errorf("job_last_duration_seconds = %v, want ~0.25", got)
	}
	ts := testutil.ToFloat64(
		metrics.JobLastRunTimestamp.WithLabelValues(job),
	)
	now := float64(time.Now().Unix())
	if ts < now-5 || ts > now+5 {
		t.Errorf("job_last_run_timestamp_seconds = %v, want ~%v (within 5s)", ts, now)
	}

	// Consecutive failures must reset to 0 on success.
	if got := testutil.ToFloat64(
		metrics.JobConsecutiveFailures.WithLabelValues(job),
	); got != 0 {
		t.Errorf("job_consecutive_failures after success = %v, want 0", got)
	}
}

// TestRecordJobExecution_Failure verifies the failure path
// increments job_runs_total{status=failed} and bumps
// job_consecutive_failures by 1.
func TestRecordJobExecution_Failure(t *testing.T) {
	resetJobMetrics()
	job := uniqueJobName("failure_path")

	metrics.RecordJobExecution(job, false, 0, 100*time.Millisecond)

	if got := testutil.ToFloat64(
		metrics.JobRunsTotal.WithLabelValues(job, "failed"),
	); got != 1 {
		t.Errorf("job_runs_total{status=failed} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.JobRunsTotal.WithLabelValues(job, "success"),
	); got != 0 {
		t.Errorf("job_runs_total{status=success} on a failed run = %v, want 0", got)
	}
	if got := testutil.ToFloat64(
		metrics.JobConsecutiveFailures.WithLabelValues(job),
	); got != 1 {
		t.Errorf("job_consecutive_failures = %v, want 1", got)
	}
}

// TestRecordJobExecution_ConsecutiveFailureSequence exercises
// the "flapping detector" gauge: 2 fails → counter=2, 1 success
// → counter=0, another fail → counter=1 again.
func TestRecordJobExecution_ConsecutiveFailureSequence(t *testing.T) {
	resetJobMetrics()
	job := uniqueJobName("consecutive")

	// Two failures in a row
	metrics.RecordJobExecution(job, false, 0, 10*time.Millisecond)
	metrics.RecordJobExecution(job, false, 0, 10*time.Millisecond)
	if got := testutil.ToFloat64(
		metrics.JobConsecutiveFailures.WithLabelValues(job),
	); got != 2 {
		t.Errorf("after 2 failures: job_consecutive_failures = %v, want 2", got)
	}

	// A success resets the counter
	metrics.RecordJobExecution(job, true, 3, 10*time.Millisecond)
	if got := testutil.ToFloat64(
		metrics.JobConsecutiveFailures.WithLabelValues(job),
	); got != 0 {
		t.Errorf("after success: job_consecutive_failures = %v, want 0", got)
	}

	// The next failure increments from 0 to 1 (not 3 — that's the
	// whole point of "consecutive" rather than "cumulative").
	metrics.RecordJobExecution(job, false, 0, 10*time.Millisecond)
	if got := testutil.ToFloat64(
		metrics.JobConsecutiveFailures.WithLabelValues(job),
	); got != 1 {
		t.Errorf("after fail-then-success-then-fail: job_consecutive_failures = %v, want 1", got)
	}

	// Cumulative counters: 2 initial fails + 1 success + 1 final
	// fail = 3 failed, 1 success. The "consecutive" gauge reset
	// to 0 between them, but the cumulative counter does NOT.
	if got := testutil.ToFloat64(
		metrics.JobRunsTotal.WithLabelValues(job, "failed"),
	); got != 3 {
		t.Errorf("cumulative job_runs_total{status=failed} = %v, want 3", got)
	}
	if got := testutil.ToFloat64(
		metrics.JobRunsTotal.WithLabelValues(job, "success"),
	); got != 1 {
		t.Errorf("cumulative job_runs_total{status=success} = %v, want 1", got)
	}
}

// TestRecordJobExecution_AppearsInScrapeOutput is an end-to-end
// guard: after RecordJobExecution runs, the resulting series must
// show up in the /metrics text-format payload (so Prometheus can
// actually scrape it). The earlier unit tests use testutil which
// bypasses the HTTP handler.
func TestRecordJobExecution_AppearsInScrapeOutput(t *testing.T) {
	resetJobMetrics()
	job := uniqueJobName("scrape_check")

	metrics.RecordJobExecution(job, true, 13, 50*time.Millisecond)
	metrics.RecordJobExecution(job, false, 0, 50*time.Millisecond)

	body := scrapeBody(t)

	mustContain := []string{
		"job_runs_total",
		"job_last_duration_seconds",
		"job_last_run_timestamp_seconds",
		"job_records_processed_total",
		"job_consecutive_failures",
	}
	for _, name := range mustContain {
		if !strings.Contains(body, name) {
			t.Errorf("/metrics payload missing %q (first 200 chars): %s",
				name, firstLines(body))
		}
	}

	// # TYPE preamble for counter vs gauge must be correct.
	if !strings.Contains(body, "# TYPE job_runs_total counter") {
		t.Errorf("job_runs_total should be a counter")
	}
	if !strings.Contains(body, "# TYPE job_last_duration_seconds gauge") {
		t.Errorf("job_last_duration_seconds should be a gauge")
	}
	if !strings.Contains(body, "# TYPE job_consecutive_failures gauge") {
		t.Errorf("job_consecutive_failures should be a gauge")
	}
}

// TestJobMetrics_LabelCardinalityDiscipline guards against
// accidentally introducing per-run labels (e.g. records_affected
// as a label, started_at as a label). Such labels would explode
// the time-series count over the lifetime of the process.
//
// Strategy: drive RecordJobExecution so all five metrics are
// populated, scrape, then parse the metric lines and assert each
// one has EXACTLY the labels in the allow-list and no more.
func TestJobMetrics_LabelCardinalityDiscipline(t *testing.T) {
	allowedJobLabels := map[string][]string{
		"job_runs_total":                 {"job", "status"},
		"job_last_duration_seconds":      {"job"},
		"job_last_run_timestamp_seconds": {"job"},
		"job_records_processed_total":    {"job"},
		"job_consecutive_failures":       {"job"},
	}

	resetJobMetrics()
	job := uniqueJobName("cardinality_check")
	metrics.RecordJobExecution(job, true, 1, time.Millisecond)
	body := scrapeBody(t)

	seen := map[string]map[string]bool{} // metricName -> labelSetKey -> present
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "job_") {
			continue
		}
		if strings.HasPrefix(line, "# ") {
			continue
		}
		openBrace := strings.Index(line, "{")
		closeBrace := strings.Index(line, "}")
		if openBrace == -1 || closeBrace == -1 || closeBrace < openBrace {
			continue
		}
		name := line[:openBrace]
		labels := line[openBrace+1 : closeBrace]
		allowed, ok := allowedJobLabels[name]
		if !ok {
			continue
		}
		presentLabels := map[string]bool{}
		for _, kv := range strings.Split(labels, ",") {
			parts := strings.SplitN(kv, "=", 2)
			if len(parts) != 2 {
				continue
			}
			presentLabels[parts[0]] = true
		}
		for _, want := range allowed {
			if !presentLabels[want] {
				t.Errorf("metric %q missing required label %q (line: %s)", name, want, line)
			}
		}
		if len(presentLabels) != len(allowed) {
			t.Errorf("metric %q has extra labels: got %v, allowed %v (line: %s)",
				name, presentLabels, allowed, line)
		}
		if seen[name] == nil {
			seen[name] = map[string]bool{}
		}
		seen[name][labels] = true
	}

	// Every metric in the allow-list must have at least one
	// emitted series — a never-emitted metric is also a
	// regression (means the wiring is broken).
	for name := range allowedJobLabels {
		if len(seen[name]) == 0 {
			t.Errorf("metric %q has no series in /metrics output", name)
		}
	}
}

// TestJobMetrics_AcceptsArbitraryJobName verifies that adding a
// new job to config.yaml automatically creates a new label
// series on first run — no code change required. This is the
// "fixed enum today, dynamic tomorrow" promise: a job name
// neither declared in code nor in any constant still works.
func TestJobMetrics_AcceptsArbitraryJobName(t *testing.T) {
	resetJobMetrics()
	job := "totally_new_job_added_to_config_2026_07_10"
	metrics.RecordJobExecution(job, true, 1, time.Millisecond)

	if got := testutil.ToFloat64(
		metrics.JobRunsTotal.WithLabelValues(job, "success"),
	); got != 1 {
		t.Errorf("unknown job name should still be accepted, got %v", got)
	}
}
