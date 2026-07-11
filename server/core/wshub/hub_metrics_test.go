package wshub

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"alphahunter/core/metrics"
	"alphahunter/model"
)

// resetForWiring clears only the WS counters — we share the
// metrics.Registry with other tests in the metrics package and
// don't want to wipe unrelated state.
func resetForWiring() {
	metrics.WSConnectionsTotal.Reset()
	metrics.WSMessagesTotal.Reset()
	metrics.WSDroppedTotal.Reset()
}

// TestHubMetricsWiring_RegisterAndBroadcast is the integration
// test that confirms the metric calls actually fire from the hub
// hot path. The unit tests in metrics/ws_test.go cover the
// record helpers themselves; this one would catch a bug like
// "we wired RecordWSConnection into Hub.Register but used the
// wrong op label and nobody noticed".
func TestHubMetricsWiring_RegisterAndBroadcast(t *testing.T) {
	resetForWiring()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := NewHub(nil)
	go h.Run(ctx)
	defer h.Stop()

	// Construct a real Client with a buffered send channel — no
	// actual websocket.Conn is needed because Broadcast only
	// writes into client.send; WritePump / ReadPump are not in
	// the path under test.
	c := &Client{hub: h, send: make(chan []byte, SendBufSize)}
	h.Register(c)
	h.Subscribe(c, []string{"600000.SH"})

	waitForHub(t, func() bool { return h.ClientCount() == 1 })

	h.Broadcast([]model.QuoteRealtime{{
		TSCode:       "600000.SH",
		SnapshotTime: time.Now(),
	}})

	// Wait for fanout to drain — the goroutine inside fanout is
	// synchronous under RLock, so by the time h.Stats() reports
	// fanoutCount > 0 the counter has been incremented.
	waitForHub(t, func() bool {
		return testutil.ToFloat64(
			metrics.WSMessagesTotal.WithLabelValues("out", "quote"),
		) >= 1
	})

	if got := testutil.ToFloat64(
		metrics.WSConnectionsTotal.WithLabelValues("open"),
	); got != 1 {
		t.Errorf("ws_connections_total{op=open} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.WSMessagesTotal.WithLabelValues("out", "quote"),
	); got != 1 {
		t.Errorf("ws_messages_total{direction=out,kind=quote} = %v, want 1", got)
	}
}

// TestHubMetricsWiring_UnregisterEmitsClose confirms the close
// path increments ws_connections_total{op=close} (NOT op=drop,
// which is reserved for hub-kicked disconnects).
func TestHubMetricsWiring_UnregisterEmitsClose(t *testing.T) {
	resetForWiring()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := NewHub(nil)
	go h.Run(ctx)
	defer h.Stop()

	c := &Client{hub: h, send: make(chan []byte, SendBufSize)}
	h.Register(c)
	waitForHub(t, func() bool { return h.ClientCount() == 1 })

	h.Unregister(c)
	waitForHub(t, func() bool { return h.ClientCount() == 0 })

	if got := testutil.ToFloat64(
		metrics.WSConnectionsTotal.WithLabelValues("close"),
	); got != 1 {
		t.Errorf("ws_connections_total{op=close} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.WSConnectionsTotal.WithLabelValues("drop"),
	); got != 0 {
		t.Errorf("ws_connections_total{op=drop} = %v, want 0 (close != drop)", got)
	}
}

// TestHubMetricsWiring_BroadcastDropEmitsReason fills the hub
// broadcast channel to capacity and then issues one more
// Broadcast — the second one must be dropped at the call site
// (channel full) and increment ws_dropped_total{reason=broadcast}.
func TestHubMetricsWiring_BroadcastDropEmitsReason(t *testing.T) {
	resetForWiring()

	// Build a hub but DO NOT start its Run loop — the broadcast
	// channel will stay empty, so the first call succeeds but
	// the second is dropped (Run is what drains the channel).
	h := NewHub(nil)

	// First broadcast: goes into the buffered channel.
	h.Broadcast([]model.QuoteRealtime{{TSCode: "600000.SH"}})
	// Second broadcast: the channel has capacity 16, so we need
	// to fill it. Looping is cheap and avoids depending on the
	// channel's exact size (could change).
	for i := 0; i < 100; i++ {
		h.Broadcast([]model.QuoteRealtime{{TSCode: "600000.SH"}})
	}

	if got := testutil.ToFloat64(
		metrics.WSDroppedTotal.WithLabelValues("broadcast"),
	); got < 1 {
		t.Errorf("ws_dropped_total{reason=broadcast} = %v, want >= 1 (hub.run not started, all but the first should be dropped)", got)
	}
}
