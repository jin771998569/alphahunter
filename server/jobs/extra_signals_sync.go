package jobs

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/service"
)

// extraSignalsSyncTimeout caps one tick. The hot tier
// (depth_poll_hot) writes depth_snapshot rows every 10s;
// we run on the same cadence so the signals fire off
// the freshest data. 50-200 hot codes × 2 service calls
// × < 5ms each = ~10s worst case; 2 minutes is plenty.
const extraSignalsSyncTimeout = 2 * time.Minute

// ExtraSignalsSync is the cron-driven driver for the
// G18.10 imbalance + spread signals. Walks the hot-tier
// code set (same as depth_poll_hot / large_order_poll_hot /
// ai_pick_sync) and computes one signal per (ts_code,
// signal_type) per tick.
//
// Pipeline:
//
//	hotCodes (watchlist ∪ config.Depth.HotCodes)
//	  → for each code:
//	    ImbalanceService.Compute(code, now)
//	      → reads latest depth_snapshot
//	      → if |imbalance| >= 0.7 → write orderbook_imbalance row
//	    SpreadSignalService.Compute(code, now)
//	      → reads latest depth_snapshot + 5min baseline
//	      → if curr_spread/baseline >= 1.5x → write spread_signal row
//
// Per-signal failure (panic, db error) is non-fatal —
// log+continue to the next code. One bad code doesn't
// fail the whole tick. The JobLog status is still
// success-with-N-rows.
//
// Scheduling: 10s tick, weekdays (same as depth_poll_hot).
// Alignment with the hot tier is critical: this job
// reads the depth_snapshot rows depth_poll_hot just
// wrote. If the poll cron is disabled, the signals
// cron has nothing to read and silently does nothing —
// no error, no log warn (a future G18.x follow-up
// could add a "data too stale" warn after, say, 60s
// without a new snapshot).
func ExtraSignalsSync(imbalanceSvc *service.OrderBookImbalanceService, spreadSvc *service.SpreadSignalService, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if imbalanceSvc == nil && spreadSvc == nil {
			return 0, errors.New("extra_signals_sync: no services wired")
		}
		ctx, cancel := context.WithTimeout(context.Background(), extraSignalsSyncTimeout)
		defer cancel()

		codes, err := hotCodes(db)
		if err != nil {
			return 0, err
		}
		if len(codes) == 0 {
			log.Debug("extra_signals_sync: no hot codes, skipping tick")
			return 0, nil
		}
		now := time.Now()
		var (
			inserted  int
			below     int
			deduped   int
			noData    int
			failures  int
		)
		for _, code := range codes {
			if imbalanceSvc != nil {
				res, err := imbalanceSvc.Compute(ctx, code, now)
				if err != nil {
					failures++
					log.Warn("extra_signals_sync: imbalance failed",
						zap.String("ts_code", code),
						zap.Error(err),
					)
				} else {
					switch res.Action {
					case "inserted":
						inserted++
					case "below_threshold":
						below++
					case "deduped":
						deduped++
					case "no_data":
						noData++
					}
				}
			}
			if spreadSvc != nil {
				res, err := spreadSvc.Compute(ctx, code, now)
				if err != nil {
					failures++
					log.Warn("extra_signals_sync: spread failed",
						zap.String("ts_code", code),
						zap.Error(err),
					)
				} else {
					switch res.Action {
					case "inserted":
						inserted++
					case "below_threshold":
						below++
					case "no_data":
						noData++
					}
				}
			}
		}
		// records_affected = inserted (signals written)
		// — "below_threshold" and "no_data" are by-design
		// no-ops, not a job failure.
		log.Info("extra_signals_sync: complete",
			zap.Int("codes", len(codes)),
			zap.Int("inserted", inserted),
			zap.Int("below_threshold", below),
			zap.Int("deduped", deduped),
			zap.Int("no_data", noData),
			zap.Int("failures", failures),
		)
		return inserted, nil
	}
}
