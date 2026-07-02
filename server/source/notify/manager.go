package notify

import (
	"context"
	"sync"

	"go.uber.org/zap"
)

// Manager routes Send() to all enabled channels in parallel.
type Manager struct {
	channels []Channel
	log      *zap.Logger
}

// NewManager builds the manager from a slice of channels. Empty is OK
// (Send becomes a no-op).
func NewManager(channels []Channel, log *zap.Logger) *Manager {
	if log == nil {
		log = zap.NewNop()
	}
	names := make([]string, 0, len(channels))
	for _, c := range channels {
		names = append(names, c.Name())
	}
	log.Info("notify manager wired", zap.Strings("channels", names))
	return &Manager{channels: channels, log: log}
}

// Send broadcasts msg to every channel concurrently. Returns the first
// error encountered; other channels' results are logged. ctx is shared.
func (m *Manager) Send(ctx context.Context, msg Message) error {
	if len(m.channels) == 0 {
		return nil
	}
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		firstErr error
	)
	for _, ch := range m.channels {
		ch := ch
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ch.Send(ctx, msg); err != nil {
				m.log.Warn("notify channel send failed",
					zap.String("channel", ch.Name()),
					zap.Error(err),
				)
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return firstErr
}

// Channels returns the registered channel names.
func (m *Manager) Channels() []string {
	out := make([]string, 0, len(m.channels))
	for _, c := range m.channels {
		out = append(out, c.Name())
	}
	return out
}