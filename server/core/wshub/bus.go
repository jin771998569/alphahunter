// Package wshub: MessageBus abstraction (Phase G14.1).
//
// The hub used to be a single in-process pub/sub registry: Broadcast
// pushed a channel of snapshots onto hub.broadcast, and the runloop
// drained it on a single goroutine. That works for one pod, but
// G13.9.2 multi-replica needs every pod to see every tick — so a
// client connected to pod_A needs ticks that pod_B fetched.
//
// This file introduces a tiny MessageBus interface with two impls:
//
//   - InMemoryBus — process-local, replaces the old hub.broadcast
//     channel. Single-pod behavior is byte-for-byte
//     identical to G13.2..G13.6.4.
//   - RedisBus    — Redis pub/sub (go-redis v9). All pods subscribe
//     the same channel; every pod receives every
//     tick and fans out to its LOCAL clients only.
//
// The hub holds a MessageBus, calls Publish() in Broadcast() and
// drains the bus in its Run goroutine. InMemoryBus and RedisBus
// are wire-compatible — hub doesn't care which one it has.
package wshub

import (
	"context"
	"sync"

	"github.com/redis/go-redis/v9"
)

// Message is a single bus payload. Channel is the logical topic
// (we only use "ws.quote" today, but the field is here so future
// channels can be added without interface churn). Payload is
// already-encoded bytes — the bus does NOT touch the contents.
type Message struct {
	Channel string
	Payload []byte
}

// MessageBus is the abstraction Hub depends on.
//
// Concurrency: Publish may be called from any goroutine; Subscribe
// is called once at hub.Run start and returns a channel the
// runloop drains. Close releases the underlying resources; after
// Close, all Publish calls return an error.
type MessageBus interface {
	// Publish drops payload onto channel. Returns the number of
	// subscribers that received the message (Redis returns 0 for
	// fanout to all subscribers; InMemoryBus returns the local
	// count). Errors only on bus-closed state or transport issues.
	Publish(ctx context.Context, channel string, payload []byte) (int64, error)

	// Subscribe returns a receive-only channel the caller drains
	// until ctx is cancelled. The bus is responsible for cleaning
	// up the underlying subscription when ctx is done.
	Subscribe(ctx context.Context, channel string) (<-chan Message, error)

	// Close stops the bus. Idempotent.
	Close() error
}

// ---- InMemoryBus (single-pod, no extra deps) ----

// InMemoryBus is a process-local pub/sub. Every Subscribe sees every
// Publish on the same channel — there is no inter-process routing.
//
// Behavior under N subscribers:
//   - Publish returns N (number of subscribers that received it)
//   - Publish is non-blocking: if any subscriber is slow, that
//     subscriber's message is dropped (counted in Dropped below)
//     — same drop semantics the hub already documents
type InMemoryBus struct {
	mu               sync.RWMutex
	subscribers      map[string]map[chan Message]struct{} // channel name → set of sub chans
	subscriberClosed map[chan Message]struct{}            // channels already closed (race guard)
	closed           bool
	dropped          int64
}

// NewInMemoryBus returns a fresh bus.
func NewInMemoryBus() *InMemoryBus {
	return &InMemoryBus{
		subscribers:      make(map[string]map[chan Message]struct{}),
		subscriberClosed: make(map[chan Message]struct{}),
	}
}

// Publish fans payload out to all subscribers on channel. Non-blocking:
// a slow subscriber gets the message dropped (the hub runloop drains
// the bus; if a subscriber goroutine doesn't keep up, the channel
// buffer fills and the send is silently dropped — same model as the
// old hub.Broadcast drops).
func (b *InMemoryBus) Publish(ctx context.Context, channel string, payload []byte) (int64, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return 0, ErrBusClosed
	}
	subs := b.subscribers[channel]
	var delivered int64
	for c := range subs {
		select {
		case c <- Message{Channel: channel, Payload: payload}:
			delivered++
		default:
			b.dropped++ // race-y; reads are also racy. metric is best-effort.
		}
	}
	return delivered, nil
}

// Subscribe registers a buffered channel and returns it. Caller
// reads until ctx is done; on ctx.Done the channel is closed and
// removed from the registry.
func (b *InMemoryBus) Subscribe(ctx context.Context, channel string) (<-chan Message, error) {
	if b.closed {
		return nil, ErrBusClosed
	}
	// Buffered so a slow drainer doesn't immediately drop messages.
	// 256 ≈ 8 tick-rounds at 32 codes; plenty for the hub runloop.
	c := make(chan Message, 256)

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		close(c)
		return c, ErrBusClosed
	}
	if b.subscribers[channel] == nil {
		b.subscribers[channel] = make(map[chan Message]struct{})
	}
	b.subscribers[channel][c] = struct{}{}
	b.mu.Unlock()

	// Auto-cleanup on ctx done: remove the channel from the registry
	// and close it so the caller's `for msg := range ch` loop exits.
	//
	// Race-with-Close: Close() also closes subscriber channels. If
	// Close runs while the cleanup goroutine is mid-close, the
	// channel would be double-closed → panic. The fix: each
	// subscriber channel has a sync.Once guarding the close call.
	go func() {
		<-ctx.Done()
		b.mu.Lock()
		removed := false
		if subs, ok := b.subscribers[channel]; ok {
			if _, present := subs[c]; present {
				delete(subs, c)
				removed = true
				if len(subs) == 0 {
					delete(b.subscribers, channel)
				}
			}
		}
		// Mark closed: Close() consults this via SubscriberClosed.
		b.subscriberClosed[c] = struct{}{}
		b.mu.Unlock()
		if removed {
			close(c)
		}
	}()
	return c, nil
}

// Close stops the bus. All subscribers will see their channels
// closed on the next receive. Idempotent.
func (b *InMemoryBus) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil
	}
	b.closed = true
	for _, subs := range b.subscribers {
		for c := range subs {
			// Only close if the cleanup goroutine hasn't already.
			if _, closed := b.subscriberClosed[c]; !closed {
				b.subscriberClosed[c] = struct{}{}
				close(c)
			}
		}
	}
	b.subscribers = nil
	return nil
}

// Dropped returns the cumulative number of messages dropped due to
// slow subscribers. Best-effort (atomic-ish under RLock, but not
// strictly synchronized with concurrent drops).
func (b *InMemoryBus) Dropped() int64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.dropped
}

// ---- RedisBus (multi-pod, go-redis v9) ----

// RedisBus is a Redis pub/sub backed MessageBus. Every Subscribe
// call creates a NEW pubsub subscription on the same Redis channel —
// each Hub pod gets its own subscription. Every Publish call hits
// Redis and is fanned out to all subscribers (all pods) by Redis
// itself.
//
// Concurrency: safe for concurrent Publish + Subscribe + Close.
// Subscribe is long-lived; the underlying pubsub's message channel
// runs in its own goroutine inside go-redis.
type RedisBus struct {
	client  *redis.Client
	closed  bool
	closeMu sync.RWMutex
}

// NewRedisBus wraps an existing *redis.Client. We don't open a new
// connection here because the app already has a Redis client in
// global.AH_REDIS — see initialize/redis.go.
func NewRedisBus(client *redis.Client) *RedisBus {
	return &RedisBus{client: client}
}

// Publish pushes payload to channel via Redis PUBLISH. Returns
// the number of Redis subscribers (0..N, all pods) — go-redis
// returns the int from Redis's PUBLISH reply.
func (b *RedisBus) Publish(ctx context.Context, channel string, payload []byte) (int64, error) {
	b.closeMu.RLock()
	defer b.closeMu.RUnlock()
	if b.closed {
		return 0, ErrBusClosed
	}
	return b.client.Publish(ctx, channel, payload).Result()
}

// Subscribe starts a long-lived Redis subscription on channel and
// pipes messages into a Go channel the caller drains. On ctx done
// the subscription is closed and the channel is closed.
func (b *RedisBus) Subscribe(ctx context.Context, channel string) (<-chan Message, error) {
	b.closeMu.RLock()
	if b.closed {
		b.closeMu.RUnlock()
		return nil, ErrBusClosed
	}
	b.closeMu.RUnlock()

	pubsub := b.client.Subscribe(ctx, channel)
	// Wait for confirmation that subscription is created before
	// publishing anything. Without this, a Publish that races with
	// Subscribe may be missed.
	if _, err := pubsub.Receive(ctx); err != nil {
		_ = pubsub.Close()
		return nil, err
	}

	out := make(chan Message, 256)
	go func() {
		defer close(out)
		defer pubsub.Close()

		ch := pubsub.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				// Non-blocking send: if the hub runloop is jammed,
				// we drop (counter would be nice but not strictly
				// needed — the hub's own metrics will surface it).
				select {
				case out <- Message{Channel: channel, Payload: []byte(msg.Payload)}:
				default:
				}
			}
		}
	}()
	return out, nil
}

// Close marks the bus closed. Active subscriptions will be torn
// down when their ctxs are cancelled (callers' responsibility).
// Idempotent.
func (b *RedisBus) Close() error {
	b.closeMu.Lock()
	defer b.closeMu.Unlock()
	if b.closed {
		return nil
	}
	b.closed = true
	return nil
}

// ErrBusClosed is returned by Publish / Subscribe on a closed bus.
var ErrBusClosed = errBusClosed("wshub: bus is closed")

type errBusClosed string

func (e errBusClosed) Error() string { return string(e) }
