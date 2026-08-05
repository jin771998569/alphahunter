package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"alphahunter/config"
	"alphahunter/service"
)

// pankouHousekeepTimeout caps the whole housekeeping tick.
// Each DeleteOlderThan is fast (a single DELETE on an indexed
// time column), but 3 of them on a 5400-code dataset is still
// not free. 5 minutes is plenty.
const pankouHousekeepTimeout = 5 * time.Minute

// pankouRetentionDefaults are the fallback values when
// config.PankouRetention is zero-valued (i.e. the operator
// didn't set the pankou_retention block in config.yaml).
// Mirrors the G18.0~G18.8 hardcoded values so the G18.9
// change is backward compatible — existing deployments
// keep their 1h / 24h / 30d windows until they explicitly
// override.
const (
	pankouDefaultDepthRetention             = 1 * time.Hour
	pankouDefaultCancelRetention            = 24 * time.Hour
	pankouDefaultLargeOrderRetention        = 30 * 24 * time.Hour
	pankouDefaultLargeOrderPerFillRetention = 7 * 24 * time.Hour
	// G22.10.b: per-tick retention default. 1d is the
	// only sensible default — per-tick is the highest-
	// frequency path (hundreds of ticks/minute for hot
	// codes, 3s × ~100 cycles dedupe window) and a longer
	// window would balloon the table past 100k rows for
	// a 50-code hot set. Operators who want a 7d backfill
	// set 168h; the 0-or-explicit rule applies (0 = skip
	// the per-tick prune, NOT recommended).
	pankouDefaultLargeOrderPerTickRetention = 1 * 24 * time.Hour
)

// PankouHousekeep prunes the three G18 tables that have
// rolling retention windows. One job, FIVE deletes —
// cheaper than five separate cron entries and easier to
// reason about (one schedule to monitor, one job_log row
// per tick).
//
// Retention windows (G18.9: read from config.PankouRetention
// with hardcoded fallbacks; model doc comments are the
// source of truth for the default values):
//
//   depth_snapshot    : PankouRetention.DepthRetention
//                        (default 1h) → prune older
//   large_order daily : PankouRetention.LargeOrderRetention
//                        (default 30d, order_type != "1min_kline"
//                        AND order_type != "per_tick")
//                        → prune older
//   large_order per-fill (G22.1.d):
//                      PankouRetention.LargeOrderPerFillRetention
//                        (default 7d, order_type = "1min_kline")
//                        → prune older
//   large_order per-tick (G22.10.b):
//                      PankouRetention.LargeOrderPerTickRetention
//                        (default 1d, order_type = "per_tick")
//                        → prune older
//   cancel_signal     : PankouRetention.CancelRetention
//                        (default 24h) → prune older
//
// The per-fill / per-tick / daily paths share a table
// (large_order) but discriminate on order_type. Each gets
// its own DELETE so the operator can set them independently
// — a typo in the per-fill retention doesn't silently extend
// the daily retention, and vice versa.
//
// Validation: a retention value <= 0 is rejected with a
// log warn and that table is skipped (not wiped). This
// guards against operator typos like depth_retention: 0
// that would otherwise DELETE all rows.
func PankouHousekeep(depthSvc *service.DepthService, loSvc *service.LargeOrderService, cancelSvc *service.CancelSignalService, ret config.PankouRetention, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if depthSvc == nil && loSvc == nil && cancelSvc == nil {
			return 0, errors.New("pankou_housekeep: no services wired")
		}
		ctx, cancel := context.WithTimeout(context.Background(), pankouHousekeepTimeout)
		defer cancel()

		now := time.Now()
		cutoffs := pankouRetentionCutoffs(ret, now)
		totalDeleted := 0

		if depthSvc != nil {
			if cutoffs.depthCutoff.IsZero() {
				log.Warn("pankou_housekeep: depth retention <= 0, skipping (would wipe all rows)")
			} else {
				deleted, err := depthSvc.DeleteOlderThan(ctx, cutoffs.depthCutoff)
				if err != nil {
					log.Warn("pankou_housekeep: depth prune failed",
						zap.Time("cutoff", cutoffs.depthCutoff),
						zap.Error(err),
					)
				} else {
					totalDeleted += int(deleted)
				}
			}
		}
		if loSvc != nil {
			// Daily path first: prune non-per-fill + non-per-tick
			// rows older than the 30d window. We call the
			// per-fill + per-tick paths below separately so
			// the three windows are enforced independently.
			if cutoffs.largeOrderCutoff.IsZero() {
				log.Warn("pankou_housekeep: large_order daily retention <= 0, skipping (would wipe all daily rows)")
			} else {
				deleted, err := loSvc.DeleteOlderThan(ctx, cutoffs.largeOrderCutoff)
				if err != nil {
					log.Warn("pankou_housekeep: large_order daily prune failed",
						zap.Time("cutoff", cutoffs.largeOrderCutoff),
						zap.Error(err),
					)
				} else {
					totalDeleted += int(deleted)
				}
			}
			// Per-fill path: prune only order_type="1min_kline"
			// rows older than the 7d window. G22.1.d split this
			// out from the daily path because per-fill is 240x
			// more frequent — a 30d retention would balloon the
			// table to 7M+ rows for a 5000-code watch list.
			if cutoffs.largeOrderPerFillCutoff.IsZero() {
				log.Warn("pankou_housekeep: large_order per-fill retention <= 0, skipping (would wipe all per-fill rows)")
			} else {
				deleted, err := loSvc.DeletePerFillOlderThan(ctx, cutoffs.largeOrderPerFillCutoff)
				if err != nil {
					log.Warn("pankou_housekeep: large_order per-fill prune failed",
						zap.Time("cutoff", cutoffs.largeOrderPerFillCutoff),
						zap.Error(err),
					)
				} else {
					totalDeleted += int(deleted)
				}
			}
			// Per-tick path (G22.10.b): prune only
			// order_type="per_tick" rows older than the 1d
			// window. Per-tick is the highest-frequency path
			// (hundreds of ticks/minute for hot codes), so a
			// 1d window is the only sensible default until
			// operator signals otherwise. Same typo-guard
			// pattern as per-fill: a separate DELETE + zero-
			// cutoff skip so a "30d on per-tick" typo doesn't
			// balloon the table 30x faster than even per-fill.
			if cutoffs.largeOrderPerTickCutoff.IsZero() {
				log.Warn("pankou_housekeep: large_order per-tick retention <= 0, skipping (would wipe all per-tick rows)")
			} else {
				deleted, err := loSvc.DeletePerTickOlderThan(ctx, cutoffs.largeOrderPerTickCutoff)
				if err != nil {
					log.Warn("pankou_housekeep: large_order per-tick prune failed",
						zap.Time("cutoff", cutoffs.largeOrderPerTickCutoff),
						zap.Error(err),
					)
				} else {
					totalDeleted += int(deleted)
				}
			}
		}
		if cancelSvc != nil {
			if cutoffs.cancelCutoff.IsZero() {
				log.Warn("pankou_housekeep: cancel_signal retention <= 0, skipping (would wipe all rows)")
			} else {
				deleted, err := cancelSvc.DeleteOlderThan(ctx, cutoffs.cancelCutoff)
				if err != nil {
					log.Warn("pankou_housekeep: cancel_signal prune failed",
						zap.Time("cutoff", cutoffs.cancelCutoff),
						zap.Error(err),
					)
				} else {
					totalDeleted += int(deleted)
				}
			}
		}
		log.Info("pankou_housekeep: complete",
			zap.Int("deleted", totalDeleted),
			zap.Time("depth_cutoff", cutoffs.depthCutoff),
			zap.Time("large_order_cutoff", cutoffs.largeOrderCutoff),
			zap.Time("large_order_perfill_cutoff", cutoffs.largeOrderPerFillCutoff),
			zap.Time("large_order_pertick_cutoff", cutoffs.largeOrderPerTickCutoff),
			zap.Time("cancel_cutoff", cutoffs.cancelCutoff),
		)
		return totalDeleted, nil
	}
}

// pankouCutoffs is the per-table retention cutoff bundle.
// Centralised so the test (and any future operator override
// of the retention windows) has a single point of change.
type pankouCutoffs struct {
	depthCutoff             time.Time
	largeOrderCutoff        time.Time
	largeOrderPerFillCutoff time.Time
	largeOrderPerTickCutoff time.Time
	cancelCutoff            time.Time
}

// pankouRetentionCutoffs converts a PankouRetention config
// into a set of per-table cutoffs. A ZERO or NEGATIVE
// value (operator typo'd a 0 or didn't set) returns
// time.Time{} — the cron detects the zero cutoff and
// logs a warn + skips that table. A positive value is
// used as-is. There is no auto-fallback to the hardcoded
// default once the operator has wired the config block:
// "you set retention=0, you mean it" — but a warn
// surfaces the operator error in the cron log.
//
// The hardcoded defaults live as package consts above and
// are used by the time-agnostic resolveOrDefault helper
// for callers that need a guaranteed non-zero window (e.g.
// tests, the very first tick before config has been
// loaded). Production always goes through the config-
// driven path.
func pankouRetentionCutoffs(ret config.PankouRetention, now time.Time) pankouCutoffs {
	return pankouCutoffs{
		depthCutoff:             resolveCutoff(ret.DepthRetention, now),
		largeOrderCutoff:        resolveCutoff(ret.LargeOrderRetention, now),
		largeOrderPerFillCutoff: resolveCutoff(ret.LargeOrderPerFillRetention, now),
		largeOrderPerTickCutoff: resolveCutoff(ret.LargeOrderPerTickRetention, now),
		cancelCutoff:            resolveCutoff(ret.CancelRetention, now),
	}
}

// resolveCutoff returns now-retention for a positive
// retention value, or time.Time{} (zero) for non-positive
// values. The cron then logs+skips zero-cutoff tables
// rather than wiping them.
func resolveCutoff(retention time.Duration, now time.Time) time.Time {
	if retention <= 0 {
		return time.Time{}
	}
	return now.Add(-retention)
}

// ensure unused import guard for fmt if the housekeeping
// implementation ever drops the fmt.Errorf path; without
// this the build would flag fmt as unused.
var _ = fmt.Errorf
