package wshub

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"alphahunter/core/metrics"
)

// Client is one WebSocket connection wrapped with a hub-side identity
// + a buffered outbound queue.
//
// Lifecycle:
//
//	client := NewClient(hub, conn, log)
//	hub.Register(client)
//	go client.WritePump()
//	client.ReadPump(onMessage)   // blocking; ReadPump's defer
//	                              // unregisters the client + closes the conn
//
// ReadPump / WritePump are the only methods that touch the websocket
// connection directly. The hub only ever talks to client.send via
// fanout (and closes it via Close).
type Client struct {
	hub  *Hub
	conn *websocket.Conn
	send chan []byte

	// unregisterFn is invoked by ReadPump's defer when the
	// connection dies. Defaults to a closure that calls
	// c.hub.Unregister; handlers using a non-Hub hub (G22.7
	// JobHub) can override with SetUnregisterFn so the
	// cleanup path lands on the right hub type.
	//
	// Untyped function field on purpose: Hub.Unregister and
	// JobHub.Unregister share the signature `func(*Client)`
	// but the receiver type differs, so we can't store either
	// directly without a type assertion. A function value
	// closes over whichever hub the handler wants.
	unregisterFn func(*Client)

	closeOnce sync.Once
	closed    atomic.Bool

	// Optional caller-supplied metadata (e.g. remote IP). Set after
	// NewClient via SetMeta; treated as opaque by the hub.
	mu   sync.RWMutex
	meta map[string]string
}

// NewClient builds a Client with the standard outbound buffer size.
// The connection's read limit + initial read deadline are NOT set
// here — ReadPump owns those so the values stay next to the handler.
//
// The unregister closure is wired to c.hub.Unregister by default;
// callers using a different hub type (JobHub, future hubs) should
// override with SetUnregisterFn.
func NewClient(hub *Hub, conn *websocket.Conn) *Client {
	c := &Client{
		hub:  hub,
		conn: conn,
		send: make(chan []byte, SendBufSize),
	}
	if hub != nil {
		c.unregisterFn = func(client *Client) { hub.Unregister(client) }
	}
	return c
}

// SetUnregisterFn overrides the function called from ReadPump's
// defer to remove the client from its hub. Used by handlers that
// register with a non-Hub hub (Phase G22.7 JobHub). Pass nil to
// restore the default (c.hub.Unregister).
//
// fn is invoked synchronously from the ReadPump goroutine; it
// must be safe to call from any goroutine (Hub.Unregister +
// JobHub.Unregister both are).
func (c *Client) SetUnregisterFn(fn func(*Client)) {
	c.unregisterFn = fn
}

// NewTestClient returns a Client suitable for unit tests that drive
// a hub's fanout path without a real websocket connection. The
// send channel is the only field the fanout reads; hub and conn
// stay nil. Production code MUST use NewClient(hub, conn) — the
// pumps and the handler chain assume a live conn.
//
// G22.7: JobHub.Register / Hub.Register both treat the client
// pointer as opaque (the lookup key is the (subs, client) pair,
// not the client.hub field), so a NewTestClient is registered the
// same way for either hub.
func NewTestClient() *Client {
	return &Client{
		send: make(chan []byte, SendBufSize),
	}
}

// SetMeta stores an arbitrary key/value pair on the client (e.g.
// "remote_ip" -> "1.2.3.4"). Hub doesn't read these; handlers do
// for logging.
func (c *Client) SetMeta(k, v string) {
	c.mu.Lock()
	if c.meta == nil {
		c.meta = make(map[string]string)
	}
	c.meta[k] = v
	c.mu.Unlock()
}

// Meta returns a copy of the metadata map. Empty string for missing keys.
func (c *Client) Meta(k string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.meta[k]
}

// Close releases the websocket connection and marks the client closed.
// Idempotent. Called by hub.Unregister (in the runloop) and by the
// handler's defer when ReadPump exits.
//
// We deliberately close the underlying conn rather than the send chan
// here — closing send would race with hub fanout which writes into it.
// The WritePump interprets a closed conn as "stop".
func (c *Client) Close() {
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		if c.conn != nil {
			_ = c.conn.Close()
		}
	})
}

// IsClosed reports whether Close has run.
func (c *Client) IsClosed() bool { return c.closed.Load() }

// Hub returns the hub this client is registered with. Handlers use
// this to call Subscribe / Unsubscribe / Unregister without the
// hub being passed around as a separate parameter.
func (c *Client) Hub() *Hub { return c.hub }

// Messages returns the outbound channel as a receive-only handle.
// This exists for tests and for any future consumer that wants to
// drain the queue without going through WritePump (which would
// require a live websocket.Conn). Production code should use
// WritePump / Send instead.
func (c *Client) Messages() <-chan []byte { return c.send }

// ReadPump reads frames from the socket and dispatches them via
// onMessage. It blocks until the connection dies (read error,
// peer close, ping timeout, oversized frame). The defer unregisters
// the client from the hub and closes the connection.
//
// Why onMessage is a callback (instead of the hub exposing its own
// subscribe API): the wire-format-to-hub-action mapping (action
// "subscribe" -> hub.Subscribe) belongs at the handler boundary, not
// in the hub. ReadPump stays protocol-agnostic so a future protocol
// variant (msgpack, protobuf) can reuse it.
func (c *Client) ReadPump(onMessage func(*Client, ClientMessage)) {
	defer func() {
		if c.unregisterFn != nil {
			c.unregisterFn(c)
		} else if c.hub != nil {
			// Defensive fallback: if a caller forgot to wire
			// unregisterFn AND the hub is set, route through
			// the market hub. Both cases only fire for
			// misconfigured handlers; the market path is
			// the historical default.
			c.hub.Unregister(c)
		}
		c.Close()
	}()
	c.conn.SetReadLimit(MaxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(PongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(PongWait))
		return nil
	})
	for {
		_, raw, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		// Inbound message metric. "ping" is a known control frame;
		// anything else falls into "other" (subscribe / unsubscribe
		// / future actions). Decoded below — we still need a kind
		// label even on bad json so dashboards can spot malformed
		// clients by an elevated "other" rate.
		var msg ClientMessage
		if jerr := json.Unmarshal(raw, &msg); jerr != nil {
			metrics.RecordWSMessage("in", "other")
			c.SendError("bad json: " + jerr.Error())
			continue
		}
		kind := "other"
		switch msg.Action {
		case "ping":
			kind = "control"
		}
		metrics.RecordWSMessage("in", kind)
		if onMessage != nil {
			onMessage(c, msg)
		}
	}
}

// WritePump pulls bytes from client.send and writes them to the
// socket. It also emits Ping frames on PingPeriod so dead peers are
// detected within PongWait even when they're not sending data.
//
// WritePump exits when:
//   - send is closed AND drained (handler signals "shutdown"), OR
//   - the connection write fails (peer gone).
func (c *Client) WritePump() {
	ticker := time.NewTicker(PingPeriod)
	defer func() {
		ticker.Stop()
		c.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(WriteWait))
			if !ok {
				// send closed -> graceful close frame.
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(WriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// Send enqueues one message for WritePump. Non-blocking; drops on
// full buffer (the hub will have already kicked the client off in
// that case — Send is for handler responses, not fanout).
func (c *Client) Send(msg []byte) bool {
	if c.closed.Load() {
		return false
	}
	select {
	case c.send <- msg:
		return true
	default:
		return false
	}
}

// SendServerMessage is a convenience wrapper for the handler path:
// encode + send in one call. Returns false if the buffer was full.
func (c *Client) SendServerMessage(sm ServerMessage) bool {
	return c.Send(EncodeServerMessage(sm))
}

// SendError emits a {"type":"error",...} frame. Used by the handler
// when the client sends a bad action / invalid codes.
func (c *Client) SendError(msg string) bool {
	return c.SendServerMessage(ServerMessage{Type: "error", Message: msg})
}
