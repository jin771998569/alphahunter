package wshub

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"alphahunter/model"
)

func waitForHub(t *testing.T, pred func() bool) {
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

func TestHubSubscribeBroadcast(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := NewHub(nil, NewInMemoryBus(), "ws.test")
	go h.Run(ctx)
	defer h.Stop()

	c := &Client{hub: h, send: make(chan []byte, SendBufSize)}
	h.Register(c)
	h.Subscribe(c, []string{"600000.SH"})

	waitForHub(t, func() bool {
		st := h.Stats()
		return st.Clients == 1 && st.Codes == 1
	})

	h.Broadcast([]model.QuoteRealtime{{
		TSCode:       "600000.SH",
		SnapshotTime: time.Date(2026, 7, 7, 9, 30, 0, 0, time.UTC),
	}})

	select {
	case raw := <-c.send:
		var msg ServerMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			t.Fatalf("decode server message: %v", err)
		}
		if msg.Type != "quote" || msg.Code != "600000.SH" {
			t.Fatalf("unexpected message: %+v", msg)
		}
	case <-time.After(testSanityTimeout):
		t.Fatalf("timed out waiting for quote message")
	}
}

func TestHubStopClosesClientsAndClearsState(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := NewHub(nil, NewInMemoryBus(), "ws.test")
	go h.Run(ctx)

	c := &Client{hub: h, send: make(chan []byte, SendBufSize)}
	h.Register(c)
	h.Subscribe(c, []string{"000001.SZ"})
	waitForHub(t, func() bool {
		st := h.Stats()
		return st.Clients == 1 && st.Codes == 1
	})

	h.Stop()
	waitForHub(t, func() bool {
		st := h.Stats()
		return !st.RunloopLive && st.Clients == 0 && st.Codes == 0 && c.IsClosed()
	})
}
