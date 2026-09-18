package facts

import (
	"testing"
	"time"
)

func TestResolveFreshness_InclusiveBoundaries(t *testing.T) {
	now := time.Date(2026, 9, 18, 15, 0, 0, 0, time.UTC)
	policy := FreshnessPolicy{Realtime: time.Minute, Intraday: 15 * time.Minute, Daily: 36 * time.Hour}
	cases := []struct {
		name string
		age  time.Duration
		want Freshness
	}{
		{"realtime cutoff", time.Minute, FreshnessRealtime},
		{"intraday cutoff", 15 * time.Minute, FreshnessIntraday},
		{"daily cutoff", 36 * time.Hour, FreshnessDaily},
		{"stale after daily", 36*time.Hour + time.Nanosecond, FreshnessStale},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveFreshness(now.Add(-tc.age), now, policy)
			if got != tc.want {
				t.Fatalf("ResolveFreshness(age=%s) = %q, want %q", tc.age, got, tc.want)
			}
		})
	}
}

func TestResolveFreshness_ZeroAndFutureTimes(t *testing.T) {
	now := time.Date(2026, 9, 18, 15, 0, 0, 0, time.UTC)
	policy := FreshnessPolicy{Realtime: time.Minute, Intraday: 15 * time.Minute, Daily: 36 * time.Hour}
	if got := ResolveFreshness(time.Time{}, now, policy); got != FreshnessUnknown {
		t.Fatalf("zero observed time = %q, want unknown", got)
	}
	if got := ResolveFreshness(now, time.Time{}, policy); got != FreshnessUnknown {
		t.Fatalf("zero now = %q, want unknown", got)
	}
	if got := ResolveFreshness(now.Add(time.Second), now, policy); got != FreshnessRealtime {
		t.Fatalf("future observation = %q, want realtime", got)
	}
}
