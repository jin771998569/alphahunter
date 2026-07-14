package wshub

import (
	"context"
	"encoding/json"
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
//	h := NewHub(log, bus, "ws.quote")
//	go h.Run(ctx)   // serial mutation loop; also subscribes bus
//	... clients come and go via Register / Unregister ...
//	h.Stop()        // signals Run to exit; closing all clients is
//	                // the responsibility of whoever called Unregister
//
// G14.1: Hub is no longer a single in-process pub/sub. The actual
// message routing is delegated to a MessageBus (InMemoryBus for
// single-pod, RedisBus for multi-pod G13.9.2 deployments). Hub keeps
// the in-process concerns — the client registry, the runloop, the
// slow-client kicks — and uses the bus for the cross-pod message
// fanout.
//
// Wire model: Broadcast() encodes each snapshot as a ServerMessage
// and publishes it to the bus. Each Hub instance subscribes the bus
// in Run() and re-fans out to its LOCAL clients. With InMemoryBus,
// "local" is the same process. With RedisBus, "local" is the
// clients connected to this pod — every pod receives every tick,
// so any pod that has a client for stock X can deliver the tick.
type Hub struct {
	log *zap.Logger

	bus        MessageBus
	busChannel string // logical topic on the bus (e.g. "ws.quote")

	mu      sync.RWMutex
	clients map[*Client]struct{}
	subs    map[string]map[*Client]struct{} // ts_code -> clients

	register    chan *Client
	unregister  chan *Client
	subscribe   chan subscribeReq
	unsubscribe chan unsubscribeReq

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

// NewHub builds a Hub ready for Run.
//
// bus must NOT be nil; pass wshub.NewInMemoryBus() for single-pod or
// wshub.NewRedisBus(client) for multi-pod. channel is the logical
// topic on the bus — all pods in a deployment MUST use the same
// channel name (default "ws.quote").
func NewHub(log *zap.Logger, bus MessageBus, channel string) *Hub {
	if log == nil {
		log = zap.NewNop()
	}
	if bus == nil {
		// Defensive: a nil bus would crash on first Broadcast.
		// We use InMemoryBus as the no-config fallback so a Hub
		// built without explicit wiring still works.
		bus = NewInMemoryBus()
	}
	if channel == "" {
		channel = "ws.quote"
	}
	return &Hub{
		log:         log,
		bus:         bus,
		busChannel:  channel,
		clients:     make(map[*Client]struct{}),
		subs:        make(map[string]map[*Client]struct{}),
		register:    make(chan *Client, 64),
		unregister:  make(chan *Client, 64),
		subscribe:   make(chan subscribeReq, 128),
		unsubscribe: make(chan unsubscribeReq, 128),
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
//
// G14.1: Run also subscribes the bus; messages received from the
// bus are decoded (ServerMessage) and pushed to local clients
// only. The bus's own Close is the caller's responsibility (see
// initialize/ws_hub_manager.go for the shutdown order).
func (h *Hub) Run(ctx context.Context) {
	// Subscribe the bus BEFORE doing any other work. If subscription
	// fails we can't function — log and exit; main.go will see the
	// goroutine return and proceed to shutdown.
	msgCh, err := h.bus.Subscribe(ctx, h.busChannel)
	if err != nil {
		h.log.Error("ws hub: bus subscribe failed",
			zap.String("channel", h.busChannel),
			zap.Error(err),
		)
		return
	}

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
		case msg := <-msgCh:
			// msg.Payload is a pre-encoded ServerMessage from the bus.
			// We re-decode just enough to look up the target ts_code
			// (ServerMessage.Code). Decoding cost is dominated by
			// network I/O — negligible at typical tick rates.
			h.fanoutEncoded(msg.Payload)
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

// Broadcast encodes each snapshot as a ServerMessage and publishes
// to the bus. The bus fans out to every pod's hub instance; each
// pod then delivers to its LOCAL clients only.
//
// Non-blocking: Publish is best-effort. If the bus back-pressures
// (e.g. in-memory subscriber buffer full), we drop and increment
// metrics. Slow subscribers are kicked by fanoutEncoded on the
// receiving end.
//
// G14.1: this replaces the old in-process h.broadcast channel. The
// public API is unchanged so QuotePushTick and tests don't need
// to know about the bus.
func (h *Hub) Broadcast(snaps []model.QuoteRealtime) {
	if len(snaps) == 0 {
		return
	}
	for _, snap := range snaps {
		// Encode per-stock (not batched): each ServerMessage carries
		// one stock's snapshot, so the receiving pod can route to
		// the right subs without a second decode pass.
		encoded := EncodeServerMessage(ServerMessage{
			Type: "quote",
			Code: snap.TSCode,
			Data: QuotePayloadFromModel(snap),
		})
		// Publish with a fresh background context — we don't want
		// a request-scoped ctx cancel to silently drop a tick.
		if _, err := h.bus.Publish(context.Background(), h.busChannel, encoded); err != nil {
			h.dropCount.Add(1)
			metrics.RecordWSDrop("broadcast")
			h.log.Warn("ws hub: bus publish failed",
				zap.String("channel", h.busChannel),
				zap.String("ts_code", snap.TSCode),
				zap.Error(err),
			)
			continue
		}
		h.bcstCount.Add(1)
	}
}

// fanoutEncoded decodes the pre-encoded ServerMessage from the bus
// and pushes the raw bytes to every LOCAL client subscribed to its
// stock. Slow clients (full send channel) are kicked off in a
// goroutine so the runloop isn't blocked by a stuck socket.
//
// Why re-decode here: the encoded bytes are still in ServerMessage
// form; we need the .Code field to look up the subscriber set. A
// second encode-free path would need to thread ts_code through the
// bus Message struct, which makes the bus more domain-aware than
// it should be. JSON unmarshal cost (~5μs) is fine at typical
// tick rates.
func (h *Hub) fanoutEncoded(encoded []byte) {
	var sm ServerMessage
	if err := json.Unmarshal(encoded, &sm); err != nil {
		h.log.Warn("ws hub: bus message decode failed", zap.Error(err))
		return
	}
	if sm.Code == "" {
		return
	}
	h.mu.RLock()
	set, ok := h.subs[sm.Code]
	h.mu.RUnlock()
	if !ok || len(set) == 0 {
		return
	}
	for c := range set {
		select {
		case c.send <- encoded:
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
