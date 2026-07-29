package v1_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"go.uber.org/zap"

	"alphahunter/api/v1"
	"alphahunter/core/wshub"
	"alphahunter/global"
)

// TestJobWSSubscribeAndProgress is the job-hub twin of
// TestMarketWSSubscribeAndQuote: dial the WS endpoint, send a
// subscribe with job_ids, wait for the ack, then publish a
// progress event and assert the wire shape.
func TestJobWSSubscribeAndProgress(t *testing.T) {
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	gin.SetMode(gin.TestMode)

	hub := wshub.NewJobHub(zap.NewNop(), wshub.NewInMemoryBus(), "ws.test.job")
	ctx, cancel := contextWithTimeout(t, 5*time.Second)
	defer cancel()
	go hub.Run(ctx)
	defer hub.Stop()

	r := gin.New()
	r.GET("/ws/job", v1.MakeJobWSHandler(hub))
	srv := httptest.NewServer(r)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/job"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteJSON(map[string]any{
		"action":  "subscribe",
		"job_ids": []uint64{99, 100},
	}); err != nil {
		t.Fatalf("write subscribe: %v", err)
	}

	var ack wshub.ServerMessage
	readJSON(t, conn, &ack)
	if ack.Type != "subscribed" {
		t.Fatalf("expected subscribed ack, got %+v", ack)
	}

	waitForWS(t, func() bool {
		st := hub.Stats()
		return st.Clients == 1 && st.Jobs == 2
	})

	hub.Publish(wshub.JobProgressEvent{
		JobID:    99,
		Kind:     "backtest",
		Status:   "running",
		Progress: 0.5,
		Message:  "kline fetched",
		TS:       time.Now(),
	})

	var progress wshub.ServerMessage
	readJSON(t, conn, &progress)
	if progress.Type != "job_progress" {
		t.Fatalf("expected type=job_progress, got %q", progress.Type)
	}
	if progress.Code != "99" {
		t.Fatalf("expected code=99, got %q", progress.Code)
	}
	payload, ok := progress.Data.(map[string]interface{})
	if !ok {
		t.Fatalf("data not a map: %T", progress.Data)
	}
	if payload["kind"] != "backtest" || payload["status"] != "running" {
		t.Fatalf("payload mismatch: %+v", payload)
	}
}

// TestJobWSSubscribeFiltersZero verifies the handler drops
// job_id=0 entries before reaching the hub. The wire ack
// includes only the kept ids.
func TestJobWSSubscribeFiltersZero(t *testing.T) {
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	gin.SetMode(gin.TestMode)

	hub := wshub.NewJobHub(zap.NewNop(), wshub.NewInMemoryBus(), "ws.test.job")
	ctx, cancel := contextWithTimeout(t, 5*time.Second)
	defer cancel()
	go hub.Run(ctx)
	defer hub.Stop()

	r := gin.New()
	r.GET("/ws/job", v1.MakeJobWSHandler(hub))
	srv := httptest.NewServer(r)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/job"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	// Mixed input with 0 + real ids; the 0s should be filtered
	// and the error frame should mention the count.
	if err := conn.WriteJSON(map[string]any{
		"action":  "subscribe",
		"job_ids": []uint64{0, 5, 0, 9},
	}); err != nil {
		t.Fatalf("write: %v", err)
	}

	// First frame: the error frame about the 0 ids.
	var errFrame wshub.ServerMessage
	readJSON(t, conn, &errFrame)
	if errFrame.Type != "error" {
		t.Fatalf("expected error frame, got %+v", errFrame)
	}
	if !strings.Contains(errFrame.Message, "ignored 2 invalid") {
		t.Fatalf("unexpected error message: %q", errFrame.Message)
	}

	// Second frame: the subscribed ack with the kept ids.
	var ack wshub.ServerMessage
	readJSON(t, conn, &ack)
	if ack.Type != "subscribed" {
		t.Fatalf("expected subscribed, got %+v", ack)
	}
	dataList, ok := ack.Data.([]interface{})
	if !ok {
		t.Fatalf("subscribed.Data not a list: %T", ack.Data)
	}
	if len(dataList) != 2 {
		t.Fatalf("expected 2 ids in ack, got %d: %+v", len(dataList), dataList)
	}

	// Wait for the hub to register the 2 real subs (5 and 9).
	waitForWS(t, func() bool { return hub.Stats().Jobs == 2 })
}

// TestJobWSUnsubscribe exercises the unsubscribe branch end-to-
// end through the upgrade path.
func TestJobWSUnsubscribe(t *testing.T) {
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	gin.SetMode(gin.TestMode)

	hub := wshub.NewJobHub(zap.NewNop(), wshub.NewInMemoryBus(), "ws.test.job")
	ctx, cancel := contextWithTimeout(t, 5*time.Second)
	defer cancel()
	go hub.Run(ctx)
	defer hub.Stop()

	r := gin.New()
	r.GET("/ws/job", v1.MakeJobWSHandler(hub))
	srv := httptest.NewServer(r)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/job"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteJSON(map[string]any{
		"action":  "subscribe",
		"job_ids": []uint64{1, 2},
	}); err != nil {
		t.Fatalf("write: %v", err)
	}
	var sub wshub.ServerMessage
	readJSON(t, conn, &sub)

	waitForWS(t, func() bool { return hub.Stats().Jobs == 2 })

	if err := conn.WriteJSON(map[string]any{
		"action":  "unsubscribe",
		"job_ids": []uint64{1},
	}); err != nil {
		t.Fatalf("write unsub: %v", err)
	}
	var unsub wshub.ServerMessage
	readJSON(t, conn, &unsub)
	if unsub.Type != "unsubscribed" {
		t.Fatalf("expected unsubscribed, got %+v", unsub)
	}

	waitForWS(t, func() bool { return hub.Stats().Jobs == 1 })
}

// TestJobWSPingPong verifies the basic control frame round trip.
func TestJobWSPingPong(t *testing.T) {
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	gin.SetMode(gin.TestMode)

	hub := wshub.NewJobHub(zap.NewNop(), wshub.NewInMemoryBus(), "ws.test.job")
	ctx, cancel := contextWithTimeout(t, 5*time.Second)
	defer cancel()
	go hub.Run(ctx)
	defer hub.Stop()

	r := gin.New()
	r.GET("/ws/job", v1.MakeJobWSHandler(hub))
	srv := httptest.NewServer(r)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/job"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteJSON(map[string]any{"action": "ping"}); err != nil {
		t.Fatalf("write ping: %v", err)
	}
	var pong wshub.ServerMessage
	readJSON(t, conn, &pong)
	if pong.Type != "pong" {
		t.Fatalf("expected pong, got %+v", pong)
	}
}

// TestJobWSUnknownAction verifies unknown actions get an error
// frame back (same UX contract as the market hub).
func TestJobWSUnknownAction(t *testing.T) {
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	gin.SetMode(gin.TestMode)

	hub := wshub.NewJobHub(zap.NewNop(), wshub.NewInMemoryBus(), "ws.test.job")
	ctx, cancel := contextWithTimeout(t, 5*time.Second)
	defer cancel()
	go hub.Run(ctx)
	defer hub.Stop()

	r := gin.New()
	r.GET("/ws/job", v1.MakeJobWSHandler(hub))
	srv := httptest.NewServer(r)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/job"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteJSON(map[string]any{"action": "wat"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	var resp wshub.ServerMessage
	readJSON(t, conn, &resp)
	if resp.Type != "error" {
		t.Fatalf("expected error, got %+v", resp)
	}
	if !strings.Contains(resp.Message, "unknown action") {
		t.Fatalf("unexpected error message: %q", resp.Message)
	}
}

// TestJobWSNilHubReturns503 covers the nil-hub defensive path
// (matches the market handler).
func TestJobWSNilHubReturns503(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/ws/job", v1.MakeJobWSHandler(nil))

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/ws/job", nil)
	r.ServeHTTP(w, req)
	if w.Code != 503 {
		t.Fatalf("expected 503, got %d body=%s", w.Code, w.Body.String())
	}
}

// TestJobWSStatsHandler exercises the diagnostics endpoint.
func TestJobWSStatsHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	hub := wshub.NewJobHub(zap.NewNop(), wshub.NewInMemoryBus(), "ws.test.job")
	r := gin.New()
	r.GET("/ws/job/stats", v1.MakeJobWSStatsHandler(hub))

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/ws/job/stats", nil)
	r.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// Stats has 6 documented fields; presence is enough.
	for _, k := range []string{"clients", "jobs", "broadcast_sent", "progress_sent", "dropped", "runloop_live"} {
		if _, ok := resp[k]; !ok {
			t.Errorf("missing field %q in stats: %+v", k, resp)
		}
	}
}

func TestJobWSStatsHandlerNilHub(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/ws/job/stats", v1.MakeJobWSStatsHandler(nil))
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/ws/job/stats", nil)
	r.ServeHTTP(w, req)
	if w.Code != 503 {
		t.Fatalf("expected 503, got %d body=%s", w.Code, w.Body.String())
	}
}
