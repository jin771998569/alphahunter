package news

import (
	"context"
	"time"
)

// MockConfig tunes MockProvider for tests / dev.
type MockConfig struct {
	Name string

	// FixedItems is returned verbatim (capped to limit by Fetch).
	FixedItems []News
}

// MockProvider is a deterministic Provider. No network calls.
type MockProvider struct {
	cfg MockConfig
}

var _ Provider = (*MockProvider)(nil)

// NewMock builds a MockProvider. cfg.Name defaults to "mock".
func NewMock(cfg MockConfig) *MockProvider {
	if cfg.Name == "" {
		cfg.Name = "mock"
	}
	return &MockProvider{cfg: cfg}
}

// Name returns the configured name.
func (p *MockProvider) Name() string { return p.cfg.Name }

// HealthCheck always nil (no network).
func (p *MockProvider) HealthCheck(ctx context.Context) error { return nil }

// Fetch returns cfg.FixedItems (capped to limit).
func (p *MockProvider) Fetch(ctx context.Context, tsCode string, since time.Time, limit int) ([]News, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make([]News, 0, len(p.cfg.FixedItems))
	for _, n := range p.cfg.FixedItems {
		if !since.IsZero() && n.PubTime.Before(since) {
			continue
		}
		out = append(out, n)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}