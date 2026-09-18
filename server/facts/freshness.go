package facts

import "time"

// FreshnessPolicy defines the inclusive age windows for the three supported
// data cadences. Values older than Daily are marked stale.
type FreshnessPolicy struct {
	Realtime time.Duration
	Intraday time.Duration
	Daily    time.Duration
}

func ResolveFreshness(observedAt, now time.Time, policy FreshnessPolicy) Freshness {
	if observedAt.IsZero() || now.IsZero() {
		return FreshnessUnknown
	}
	age := now.Sub(observedAt)
	if age < 0 {
		return FreshnessRealtime
	}
	if policy.Realtime > 0 && age <= policy.Realtime {
		return FreshnessRealtime
	}
	if policy.Intraday > 0 && age <= policy.Intraday {
		return FreshnessIntraday
	}
	if policy.Daily > 0 && age <= policy.Daily {
		return FreshnessDaily
	}
	return FreshnessStale
}
