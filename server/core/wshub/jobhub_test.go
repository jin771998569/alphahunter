package wshub

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// waitForJobHub is the JobHub twin of waitForHub — same pattern,
// different hub. The original test helper is hardcoded to Hub;
// replicating it keeps each hub's test file self-contained.
func waitForJobHub(t *testing.T, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(testSanityTimeout)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not reached before %s", testSanityTimeout)
}

func TestJobHubSubscribePublish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := NewJobHub(nil, NewInMemoryBus(), "ws.test.job")
	go h.Run(ctx)
	defer h.Stop()

	c := &Client{hub: nil /* only used by Close path */, send: make(chan []byte, SendBufSize)}
	h.Register(c)
	h.Subscribe(c, []uint64{42})

	waitForJobHub(t, func() bool {
		st := h.Stats()
		return st.Clients == 1 && st.Jobs == 1
	})

	h.Publish(JobProgressEvent{
		JobID:    42,
		Kind:     "backtest",
		Status:   "running",
		Progress: 0.5,
		Message:  "kline fetched",
		TS:       time.Date(2026, 7, 29, 15, 0, 0, 0, time.Local),
	})

	select {
	case raw := <-c.send:
		var msg ServerMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			t.Fatalf("decode server message: %v", err)
		}
		if msg.Type != "job_progress" {
			t.Fatalf("expected type=job_progress, got %q", msg.Type)
		}
		if msg.Code != "42" {
			t.Fatalf("expected code=42, got %q", msg.Code)
		}
		payload, ok := msg.Data.(map[string]interface{})
		if !ok {
			t.Fatalf("data not a map: %T", msg.Data)
		}
		if payload["kind"] != "backtest" || payload["status"] != "running" {
			t.Fatalf("unexpected payload: %+v", payload)
		}
	case <-time.After(testSanityTimeout):
		t.Fatalf("timed out waiting for job_progress message")
	}
}

func TestJobHubUnsubscribeStopsDelivery(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := NewJobHub(nil, NewInMemoryBus(), "ws.test.job")
	go h.Run(ctx)
	defer h.Stop()

	c := &Client{hub: nil, send: make(chan []byte, SendBufSize)}
	h.Register(c)
	h.Subscribe(c, []uint64{1, 2})
	waitForJobHub(t, func() bool { return h.Stats().Jobs == 2 })

	h.Unsubscribe(c, []uint64{1})
	waitForJobHub(t, func() bool { return h.Stats().Jobs == 1 })

	// Drain any in-flight messages from the prior subscribe (none
	// expected since we never published, but be defensive).
	drain(c.send)

	h.Publish(JobProgressEvent{JobID: 1, Kind: "backtest", Status: "running"})
	h.Publish(JobProgressEvent{JobID: 2, Kind: "backtest", Status: "running"})

	select {
	case raw := <-c.send:
		var msg ServerMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if msg.Code != "2" {
			t.Fatalf("expected only jid=2, got jid=%s", msg.Code)
		}
	case <-time.After(testSanityTimeout):
		t.Fatalf("timed out waiting for jid=2 message")
	}
	// jid=1 should not arrive; give the runloop a beat, then assert.
	select {
	case raw := <-c.send:
		t.Fatalf("unexpected message for unsubscribed jid: %s", string(raw))
	case <-time.After(50 * time.Millisecond):
		// good
	}
}

func TestJobHubPerClientIsolation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := NewJobHub(nil, NewInMemoryBus(), "ws.test.job")
	go h.Run(ctx)
	defer h.Stop()

	c1 := &Client{hub: nil, send: make(chan []byte, SendBufSize)}
	c2 := &Client{hub: nil, send: make(chan []byte, SendBufSize)}
	h.Register(c1)
	h.Register(c2)
	h.Subscribe(c1, []uint64{7})
	// c2 doesn't subscribe to anything.
	waitForJobHub(t, func() bool { return h.Stats().Clients == 2 })

	h.Publish(JobProgressEvent{JobID: 7, Kind: "backtest", Status: "running"})

	// c1 should receive.
	select {
	case <-c1.send:
		// good
	case <-time.After(testSanityTimeout):
		t.Fatalf("c1 timed out")
	}
	// c2 should not.
	select {
	case raw := <-c2.send:
		t.Fatalf("c2 received an unexpected message: %s", string(raw))
	case <-time.After(50 * time.Millisecond):
		// good
	}
}

func TestJobHubPublishRejectsZeroJobID(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := NewJobHub(nil, NewInMemoryBus(), "ws.test.job")
	go h.Run(ctx)
	defer h.Stop()

	// No client needed — Publish should drop on the floor without
	// touching the bus. The "should not be in subs" is the test:
	// after Publish, Stats().BroadcastSent should still be 0.
	h.Publish(JobProgressEvent{JobID: 0, Kind: "backtest", Status: "running"})

	// Give the runloop a beat to process anything (there should be
	// nothing), then assert nothing was published.
	time.Sleep(20 * time.Millisecond)
	if st := h.Stats(); st.BroadcastSent != 0 {
		t.Fatalf("expected BroadcastSent=0, got %d", st.BroadcastSent)
	}
}

func TestJobHubStopClosesClientsAndClearsState(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := NewJobHub(nil, NewInMemoryBus(), "ws.test.job")
	go h.Run(ctx)

	c := &Client{hub: nil, send: make(chan []byte, SendBufSize)}
	h.Register(c)
	h.Subscribe(c, []uint64{99})
	waitForJobHub(t, func() bool { return h.Stats().Clients == 1 && h.Stats().Jobs == 1 })

	h.Stop()
	waitForJobHub(t, func() bool {
		st := h.Stats()
		return !st.RunloopLive && st.Clients == 0 && st.Jobs == 0 && c.IsClosed()
	})
}

func TestJobHubSubscribeSkipsZeroJobID(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := NewJobHub(nil, NewInMemoryBus(), "ws.test.job")
	go h.Run(ctx)
	defer h.Stop()

	c := &Client{hub: nil, send: make(chan []byte, SendBufSize)}
	h.Register(c)
	// Mixed input with 0 + real ids: 0 should be silently dropped.
	h.Subscribe(c, []uint64{0, 5, 0, 9})

	waitForJobHub(t, func() bool { return h.Stats().Jobs == 2 })

	h.Publish(JobProgressEvent{JobID: 5, Kind: "backtest", Status: "running"})
	select {
	case <-c.send:
		// good — jid=5 delivered
	case <-time.After(testSanityTimeout):
		t.Fatalf("jid=5 not delivered")
	}
}

func TestJobHubClientCount(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := NewJobHub(nil, NewInMemoryBus(), "ws.test.job")
	go h.Run(ctx)
	defer h.Stop()

	if n := h.ClientCount(); n != 0 {
		t.Fatalf("expected 0, got %d", n)
	}
	c := &Client{hub: nil, send: make(chan []byte, SendBufSize)}
	h.Register(c)
	waitForJobHub(t, func() bool { return h.ClientCount() == 1 })
}

func TestJobIDKeyRoundTrip(t *testing.T) {
	for _, jid := range []uint64{0, 1, 42, 1 << 30, 1<<64 - 1} {
		key := jobIDKey(jid)
		got, err := JobIDFromKey(key)
		if err != nil {
			t.Fatalf("JobIDFromKey(%q): %v", key, err)
		}
		if got != jid {
			t.Fatalf("round-trip mismatch: in=%d out=%d", jid, got)
		}
	}
}

func drain(ch chan []byte) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}
