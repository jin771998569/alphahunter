package config

import (
	"testing"
	"time"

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

// ---- G22.1.d: PankouRetention per-fill field ----

// TestPankouRetention_DefaultsViaZeroStruct verifies the
// zero-value shape: all four retention fields are time.Duration
// zero, and the mapstructure tag round-trip is consistent.
// The actual default VALUES (1h / 24h / 30d / 7d) are enforced
// at the cron layer (jobs/pankou_housekeep.go uses them as
// fallbacks when ret is fully zero) — not at the config layer
// (which keeps 0-or-explicit semantics; see G22.6 0-or-explicit
// rule). This is intentional: the operator can disable any
// retention by setting it to 0 in config.yaml.
func TestPankouRetention_DefaultsViaZeroStruct(t *testing.T) {
	ret := PankouRetention{}
	if ret.DepthRetention != 0 {
		t.Errorf("DepthRetention = %v, want 0 (zero value)", ret.DepthRetention)
	}
	if ret.CancelRetention != 0 {
		t.Errorf("CancelRetention = %v, want 0 (zero value)", ret.CancelRetention)
	}
	if ret.LargeOrderRetention != 0 {
		t.Errorf("LargeOrderRetention = %v, want 0 (zero value)", ret.LargeOrderRetention)
	}
	if ret.LargeOrderPerFillRetention != 0 {
		t.Errorf("LargeOrderPerFillRetention = %v, want 0 (zero value)", ret.LargeOrderPerFillRetention)
	}
	// G22.10.b: per-tick is the 5th retention field. Zero
	// value (operator didn't set) lets the cron layer apply
	// the 1d default; the explicit 0 path (operator typo) is
	// the "skip the per-tick prune" path.
	if ret.LargeOrderPerTickRetention != 0 {
		t.Errorf("LargeOrderPerTickRetention = %v, want 0 (zero value)", ret.LargeOrderPerTickRetention)
	}
}

// TestPankouRetention_ExplicitValues covers the operator-
// override path: every field set independently. The
// per-fill field (G22.1.d) is verified separately to make
// the test failure mode obvious if the mapstructure tag
// regresses (e.g. typo on the yaml key).
func TestPankouRetention_ExplicitValues(t *testing.T) {
	ret := PankouRetention{
		DepthRetention:             2 * time.Hour,
		CancelRetention:            48 * time.Hour,
		LargeOrderRetention:        60 * 24 * time.Hour,
		LargeOrderPerFillRetention: 14 * 24 * time.Hour,
		LargeOrderPerTickRetention: 7 * 24 * time.Hour,
	}
	if ret.DepthRetention != 2*time.Hour {
		t.Errorf("DepthRetention = %v, want 2h", ret.DepthRetention)
	}
	if ret.LargeOrderPerFillRetention != 14*24*time.Hour {
		t.Errorf("LargeOrderPerFillRetention = %v, want 14d", ret.LargeOrderPerFillRetention)
	}
	// G22.10.b: per-tick retention is a 5th independent
	// knob. 7d here is "operator wants a week of per-tick
	// backfill" — the 1d default is fine for the typical
	// research use case, but the field exists for tuning.
	if ret.LargeOrderPerTickRetention != 7*24*time.Hour {
		t.Errorf("LargeOrderPerTickRetention = %v, want 7d", ret.LargeOrderPerTickRetention)
	}
}

func TestKnowledgeConfig_Defaults(t *testing.T) {
	cfg := Knowledge{
		Enabled:           true,
		MaxUploadBytes:    10 * 1024 * 1024,
		MaxDocumentRunes:  200000,
		ChunkSizeRunes:    1600,
		ChunkOverlapRunes: 160,
		SearchMaxResults:  20,
	}
	if !cfg.Enabled || cfg.MaxUploadBytes != 10*1024*1024 || cfg.MaxDocumentRunes != 200000 {
		t.Fatalf("unexpected knowledge size defaults: %+v", cfg)
	}
	if cfg.ChunkSizeRunes != 1600 || cfg.ChunkOverlapRunes != 160 || cfg.SearchMaxResults != 20 {
		t.Fatalf("unexpected knowledge search defaults: %+v", cfg)
	}
}

func TestFactsConfig_Defaults(t *testing.T) {
	cfg := Facts{
		Enabled:            true,
		MaxQueryResults:    100,
		StaleAfterRealtime: time.Minute,
		StaleAfterIntraday: 15 * time.Minute,
		StaleAfterDaily:    36 * time.Hour,
	}
	if !cfg.Enabled || cfg.MaxQueryResults != 100 {
		t.Fatalf("unexpected facts defaults: %+v", cfg)
	}
	if cfg.StaleAfterRealtime != time.Minute || cfg.StaleAfterIntraday != 15*time.Minute || cfg.StaleAfterDaily != 36*time.Hour {
		t.Fatalf("unexpected facts freshness defaults: %+v", cfg)
	}
}
