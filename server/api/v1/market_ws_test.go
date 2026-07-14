package v1_test

import (
	"context"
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
	"alphahunter/model"
)

func TestMarketWSSubscribeAndQuote(t *testing.T) {
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	gin.SetMode(gin.TestMode)

	hub := wshub.NewHub(zap.NewNop(), wshub.NewInMemoryBus(), "ws.test")
	ctx, cancel := contextWithTimeout(t, 5*time.Second)
	defer cancel()
	go hub.Run(ctx)
	defer hub.Stop()

	r := gin.New()
	r.GET("/ws/market", v1.MakeMarketWSHandler(hub))
	srv := httptest.NewServer(r)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/market"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteJSON(map[string]any{
		"action": "subscribe",
		"codes":  []string{"600000.SH"},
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
		return st.Clients == 1 && st.Codes == 1
	})

	hub.Broadcast([]model.QuoteRealtime{{TSCode: "600000.SH", SnapshotTime: time.Now()}})

	var quote wshub.ServerMessage
	readJSON(t, conn, &quote)
	if quote.Type != "quote" || quote.Code != "600000.SH" {
		t.Fatalf("expected quote for 600000.SH, got %+v", quote)
	}
}

func TestWSStatsHandlerNilHub(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/ws/stats", v1.MakeWSStatsHandler(nil))

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/ws/stats", nil)
	r.ServeHTTP(w, req)
	if w.Code != 503 {
		t.Fatalf("expected 503, got %d body=%s", w.Code, w.Body.String())
	}
}

func readJSON(t *testing.T, conn *websocket.Conn, dest any) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read ws message: %v", err)
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		t.Fatalf("decode ws message %q: %v", raw, err)
	}
}

func waitForWS(t *testing.T, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not reached before timeout")
}

func contextWithTimeout(t *testing.T, d time.Duration) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), d)
}
