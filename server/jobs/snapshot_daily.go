package jobs

import (
	"context"
	"time"

	"go.uber.org/zap"

	"alphahunter/service"
)

// snapshotDailyTimeout covers the whole "iterate all portfolios +
// upsert one row each" sweep. A user with ~50 portfolios on a local
// MySQL finishes in well under a second; the 5 min ceiling is for
// pathological catalogs (thousands of portfolios in a single db).
const snapshotDailyTimeout = 5 * time.Minute

// SnapshotDaily rolls up every portfolio's market value / cost basis
// / unrealized P&L into a daily portfolio_snapshot row.
//
// Scheduling (G7.7): configured in config.yaml under scheduler.jobs,
// default spec "0 45 16 * * 1-5" — workday 16:45 Asia/Shanghai, 15
// minutes after kline_sync (16:30) so the daily kline is fresh and
// quote_realtime has the latest closing print, but still within
// trading-day-end so the day doesn't get clobbered by tomorrow's
// run.
//
// Snapshot semantics: one row per (portfolio_id, snapshot_date).
// Re-running on the same day overwrites (clause.OnConflict) — a late
// quote_sync (per-minute, off-schedule) can refresh today's snapshot
// via the manual API (POST /portfolios/:id/snapshots) without leaving
// tomorrow a "missing" gap.
//
// Records-affected: returns the count of portfolios that were
// successfully snapshotted (= number of rows upserted). On
// SnapshotService wired but empty catalog returns (0, nil) — not an
// error, the system is just empty.
func SnapshotDaily(svc *service.SnapshotService, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if svc == nil {
			return 0, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), snapshotDailyTimeout)
		defer cancel()

		ok, err := svc.TakeAll(ctx)
		if err != nil {
			return 0, err
		}
		log.Info("snapshot_daily: completed",
			zap.Int("portfolios_snapshotted", ok),
		)
		return ok, nil
	}
}
