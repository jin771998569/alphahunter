package wshub

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"alphahunter/core/metrics"
	"alphahunter/model"
)

// Hub is the in-memory subscription registry + fanout point for
// WebSocket clients streaming live quote snapshots.
//
// Lifecycle:
//
//	h := NewHub(log)
//	go h.Run(ctx)   // serial mutation loop
//	... clients come and go via Register / Unregister ...
//	h.Stop()        // signals Run to exit; closing all clients is
//	                // the responsibility of whoever called Unregister
//
// All mutation methods are non-blocking: they push onto an internal
// channel that Run drains on its single goroutine. This keeps the
// clients + subs maps lock-free on the read path and avoids subtle
// races between concurrent Broadcast calls and Subscribe calls.
//
// Why a single goroutine: the operations are O(N) over a small N
// (clients and codes are both in the low thousands at most), and
// staying single-threaded means we never have to reason about a
// "client just unsubscribed mid-fanout" race — the fanout reads
// subs under RLock and the unsubscribe mutates under full Lock,
// but because both are queued through Run, the Lock only
// serializes against Stats / SubscribedCodes reads, not against
// other mutations. That's a lot simpler than per-key locking.
type Hub struct {
	log *zap.Logger

	mu      sync.RWMutex
	clients map[*Client]struct{}
	subs    map[string]map[*Client]struct{} // ts_code -> clients

	register    chan *Client
	unregister  chan *Client
	subscribe   chan subscribeReq
	unsubscribe chan unsubscribeReq
	broadcast   chan []model.QuoteRealtime

	stopped  chan struct{}
	stopOnce sync.Once

	// Counters exposed via Stats.
	dropCount   atomic.Int64
	bcstCount   atomic.Int64
	fanoutCount atomic.Int64
}

type subscribeReq struct {
	client *Client
	codes  []string
}

type unsubscribeReq struct {
	client *Client
	codes  []string
}

// NewHub builds a Hub ready for Run. The mutation channels are
// buffered so request goroutines can enqueue a short burst of register /
// subscribe work without depending on the runloop selecting that exact
// channel at that exact nanosecond. Hot-path methods still use
// non-blocking sends and increment Dropped when a buffer is full — a
// slow hub should shed work, not wedge the HTTP handler.
func NewHub(log *zap.Logger) *Hub {
	if log == nil {
		log = zap.NewNop()
	}
	return &Hub{
		log:         log,
		clients:     make(map[*Client]struct{}),
		subs:        make(map[string]map[*Client]struct{}),
		register:    make(chan *Client, 64),
		unregister:  make(chan *Client, 64),
		subscribe:   make(chan subscribeReq, 128),
		unsubscribe: make(chan unsubscribeReq, 128),
		broadcast:   make(chan []model.QuoteRealtime, 16),
		stopped:     make(chan struct{}),
	}
}

// Run is the hub's single mutation goroutine. It blocks until ctx is
// cancelled or Stop is called. Caller is responsible for `go h.Run(ctx)`.
//
// Run does not itself close Client.send channels — Unregister does,
// and clients are expected to call Unregister from their ReadPump
// defer. After Run exits, Register/Unregister/Subscribe/Unsubscribe
// will block forever (since Run is the only consumer), so the caller
// must guarantee no one is still calling those methods.
func (h *Hub) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			h.stopOnce.Do(func() { close(h.stopped) })
			h.closeAll()
			return
		case <-h.stopped:
			h.closeAll()
			return
		case c := <-h.register:
			h.mu.Lock()
			h.clients[c] = struct{}{}
			h.mu.Unlock()
			metrics.RecordWSConnection("open")
			h.log.Debug("ws client registered", zap.Int("total", len(h.clients)))
		case c := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[c]; ok {
				delete(h.clients, c)
				for code, set := range h.subs {
					delete(set, c)
					if len(set) == 0 {
						delete(h.subs, code)
					}
				}
				// Idempotent: Close uses sync.Once internally, so even
				// if the client already closed, this is a no-op.
				c.Close()
				metrics.RecordWSConnection("close")
			}
			h.mu.Unlock()
			h.log.Debug("ws client unregistered", zap.Int("total", len(h.clients)))
		case req := <-h.subscribe:
			h.mu.Lock()
			for _, code := range req.codes {
				if _, ok := h.subs[code]; !ok {
					h.subs[code] = make(map[*Client]struct{})
				}
				h.subs[code][req.client] = struct{}{}
			}
			h.mu.Unlock()
		case req := <-h.unsubscribe:
			h.mu.Lock()
			for _, code := range req.codes {
				if set, ok := h.subs[code]; ok {
					delete(set, req.client)
					if len(set) == 0 {
						delete(h.subs, code)
					}
				}
			}
			h.mu.Unlock()
		case snaps := <-h.broadcast:
			h.fanout(snaps)
		}
	}
}

// Stop signals Run to close live clients and exit on the next loop
// iteration. Safe to call multiple times.
func (h *Hub) Stop() {
	h.stopOnce.Do(func() { close(h.stopped) })
}

func (h *Hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		c.Close()
		delete(h.clients, c)
	}
	for code := range h.subs {
		delete(h.subs, code)
	}
}

// Register enqueues a client. Non-blocking: if the runloop is jammed
// we drop and log (the request goroutine must not deadlock on hub I/O).
func (h *Hub) Register(c *Client) {
	select {
	case h.register <- c:
	default:
		h.dropCount.Add(1)
		metrics.RecordWSDrop("register")
		metrics.RecordWSConnection("drop")
		h.log.Warn("ws hub: register dropped (runloop busy)")
	}
}

// Unregister enqueues a client removal. Same non-blocking semantics
// as Register.
func (h *Hub) Unregister(c *Client) {
	select {
	case h.unregister <- c:
	default:
		h.dropCount.Add(1)
		metrics.RecordWSDrop("unregister")
		h.log.Warn("ws hub: unregister dropped (runloop busy)")
	}
}

// Subscribe enqueues a subscribe request for the given codes. Empty
// / nil codes is a no-op (don't enqueue). Invalid codes are not
// filtered here — that's the handler's job (it owns the input
// surface); the hub trusts what arrives on the channel.
func (h *Hub) Subscribe(c *Client, codes []string) {
	if len(codes) == 0 {
		return
	}
	cp := make([]string, len(codes))
	copy(cp, codes)
	select {
	case h.subscribe <- subscribeReq{client: c, codes: cp}:
	default:
		h.dropCount.Add(1)
		metrics.RecordWSDrop("subscribe")
		h.log.Warn("ws hub: subscribe dropped (runloop busy)")
	}
}

// Unsubscribe enqueues an unsubscribe request. Empty / nil is a no-op.
func (h *Hub) Unsubscribe(c *Client, codes []string) {
	if len(codes) == 0 {
		return
	}
	cp := make([]string, len(codes))
	copy(cp, codes)
	select {
	case h.unsubscribe <- unsubscribeReq{client: c, codes: cp}:
	default:
		h.dropCount.Add(1)
		metrics.RecordWSDrop("unsubscribe")
		h.log.Warn("ws hub: unsubscribe dropped (runloop busy)")
	}
}

// Broadcast enqueues a batch of snapshots for fanout. Non-blocking:
// if the runloop is jammed we drop and increment a counter (Stats()
// exposes it). Each snapshot becomes one ServerMessage to every
// subscribed client.
func (h *Hub) Broadcast(snaps []model.QuoteRealtime) {
	if len(snaps) == 0 {
		return
	}
	select {
	case h.broadcast <- snaps:
		h.bcstCount.Add(1)
	default:
		h.dropCount.Add(1)
		metrics.RecordWSDrop("broadcast")
		h.log.Warn("ws hub: broadcast dropped (runloop busy)",
			zap.Int("snapshots", len(snaps)))
	}
}

// fanout is the only read-side helper Run calls. It walks subs once
// under RLock and pushes one ServerMessage per snapshot to every
// subscribed client. Slow clients (full send channel) are kicked
// off in a goroutine so the runloop isn't blocked by a stuck socket.
//
// Why per-snapshot messages (instead of grouping by client): keeps
// the encode cost constant per message and the wire format stable;
// the alternative (one message per client with multiple data items)
// means re-marshaling per-client which is harder to reason about
// when broadcast rate is high.
func (h *Hub) fanout(snaps []model.QuoteRealtime) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, snap := range snaps {
		set, ok := h.subs[snap.TSCode]
		if !ok || len(set) == 0 {
			continue
		}
		msg := EncodeServerMessage(ServerMessage{
			Type: "quote",
			Code: snap.TSCode,
			Data: QuotePayloadFromModel(snap),
		})
		for c := range set {
			select {
			case c.send <- msg:
				h.fanoutCount.Add(1)
				metrics.RecordWSMessage("out", "quote")
			default:
				// Client's send buffer is full. Schedule an
				// Unregister without holding RLock — the runloop
				// will re-acquire Lock and clean up.
				go h.Unregister(c)
				h.dropCount.Add(1)
				metrics.RecordWSDrop("slow_client")
				metrics.RecordWSConnection("drop")
			}
		}
	}
}

// SubscribedCodes returns a snapshot of ts_codes with at least one
// subscriber. Used by QuotePushTick so the fetcher knows what to
// pull this tick.
//
// Order is not guaranteed (map iteration). Callers that need stable
// ordering must sort the result themselves.
func (h *Hub) SubscribedCodes() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]string, 0, len(h.subs))
	for code := range h.subs {
		out = append(out, code)
	}
	return out
}

// Stats is a debug snapshot of hub state. Used by /api/v1/ws/stats
// (handler TBD in a later commit) and by tests.
type Stats struct {
	Clients       int    `json:"clients"`
	Codes         int    `json:"codes"`
	BroadcastSent int64  `json:"broadcast_sent"`
	QuotesPushed  int64  `json:"quotes_pushed"`
	Dropped       int64  `json:"dropped"`
	RunloopLive   bool   `json:"runloop_live"`
	Note          string `json:"note,omitempty"`
}

// Stats returns a snapshot. Safe to call from any goroutine.
func (h *Hub) Stats() Stats {
	h.mu.RLock()
	nClients := len(h.clients)
	nCodes := len(h.subs)
	h.mu.RUnlock()
	live := true
	select {
	case <-h.stopped:
		live = false
	default:
	}
	return Stats{
		Clients:       nClients,
		Codes:         nCodes,
		BroadcastSent: h.bcstCount.Load(),
		QuotesPushed:  h.fanoutCount.Load(),
		Dropped:       h.dropCount.Load(),
		RunloopLive:   live,
		Note:          "clients=cursors, broadcast_sent=Broadcast calls, quotes_pushed=per-client messages, dropped=overflow / slow-client",
	}
}

// ClientCount is a cheaper version of Stats() that only returns the
// number of live clients. Useful for tests that don't want the full
// snapshot.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// sanity timeout used by tests to fail fast instead of hanging on a
// deadlocked runloop.
var testSanityTimeout = 5 * time.Second
