// Package jobs contains the cron-driven background work for
// alphahunter server. Each file is one job; jobs run on the robfig/cron
// scheduler wired by initialize/scheduler.go.
//
// quote_push.go (Phase G13.2) is a long-lived *ticker* rather than a
// scheduler job — it runs in its own goroutine for the lifetime of
// the process, not on a cron schedule. It still lives in jobs/ because
// the only thing it does is "periodically call source.FetchQuoteRealtime
// and feed the result to wshub.Hub". main.go wires it up in commit 2
// of G13.2 alongside the WS hub.
package jobs

import (
	"context"
	"sort"
	"time"

	"go.uber.org/zap"

	"alphahunter/core/wshub"
	"alphahunter/source"
)

// QuotePushConfig tunes the ticker loop. Zero values get sensible
// defaults so callers can omit fields they don't care about.
type QuotePushConfig struct {
	// Interval between fetches. Default 3s.
	Interval time.Duration
	// Per-fetch timeout. Default 10s.
	FetchTimeout time.Duration
	// TradingHoursOnly, when true, skips the fetch outside A-share
	// trading hours (Mon-Fri 09:30-11:30 + 13:00-15:00 Asia/Shanghai).
	// The zero value remains false for explicit callers; committed app
	// config defaults this to true to protect public market endpoints.
	TradingHoursOnly bool
	// Logger receives one info/warn line per tick. nil → zap.NewNop.
	Logger *zap.Logger
}

// InAshareTradingHours reports whether now falls inside the regular
// A-share continuous auction windows: Mon-Fri 09:30-11:30 and
// 13:00-15:00 Asia/Shanghai. It intentionally ignores exchange
// holidays; adding an exchange calendar is a later phase.
func InAshareTradingHours(now time.Time) bool {
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	local := now.In(loc)
	weekday := local.Weekday()
	if weekday == time.Saturday || weekday == time.Sunday {
		return false
	}
	hh, mm, _ := local.Clock()
	mins := hh*60 + mm
	return (mins >= 9*60+30 && mins < 11*60+30) ||
		(mins >= 13*60 && mins < 15*60)
}

// QuotePushTick runs the fetch-broadcast loop until ctx is done.
//
// Lifecycle: caller does `go jobs.QuotePushTick(ctx, hub, src, cfg)`.
// On ctx cancel the loop returns ctx.Err() promptly at the next tick
// boundary; an in-flight FetchQuoteRealtime is allowed to finish (it
// uses its own context.WithTimeout(context.Background(), ...) so it
// survives the cancel).
//
// Why we don't inherit ctx into the fetch: the ticker should stop on
// the NEXT tick, not abort a half-done HTTP call mid-flight. Mirrors
// the same discipline as G13.1 async backtest workers (see
// GOTCHAS.md "异步 worker 不能继承 handler request context").
func QuotePushTick(ctx context.Context, hub *wshub.Hub, src source.Source, cfg QuotePushConfig) error {
	interval := cfg.Interval
	if interval <= 0 {
		interval = 3 * time.Second
	}
	timeout := cfg.FetchTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	log := cfg.Logger
	if log == nil {
		log = zap.NewNop()
	}

	t := time.NewTicker(interval)
	defer t.Stop()

	log.Info("quote_push: started",
		zap.Duration("interval", interval),
		zap.Duration("fetch_timeout", timeout),
		zap.Bool("trading_hours_only", cfg.TradingHoursOnly),
	)
	for {
		select {
		case <-ctx.Done():
			log.Info("quote_push: stopping", zap.Error(ctx.Err()))
			return ctx.Err()
		case <-t.C:
			if cfg.TradingHoursOnly && !InAshareTradingHours(time.Now()) {
				continue
			}
			codes := hub.SubscribedCodes()
			if len(codes) == 0 {
				continue
			}
			sort.Strings(codes)
			// Each tick uses its own context.Background so an
			// external ctx cancel doesn't kill an in-flight fetch.
			fetchCtx, cancel := context.WithTimeout(context.Background(), timeout)
			snaps, err := src.FetchQuoteRealtime(fetchCtx, codes)
			cancel()
			if err != nil {
				log.Warn("quote_push: fetch failed",
					zap.Error(err),
					zap.Int("codes", len(codes)),
				)
				continue
			}
			if len(snaps) == 0 {
				continue
			}
			hub.Broadcast(snaps)
			log.Debug("quote_push: broadcast",
				zap.Int("snapshots", len(snaps)),
				zap.Int("codes", len(codes)),
			)
		}
	}
}
