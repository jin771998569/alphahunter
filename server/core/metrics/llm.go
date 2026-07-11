package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// LLM manager metrics (Phase G13.6.4b).
//
// Exposed series:
//
//	llm_calls_total              counter {provider, status}
//	                                          status ∈ success | failed
//	llm_call_duration_seconds    histogram {provider}
//	llm_fallbacks_total          counter {from, to}
//
// Cardinality:
//   - provider is whatever names are declared under
//     config.llm.providers[i].name (small enum, 1-3 entries in
//     practice; bounded at config-declared providers — not at
//     runtime). Adding a new provider in config.yaml automatically
//     creates a new label series on first call.
//   - status has 2 values; the from/to pair has at most NxN where
//     N is the number of providers. Worst case: 3 providers x
//     3 fallbacks = 9 fallback series. Negligible.
//
// Note: histograms observe the duration of the call against the
// provider that actually served it. If the primary fails transient
// and a fallback succeeds, the duration histogram observation lands
// under the fallback's label, not the primary's. This is intentional:
// dashboards want "what's the latency of the calls I actually made
// to provider X", not "what's the latency of every ChatWith that
// started by trying X".
//
// When ChatWith returns an error (all fallbacks exhausted or
// primary permanent failure), the call is recorded against the
// primary provider with status=failed. We deliberately do NOT
// record a failed event for each fallback tried, because that
// would over-count: one user-perceived failure is one
// calls_total{status=failed}, not N.
var (
	// LLMCallsTotal counts Chat / ChatWith invocations by outcome.
	LLMCallsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "llm_calls_total",
			Help: "Total LLM Chat / ChatWith invocations, partitioned by provider and outcome (success/failed).",
		},
		[]string{"provider", "status"},
	)

	// LLMCallDurationSeconds is the wall time of the LLM call
	// against the provider that actually served it. Default
	// buckets (5ms–10s) cover typical LLM latency.
	LLMCallDurationSeconds = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "llm_call_duration_seconds",
			Help:    "LLM call latency in seconds, observed against the provider that actually served the call.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"provider"},
	)

	// LLMFallbacksTotal counts when a primary provider failed
	// transiently and a fallback provider was used successfully.
	// This is a strict subset of calls_total: every
	// fallbacks_total{from=X,to=Y}++ corresponds to one
	// calls_total{provider=Y,status=success}++.
	LLMFallbacksTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "llm_fallbacks_total",
			Help: "Total LLM calls served by a fallback provider after the primary failed transiently.",
		},
		[]string{"from", "to"},
	)
)

func init() {
	Registry.MustRegister(
		LLMCallsTotal,
		LLMCallDurationSeconds,
		LLMFallbacksTotal,
	)
}

// RecordLLMCallSuccess records a successful LLM call against the
// provider that actually served it. fromProvider is empty when
// the primary provider succeeded; otherwise it's the name of the
// originally-requested provider so a fallback can be recorded.
//
// Wire site: source/llm/manager.go ChatWith, in the success
// branches of tryProvider (primary OR fallback).
func RecordLLMCallSuccess(provider string, fromProvider string, elapsed time.Duration) {
	LLMCallsTotal.WithLabelValues(provider, "success").Inc()
	LLMCallDurationSeconds.WithLabelValues(provider).Observe(elapsed.Seconds())
	if fromProvider != "" && fromProvider != provider {
		LLMFallbacksTotal.WithLabelValues(fromProvider, provider).Inc()
	}
}

// RecordLLMCallFailure records a failed LLM call against the
// primary provider. If we walked the fallback chain without
// success, this is called once at the very end — NOT once per
// fallback tried — to keep the user-perceived failure count
// aligned with calls_total{status=failed}.
//
// Wire site: source/llm/manager.go ChatWith, in the terminal
// error branches (permanent primary failure, or all fallbacks
// exhausted).
func RecordLLMCallFailure(provider string) {
	LLMCallsTotal.WithLabelValues(provider, "failed").Inc()
}

// RecordLLMCallTransient is called when the primary provider
// returns a transient error and we're about to walk the fallback
// chain. We record it as a failure against the primary (so
// dashboards see "primary was unreliable") but the user-perceived
// call hasn't failed yet — if a fallback succeeds, RecordLLMCallSuccess
// will be called for the fallback with fromProvider=primary, and
// the cumulative picture becomes: primary failed, fallback
// succeeded, user happy.
//
// Wire site: source/llm/manager.go ChatWith, immediately after
// tryProvider returns a transient error.
func RecordLLMCallTransient(provider string) {
	LLMCallsTotal.WithLabelValues(provider, "failed").Inc()
}
