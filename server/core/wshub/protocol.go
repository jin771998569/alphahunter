// Package wshub is the in-memory pub/sub hub backing the market
// WebSocket endpoint (Phase G13.2).
//
// Architecture:
//
//	HTTP client ──ws──> MarketWSHandler ──register──> Hub
//	                                                       │
//	                          QuotePushTick ──Broadcast──> Hub ─fanout──> subscribed Clients
//
// Concurrency model: a single Run goroutine serializes all mutations
// (Register / Unregister / Subscribe / Unsubscribe / Broadcast) so the
// subscribers map never sees a torn write. Client pumps run on their
// own goroutines and only touch their own `send` channel + the hub via
// the registered channels.
//
// The hub holds no cross-process state. With a single process it's
// authoritative; multi-instance deployments would need a Redis pub/sub
// backplane (out of scope for G13.2).
package wshub

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/model"
)

// ClientMessage is what the browser sends over the socket.
//
// Wire examples:
//
//	{ "action": "subscribe",   "codes": ["600519.SH", "000001.SZ"] }
//	{ "action": "unsubscribe", "codes": ["000001.SZ"] }
//	{ "action": "ping" }
type ClientMessage struct {
	Action string   `json:"action"`
	Codes  []string `json:"codes,omitempty"`
}

// ServerMessage is what we send to the browser.
//
// Types:
//
//	"quote"         — Data is a single QuoteRealtime object; Code is the ts_code.
//	"subscribed"    — Data is the []string of codes the server accepted.
//	"unsubscribed"  — Data is the []string of codes removed.
//	"error"         — Message is human-readable; Code is omitted.
//	"pong"          — reply to client "ping"; payload empty.
type ServerMessage struct {
	Type    string      `json:"type"`
	Code    string      `json:"code,omitempty"`
	Data    interface{} `json:"data,omitempty"`
	Message string      `json:"message,omitempty"`
}

// QuotePayload is the JSON shape sent over the WebSocket. It avoids
// leaking sql.Null* / decimal.NullDecimal internals to the browser.
type QuotePayload struct {
	TSCode       string    `json:"ts_code"`
	SnapshotTime time.Time `json:"snapshot_time"`
	Price        *float64  `json:"price"`
	Open         *float64  `json:"open"`
	High         *float64  `json:"high"`
	Low          *float64  `json:"low"`
	PreClose     *float64  `json:"pre_close"`
	Vol          *float64  `json:"vol"`
	Amount       *float64  `json:"amount"`
	Bid1         *float64  `json:"bid1"`
	Ask1         *float64  `json:"ask1"`
	Bid1Vol      *int64    `json:"bid1_vol"`
	Ask1Vol      *int64    `json:"ask1_vol"`
	Source       string    `json:"source"`
}

// QuotePayloadFromModel converts the GORM model into a browser-friendly
// payload. decimal.Decimal -> float64 is acceptable for dashboard
// display; persistence keeps the precise decimal values.
func QuotePayloadFromModel(q model.QuoteRealtime) QuotePayload {
	return QuotePayload{
		TSCode:       q.TSCode,
		SnapshotTime: q.SnapshotTime,
		Price:        decimalPtr(q.Price),
		Open:         decimalPtr(q.Open),
		High:         decimalPtr(q.High),
		Low:          decimalPtr(q.Low),
		PreClose:     decimalPtr(q.PreClose),
		Vol:          decimalPtr(q.Vol),
		Amount:       decimalPtr(q.Amount),
		Bid1:         decimalPtr(q.Bid1),
		Ask1:         decimalPtr(q.Ask1),
		Bid1Vol:      int64Ptr(q.Bid1Vol),
		Ask1Vol:      int64Ptr(q.Ask1Vol),
		Source:       "ws",
	}
}

func decimalPtr(v decimal.NullDecimal) *float64 {
	if !v.Valid {
		return nil
	}
	f, _ := v.Decimal.Float64()
	return &f
}

func int64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

// EncodeServerMessage marshals a ServerMessage for transmission. The
// hub uses this from fanout and the handler uses it for subscribe /
// unsubscribe / error responses.
//
// Failure to marshal is logged at the call site; we never want to
// block the hub runloop on a corrupt in-memory struct, so we return
// a tiny {"type":"error","message":"encode-failed"} payload instead.
func EncodeServerMessage(sm ServerMessage) []byte {
	b, err := json.Marshal(sm)
	if err != nil {
		fallback, _ := json.Marshal(ServerMessage{Type: "error", Message: "encode-failed"})
		return fallback
	}
	return b
}

// ---- gorilla I/O timing constants (shared by Client) ----
//
// These follow the gorilla/websocket chat example; documented in
// the gorilla repo so we keep them at the same order of magnitude.
//
// writeWait is the max time a single WriteMessage may take.
// pongWait is the read deadline; refreshed on every Pong frame.
// pingPeriod is how often we send Ping frames (must be < pongWait).
// maxMessageSize caps inbound frames — anything bigger is a bug or
// abuse, the connection should die.
// sendBufSize is the per-client outbound queue depth. When full,
// the slowest pump forces a disconnect (see fanout).
const (
	WriteWait      = 10 * time.Second
	PongWait       = 60 * time.Second
	PingPeriod     = 54 * time.Second // (PongWait * 9) / 10
	MaxMessageSize = 2048
	SendBufSize    = 64
)
