package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/service"
)

// ChipDistributionSync is the cron-driven cache warmer for the G16
// chip-distribution feature. It runs after the post-close kline_sync
// so today's kline is in kline_daily by the time we start; the
// service reads from kline_daily and writes to
// chip_distribution_results.
//
// Pipeline:
//
//	stock catalog (is_active=1)
//	  → service.ChipService.CalculateAndUpsert (per code)
//	  → JobLog row with status=success / records_affected = processed
//
// Scope (Phase G16.3):
//   - sequential; no fan-out. kline_sync + forecast_batch are also
//     sequential for the same DB-side politeness reason. With ~5,400
//     active A-shares and an O(n) indicator pipeline, a single pass
//     finishes well under 10 minutes on commodity hardware.
//   - per-code errors are logged as warns and counted in `failed`
//     but do not abort the run; the next cron tick will retry
//     those rows (idempotent — same as_of overwrites).
//   - service.ErrNotFound from a code with no kline_daily rows
//     (e.g. just-added listing) is treated as "skip" rather than
//     "fail" — a new stock often has no kline data on day 0.
//
// Scheduled daily 16:45 Asia/Shanghai in default config — 15 min
// after kline_sync so the kline writes have time to land. The
// 10-minute cap is generous; if the universe grows or you switch
// to a slower runtime, bump chipSyncTimeout.
func ChipDistributionSync(svc *service.ChipService, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("chip_distribution_sync: ChipService not wired")
		}
		ctx, cancel := context.WithTimeout(context.Background(), chipSyncTimeout)
		defer cancel()

		var codes []string
		if err := db.WithContext(ctx).
			Model(&model.Stock{}).
			Where("is_active = ?", 1).
			Order("ts_code asc").
			Pluck("ts_code", &codes).Error; err != nil {
			return 0, fmt.Errorf("chip_distribution_sync: list stock: %w", err)
		}
		if len(codes) == 0 {
			log.Warn("chip_distribution_sync: no active stocks in catalog (run stock_list_sync first?)")
			return 0, nil
		}
		log.Info("chip_distribution_sync: starting",
			zap.Int("stocks", len(codes)),
			zap.Duration("timeout", chipSyncTimeout),
		)

		var processed, failed, skipped int
		for i, code := range codes {
			if ctx.Err() != nil {
				log.Warn("chip_distribution_sync: ctx done, aborting",
					zap.Int("processed", processed),
					zap.Int("remaining", len(codes)-i),
				)
				return processed, ctx.Err()
			}
			_, err := svc.CalculateAndUpsert(ctx, service.ChipRequest{TSCode: code})
			switch {
			case err == nil:
				processed++
			case service.IsNotFound(err):
				// No kline data — common for newly-listed stocks.
				// Don't count as failure; the next cron tick will
				// retry once the kline_sync job has data.
				skipped++
			default:
				failed++
				log.Warn("chip_distribution_sync: code failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
			}
		}

		if failed > 0 {
			log.Warn("chip_distribution_sync: completed with failures",
				zap.Int("processed", processed),
				zap.Int("failed", failed),
				zap.Int("skipped", skipped),
			)
		} else {
			log.Info("chip_distribution_sync: completed",
				zap.Int("processed", processed),
				zap.Int("skipped", skipped),
			)
		}
		// records_affected = processed (real wins). Skipped / failed
		// are not in the "win" count; they show up as separate log
		// lines on the next run if they remain unaddressed.
		return processed, nil
	}
}

// chipSyncTimeout caps a single batch run. Generous for ~5,400
// active A-shares; bump the constant, not the cron spec, if you
// ever blow past it.
const chipSyncTimeout = 10 * time.Minute
