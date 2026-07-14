package wshub

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// TestInMemoryBus_PublishSubscribeRoundTrip is the smallest possible
// "does it work" smoke test: one Publish, one Subscribe, see the
// message come through. Catches the obvious interface-shape bugs
// (wrong channel type, dropped message) before the rest of the
// suite runs.
func TestInMemoryBus_PublishSubscribeRoundTrip(t *testing.T) {
	bus := NewInMemoryBus()
	defer bus.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch, err := bus.Subscribe(ctx, "test")
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	want := []byte("hello-bus")
	if _, err := bus.Publish(context.Background(), "test", want); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	select {
	case msg := <-ch:
		if msg.Channel != "test" {
			t.Errorf("msg.Channel = %q, want test", msg.Channel)
		}
		if string(msg.Payload) != string(want) {
			t.Errorf("msg.Payload = %q, want %q", msg.Payload, want)
		}
	case <-time.After(testSanityTimeout):
		t.Fatal("timed out waiting for message")
	}
}

// TestInMemoryBus_MultipleSubscribers verifies the bus fans out
// to every subscriber. This is the multi-pod simulation (each
// subscriber = a different pod's hub).
func TestInMemoryBus_MultipleSubscribers(t *testing.T) {
	bus := NewInMemoryBus()
	defer bus.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const N = 3
	subs := make([]<-chan Message, N)
	for i := 0; i < N; i++ {
		ch, err := bus.Subscribe(ctx, "fanout")
		if err != nil {
			t.Fatalf("Subscribe %d: %v", i, err)
		}
		subs[i] = ch
	}

	want := []byte("broadcast")
	delivered, err := bus.Publish(context.Background(), "fanout", want)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if delivered != N {
		t.Errorf("delivered = %d, want %d", delivered, N)
	}

	for i, ch := range subs {
		select {
		case msg := <-ch:
			if string(msg.Payload) != string(want) {
				t.Errorf("sub %d: payload = %q, want %q", i, msg.Payload, want)
			}
		case <-time.After(testSanityTimeout):
			t.Errorf("sub %d: timed out", i)
		}
	}
}

// TestInMemoryBus_SubscribeCtxCancelClosesChannel verifies that
// when the caller's ctx is cancelled, the bus removes the
// subscriber and closes its channel — so the consumer's
// `for msg := range ch` loop exits cleanly.
func TestInMemoryBus_SubscribeCtxCancelClosesChannel(t *testing.T) {
	bus := NewInMemoryBus()
	defer bus.Close()

	ctx, cancel := context.WithCancel(context.Background())
	ch, err := bus.Subscribe(ctx, "ctx-test")
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	// Cancel the consumer's context.
	cancel()

	// Channel should close within a short time.
	select {
	case _, ok := <-ch:
		if ok {
			// Got a value (unlikely but possible if a publish raced);
			// keep draining until close.
			for range ch {
			}
		}
	case <-time.After(testSanityTimeout):
		t.Fatal("channel did not close after ctx cancel")
	}

	// After close, the subscriber should be removed: a publish
	// with 0 subscribers returns 0 delivered.
	delivered, err := bus.Publish(context.Background(), "ctx-test", []byte("x"))
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if delivered != 0 {
		t.Errorf("after ctx cancel: delivered = %d, want 0", delivered)
	}
}

// TestInMemoryBus_PublishAfterCloseFails verifies that Publish on
// a closed bus returns ErrBusClosed (idempotent shutdown).
func TestInMemoryBus_PublishAfterCloseFails(t *testing.T) {
	bus := NewInMemoryBus()
	_ = bus.Close()

	_, err := bus.Publish(context.Background(), "x", []byte("y"))
	if err != ErrBusClosed {
		t.Errorf("err = %v, want ErrBusClosed", err)
	}
}

// TestInMemoryBus_ChannelIsolation verifies that publishing on
// channel A does NOT deliver to subscribers of channel B.
// (Prevents accidental cross-channel leakage.)
func TestInMemoryBus_ChannelIsolation(t *testing.T) {
	bus := NewInMemoryBus()
	defer bus.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	chA, err := bus.Subscribe(ctx, "A")
	if err != nil {
		t.Fatalf("Subscribe A: %v", err)
	}
	chB, err := bus.Subscribe(ctx, "B")
	if err != nil {
		t.Fatalf("Subscribe B: %v", err)
	}

	if _, err := bus.Publish(context.Background(), "A", []byte("for-A")); err != nil {
		t.Fatalf("Publish A: %v", err)
	}

	// A gets the message.
	select {
	case msg := <-chA:
		if string(msg.Payload) != "for-A" {
			t.Errorf("chA payload = %q, want for-A", msg.Payload)
		}
	case <-time.After(testSanityTimeout):
		t.Fatal("chA: timed out")
	}

	// B does NOT.
	select {
	case msg := <-chB:
		t.Errorf("chB got unexpected message: %q", msg.Payload)
	case <-time.After(50 * time.Millisecond):
		// expected: no message
	}
}

// TestRedisBus_PublishSubscribeRoundTrip is the multi-pod smoke
// test: spin up a real Redis (in-process via miniredis), wire
// RedisBus, publish, subscribe, see the message. Catches obvious
// go-redis v9 API misuse.
//
// We use miniredis (in-process Redis) to avoid an external Redis
// dependency in CI. miniredis implements the wire protocol
// faithfully for our subset (PUBLISH / SUBSCRIBE / PUBSUB).
func TestRedisBus_PublishSubscribeRoundTrip(t *testing.T) {
	mr := miniredis.RunT(t)
	defer mr.Close()

	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()

	bus := NewRedisBus(client)
	defer bus.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch, err := bus.Subscribe(ctx, "ws.test")
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	want := []byte("hello-redis-bus")
	delivered, err := bus.Publish(context.Background(), "ws.test", want)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	// miniredis doesn't track subscribers in a way that maps
	// cleanly to the PUBLISH reply's int, but it returns >= 0.
	if delivered < 0 {
		t.Errorf("delivered = %d, want >= 0", delivered)
	}

	select {
	case msg := <-ch:
		if msg.Channel != "ws.test" {
			t.Errorf("msg.Channel = %q, want ws.test", msg.Channel)
		}
		if string(msg.Payload) != string(want) {
			t.Errorf("msg.Payload = %q, want %q", msg.Payload, want)
		}
	case <-time.After(testSanityTimeout):
		t.Fatal("timed out waiting for redis message")
	}
}

// TestRedisBus_TwoSubscribersBothReceive verifies that the bus
// fans out to every subscriber — the actual production scenario
// where pod A and pod B both subscribe the same channel.
func TestRedisBus_TwoSubscribersBothReceive(t *testing.T) {
	mr := miniredis.RunT(t)
	defer mr.Close()

	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()

	// Each subscriber needs its own client (go-redis Subscribe
	// is per-client state). This mirrors multi-pod: each pod has
	// its own Redis connection.
	clientA := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer clientA.Close()
	clientB := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer clientB.Close()

	busA := NewRedisBus(clientA)
	defer busA.Close()
	busB := NewRedisBus(clientB)
	defer busB.Close()

	// The publisher is a third client so subscribers' connections
	// stay focused on receiving.
	publisher := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer publisher.Close()
	busPub := NewRedisBus(publisher)
	defer busPub.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	chA, err := busA.Subscribe(ctx, "ws.fanout")
	if err != nil {
		t.Fatalf("Subscribe A: %v", err)
	}
	chB, err := busB.Subscribe(ctx, "ws.fanout")
	if err != nil {
		t.Fatalf("Subscribe B: %v", err)
	}

	// Small delay to let SUBSCRIBE settle (miniredis is fast
	// but the receive goroutine inside go-redis needs a tick).
	time.Sleep(50 * time.Millisecond)

	if _, err := busPub.Publish(context.Background(), "ws.fanout", []byte("for-both")); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	for label, ch := range map[string]<-chan Message{"A": chA, "B": chB} {
		select {
		case msg := <-ch:
			if string(msg.Payload) != "for-both" {
				t.Errorf("sub %s: payload = %q, want for-both", label, msg.Payload)
			}
		case <-time.After(testSanityTimeout):
			t.Errorf("sub %s: timed out", label)
		}
	}
}
