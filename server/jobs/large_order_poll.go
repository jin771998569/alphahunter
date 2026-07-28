package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/service"
	"alphahunter/source"
)

// G22.8: the per-tick + per-request timeouts for the
// large_order poller now come from PankouPollerTimeouts
// (see depth_poll.go for the defaulting helper). The
// G18.5 hardcoded consts (defaultLargeOrderHotTimeout /
// defaultLargeOrderColdTimeout / defaultLargeOrderRequestTimeout
// in depth_poll.go) are the single source of truth for
// the defaults.

// LargeOrderPollHot is the hot-tier large-order poller. 10s
// tick. Mirrors DepthPollHot's hot list: watchlist ∪ config
// hot codes. Per call, one row per (ts_code, tier) is upserted
// via clause.OnConflict (G16.7).
//
// G22.8: the per-tick + per-request timeouts are
// caller-supplied (via PankouPollerTimeouts) so the
// operator can tune them via pankou_config.large_order_*
// in config.yaml. 0 = use the G18.5 default.
func LargeOrderPollHot(svc *service.LargeOrderService, src source.Source, db *gorm.DB, log *zap.Logger, timeouts PankouPollerTimeouts) func() (int, error) {
	hotTimeout, _, reqTimeout := resolvedLargeOrderTimeouts(timeouts)
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("large_order_poll_hot: LargeOrderService not wired")
		}
		if src == nil {
			return 0, errors.New("large_order_poll_hot: source nil")
		}
		codes, err := hotCodes(db)
		if err != nil {
			return 0, fmt.Errorf("large_order_poll_hot: hotCodes: %w", err)
		}
		if len(codes) == 0 {
			log.Debug("large_order_poll_hot: hot list empty, skipping tick")
			return 0, nil
		}

		ctx, cancel := context.WithTimeout(context.Background(), hotTimeout)
		defer cancel()

		totalRows := 0
		// `since` for the G18.1 source. The fund-flow endpoint
		// is daily-aggregated, so the cutoff doesn't really
		// matter (the source always returns the latest day).
		// We pass a 1-day-ago cutoff so a future per-fill
		// source doesn't have to special-case "all history".
		since := time.Now().AddDate(0, 0, -1)

		for _, code := range codes {
			reqCtx, reqCancel := context.WithTimeout(ctx, reqTimeout)
			rows, err := src.FetchLargeOrder(reqCtx, code, since)
			reqCancel()
			if err != nil {
				if errors.Is(err, source.ErrNoData) {
					continue
				}
				log.Warn("large_order_poll_hot: fetch failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			if len(rows) == 0 {
				continue
			}
			if err := svc.SyncDaily(ctx, rows[0].TradeTime, rows); err != nil {
				log.Warn("large_order_poll_hot: sync failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			totalRows += len(rows)
		}
		log.Info("large_order_poll_hot: complete",
			zap.Int("codes", len(codes)),
			zap.Int("rows", totalRows),
		)
		return totalRows, nil
	}
}

// LargeOrderPollCold is the cold-tier large-order poller.
// 5min tick. Processes all is_active=1 stocks minus the hot
// list. No special signal compute (large_order is its own
// signal — the hot tier's 10s tick is where the interesting
// flow shows up).
func LargeOrderPollCold(svc *service.LargeOrderService, src source.Source, db *gorm.DB, log *zap.Logger, timeouts PankouPollerTimeouts) func() (int, error) {
	_, coldTimeout, reqTimeout := resolvedLargeOrderTimeouts(timeouts)
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("large_order_poll_cold: LargeOrderService not wired")
		}
		if src == nil {
			return 0, errors.New("large_order_poll_cold: source nil")
		}
		hot, err := hotCodes(db)
		if err != nil {
			return 0, fmt.Errorf("large_order_poll_cold: hotCodes: %w", err)
		}
		hotSet := make(map[string]struct{}, len(hot))
		for _, c := range hot {
			hotSet[c] = struct{}{}
		}
		codes, err := activeCodes(db, hotSet)
		if err != nil {
			return 0, fmt.Errorf("large_order_poll_cold: activeCodes: %w", err)
		}
		if len(codes) == 0 {
			log.Debug("large_order_poll_cold: code list empty, skipping tick")
			return 0, nil
		}

		ctx, cancel := context.WithTimeout(context.Background(), coldTimeout)
		defer cancel()

		totalRows := 0
		since := time.Now().AddDate(0, 0, -1)
		for _, code := range codes {
			reqCtx, reqCancel := context.WithTimeout(ctx, reqTimeout)
			rows, err := src.FetchLargeOrder(reqCtx, code, since)
			reqCancel()
			if err != nil {
				if errors.Is(err, source.ErrNoData) {
					continue
				}
				log.Warn("large_order_poll_cold: fetch failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			if len(rows) == 0 {
				continue
			}
			if err := svc.SyncDaily(ctx, rows[0].TradeTime, rows); err != nil {
				log.Warn("large_order_poll_cold: sync failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			totalRows += len(rows)
		}
		log.Info("large_order_poll_cold: complete",
			zap.Int("codes", len(codes)),
			zap.Int("rows", totalRows),
		)
		return totalRows, nil
	}
}
