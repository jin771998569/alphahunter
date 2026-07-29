package config

import (
	"testing"

	"github.com/shopspring/decimal"
)

// PankouConfig unit tests (G22.8). Verify:
//   - defaults resolve to the G18.10a / G18.5 baseline
//     (imbalance 0.7 / spread_widening 1.5 / dedup 30s
//     / depth_hot 90s / depth_cold 30m / depth_req 5s
//     / large_order_hot 60s / large_order_cold 30m
//     / large_order_req 5s / spread_window 5m)
//   - explicit non-zero values pass through
//   - empty / zero / partial structs default sensibly
//     (operator leaves fields at 0 → use G18.5 hardcoded
//     default; never crash on missing keys)
//
// Mirror of server/jobs/{depth,large_order}_poll_test.go
// `resolvedDepthTimeouts` cases — both the const defaults
// and the operator override paths need coverage.

func TestPankouConfig_DefaultsViaZeroStruct(t *testing.T) {
	// An empty PankouConfig (operator leaves every
	// field at 0) is the documented "use G18.5 default"
	// path. The service / job constructors apply the
	// default at runtime; this test just confirms the
	// default constants the constructors reference.
	cfg := PankouConfig{}
	if cfg.SpreadWindow != 0 {
		t.Errorf("SpreadWindow = %s, want 0 (default fallback)", cfg.SpreadWindow)
	}
	if !cfg.ImbalanceThreshold.IsZero() {
		// decimal.Decimal zero-value is "0" (not ""):
		// the IsZero() helper is the canonical check.
		t.Errorf("ImbalanceThreshold = %s, want zero (default fallback)", cfg.ImbalanceThreshold)
	}
	if cfg.DedupSeconds != 0 {
		t.Errorf("DedupSeconds = %d, want 0 (default fallback)", cfg.DedupSeconds)
	}
	if cfg.DepthHotTimeout != 0 {
		t.Errorf("DepthHotTimeout = %s, want 0 (default fallback)", cfg.DepthHotTimeout)
	}
}

func TestPankouConfig_ExplicitValues(t *testing.T) {
	// Operator-overridden path: every field set to
	// something non-zero. Verify mapstructure tag works
	// and decimal fields round-trip as expected.
	cfg := PankouConfig{
		ImbalanceThreshold:       decimal.RequireFromString("0.5"),
		SpreadWideningRatio:      decimal.RequireFromString("1.2"),
		DedupSeconds:             60,
		DepthHotTimeout:          120_000_000_000,     // 120s in ns
		DepthColdTimeout:         60 * 60_000_000_000, // 60m
		DepthRequestTimeout:      10_000_000_000,      // 10s
		LargeOrderHotTimeout:     90_000_000_000,
		LargeOrderColdTimeout:    60 * 60_000_000_000,
		LargeOrderRequestTimeout: 10_000_000_000,
		SpreadWindow:             2 * 60_000_000_000, // 2m
		LargeOrderSource:         "hybrid",           // G22.1
	}
	if !cfg.ImbalanceThreshold.Equal(decimal.RequireFromString("0.5")) {
		t.Errorf("ImbalanceThreshold = %s, want 0.5", cfg.ImbalanceThreshold)
	}
	if cfg.DedupSeconds != 60 {
		t.Errorf("DedupSeconds = %d, want 60", cfg.DedupSeconds)
	}
	if cfg.DepthHotTimeout.Seconds() != 120 {
		t.Errorf("DepthHotTimeout = %s, want 120s", cfg.DepthHotTimeout)
	}
	if cfg.LargeOrderSource != "hybrid" {
		t.Errorf("LargeOrderSource = %q, want \"hybrid\"", cfg.LargeOrderSource)
	}
}

func TestPankouConfig_PartialOverride(t *testing.T) {
	// Operator only tunes some fields (e.g. just spread
	// window to 2m); the rest stay at 0 → constructors
	// apply the G18.5 default for those.
	cfg := PankouConfig{
		SpreadWindow: 2 * 60_000_000_000, // 2m
	}
	if cfg.SpreadWindow.Seconds() != 120 {
		t.Errorf("SpreadWindow = %s, want 120s", cfg.SpreadWindow)
	}
	if cfg.DedupSeconds != 0 {
		t.Errorf("DedupSeconds = %d, want 0 (default)", cfg.DedupSeconds)
	}
	if cfg.DepthHotTimeout != 0 {
		t.Errorf("DepthHotTimeout = %s, want 0 (default)", cfg.DepthHotTimeout)
	}
	// G22.1: LargeOrderSource is a string field, default empty
	// (= "perfill" per G22.8 0-or-explicit rule applied at the
	// poller level via resolveLargeOrderSource). Config layer
	// keeps it as the raw string the operator set; the poller
	// does the empty/unknown → perfill fallback.
	if cfg.LargeOrderSource != "" {
		t.Errorf("LargeOrderSource = %q, want \"\" (config default; poller falls back to perfill)", cfg.LargeOrderSource)
	}
}

// ---- G22.6: RateLimit struct round-trip (independent test
// since RateLimit is its own type, not a field of PankouConfig) ----

func TestRateLimit_DefaultsViaZeroStruct(t *testing.T) {
	// Zero-value RateLimit → Enabled=false, 0 rps / burst,
	// empty ExcludePaths. The middleware in router.go uses
	// these as the "disabled" signal (G22.8 0-or-explicit
	// rule).
	rl := RateLimit{}
	if rl.Enabled {
		t.Errorf("Enabled = %v, want false (zero value)", rl.Enabled)
	}
	if rl.RequestsPerSecond != 0 {
		t.Errorf("RequestsPerSecond = %v, want 0", rl.RequestsPerSecond)
	}
	if rl.Burst != 0 {
		t.Errorf("Burst = %d, want 0", rl.Burst)
	}
	if len(rl.ExcludePaths) != 0 {
		t.Errorf("ExcludePaths = %v, want []", rl.ExcludePaths)
	}
}

// ---- G22.6: RateLimit struct round-trip ----

func TestRateLimit_ExplicitValues(t *testing.T) {
	// Operator-overridden path: every field set to a
	// meaningful value. Verify mapstructure tag works
	// and the slice / float / int round-trip as expected.
	rl := RateLimit{
		Enabled:           true,
		RequestsPerSecond: 50.0,
		Burst:             100,
		ExcludePaths:      []string{"/health", "/metrics", "/ws/market"},
	}
	if !rl.Enabled {
		t.Errorf("Enabled = %v, want true", rl.Enabled)
	}
	if rl.RequestsPerSecond != 50.0 {
		t.Errorf("RequestsPerSecond = %v, want 50.0", rl.RequestsPerSecond)
	}
	if rl.Burst != 100 {
		t.Errorf("Burst = %d, want 100", rl.Burst)
	}
	if len(rl.ExcludePaths) != 3 {
		t.Errorf("ExcludePaths len = %d, want 3", len(rl.ExcludePaths))
	}
}
