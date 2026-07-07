package initialize

import (
	"go.uber.org/zap"

	"alphahunter/core/wshub"
	"alphahunter/global"
)

// InitWSHub builds the WebSocket pub/sub hub (Phase G13.2). Returns
// nil + logs a warning when config.ws.enabled=false so callers can
// skip wiring the WS route.
//
// The hub Run goroutine is NOT started here — main.go is the only
// place that should manage long-lived goroutines, and we want the
// graceful shutdown sequence in main.go to own the hub's lifecycle.
// See main.go (commit 2) for the `go hub.Run(ctx)` call and the
// matching `hub.Stop()` in the shutdown sequence.
func InitWSHub() *wshub.Hub {
	global.AH_WS_HUB = nil
	if !global.AH_CONFIG.WS.Enabled {
		global.AH_LOG.Info("ws hub disabled in config; skipping",
			zap.String("phase", "G13.2"),
		)
		return nil
	}
	hub := wshub.NewHub(global.AH_LOG)
	global.AH_WS_HUB = hub
	global.AH_LOG.Info("ws hub initialized",
		zap.String("phase", "G13.2"),
		zap.Duration("push_interval", global.AH_CONFIG.WS.PushInterval),
		zap.Duration("fetch_timeout", global.AH_CONFIG.WS.FetchTimeout),
		zap.Bool("trading_hours_only", global.AH_CONFIG.WS.TradingHoursOnly),
	)
	return hub
}
