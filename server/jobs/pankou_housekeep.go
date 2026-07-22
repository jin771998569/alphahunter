package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"alphahunter/service"
)

// pankouHousekeepTimeout caps the whole housekeeping tick.
// Each DeleteOlderThan is fast (a single DELETE on an indexed
// time column), but 3 of them on a 5400-code dataset is still
// not free. 5 minutes is plenty.
const pankouHousekeepTimeout = 5 * time.Minute

// PankouHousekeep prunes the three G18 tables that have
// rolling retention windows. One job, three deletes —
// cheaper than three separate cron entries and easier to
// reason about (one schedule to monitor, one job_log row
// per tick).
//
// Retention windows (model doc comments are the source of
// truth; this is the operator-facing cheat sheet):
//
//   depth_snapshot    : 1h hot window  → prune older
//   large_order       : 30d            → prune older
//   cancel_signal     : 24h            → prune older
func PankouHousekeep(depthSvc *service.DepthService, loSvc *service.LargeOrderService, cancelSvc *service.CancelSignalService, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if depthSvc == nil && loSvc == nil && cancelSvc == nil {
			return 0, errors.New("pankou_housekeep: no services wired")
		}
		ctx, cancel := context.WithTimeout(context.Background(), pankouHousekeepTimeout)
		defer cancel()

		now := time.Now()
		cutoffs := pankouRetentionCutoffs(now)
		totalDeleted := 0

		if depthSvc != nil {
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
		if loSvc != nil {
			deleted, err := loSvc.DeleteOlderThan(ctx, cutoffs.largeOrderCutoff)
			if err != nil {
				log.Warn("pankou_housekeep: large_order prune failed",
					zap.Time("cutoff", cutoffs.largeOrderCutoff),
					zap.Error(err),
				)
			} else {
				totalDeleted += int(deleted)
			}
		}
		if cancelSvc != nil {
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
		log.Info("pankou_housekeep: complete",
			zap.Int("deleted", totalDeleted),
			zap.Time("depth_cutoff", cutoffs.depthCutoff),
			zap.Time("large_order_cutoff", cutoffs.largeOrderCutoff),
			zap.Time("cancel_cutoff", cutoffs.cancelCutoff),
		)
		return totalDeleted, nil
	}
}

// pankouCutoffs is the per-table retention cutoff bundle.
// Centralised so the test (and any future operator override
// of the retention windows) has a single point of change.
type pankouCutoffs struct {
	depthCutoff      time.Time
	largeOrderCutoff time.Time
	cancelCutoff     time.Time
}

// pankouRetentionWindows mirrors the model doc comments. Hours
// for the short ones, days for the longer one. Kept as
// package-level consts so the cron can be tuned without
// re-deploying (config-driven cutoffs are a G18.x follow-up).
const (
	pankouDepthRetention      = 1 * time.Hour
	pankouCancelRetention     = 24 * time.Hour
	pankouLargeOrderRetention = 30 * 24 * time.Hour
)

func pankouRetentionCutoffs(now time.Time) pankouCutoffs {
	return pankouCutoffs{
		depthCutoff:      now.Add(-pankouDepthRetention),
		largeOrderCutoff: now.Add(-pankouLargeOrderRetention),
		cancelCutoff:     now.Add(-pankouCancelRetention),
	}
}

// ensure unused import guard for fmt if the housekeeping
// implementation ever drops the fmt.Errorf path; without
// this the build would flag fmt as unused.
var _ = fmt.Errorf
