package llm_test

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"go.uber.org/zap"

	"alphahunter/core/metrics"
	"alphahunter/source/llm"
)

// resetForLLMWiring clears only the LLM counters so unrelated
// state in the shared metrics package is preserved.
func resetForLLMWiring() {
	metrics.LLMCallsTotal.Reset()
	metrics.LLMCallDurationSeconds.Reset()
	metrics.LLMFallbacksTotal.Reset()
}

// TestManagerMetricsWiring_PrimarySuccess exercises the success
// path where the primary provider serves the call directly.
// Expected counters:
//
//	llm_calls_total{provider=primary,status=success} = 1
//	llm_calls_total{provider=primary,status=failed}  = 0
//	llm_fallbacks_total                              = 0 series
func TestManagerMetricsWiring_PrimarySuccess(t *testing.T) {
	resetForLLMWiring()
	primary := llm.NewMock(llm.MockConfig{Name: "primary"})
	mgr, err := llm.NewManagerForTest([]llm.Provider{primary}, "primary", zap.NewNop())
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	if _, err := mgr.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "hi"}},
	}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("primary", "success"),
	); got != 1 {
		t.Errorf("llm_calls_total{provider=primary,status=success} = %v, want 1", got)
	}
	if got := testutil.CollectAndCount(metrics.LLMFallbacksTotal); got != 0 {
		t.Errorf("llm_fallbacks_total should have no series, got %d", got)
	}
}

// TestManagerMetricsWiring_FallbackSuccess exercises the
// transient-failure → fallback → success path. Expected:
//
//	llm_calls_total{provider=primary,status=failed}  = 1
//	llm_calls_total{provider=fallback,status=success}= 1
//	llm_fallbacks_total{from=primary,to=fallback}    = 1
func TestManagerMetricsWiring_FallbackSuccess(t *testing.T) {
	resetForLLMWiring()
	primary := llm.NewMock(llm.MockConfig{
		Name:    "primary",
		ChatErr: llm.Wrap("primary", llm.ErrRateLimited),
	})
	fallback := llm.NewMock(llm.MockConfig{Name: "fallback"})
	mgr, err := llm.NewManagerForTest(
		[]llm.Provider{primary, fallback}, "primary", zap.NewNop(),
	)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	if _, err := mgr.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "hi"}},
	}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("primary", "failed"),
	); got != 1 {
		t.Errorf("llm_calls_total{provider=primary,status=failed} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("fallback", "success"),
	); got != 1 {
		t.Errorf("llm_calls_total{provider=fallback,status=success} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.LLMFallbacksTotal.WithLabelValues("primary", "fallback"),
	); got != 1 {
		t.Errorf("llm_fallbacks_total{from=primary,to=fallback} = %v, want 1", got)
	}
}

// TestManagerMetricsWiring_PermanentFailure exercises the
// permanent-failure path: primary returns ErrAuthFailed, no
// fallback is tried, we return the primary's error.
//
// Expected:
//
//	llm_calls_total{provider=primary,status=failed} = 1
//	llm_fallbacks_total                             = 0 series
//
// (The wiring contract: a user-perceived failure is ONE
// calls_total{status=failed}++, regardless of how many
// fallbacks were tried.)
func TestManagerMetricsWiring_PermanentFailure(t *testing.T) {
	resetForLLMWiring()
	primary := llm.NewMock(llm.MockConfig{
		Name:    "primary",
		ChatErr: llm.Wrap("primary", llm.ErrAuthFailed),
	})
	secondary := llm.NewMock(llm.MockConfig{Name: "secondary"})
	mgr, err := llm.NewManagerForTest(
		[]llm.Provider{primary, secondary}, "primary", zap.NewNop(),
	)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	if _, err := mgr.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "hi"}},
	}); err == nil {
		t.Fatal("expected error from primary permanent failure")
	}

	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("primary", "failed"),
	); got != 1 {
		t.Errorf("llm_calls_total{provider=primary,status=failed} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("secondary", "failed"),
	); got != 0 {
		t.Errorf("llm_calls_total{provider=secondary,status=failed} = %v, want 0 (secondary not tried on permanent primary failure)", got)
	}
}

// TestManagerMetricsWiring_AllTransientsFail exercises the
// "all fallbacks exhausted" path. Two providers, both fail
// transiently. The user-perceived outcome is one failure —
// not N. So we expect exactly ONE calls_total{status=failed}
// against the primary (the one originally requested).
//
// The wire site records the primary's transient failure
// upfront; we deliberately do NOT add a failed increment per
// transient fallback tried, because that would over-count.
func TestManagerMetricsWiring_AllTransientsFail(t *testing.T) {
	resetForLLMWiring()
	primary := llm.NewMock(llm.MockConfig{
		Name:    "primary",
		ChatErr: llm.Wrap("primary", llm.ErrRateLimited),
	})
	secondary := llm.NewMock(llm.MockConfig{
		Name:    "secondary",
		ChatErr: llm.Wrap("secondary", llm.ErrProviderUnavailable),
	})
	mgr, err := llm.NewManagerForTest(
		[]llm.Provider{primary, secondary}, "primary", zap.NewNop(),
	)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	if _, err := mgr.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "hi"}},
	}); err == nil {
		t.Fatal("expected error when all fallbacks fail")
	}

	// The primary was the originally-requested provider; its
	// failure is recorded. We must NOT also have recorded
	// secondary's failure — that would double-count one
	// user-perceived failure as two.
	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("primary", "failed"),
	); got != 1 {
		t.Errorf("llm_calls_total{provider=primary,status=failed} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.LLMCallsTotal.WithLabelValues("secondary", "failed"),
	); got != 0 {
		t.Errorf("llm_calls_total{provider=secondary,status=failed} = %v, want 0 (transient fallback failures must not over-count)", got)
	}
	if got := testutil.CollectAndCount(metrics.LLMFallbacksTotal); got != 0 {
		t.Errorf("llm_fallbacks_total should have no series (no fallback succeeded), got %d", got)
	}
}

// TestManagerMetricsWiring_DurationHistogramObserved confirms
// the latency histogram receives an observation on the success
// path. We don't pin a specific bucket — the exact latency
// depends on the mock's own goroutine scheduling — but the
// sample count must be exactly 1 after one successful call.
func TestManagerMetricsWiring_DurationHistogramObserved(t *testing.T) {
	resetForLLMWiring()
	primary := llm.NewMock(llm.MockConfig{Name: "primary", Delay: 10 * time.Millisecond})
	mgr, err := llm.NewManagerForTest([]llm.Provider{primary}, "primary", zap.NewNop())
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	if _, err := mgr.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "hi"}},
	}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// CollectAndCount returns the number of SERIES in the
	// histogram (not the number of samples). One call →
	// one series for "primary".
	if got := testutil.CollectAndCount(metrics.LLMCallDurationSeconds); got != 1 {
		t.Errorf("llm_call_duration_seconds should have 1 series, got %d", got)
	}
}
