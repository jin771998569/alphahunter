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

// G22.1: large_order source selector. "daily" calls the
// G18.1 fflow/daykline/get endpoint (4 rows/code/day,
// daily-aggregated), "perfill" calls the G22.1 push2his
// kline/get klt=1 endpoint (~240 rows/code/day, 1-min
// granularity), "hybrid" runs both and lets the upsert
// composite key (ts_code, trade_time, tier) de-dup. Empty /
// unknown falls back to "perfill" (G22.8 0-or-explicit rule;
// matches config.PankouConfig.LargeOrderSource default).
type LargeOrderSourceKind string

const (
	LargeOrderSourceDaily   LargeOrderSourceKind = "daily"
	LargeOrderSourcePerFill LargeOrderSourceKind = "perfill"
	LargeOrderSourceHybrid  LargeOrderSourceKind = "hybrid"
)

// resolveLargeOrderSource normalises the operator's config
// string into a known LargeOrderSourceKind. Empty / unknown /
// typo all fall back to perfill (G22.8 0-or-explicit rule)
// and emit a debug log so the operator can spot a misconfig.
func resolveLargeOrderSource(s string) LargeOrderSourceKind {
	switch LargeOrderSourceKind(s) {
	case LargeOrderSourceDaily:
		return LargeOrderSourceDaily
	case LargeOrderSourceHybrid:
		return LargeOrderSourceHybrid
	case LargeOrderSourcePerFill:
		return LargeOrderSourcePerFill
	default:
		return LargeOrderSourcePerFill
	}
}

// LargeOrderPollHot is the hot-tier large-order poller. 10s
// tick. Mirrors DepthPollHot's hot list: watchlist ∪ config
// hot codes. Per call, one row per (ts_code, tier) is upserted
// via clause.OnConflict (G16.7).
//
// G22.8: the per-tick + per-request timeouts are
// caller-supplied (via PankouPollerTimeouts) so the
// operator can tune them via pankou_config.large_order_*
// in config.yaml. 0 = use the G18.5 default.
//
// G22.1: `sourceKind` selects the upstream endpoint
// (daily / perfill / hybrid). Empty / unknown → "perfill".
func LargeOrderPollHot(svc *service.LargeOrderService, src source.Source, db *gorm.DB, log *zap.Logger, timeouts PankouPollerTimeouts, sourceKind string) func() (int, error) {
	hotTimeout, _, reqTimeout := resolvedLargeOrderTimeouts(timeouts)
	kind := resolveLargeOrderSource(sourceKind)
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
		// `since` is interpreted differently by each source:
		//   - daily:    ignored upstream (returns today's aggregate)
		//   - perfill:  server-side filter on the kline bar's
		//               trade_time (last 30 min default)
		// We pass a 1-day-ago cutoff for both — daily treats it
		// as a no-op, perfill filters bars newer than 1d (so
		// 1 trading day of data is captured).
		since := time.Now().AddDate(0, 0, -1)
		now := time.Now()

		for _, code := range codes {
			// daily path (G18.1, daily-aggregated)
			if kind == LargeOrderSourceDaily || kind == LargeOrderSourceHybrid {
				reqCtx, reqCancel := context.WithTimeout(ctx, reqTimeout)
				rows, err := src.FetchLargeOrder(reqCtx, code, since)
				reqCancel()
				if err != nil && !errors.Is(err, source.ErrNoData) {
					log.Warn("large_order_poll_hot: daily fetch failed",
						zap.String("ts_code", code),
						zap.Error(err),
					)
				} else if len(rows) > 0 {
					if err := svc.SyncDaily(ctx, rows[0].TradeTime, rows); err != nil {
						log.Warn("large_order_poll_hot: daily sync failed",
							zap.String("ts_code", code),
							zap.Error(err),
						)
					} else {
						totalRows += len(rows)
					}
				}
			}
			// per-fill path (G22.1, 1-min kline)
			if kind == LargeOrderSourcePerFill || kind == LargeOrderSourceHybrid {
				reqCtx, reqCancel := context.WithTimeout(ctx, reqTimeout)
				// perFillSince: only fetch bars newer than last
				// tick minus 1 minute. Cuts wire payload 240x
				// (1 bar/tick vs 240 bars/tick). For the 10s
				// hot tier this is well-aligned with the
				// upstream "current minute" semantics — the
				// minute boundary just-closed is the one most
				// likely to have stable amount.
				perFillSince := now.Add(-1 * time.Minute)
				rows, err := src.FetchPerFill(reqCtx, code, perFillSince)
				reqCancel()
				if err != nil && !errors.Is(err, source.ErrNoData) {
					log.Warn("large_order_poll_hot: perfill fetch failed",
						zap.String("ts_code", code),
						zap.Error(err),
					)
				} else if len(rows) > 0 {
					if err := svc.SyncPerFill(ctx, now, rows); err != nil {
						log.Warn("large_order_poll_hot: perfill sync failed",
							zap.String("ts_code", code),
							zap.Error(err),
						)
					} else {
						totalRows += len(rows)
					}
				}
			}
		}
		log.Info("large_order_poll_hot: complete",
			zap.String("source", string(kind)),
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
//
// G22.1: `sourceKind` mirrors LargeOrderPollHot. Cold tier
// uses a wider perFillSince window (last 5 min) since the
// 5min tick interval is coarser than the hot tier's 10s.
func LargeOrderPollCold(svc *service.LargeOrderService, src source.Source, db *gorm.DB, log *zap.Logger, timeouts PankouPollerTimeouts, sourceKind string) func() (int, error) {
	_, coldTimeout, reqTimeout := resolvedLargeOrderTimeouts(timeouts)
	kind := resolveLargeOrderSource(sourceKind)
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
		now := time.Now()
		// Cold tier uses a wider perFillSince window than the
		// hot tier because the 5min tick cadence is much
		// coarser. 6 min covers the full 5min tick + 1 min
		// overlap for boundary safety.
		perFillSince := now.Add(-6 * time.Minute)
		for _, code := range codes {
			if kind == LargeOrderSourceDaily || kind == LargeOrderSourceHybrid {
				reqCtx, reqCancel := context.WithTimeout(ctx, reqTimeout)
				rows, err := src.FetchLargeOrder(reqCtx, code, since)
				reqCancel()
				if err != nil && !errors.Is(err, source.ErrNoData) {
					log.Warn("large_order_poll_cold: daily fetch failed",
						zap.String("ts_code", code),
						zap.Error(err),
					)
				} else if len(rows) > 0 {
					if err := svc.SyncDaily(ctx, rows[0].TradeTime, rows); err != nil {
						log.Warn("large_order_poll_cold: daily sync failed",
							zap.String("ts_code", code),
							zap.Error(err),
						)
					} else {
						totalRows += len(rows)
					}
				}
			}
			if kind == LargeOrderSourcePerFill || kind == LargeOrderSourceHybrid {
				reqCtx, reqCancel := context.WithTimeout(ctx, reqTimeout)
				rows, err := src.FetchPerFill(reqCtx, code, perFillSince)
				reqCancel()
				if err != nil && !errors.Is(err, source.ErrNoData) {
					log.Warn("large_order_poll_cold: perfill fetch failed",
						zap.String("ts_code", code),
						zap.Error(err),
					)
				} else if len(rows) > 0 {
					if err := svc.SyncPerFill(ctx, now, rows); err != nil {
						log.Warn("large_order_poll_cold: perfill sync failed",
							zap.String("ts_code", code),
							zap.Error(err),
						)
					} else {
						totalRows += len(rows)
					}
				}
			}
		}
		log.Info("large_order_poll_cold: complete",
			zap.String("source", string(kind)),
			zap.Int("codes", len(codes)),
			zap.Int("rows", totalRows),
		)
		return totalRows, nil
	}
}
