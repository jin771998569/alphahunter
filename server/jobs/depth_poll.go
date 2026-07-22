package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source"
)

// depthPollHotTimeout caps a single hot-tier tick. 100 codes ×
// 1-2 HTTP calls each at ~500ms → ~50-100s worst case. We give
// it 90s so a slow upstream doesn't bleed into the next tick.
const depthPollHotTimeout = 90 * time.Second

// depthPollColdTimeout caps a single cold-tier tick. 5400 codes
// × 1 call at 200ms ≈ 18 minutes worst case. We give it 30
// minutes so the cron can overlap (the next tick won't be
// started by cron until the previous one finishes; the lock
// pattern is a no-op here since depth_poll_cold and
// depth_poll_hot are separate jobs with separate locks).
const depthPollColdTimeout = 30 * time.Minute

// depthPollRequestTimeout caps each individual source.FetchDepth
// call. Short enough that a single hung upstream doesn't stall
// the whole tick.
const depthPollRequestTimeout = 5 * time.Second

// DepthPollHot is the hot-tier depth poller. 10s tick (cron
// spec `*/10 * * * * *`). Processes a small "hot" code set
// (watchlist ∪ config hot list) with snapshot persistence +
// cancel-signal compute + (in a G18.5 follow-up) WS push to
// the frontend.
//
// "Hot" means: 10s tick → ~5-10s upstream latency is OK →
// the latest snapshot is always fresh. Watchlist ∪ a static
// top-N from config covers the everyday user-facing codes
// (大盘蓝筹 / 用户的自选股). Anything not in the hot set
// lives in the cold tier (5min tick, no signal compute).
func DepthPollHot(svc *service.DepthService, cancelSvc *service.CancelSignalService, src source.Source, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("depth_poll_hot: DepthService not wired")
		}
		if src == nil {
			return 0, errors.New("depth_poll_hot: source nil")
		}
		codes, err := hotCodes(db)
		if err != nil {
			return 0, fmt.Errorf("depth_poll_hot: hotCodes: %w", err)
		}
		if len(codes) == 0 {
			log.Debug("depth_poll_hot: hot list empty, skipping tick")
			return 0, nil
		}

		ctx, cancel := context.WithTimeout(context.Background(), depthPollHotTimeout)
		defer cancel()

		totalRows := 0
		totalSignals := 0
		for _, code := range codes {
			reqCtx, reqCancel := context.WithTimeout(ctx, depthPollRequestTimeout)
			rows, err := src.FetchDepth(reqCtx, code)
			reqCancel()
			if err != nil {
				if errors.Is(err, source.ErrNoData) {
					// Single code "no data" is normal during
					// non-trading hours or for illiquid codes.
					// Don't fail the whole tick; just skip.
					continue
				}
				log.Warn("depth_poll_hot: fetch failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			if len(rows) == 0 {
				continue
			}
			if err := svc.InsertBatch(ctx, rows); err != nil {
				log.Warn("depth_poll_hot: insert failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			totalRows += len(rows)

			// Cancel signal compute (G18.3 hot tier only). The
			// cold tier skips this because the 5min tick interval
			// makes "rapid drop" detection unreliable (drops
			// happen between ticks, not within them).
			if cancelSvc == nil {
				continue
			}
			signalTime := rows[0].SnapshotTime
			prev, perr := svc.GetLatestBefore(ctx, code, signalTime)
			if perr != nil {
				if !service.IsNotFound(perr) {
					log.Warn("depth_poll_hot: get prev failed",
						zap.String("ts_code", code),
						zap.Error(perr),
					)
				}
				continue
			}
			signals := service.ComputeSignals(code, prev, rows, signalTime)
			if len(signals) == 0 {
				continue
			}
			if err := cancelSvc.InsertBatch(ctx, signals); err != nil {
				log.Warn("depth_poll_hot: signal insert failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			totalSignals += len(signals)
		}
		log.Info("depth_poll_hot: complete",
			zap.Int("codes", len(codes)),
			zap.Int("rows", totalRows),
			zap.Int("signals", totalSignals),
		)
		return totalRows, nil
	}
}

// DepthPollCold is the cold-tier depth poller. 5min tick.
// Processes all is_active=1 stocks (minus the hot list to
// avoid duplicate work) with snapshot persistence. No cancel
// signal compute (interval is too coarse for "rapid drop"
// detection).
//
// Bandwidth: 5400 codes × 1 FetchDepth call / 5min ≈ 18 req/s,
// which sits comfortably under eastmoney's ~30 req/s limit.
// If the upstream rate-limits, the cron + SkipIfStillRunning
// config in the scheduler_jobs row will keep the next tick
// from overlapping.
func DepthPollCold(svc *service.DepthService, src source.Source, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("depth_poll_cold: DepthService not wired")
		}
		if src == nil {
			return 0, errors.New("depth_poll_cold: source nil")
		}
		hot, err := hotCodes(db)
		if err != nil {
			return 0, fmt.Errorf("depth_poll_cold: hotCodes: %w", err)
		}
		hotSet := make(map[string]struct{}, len(hot))
		for _, c := range hot {
			hotSet[c] = struct{}{}
		}
		codes, err := activeCodes(db, hotSet)
		if err != nil {
			return 0, fmt.Errorf("depth_poll_cold: activeCodes: %w", err)
		}
		if len(codes) == 0 {
			log.Debug("depth_poll_cold: code list empty, skipping tick")
			return 0, nil
		}

		ctx, cancel := context.WithTimeout(context.Background(), depthPollColdTimeout)
		defer cancel()

		totalRows := 0
		for _, code := range codes {
			reqCtx, reqCancel := context.WithTimeout(ctx, depthPollRequestTimeout)
			rows, err := src.FetchDepth(reqCtx, code)
			reqCancel()
			if err != nil {
				if errors.Is(err, source.ErrNoData) {
					continue
				}
				log.Warn("depth_poll_cold: fetch failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			if len(rows) == 0 {
				continue
			}
			if err := svc.InsertBatch(ctx, rows); err != nil {
				log.Warn("depth_poll_cold: insert failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			totalRows += len(rows)
		}
		log.Info("depth_poll_cold: complete",
			zap.Int("codes", len(codes)),
			zap.Int("rows", totalRows),
		)
		return totalRows, nil
	}
}

// hotCodes returns the union of (a) every distinct ts_code in
// the watchlist table across all users, and (b) the static
// hot list from config (alphahunter.config.depth.hot_codes,
// a YAML list). Returns an empty slice (not nil) when
// the watchlist is empty AND the config list is empty — the
// poller skips the tick in that case.
//
// Why "DISTINCT ts_code": multiple users may watch the same
// code, and we don't want the poller to fetch it twice.
// Same dedup applies to the config list when the same code
// is in both — we don't want to fetch it twice from the
// poller's perspective either.
//
// G18.8 fix: G18.0~G18.7 had a comment claiming this
// function reads config.depth.hot_codes but the
// implementation only read the watchlist. The config branch
// was a TODO that never landed. Without it, "hot tier"
// really meant "watchlist tier" — operators who hadn't
// populated the watchlist table (e.g. fresh deploy, no
// admin UI access yet) couldn't get any hot tier coverage
// without an empty watchlist.
func hotCodes(db *gorm.DB) ([]string, error) {
	seen := make(map[string]struct{})
	out := make([]string, 0)

	// (a) watchlist table — all users.
	var watched []string
	if err := db.Model(&model.Watchlist{}).
		Distinct("ts_code").
		Pluck("ts_code", &watched).Error; err != nil {
		return nil, err
	}
	for _, c := range watched {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if _, ok := seen[c]; ok {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}

	// (b) config-level hot list. We don't validate the
	// config field at job time — bad entries just produce
	// "fetch failed" warnings on each tick, the same as
	// bad watchlist entries.
	for _, c := range global.AH_CONFIG.Depth.HotCodes {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if _, ok := seen[c]; ok {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}

	return out, nil
}

// activeCodes returns the is_active=1 stock list, excluding
// any code in `exclude`. Used by DepthPollCold and
// LargeOrderPollCold to skip codes the hot tier is already
// handling.
func activeCodes(db *gorm.DB, exclude map[string]struct{}) ([]string, error) {
	var codes []string
	if err := db.Model(&model.Stock{}).
		Where("is_active = ?", 1).
		Pluck("ts_code", &codes).Error; err != nil {
		return nil, err
	}
	if len(exclude) == 0 {
		return codes, nil
	}
	out := codes[:0]
	for _, c := range codes {
		if _, skip := exclude[c]; !skip {
			out = append(out, c)
		}
	}
	return out, nil
}
