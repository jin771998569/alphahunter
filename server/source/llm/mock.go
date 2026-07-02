package llm

import (
	"context"
	"sync"
	"time"
)

// MockConfig tunes MockProvider behavior. Kept tiny — the mock is for
// tests + dev (no API quota burn), not for production traffic.
type MockConfig struct {
	// Name is what Name() returns. Default "mock" if empty.
	Name string

	// EchoPrefix is prepended to the last user message in the
	// response. Default "[mock] ". Use a different prefix to assert
	// the request actually flowed through Manager → Provider.
	EchoPrefix string

	// Delay simulates latency (useful for timeouts in tests).
	// Default zero.
	Delay time.Duration

	// HealthErr is returned by HealthCheck if non-nil.
	HealthErr error

	// ChatErr is returned by Chat if non-nil (skips echo logic).
	ChatErr error

	// FixedResponse, if non-empty, is returned verbatim instead of
	// echoing the user message. Useful for tests that want to assert
	// JSON-shape parsing without building an LLM-shaped payload.
	FixedResponse string

	// Latency records the wall-clock duration of each Chat call.
	// Tests can assert delay behavior without sleeping.
	Latency time.Duration
}

// MockProvider is a deterministic Provider for tests and dev. It does
// NOT make any network calls.
//
// Default behavior:
//   - HealthCheck returns nil (unless HealthErr is set).
//   - Chat returns the last user message with EchoPrefix prepended
//     (unless FixedResponse is set), wrapped in a ChatResponse with
//     zero Usage. If ChatErr is set, it's returned instead.
//
// The struct is safe for concurrent use — concurrent Chat /
// HealthCheck calls share state but only read after construction.
type MockProvider struct {
	cfg MockConfig

	mu      sync.Mutex
	latency time.Duration
}

var _ Provider = (*MockProvider)(nil)

// NewMock builds a MockProvider. cfg.Name defaults to "mock" if empty.
func NewMock(cfg MockConfig) *MockProvider {
	if cfg.Name == "" {
		cfg.Name = "mock"
	}
	if cfg.EchoPrefix == "" {
		cfg.EchoPrefix = "[mock] "
	}
	return &MockProvider{cfg: cfg}
}

// Name returns the configured name (defaults to "mock").
func (p *MockProvider) Name() string { return p.cfg.Name }

// HealthCheck returns cfg.HealthErr or nil.
func (p *MockProvider) HealthCheck(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return p.cfg.HealthErr
}

// Chat echoes the last user message with EchoPrefix, or returns
// FixedResponse / ChatErr / ctx.Err() as appropriate.
func (p *MockProvider) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.cfg.Delay > 0 {
		select {
		case <-time.After(p.cfg.Delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if p.cfg.ChatErr != nil {
		return nil, p.cfg.ChatErr
	}

	start := time.Now()
	defer func() {
		p.mu.Lock()
		p.latency = time.Since(start)
		p.mu.Unlock()
	}()

	content := p.cfg.FixedResponse
	if content == "" {
		// Echo last user message. If no user message present, fall
		// back to a stable placeholder so tests don't have to special
		// case empty requests.
		if last := lastUserContent(req.Messages); last != "" {
			content = p.cfg.EchoPrefix + last
		} else {
			content = p.cfg.EchoPrefix + "(no user message)"
		}
	}

	return &ChatResponse{
		Content:  content,
		Usage:    Usage{}, // mock doesn't simulate tokens
		Model:    "mock-model",
		Provider: p.cfg.Name,
	}, nil
}

// Latency returns the wall-clock duration of the last Chat call.
// Useful for asserting delay behavior in tests.
func (p *MockProvider) Latency() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.latency
}

func lastUserContent(msgs []ChatMessage) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == RoleUser {
			return msgs[i].Content
		}
	}
	return ""
}