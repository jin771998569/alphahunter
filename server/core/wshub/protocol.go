// Package wshub is the in-memory pub/sub hub backing the market
// WebSocket endpoint (Phase G13.2) and the job-progress WebSocket
// endpoint (Phase G22.7).
//
// Architecture:
//
//	HTTP client ──ws──> MarketWSHandler ──register──> Hub (channel "ws.quote")
//	                                                       │
//	                          QuotePushTick ──Broadcast──> Hub ─fanout──> subscribed Clients
//
//	HTTP client ──ws──> JobWSHandler     ──register──> JobHub (channel "ws.job")
//	                                                       │
//	                          JobPublisher ──Publish──> JobHub ─fanout──> subscribed Clients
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
//
// G22.7: market hub and job hub are SEPARATE types (not one generic
// hub with a mode flag) because their wire shapes differ — market
// fanout keys on ts_code, job fanout keys on job_id, and the payload
// structs are different. They share a MessageBus instance (different
// channels) so a single Redis deployment covers both without
// duplicating the transport.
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
// Wire examples (market hub):
//
//	{ "action": "subscribe",   "codes": ["600519.SH", "000001.SZ"] }
//	{ "action": "unsubscribe", "codes": ["000001.SZ"] }
//	{ "action": "ping" }
//
// Wire examples (job hub, G22.7):
//
//	{ "action": "subscribe",   "job_ids": [123, 456] }
//	{ "action": "unsubscribe", "job_ids": [123] }
//	{ "action": "ping" }
//
// Codes and JobIDs are mutually exclusive in practice — the market
// handler ignores JobIDs and the job handler ignores Codes — but the
// shared struct means both fields can be present (e.g. a "subscribe
// to all" wildcard) without breaking the decoder.
type ClientMessage struct {
	Action string   `json:"action"`
	Codes  []string `json:"codes,omitempty"`
	JobIDs []uint64 `json:"job_ids,omitempty"`
}

// ServerMessage is what we send to the browser.
//
// Types:
//
//	"quote"         — Data is a single QuotePayload; Code is the ts_code.
//	                  (market hub only)
//	"job_progress"  — Data is a JobProgressPayload; Code is the job_id
//	                  as a string. (job hub only, G22.7)
//	"subscribed"    — Data is the []string of keys the server accepted
//	                  (ts_codes for market, job_ids as strings for job).
//	"unsubscribed"  — Data is the []string of keys removed.
//	"error"         — Message is human-readable; Code is omitted.
//	"pong"          — reply to client "ping"; payload empty.
type ServerMessage struct {
	Type    string      `json:"type"`
	Code    string      `json:"code,omitempty"`
	Data    interface{} `json:"data,omitempty"`
	Message string      `json:"message,omitempty"`
}

// JobProgressPayload is the JSON shape sent over the job WebSocket
// when a job (currently only backtest) transitions state. The
// publisher constructs this; the JobHub's Broadcast wraps it in a
// ServerMessage with Type="job_progress" and Code=jobID-as-string.
//
// Progress is a 0.0..1.0 fraction the frontend can drive a progress
// bar from. For backtest we emit ~0.0 (running start) / ~0.6
// (kline fetched, engine starting) / ~1.0 (terminal); for future
// cron-driven jobs the publisher can use whatever granularity
// matches the work.
//
// Kind is a stable string discriminator (currently "backtest";
// future: "ai_pick_generate", "extra_signals_sync", ...). It is
// NOT a metric label and not used for routing — the routing key
// is the job_id (ServerMessage.Code).
type JobProgressPayload struct {
	JobID    uint64    `json:"job_id"`
	Kind     string    `json:"kind"`
	Status   string    `json:"status"`
	Progress float64   `json:"progress"`
	Message  string    `json:"message,omitempty"`
	TS       time.Time `json:"ts"`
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
