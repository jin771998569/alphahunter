package initialize

import (
	"go.uber.org/zap"

	"alphahunter/core/wshub"
	"alphahunter/global"
)

// InitJobHub builds the WebSocket pub/sub hub for job progress
// events (Phase G22.7). Returns nil + logs an info when
// config.ws.enabled=false so callers can skip wiring the
// /ws/job route.
//
// G22.7: the job hub shares a MessageBus with the market hub
// (init/ws_hub_manager.go). The bus is the transport; channels
// ("ws.quote" vs "ws.job") are the namespaces. We do NOT create
// a new bus here — the existing global.AH_WS_BUS is reused.
//
// The hub Run goroutine is NOT started here — main.go is the
// only place that should manage long-lived goroutines, and we
// want the graceful-shutdown sequence in main.go to own the
// hub's lifecycle. See main.go for the `go hub.Run(ctx)` call
// and the matching `hub.Stop()` in the shutdown sequence.
//
// Channel name comes from config.ws.bus_channel_job with a
// default of "ws.job" so it can be overridden independently of
// the market channel (e.g. operators may want to route the two
// channels to different Redis prefixes in a multi-tenant
// deployment).
func InitJobHub() *wshub.JobHub {
	global.AH_JOB_HUB = nil
	if !global.AH_CONFIG.WS.Enabled {
		global.AH_LOG.Info("job hub disabled in config; skipping",
			zap.String("phase", "G22.7"),
		)
		return nil
	}
	if global.AH_WS_BUS == nil {
		// Defensive: InitWSHub should have set the bus already.
		// If we get here with a nil bus, fall back to an
		// in-memory bus of our own — better than crashing.
		global.AH_LOG.Warn("job hub: AH_WS_BUS is nil; using fresh in-memory bus",
			zap.String("phase", "G22.7"),
		)
		global.AH_WS_BUS = wshub.NewInMemoryBus()
	}

	channel := "ws.job"
	if v, ok := lookupWSJobChannel(); ok {
		channel = v
	}

	hub := wshub.NewJobHub(global.AH_LOG, global.AH_WS_BUS, channel)
	global.AH_JOB_HUB = hub
	global.AH_LOG.Info("job hub initialized",
		zap.String("phase", "G22.7"),
		zap.String("bus_channel", channel),
	)
	return hub
}

// lookupWSJobChannel returns the configured channel name for the
// job hub, or ("", false) if config doesn't have one. We keep
// this in a separate function so a future addition of
// config.ws.bus_channel_job doesn't ripple through every callsite.
//
// The check is intentionally permissive — missing key, empty
// string, and wrong type all collapse to ("", false). The caller
// defaults to "ws.job".
func lookupWSJobChannel() (string, bool) {
	// We don't want to couple this file to viper directly just
	// for a single override; read through AH_VP if it's set
	// (the standard pattern in this package is to read through
	// the typed config, but a sub-channel override isn't worth
	// a new config field for G22.7).
	if global.AH_VP == nil {
		return "", false
	}
	v := global.AH_VP.GetString("ws.bus_channel_job")
	if v == "" {
		return "", false
	}
	return v, true
}
