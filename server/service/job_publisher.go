package service

import (
	"context"

	"alphahunter/core/wshub"
)

// JobPublisher emits job progress events to a job hub. Phase G22.7
// uses this to push backtest state transitions to subscribed WS
// clients; future publishers (ai_pick generate, extra_signals_sync,
// ...) plug in the same interface without hub changes.
//
// The interface lives in service/ rather than core/wshub/ so
// BacktestService (and other future emitters) can take a
// publisher-shaped dependency without importing the wshub hub
// concrete type — that way unit tests pass a recording stub
// instead of needing a real InMemoryBus + a fake Client.
//
// Pass a nil interface to a service to disable emission entirely
// (publishProgress field is checked before every call). This is
// the default for unit tests that don't care about progress flow.
type JobPublisher interface {
	PublishProgress(ctx context.Context, event wshub.JobProgressEvent)
}

// BusJobPublisher is the production JobPublisher — a thin wrapper
// around a *wshub.JobHub. The hub owns the bus transport, the
// fanout, the slow-client kicks, and the metrics; the publisher
// just forwards the event.
//
// Constructed once in main.go after InitJobHub returns the hub
// and InitBacktestService has built the service. main.go then
// calls btSvc.SetPublisher(NewBusJobPublisher(hub)) to inject.
type BusJobPublisher struct {
	hub *wshub.JobHub
}

// Compile-time check that BusJobPublisher satisfies JobPublisher.
// (Catch signature drift at build time, not at the first Publish
// call from a worker goroutine.)
var _ JobPublisher = (*BusJobPublisher)(nil)

// NewBusJobPublisher returns a publisher bound to the given hub.
// A nil hub is allowed — every Publish call becomes a no-op so
// the wire stays valid even when the hub isn't initialized (e.g.
// config.ws.enabled=false in single-pod mode).
func NewBusJobPublisher(hub *wshub.JobHub) *BusJobPublisher {
	return &BusJobPublisher{hub: hub}
}

// PublishProgress forwards the event to the hub. The hub itself
// is the one that knows about the bus channel name + wire format
// + routing. The hub.Publish call is non-blocking and drops on
// closed bus (logs warn at the hub level).
//
// The ctx parameter is accepted for interface uniformity but not
// used: hub.Publish uses an internal background context so a
// request-scoped ctx cancel doesn't silently drop a progress
// event. Callers should not rely on ctx to abort a publish.
func (p *BusJobPublisher) PublishProgress(ctx context.Context, event wshub.JobProgressEvent) {
	if p == nil || p.hub == nil {
		return
	}
	p.hub.Publish(event)
}

// NoopJobPublisher drops every event. Useful for unit tests that
// exercise the BacktestService code paths without a hub. Also
// used as the "no publisher wired" sentinel — see
// BacktestService.SetPublisher.
type NoopJobPublisher struct{}

// NoopJobPublisher satisfies JobPublisher.
var _ JobPublisher = NoopJobPublisher{}

// PublishProgress is intentionally empty.
func (NoopJobPublisher) PublishProgress(ctx context.Context, event wshub.JobProgressEvent) {
}

// recordingPublisher is a JobPublisher used by tests to capture
// emitted events. It is intentionally package-private so
// production code can't accidentally wire one up; tests in
// other files reach it through NewRecordingPublisher.
//
// Records events in a slice the test can read; PublishProgress
// returns synchronously so the test can assert on the slice
// after a deterministic barrier (e.g. WaitGroup.Wait or
// channel close) without racing the publisher goroutine.
type recordingPublisher struct {
	events chan wshub.JobProgressEvent
}

// NewRecordingPublisher returns a JobPublisher + a read-only channel
// of every event the publisher saw. The channel is buffered (size
// 16) so a slow test doesn't block the publisher goroutine; tests
// that need to count exact deliveries should drain the channel
// after a sync barrier.
func NewRecordingPublisher() (JobPublisher, <-chan wshub.JobProgressEvent) {
	ch := make(chan wshub.JobProgressEvent, 16)
	return &recordingPublisher{events: ch}, ch
}

func (r *recordingPublisher) PublishProgress(ctx context.Context, event wshub.JobProgressEvent) {
	// Non-blocking send; if the test's channel buffer is full,
	// the event is dropped (the test should drain).
	select {
	case r.events <- event:
	default:
	}
}
