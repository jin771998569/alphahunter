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
// G14.1: hub now needs a MessageBus. The bus type is read from
// config.ws.bus_type ("inmemory" default, or "redis" for multi-pod).
// For "redis" the global Redis client is reused — no new connection.
//
// The hub Run goroutine is NOT started here — main.go is the only
// place that should manage long-lived goroutines, and we want the
// graceful shutdown sequence in main.go to own the hub's lifecycle.
// See main.go for the `go hub.Run(ctx)` call and the matching
// `hub.Stop()` in the shutdown sequence.
//
// Bus lifecycle: the bus is closed AFTER the hub stops (so no
// messages are lost mid-shutdown). In single-pod "inmemory" mode
// the bus is internal — closing it just closes the subscribe
// channels; harmless.
func InitWSHub() *wshub.Hub {
	global.AH_WS_HUB = nil
	if !global.AH_CONFIG.WS.Enabled {
		global.AH_LOG.Info("ws hub disabled in config; skipping",
			zap.String("phase", "G13.2"),
		)
		return nil
	}

	busType := global.AH_CONFIG.WS.BusType
	if busType == "" {
		busType = "inmemory"
	}
	busChannel := global.AH_CONFIG.WS.BusChannel
	if busChannel == "" {
		busChannel = "ws.quote"
	}

	var bus wshub.MessageBus
	switch busType {
	case "inmemory":
		bus = wshub.NewInMemoryBus()
	case "redis":
		if global.AH_REDIS == nil {
			// Defensive: don't crash on a misconfigured redis bus
			// without a working client. Fall back to in-memory and
			// log loudly.
			global.AH_LOG.Warn("ws hub: bus_type=redis but AH_REDIS is nil; falling back to in-memory",
				zap.String("phase", "G14.1"),
			)
			bus = wshub.NewInMemoryBus()
			busType = "inmemory"
		} else {
			bus = wshub.NewRedisBus(global.AH_REDIS)
		}
	default:
		global.AH_LOG.Warn("ws hub: unknown bus_type; falling back to in-memory",
			zap.String("bus_type", busType),
			zap.String("phase", "G14.1"),
		)
		bus = wshub.NewInMemoryBus()
		busType = "inmemory"
	}

	hub := wshub.NewHub(global.AH_LOG, bus, busChannel)
	global.AH_WS_HUB = hub
	// G22.7: store the bus so InitJobHub can reuse it. Sharing
	// the bus instance (rather than creating a second one) keeps
	// the transport a single object — channels are the
	// namespaces. In single-pod mode this is purely an in-process
	// optimization; in multi-pod (Redis) mode it means one Redis
	// client backs both ws.quote and ws.job.
	global.AH_WS_BUS = bus
	global.AH_LOG.Info("ws hub initialized",
		zap.String("phase", "G14.1+G22.7"),
		zap.String("bus_type", busType),
		zap.String("bus_channel", busChannel),
		zap.Duration("push_interval", global.AH_CONFIG.WS.PushInterval),
		zap.Duration("fetch_timeout", global.AH_CONFIG.WS.FetchTimeout),
		zap.Bool("trading_hours_only", global.AH_CONFIG.WS.TradingHoursOnly),
	)
	return hub
}
