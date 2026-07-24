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

// extraSignalsStaleThreshold is the max age we'll tolerate
// for the most recent depth_snapshot row before warning
// that the hot tier is stalled / disabled. The hot tier
// runs at 10s tick, so a 60s gap is 6 ticks of silence —
// well past "the cron is just slow" and into "something
// is wrong" territory. G20.3 cleanup: previously silent
// (G18.10a 遗留 item).
const extraSignalsStaleThreshold = 60 * time.Second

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
		// G20.3 cleanup: data-too-stale warn. If the most
		// recent depth_snapshot is older than the threshold,
		// the hot tier is stalled / disabled and our signal
		// computations are running on stale data. Surface
		// this as a warn so operators see the gap (previously
		// G18.10a silently no-op'd and the cron log said
		// "complete" with no_data=len(codes) — confusing).
		// MAX(snapshot_time) is fast (covered by the
		// (ts_code, snapshot_time) index as a backwards
		// scan). One extra round-trip per tick, ~5ms.
		if stale, latest, age := checkStaleHotData(ctx, db, now); stale {
			log.Warn("extra_signals_sync: hot tier data stale — signals may be unreliable",
				zap.Time("latest_snapshot", latest),
				zap.Duration("age", age),
				zap.Duration("threshold", extraSignalsStaleThreshold),
				zap.Int("hot_codes", len(codes)),
			)
		}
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

// checkStaleHotData returns (stale, latest, age) where
// stale is true when the most recent depth_snapshot is
// older than extraSignalsStaleThreshold at `now`.
//
// G20.3 cleanup: G18.10a's cron silently ran on stale
// data when depth_poll_hot was disabled / stalled, and
// the log said "complete" with no_data=len(codes) —
// confusing. This surfaces the gap as a warn so the
// operator knows the signals are not actionable.
//
// Returns (false, zero, 0) when:
//   - the depth_snapshot table is empty (cold start, no
//     "stale" because there's never been any data)
//   - the query itself errors (we don't want to surface
//     transient DB errors as "stale data"; the cron-level
//     error logging is the right channel)
//
// Implementation note: we use `SELECT snapshot_time
// FROM depth_snapshot ORDER BY snapshot_time DESC LIMIT 1`
// instead of `SELECT MAX(snapshot_time)` because the
// go-sqlite3 driver (used in tests) returns the MAX()
// result as a string that GORM's Scan can't auto-
// convert to time.Time. The ORDER BY + LIMIT form
// scans a real table column that the sqlite driver
// does convert correctly. On MySQL the planner picks
// the same execution plan (a backwards index scan on
// (ts_code, snapshot_time)) so the perf is identical
// for both. This is the same pattern G18.10 uses for
// the imbalance / spread subqueries.
func checkStaleHotData(ctx context.Context, db *gorm.DB, now time.Time) (stale bool, latest time.Time, age time.Duration) {
	type latestRow struct {
		SnapshotTime time.Time
	}
	var rows []latestRow
	err := db.WithContext(ctx).Raw(
		`SELECT snapshot_time FROM depth_snapshot
		 ORDER BY snapshot_time DESC LIMIT 1`,
	).Scan(&rows).Error
	if err != nil {
		// query error — don't claim stale; cron-level
		// error logging handles this
		return false, time.Time{}, 0
	}
	if len(rows) == 0 || rows[0].SnapshotTime.IsZero() {
		// empty table — no data has ever been written
		return false, time.Time{}, 0
	}
	t := rows[0].SnapshotTime
	age = now.Sub(t)
	stale = age > extraSignalsStaleThreshold
	latest = t
	return stale, latest, age
}
