package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"alphahunter/core/wshub"
)

// startTestJobHub builds + runs a JobHub against an InMemoryBus and
// returns the hub + a cancel func. The hub uses the test channel
// name "ws.test.job" so multiple tests can coexist without cross-
// talk even on a shared default bus.
//
// The hub's runloop must be running before any Subscribe/Publish —
// callers do that by spawning the goroutine inline. Cancel stops
// the runloop and closes any registered clients.
func startTestJobHub(t *testing.T) *wshub.JobHub {
	t.Helper()
	h := wshub.NewJobHub(nil, wshub.NewInMemoryBus(), "ws.test.job")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		h.Stop()
	})
	go h.Run(ctx)
	return h
}

func TestBusJobPublisherForwardsToHub(t *testing.T) {
	h := startTestJobHub(t)

	// Use the test-only constructor so we don't need a real
	// websocket.Conn. The hub's fanout path only reads the send
	// channel, so a minimal client works for end-to-end testing.
	client := wshub.NewTestClient()
	h.Register(client)
	h.Subscribe(client, []uint64{77})
	waitFor(t, func() bool { return h.Stats().Clients == 1 && h.Stats().Jobs == 1 })

	publisher := NewBusJobPublisher(h)
	publisher.PublishProgress(context.Background(), wshub.JobProgressEvent{
		JobID:    77,
		Kind:     "backtest",
		Status:   "running",
		Progress: 0.5,
		Message:  "kline fetched",
		TS:       time.Now(),
	})

	select {
	case raw := <-client.Messages():
		var sm wshub.ServerMessage
		if err := json.Unmarshal(raw, &sm); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if sm.Type != "job_progress" {
			t.Fatalf("type=%q", sm.Type)
		}
		if sm.Code != "77" {
			t.Fatalf("code=%q", sm.Code)
		}
		payload, ok := sm.Data.(map[string]interface{})
		if !ok {
			t.Fatalf("data type=%T", sm.Data)
		}
		if payload["kind"] != "backtest" || payload["status"] != "running" {
			t.Fatalf("payload: %+v", payload)
		}
		if p, _ := payload["progress"].(float64); p != 0.5 {
			t.Fatalf("progress=%v", payload["progress"])
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for event")
	}
}

func TestBusJobPublisherNilHubIsNoop(t *testing.T) {
	// No hub — Publish must not panic.
	p := NewBusJobPublisher(nil)
	p.PublishProgress(context.Background(), wshub.JobProgressEvent{
		JobID:  1,
		Kind:   "backtest",
		Status: "running",
	})
	// Also test nil receiver:
	var p2 *BusJobPublisher
	p2.PublishProgress(context.Background(), wshub.JobProgressEvent{JobID: 1})
	// No assertion needed — if we got here, no panic.
}

func TestNoopJobPublisherIsNoop(t *testing.T) {
	NoopJobPublisher{}.PublishProgress(context.Background(), wshub.JobProgressEvent{
		JobID: 1, Kind: "backtest", Status: "running",
	})
	// No assertion needed — compiler enforces the interface; this
	// just makes sure the noop doesn't panic.
}

func TestRecordingPublisherCapturesEvents(t *testing.T) {
	pub, ch := NewRecordingPublisher()
	pub.PublishProgress(context.Background(), wshub.JobProgressEvent{
		JobID: 5, Kind: "backtest", Status: "running", Progress: 0.0,
	})
	pub.PublishProgress(context.Background(), wshub.JobProgressEvent{
		JobID: 5, Kind: "backtest", Status: "success", Progress: 1.0,
	})

	got := make([]wshub.JobProgressEvent, 0, 2)
	got = append(got, <-ch)
	got = append(got, <-ch)

	if got[0].Status != "running" || got[0].Progress != 0.0 {
		t.Fatalf("event 0: %+v", got[0])
	}
	if got[1].Status != "success" || got[1].Progress != 1.0 {
		t.Fatalf("event 1: %+v", got[1])
	}
}

// Compile-time assertion that RecordingPublisher and NoopPublisher
// satisfy JobPublisher. Without these we'd discover a signature
// drift only at the first inject site, which is in main.go.
var (
	_ JobPublisher = (*recordingPublisher)(nil)
	_ JobPublisher = NoopJobPublisher{}
)

// waitFor polls a predicate until it returns true or the deadline
// expires. Mirrors the waitFor pattern used in wshub tests but
// lives in this file (small) instead of a shared test helper.
func waitFor(t *testing.T, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("predicate not satisfied before deadline")
}
