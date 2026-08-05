// G22.10.b: realtime per-tick large-order poller.
//
// PerTickPoll is the hot-tier poller for the
// `order_type="per_tick"` rows in the large_order table.
// The 3s tick + market-hours-only gate + watchlist ∪
// config hot-code union mirror the depth/large_order hot
// tier pattern, with two differences:
//
//   - 3s tick (not 10s): per-tick threshold is 10万 (vs
//     per-fill 50万 / daily millions); a 10s tick would
//     skip a lot of interesting trades.
//   - No cold tier: per-tick is realtime signal, not
//     historical pattern mining. The 5min cold tier from
//     large_order_poll_cold doesn't apply — operators who
//     want backfill use the per-fill or daily path instead.
//
// The market-hours gate reuses the InAshareTradingHours
// helper from quote_push.go (same package); the eastmoney
// `details/get` endpoint returns empty data outside
// 09:30-11:30 / 13:00-15:00 Asia/Shanghai, so the gate
// saves the HTTP round trip + log spam during off hours.
//
// Wire: dispatch.go's `pertick_poll` case calls this with
// the global LargeOrderService + source.Manager. The hot
// code set comes from hotCodes() — watchlist ∪ Depth.HotCodes
// from config.yaml. Default-disabled in config.yaml because
// the upstream is a 公开 endpoint with rate limits; operator
// opts in once they have a watchlist and the related jobs
// (large_order_poll_hot, depth_poll_hot) running.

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

// PerTickPollDefaults are the documented defaults that
// apply when the operator leaves the corresponding config
// field at 0 (0-or-explicit rule, G22.8).
//
//   - defaultPerTickInterval = 3s: matches the WS quote
//     push interval; a finer tick would risk eastmoney
//     rate-limiting without giving us extra signal.
//   - defaultPerTickSinceLookback = 2*interval: the
//     since=now-2*interval window ensures we capture the
//     last ~2 ticks' worth of data even if a per-tick
//     call is delayed by 1 tick. 6s at the default 3s
//     interval.
const (
	defaultPerTickInterval       = 3 * time.Second
	defaultPerTickSinceLookback  = 2 // multiplier on interval
	defaultPerTickHotTimeout     = 60 * time.Second
	defaultPerTickRequestTimeout = 5 * time.Second
)

// PerTickPollConfig bundles the per-job knobs. Same shape
// as the dispatch-time PankouPollerTimeouts (G22.8) so the
// operator can tune the per-tick poller the same way:
//
//   - HotTimeout: cap on a single hot tick (all hot codes).
//     defaultPerTickHotTimeout = 60s.
//   - RequestTimeout: cap on each individual FetchPerTick
//     HTTP call. defaultPerTickRequestTimeout = 5s.
//   - Interval: the cron-driven tick cadence. The cron
//     spec in config.yaml must match — 3s default. Used
//     here to compute the since lookback (now - 2*interval).
type PerTickPollConfig struct {
	HotTimeout     time.Duration
	RequestTimeout time.Duration
	Interval        time.Duration
}

// resolvedPerTickTimeouts applies the documented defaults
// for any field the operator left at 0. Mirrors
// resolvedLargeOrderTimeouts / resolvedDepthTimeouts.
func resolvedPerTickTimeouts(cfg PerTickPollConfig) (hot, request, interval time.Duration) {
	hot = cfg.HotTimeout
	if hot == 0 {
		hot = defaultPerTickHotTimeout
	}
	request = cfg.RequestTimeout
	if request == 0 {
		request = defaultPerTickRequestTimeout
	}
	interval = cfg.Interval
	if interval == 0 {
		interval = defaultPerTickInterval
	}
	return
}

// perTickNow is the clock source for the per-tick poller.
// Tests can swap this to a deterministic function to drive
// the market-hours gate without faking time.Now at the
// system level. Production code never sets this; it stays
// as time.Now.
var perTickNow = time.Now

// PerTickPoll is the G22.10.b hot-tier per-tick poller.
// 3s tick, market-hours-only, watchlist ∪ config hot codes.
// One LargeOrderService.SyncPerTick per hot code per tick.
//
// `src` may be the source.Manager (preferred) or a single
// source — Manager.FetchPerTick walks primary → fallback
// internally (G22.10.a), and tushare / tencent return
// ErrNotImplemented so the manager short-circuits to akshare
// without a wasted wire call.
//
// Error handling matches the other hot-tier pollers:
// per-code fetch errors are logged + the code is skipped,
// not failed-the-tick. Single code "no data" (after-hours
// race with the gate, or upstream-empty) is the expected
// outcome most of the time and is silently dropped.
func PerTickPoll(svc *service.LargeOrderService, src source.Source, db *gorm.DB, log *zap.Logger, cfg PerTickPollConfig) func() (int, error) {
	hotTimeout, reqTimeout, interval := resolvedPerTickTimeouts(cfg)
	// Pre-compute the since lookback once at construction
	// time so the hot loop doesn't recompute it every tick.
	// The window is "the last 2 ticks" — enough to dedupe
	// the previous tick's rows on a re-poll but small
	// enough that we don't fetch more than we need.
	sinceLookback := time.Duration(defaultPerTickSinceLookback) * interval
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("pertick_poll: LargeOrderService not wired")
		}
		if src == nil {
			return 0, errors.New("pertick_poll: source nil")
		}
		// Market-hours gate: skip the whole tick outside
		// A-share continuous auction windows. Saves the
		// HTTP round trip + log spam during off hours;
		// the eastmoney details/get endpoint returns empty
		// data outside 09:30-11:30 / 13:00-15:00 anyway.
		if !InAshareTradingHours(perTickNow()) {
			return 0, nil
		}
		codes, err := hotCodes(db)
		if err != nil {
			return 0, fmt.Errorf("pertick_poll: hotCodes: %w", err)
		}
		if len(codes) == 0 {
			log.Debug("pertick_poll: hot list empty, skipping tick")
			return 0, nil
		}

		ctx, cancel := context.WithTimeout(context.Background(), hotTimeout)
		defer cancel()

		// since is the lower bound on HH:MM:SS within
		// today. We compute it from the current time so
		// the window slides forward as the day progresses
		// (no "from yesterday" leftover when the morning
		// session opens at 09:30).
		since := perTickNow().Add(-sinceLookback)
		totalRows := 0
		for _, code := range codes {
			reqCtx, reqCancel := context.WithTimeout(ctx, reqTimeout)
			rows, err := src.FetchPerTick(reqCtx, code, since)
			reqCancel()
			if err != nil {
				// After-hours race (gate just opened, or
				// upstream empty for a quiet code) → silent
				// skip. Any other error is logged + skip —
				// the hot tier doesn't fail-the-tick.
				if errors.Is(err, source.ErrNoData) {
					continue
				}
				log.Warn("pertick_poll: fetch failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			if len(rows) == 0 {
				continue
			}
			if err := svc.SyncPerTick(ctx, perTickNow(), rows); err != nil {
				log.Warn("pertick_poll: sync failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			totalRows += len(rows)
		}
		log.Info("pertick_poll: complete",
			zap.Int("codes", len(codes)),
			zap.Int("rows", totalRows),
		)
		return totalRows, nil
	}
}
