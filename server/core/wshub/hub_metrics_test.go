package wshub

import (
	"context"
	"errors"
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
	h := NewHub(nil, NewInMemoryBus(), "ws.test")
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
	h := NewHub(nil, NewInMemoryBus(), "ws.test")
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

// TestHubMetricsWiring_BroadcastDropEmitsReason verifies the
// "broadcast drop" path emits ws_dropped_total{reason=broadcast}.
//
// G14.1: the drop path changed. Pre-G14.1 it was "hub.broadcast
// channel full". Post-G14.1 the channel is gone; the drop fires
// when bus.Publish returns an error (bus closed, redis down, etc.).
// We exercise that path with a tiny in-test "always-fail" bus.
func TestHubMetricsWiring_BroadcastDropEmitsReason(t *testing.T) {
	resetForWiring()

	// failingBus returns an error from every Publish. Hub will
	// convert that into ws_dropped_total{reason=broadcast}.
	failingBus := &failingBusForTest{err: errors.New("simulated bus failure")}

	// Build a hub with the failing bus. We don't start Run — but
	// it doesn't matter: Broadcast calls bus.Publish synchronously
	// (the bus is the new channel), so the failure path is hit
	// regardless of Run state.
	h := NewHub(nil, failingBus, "ws.test")

	// A few Broadcast calls; all should fail at bus.Publish and
	// increment the drop counter.
	for i := 0; i < 5; i++ {
		h.Broadcast([]model.QuoteRealtime{{TSCode: "600000.SH"}})
	}

	if got := testutil.ToFloat64(
		metrics.WSDroppedTotal.WithLabelValues("broadcast"),
	); got < 1 {
		t.Errorf("ws_dropped_total{reason=broadcast} = %v, want >= 1 (bus.Publish failed 5 times, each should drop)", got)
	}
}

// failingBusForTest is a no-op MessageBus that returns err from
// every Publish. Other methods are stubs that won't be called
// in this test. Inline in this test file because the type is
// only relevant to the drop-counter test.
type failingBusForTest struct {
	err error
}

func (b *failingBusForTest) Publish(ctx context.Context, channel string, payload []byte) (int64, error) {
	return 0, b.err
}

func (b *failingBusForTest) Subscribe(ctx context.Context, channel string) (<-chan Message, error) {
	// Return a never-closing channel so the hub runloop blocks here
	// if anyone starts it. We don't start Run in this test, so this
	// is never called; the stub is just for interface completeness.
	ch := make(chan Message)
	return ch, nil
}

func (b *failingBusForTest) Close() error { return nil }
