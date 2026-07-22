package jobs

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/service"
	"alphahunter/source"
)

// ZtPoolSync is the cron-driven daily pull for the zt_pool table
// (Phase G17.3). Same shape as TopListSync: pull from
// source.FetchZtPool, write through service.ZtPoolService.SyncDaily.
//
// Sequential; one pass for ~100-300 limit-up rows fits well
// under the 5-minute timeout.
func ZtPoolSync(svc *service.ZtPoolService, src source.Source, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("zt_pool_sync: ZtPoolService not wired")
		}
		if src == nil {
			return 0, errors.New("zt_pool_sync: source nil")
		}
		tradeDate := yesterdayShanghai()

		ctx, cancel := context.WithTimeout(context.Background(), topListSyncTimeout)
		defer cancel()

		rows, err := src.FetchZtPool(ctx, tradeDate)
		if err != nil {
			if errors.Is(err, source.ErrNoData) {
				log.Info("zt_pool_sync: no data for the date, treating as zero rows",
					zap.Time("trade_date", tradeDate),
				)
				return 0, nil
			}
			return 0, fmt.Errorf("zt_pool_sync: fetch: %w", err)
		}

		if err := svc.SyncDaily(ctx, tradeDate, rows); err != nil {
			return 0, fmt.Errorf("zt_pool_sync: sync: %w", err)
		}

		log.Info("zt_pool_sync: complete",
			zap.Time("trade_date", tradeDate),
			zap.Int("rows", len(rows)),
		)
		return len(rows), nil
	}
}
