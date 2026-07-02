package notify

import (
	"context"
	"sync"
	"time"
)

// MockConfig tunes MockChannel.
type MockConfig struct {
	Name string
	// SendErr is returned by Send when non-nil.
	SendErr error
	// Delay simulates latency (useful for testing timeouts).
	Delay time.Duration
}

// MockChannel records Send calls in-memory and returns SendErr (nil
// by default). Safe for concurrent use.
type MockChannel struct {
	cfg MockConfig

	mu       sync.Mutex
	calls    []Message
	sendErr  error
}

var _ Channel = (*MockChannel)(nil)

// NewMock builds a MockChannel. cfg.Name defaults to "mock".
func NewMock(cfg MockConfig) *MockChannel {
	if cfg.Name == "" {
		cfg.Name = "mock"
	}
	return &MockChannel{cfg: cfg}
}

// Name returns the configured name.
func (c *MockChannel) Name() string { return c.cfg.Name }

// Send records the message and returns cfg.SendErr (or nil).
func (c *MockChannel) Send(ctx context.Context, msg Message) error {
	if c.cfg.Delay > 0 {
		select {
		case <-time.After(c.cfg.Delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, msg)
	return c.cfg.SendErr
}

// Calls returns a snapshot of received messages.
func (c *MockChannel) Calls() []Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Message, len(c.calls))
	copy(out, c.calls)
	return out
}