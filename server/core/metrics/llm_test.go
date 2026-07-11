package metrics_test

import (
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"alphahunter/core/metrics"
)

// resetLLMMetrics clears all LLM counter / histogram state. The
// histogram is a HistogramVec, so Reset() walks the entire label
// set and zeroes the buckets + count + sum.
func resetLLMMetrics() {
	metrics.LLMCallsTotal.Reset()
	metrics.LLMCallDurationSeconds.Reset()
	metrics.LLMFallbacksTotal.Reset()
}

// TestRecordLLMCallSuccess_NoFallback verifies the success path
// when the primary provider served the call directly: calls_total
// ++ under success, duration observed, fallbacks_total untouched.
func TestRecordLLMCallSuccess_NoFallback(t *testing.T) {
	resetLLMMetrics()
	metrics.RecordLLMCallSuccess("primary", "", 250*time.Millisecond)

	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("primary", "success"),
	); got != 1 {
		t.Errorf("llm_calls_total{provider=primary,status=success} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("primary", "failed"),
	); got != 0 {
		t.Errorf("llm_calls_total{provider=primary,status=failed} = %v, want 0", got)
	}
	// Histogram observation: the sum of observations is the
	// elapsed.Seconds() we passed in.
	if got := testutil.CollectAndCount(metrics.LLMCallDurationSeconds); got != 1 {
		t.Errorf("expected exactly 1 observation in histogram, got %d series count", got)
	}
	// fallbacks_total must NOT have incremented when fromProvider was empty.
	if got := testutil.CollectAndCount(metrics.LLMFallbacksTotal); got != 0 {
		t.Errorf("llm_fallbacks_total should have no series, got %d", got)
	}
}

// TestRecordLLMCallSuccess_WithFallback verifies the success path
// when a fallback provider served the call: both calls_total and
// fallbacks_total increment, fallbacks_total has the right from/to
// labels.
func TestRecordLLMCallSuccess_WithFallback(t *testing.T) {
	resetLLMMetrics()
	metrics.RecordLLMCallSuccess("fallback_provider", "primary", 500*time.Millisecond)

	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("fallback_provider", "success"),
	); got != 1 {
		t.Errorf("llm_calls_total{provider=fallback_provider,status=success} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.LLMFallbacksTotal.WithLabelValues("primary", "fallback_provider"),
	); got != 1 {
		t.Errorf("llm_fallbacks_total{from=primary,to=fallback_provider} = %v, want 1", got)
	}
}

// TestRecordLLMCallSuccess_SameFromProvider verifies the
// "from == to" case doesn't double-count: when the caller
// incorrectly passes fromProvider=provider (which would mean
// the primary actually succeeded with no fallback), the
// fallbacks_total is not incremented.
//
// This is a guard against a bug where future code passes the
// wrong label and creates a bogus "primary fell back to itself"
// series.
func TestRecordLLMCallSuccess_SameFromProvider(t *testing.T) {
	resetLLMMetrics()
	metrics.RecordLLMCallSuccess("primary", "primary", 100*time.Millisecond)

	if got := testutil.ToFloat64(
		metrics.LLMFallbacksTotal.WithLabelValues("primary", "primary"),
	); got != 0 {
		t.Errorf("llm_fallbacks_total{from=primary,to=primary} = %v, want 0 (self-fallback is not a fallback)", got)
	}
}

// TestRecordLLMCallFailure verifies the failure path: calls_total
// ++ under failed, duration untouched, fallbacks_total untouched.
func TestRecordLLMCallFailure(t *testing.T) {
	resetLLMMetrics()
	metrics.RecordLLMCallFailure("primary")

	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("primary", "failed"),
	); got != 1 {
		t.Errorf("llm_calls_total{provider=primary,status=failed} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("primary", "success"),
	); got != 0 {
		t.Errorf("llm_calls_total{provider=primary,status=success} = %v, want 0 (failure path must not touch success)", got)
	}
}

// TestRecordLLMCallTransient verifies the transient-failure path:
// same as RecordLLMCallFailure in metric terms (one
// calls_total{status=failed}++), but the semantic is "primary
// is unreliable, we may still succeed via fallback". The
// helper exists for code clarity at the wire site, not for
// metric differentiation.
func TestRecordLLMCallTransient(t *testing.T) {
	resetLLMMetrics()
	metrics.RecordLLMCallTransient("primary")

	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("primary", "failed"),
	); got != 1 {
		t.Errorf("llm_calls_total{provider=primary,status=failed} = %v, want 1", got)
	}
}

// TestLLMMetrics_AppearInScrapeOutput is the end-to-end guard:
// after the record helpers run, the three metric names + their
// TYPE preambles must show up in /metrics.
func TestLLMMetrics_AppearInScrapeOutput(t *testing.T) {
	resetLLMMetrics()
	// Trigger all three: primary success (calls_total + histogram),
	// fallback success (fallbacks_total), and a clean failure.
	metrics.RecordLLMCallSuccess("primary", "", 100*time.Millisecond)
	metrics.RecordLLMCallSuccess("fallback", "primary", 200*time.Millisecond)
	metrics.RecordLLMCallFailure("primary")

	body := scrapeBody(t)
	mustContain := []string{
		"llm_calls_total",
		"llm_call_duration_seconds",
		"llm_fallbacks_total",
	}
	for _, name := range mustContain {
		if !strings.Contains(body, name) {
			t.Errorf("/metrics payload missing %q (first 200 chars): %s",
				name, firstLines(body))
		}
	}
	if !strings.Contains(body, "# TYPE llm_calls_total counter") {
		t.Errorf("llm_calls_total should be a counter")
	}
	if !strings.Contains(body, "# TYPE llm_call_duration_seconds histogram") {
		t.Errorf("llm_call_duration_seconds should be a histogram")
	}
	if !strings.Contains(body, "# TYPE llm_fallbacks_total counter") {
		t.Errorf("llm_fallbacks_total should be a counter")
	}
}

// TestLLMMetrics_LabelCardinalityDiscipline guards against
// accidentally adding high-cardinality labels to the LLM metrics
// (e.g. model name, prompt hash, response token count).
func TestLLMMetrics_LabelCardinalityDiscipline(t *testing.T) {
	allowed := map[string][]string{
		"llm_calls_total":           {"provider", "status"},
		"llm_call_duration_seconds": {"provider"},
		"llm_fallbacks_total":       {"from", "to"},
	}

	resetLLMMetrics()
	metrics.RecordLLMCallSuccess("primary", "secondary", 50*time.Millisecond)
	metrics.RecordLLMCallFailure("primary")
	metrics.RecordLLMCallTransient("primary")
	body := scrapeBody(t)

	seen := map[string]map[string]bool{}
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "llm_") {
			continue
		}
		if strings.HasPrefix(line, "# ") {
			continue
		}
		open := strings.Index(line, "{")
		close := strings.Index(line, "}")
		if open == -1 || close == -1 || close < open {
			continue
		}
		name := line[:open]
		// Histogram emission: a histogram named `foo` produces
		// lines `foo_bucket{...,le="..."}`, `foo_sum{...}`,
		// `foo_count{...}`. The `_bucket` lines carry the
		// auto-generated `le` label (Prometheus convention),
		// which is NOT a label we control — so we skip the
		// discipline check on _bucket lines. The discipline
		// check on _sum / _count lines is enough to catch
		// user-added labels.
		if strings.HasSuffix(name, "_bucket") {
			continue
		}
		baseName := name
		for _, suffix := range []string{"_sum", "_count"} {
			if strings.HasSuffix(name, suffix) {
				baseName = strings.TrimSuffix(name, suffix)
				break
			}
		}
		want, ok := allowed[baseName]
		if !ok {
			continue
		}
		labels := line[open+1 : close]
		present := map[string]bool{}
		for _, kv := range strings.Split(labels, ",") {
			parts := strings.SplitN(kv, "=", 2)
			if len(parts) != 2 {
				continue
			}
			present[parts[0]] = true
		}
		for _, l := range want {
			if !present[l] {
				t.Errorf("metric %q missing required label %q (line: %s)", name, l, line)
			}
		}
		if len(present) != len(want) {
			t.Errorf("metric %q has extra labels: got %v, allowed %v (line: %s)",
				name, present, want, line)
		}
		if seen[baseName] == nil {
			seen[baseName] = map[string]bool{}
		}
		seen[baseName][labels] = true
	}
	for name := range allowed {
		if len(seen[name]) == 0 {
			t.Errorf("metric %q has no series in /metrics output", name)
		}
	}
}
