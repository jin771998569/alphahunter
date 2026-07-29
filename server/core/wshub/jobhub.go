package wshub

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"alphahunter/core/metrics"
)

// JobHub is the in-memory subscription registry + fanout point for
// WebSocket clients streaming job progress events (Phase G22.7).
//
// Why a separate type from Hub (and not a "generic" hub with a mode
// flag): the wire shape and the routing key differ. Hub keys on
// ts_code and broadcasts QuoteRealtime snapshots; JobHub keys on
// job_id and broadcasts JobProgressPayload. Sharing a single type
// would force every callsite through interface{} or two distinct
// "if mode==market" branches. Two ~200-line types is cheaper to
// reason about than one 400-line type with conditional internals.
//
// The two hubs DO share a MessageBus instance (different channels).
// In single-pod mode the bus is one InMemoryBus with two channel
// namespaces; in multi-pod mode the same Redis client backs both
// channels. Sharing the bus is the right call because the bus is a
// transport — channels are its natural namespace — and splitting
// transports would double the dial cost for no semantic gain.
//
// Lifecycle (mirrors Hub):
//
//	h := NewJobHub(log, bus, "ws.job")
//	go h.Run(ctx)   // serial mutation loop; also subscribes bus
//	... clients come and go via Register / Unregister ...
//	h.Stop()
//
// G22.7: only the backtest service publishes here, but the type is
// generic over JobProgressEvent.Kind — future publishers (ai_pick
// generate, extra_signals_sync, ...) plug in without hub changes.
type JobHub struct {
	log *zap.Logger

	bus        MessageBus
	busChannel string // "ws.job" by default

	mu      sync.RWMutex
	clients map[*Client]struct{}
	// subs is job_id (as string, matching ServerMessage.Code) → clients.
	// Using a string key matches the wire format and lets the bus
	// payload's ServerMessage.Code flow straight into the lookup
	// without a parse step.
	subs          map[string]map[*Client]struct{}
	register      chan *Client
	unregister    chan *Client
	subscribe     chan jobSubscribeReq
	unsubscribe   chan jobUnsubscribeReq
	stopped       chan struct{}
	stopOnce      sync.Once
	dropCount     atomic.Int64
	bcstCount     atomic.Int64
	fanoutCount   atomic.Int64
}

type jobSubscribeReq struct {
	client *Client
	jobIDs []uint64
}

type jobUnsubscribeReq struct {
	client *Client
	jobIDs []uint64
}

// NewJobHub builds a JobHub ready for Run. bus and channel behave
// the same as NewHub: bus is required, channel defaults to "ws.job".
// The same MessageBus instance as the market hub is fine — they
// share channels (different logical topics).
func NewJobHub(log *zap.Logger, bus MessageBus, channel string) *JobHub {
	if log == nil {
		log = zap.NewNop()
	}
	if bus == nil {
		bus = NewInMemoryBus()
	}
	if channel == "" {
		channel = "ws.job"
	}
	return &JobHub{
		log:         log,
		bus:         bus,
		busChannel:  channel,
		clients:     make(map[*Client]struct{}),
		subs:        make(map[string]map[*Client]struct{}),
		register:    make(chan *Client, 64),
		unregister:  make(chan *Client, 64),
		subscribe:   make(chan jobSubscribeReq, 128),
		unsubscribe: make(chan jobUnsubscribeReq, 128),
		stopped:     make(chan struct{}),
	}
}

// Run is the hub's single mutation goroutine. Same model as Hub.Run:
// subscribes the bus BEFORE doing other work, then drains
// register / unregister / subscribe / unsubscribe / bus messages
// until ctx is cancelled or Stop is called. Caller must `go h.Run(ctx)`.
//
// The bus is closed by the caller (initialize/ws_hub_manager.go
// owns the lifecycle) — JobHub never closes it.
func (h *JobHub) Run(ctx context.Context) {
	msgCh, err := h.bus.Subscribe(ctx, h.busChannel)
	if err != nil {
		h.log.Error("job hub: bus subscribe failed",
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
			h.log.Debug("job ws client registered", zap.Int("total", len(h.clients)))
		case c := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[c]; ok {
				delete(h.clients, c)
				for jid, set := range h.subs {
					delete(set, c)
					if len(set) == 0 {
						delete(h.subs, jid)
					}
				}
				c.Close()
				metrics.RecordWSConnection("close")
			}
			h.mu.Unlock()
			h.log.Debug("job ws client unregistered", zap.Int("total", len(h.clients)))
		case req := <-h.subscribe:
			h.mu.Lock()
			for _, jid := range req.jobIDs {
				key := jobIDKey(jid)
				if _, ok := h.subs[key]; !ok {
					h.subs[key] = make(map[*Client]struct{})
				}
				h.subs[key][req.client] = struct{}{}
			}
			h.mu.Unlock()
		case req := <-h.unsubscribe:
			h.mu.Lock()
			for _, jid := range req.jobIDs {
				key := jobIDKey(jid)
				if set, ok := h.subs[key]; ok {
					delete(set, req.client)
					if len(set) == 0 {
						delete(h.subs, key)
					}
				}
			}
			h.mu.Unlock()
		case msg := <-msgCh:
			h.fanoutEncoded(msg.Payload)
		}
	}
}

// Stop signals Run to close live clients and exit on the next loop
// iteration. Safe to call multiple times. Mirrors Hub.Stop.
func (h *JobHub) Stop() {
	h.stopOnce.Do(func() { close(h.stopped) })
}

func (h *JobHub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		c.Close()
		delete(h.clients, c)
	}
	for jid := range h.subs {
		delete(h.subs, jid)
	}
}

// Register enqueues a client. Non-blocking: if the runloop is jammed
// we drop and log. Mirrors Hub.Register — the only difference is
// the metric reason label (still "register") and the log namespace.
func (h *JobHub) Register(c *Client) {
	select {
	case h.register <- c:
	default:
		h.dropCount.Add(1)
		metrics.RecordWSDrop("register")
		metrics.RecordWSConnection("drop")
		h.log.Warn("job hub: register dropped (runloop busy)")
	}
}

// Unregister enqueues a client removal. Same non-blocking semantics
// as Hub.Unregister.
func (h *JobHub) Unregister(c *Client) {
	select {
	case h.unregister <- c:
	default:
		h.dropCount.Add(1)
		metrics.RecordWSDrop("unregister")
		h.log.Warn("job hub: unregister dropped (runloop busy)")
	}
}

// Subscribe enqueues a subscribe request for the given job_ids.
// Empty / nil jobIDs is a no-op. jobID 0 is rejected because the
// wire format uses "" for "no routing key" — accepting it would
// collide with the bus-payload "no code" edge case.
func (h *JobHub) Subscribe(c *Client, jobIDs []uint64) {
	cleaned := make([]uint64, 0, len(jobIDs))
	for _, jid := range jobIDs {
		if jid == 0 {
			continue
		}
		cleaned = append(cleaned, jid)
	}
	if len(cleaned) == 0 {
		return
	}
	select {
	case h.subscribe <- jobSubscribeReq{client: c, jobIDs: cleaned}:
	default:
		h.dropCount.Add(1)
		metrics.RecordWSDrop("subscribe")
		h.log.Warn("job hub: subscribe dropped (runloop busy)")
	}
}

// Unsubscribe enqueues an unsubscribe request. Empty / nil is a
// no-op. Same jid=0 skip as Subscribe.
func (h *JobHub) Unsubscribe(c *Client, jobIDs []uint64) {
	cleaned := make([]uint64, 0, len(jobIDs))
	for _, jid := range jobIDs {
		if jid == 0 {
			continue
		}
		cleaned = append(cleaned, jid)
	}
	if len(cleaned) == 0 {
		return
	}
	select {
	case h.unsubscribe <- jobUnsubscribeReq{client: c, jobIDs: cleaned}:
	default:
		h.dropCount.Add(1)
		metrics.RecordWSDrop("unsubscribe")
		h.log.Warn("job hub: unsubscribe dropped (runloop busy)")
	}
}

// Publish encodes the event as a ServerMessage and drops it on the
// bus. The bus fans out to every pod's JobHub; each pod delivers to
// its LOCAL clients only. Non-blocking: a slow bus / closed channel
// is dropped (the publisher's caller has no way to react anyway).
//
// The publisher service (service.JobPublisher) is the intended
// caller — tests can call Publish directly. We accept a struct
// rather than a *JobProgressPayload so future fields (e.g. attempt
// counter, request_id) can be added without breaking the signature.
func (h *JobHub) Publish(event JobProgressEvent) {
	if event.JobID == 0 {
		h.log.Warn("job hub: refusing to publish event with job_id=0",
			zap.String("kind", event.Kind),
			zap.String("status", event.Status),
		)
		return
	}
	encoded := EncodeServerMessage(ServerMessage{
		Type: "job_progress",
		Code: jobIDKey(event.JobID),
		Data: JobProgressPayload{
			JobID:    event.JobID,
			Kind:     event.Kind,
			Status:   event.Status,
			Progress: event.Progress,
			Message:  event.Message,
			TS:       event.TS,
		},
	})
	// Use a fresh background context — the publisher runs from a
	// background goroutine and we don't want a request-scoped ctx
	// cancel to silently drop a progress event.
	if _, err := h.bus.Publish(context.Background(), h.busChannel, encoded); err != nil {
		h.dropCount.Add(1)
		metrics.RecordWSDrop("broadcast")
		h.log.Warn("job hub: bus publish failed",
			zap.String("channel", h.busChannel),
			zap.Uint64("job_id", event.JobID),
			zap.Error(err),
		)
		return
	}
	h.bcstCount.Add(1)
}

// fanoutEncoded decodes the ServerMessage from the bus and pushes
// the raw bytes to every LOCAL client subscribed to its job_id.
// Slow clients (full send buffer) are kicked off in a goroutine
// so the runloop isn't blocked by a stuck socket.
//
// Mirrors Hub.fanoutEncoded — only the metric kind label differs
// ("job_progress" vs "quote") and the lookup key. A future
// refactor could extract a shared base; for now duplication keeps
// the two hubs fully independent.
func (h *JobHub) fanoutEncoded(encoded []byte) {
	var sm ServerMessage
	if err := json.Unmarshal(encoded, &sm); err != nil {
		h.log.Warn("job hub: bus message decode failed", zap.Error(err))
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
			metrics.RecordWSMessage("out", "job_progress")
		default:
			go h.Unregister(c)
			h.dropCount.Add(1)
			metrics.RecordWSDrop("slow_client")
			metrics.RecordWSConnection("drop")
		}
	}
}

// Stats mirrors Hub.Stats for diagnostics. Exposed via the
// /api/v1/ws/job/stats route (and tests).
type JobHubStats struct {
	Clients       int   `json:"clients"`
	Jobs          int   `json:"jobs"`
	BroadcastSent int64 `json:"broadcast_sent"`
	ProgressSent  int64 `json:"progress_sent"`
	Dropped       int64 `json:"dropped"`
	RunloopLive   bool  `json:"runloop_live"`
}

func (h *JobHub) Stats() JobHubStats {
	h.mu.RLock()
	nClients := len(h.clients)
	nJobs := len(h.subs)
	h.mu.RUnlock()
	live := true
	select {
	case <-h.stopped:
		live = false
	default:
	}
	return JobHubStats{
		Clients:       nClients,
		Jobs:          nJobs,
		BroadcastSent: h.bcstCount.Load(),
		ProgressSent:  h.fanoutCount.Load(),
		Dropped:       h.dropCount.Load(),
		RunloopLive:   live,
	}
}

// ClientCount is a cheaper version of Stats() for tests.
func (h *JobHub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// JobProgressEvent is the input to JobHub.Publish. The Kind / Status
// fields are open strings (callers can use any value) but the wire
// side is bounded by what publishers actually emit — adding a new
// kind is a one-line publisher change, no hub / metric change.
type JobProgressEvent struct {
	JobID    uint64
	Kind     string // "backtest" / "ai_pick" / "extra_signals_sync" / ...
	Status   string // "pending" / "running" / "success" / "failed"
	Progress float64
	Message  string
	TS       time.Time
}

// jobIDKey formats a uint64 as a string key for the subs map. We use
// a function so the key format lives in exactly one place — if we
// ever switch to base32 or a different radix, every callsite picks
// it up automatically.
func jobIDKey(jid uint64) string {
	return strconv.FormatUint(jid, 10)
}

// JobIDFromKey is the inverse of jobIDKey. Used by tests that build
// a ClientMessage with job_ids and want to compare against the
// route ServerMessage.Code (which is the string form).
func JobIDFromKey(key string) (uint64, error) {
	return strconv.ParseUint(key, 10, 64)
}
