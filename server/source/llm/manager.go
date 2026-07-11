package llm

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"

	"alphahunter/core/metrics"
)

// Config is the typed mirror of the `llm:` block in config.yaml.
//
// DefaultProvider selects which provider Manager.Chat (no name) uses.
// Providers is the registry; only Enabled=true ones are registered.
// Exactly one of the enabled providers should match DefaultProvider,
// otherwise Manager falls back to the first enabled entry.
//
// ProviderConfig.Type is "mock" or "openai_compatible" today. Each
// type has its own constructor that reads its specific options
// (BaseURL / APIKey / Model / Timeout for openai_compatible).
type Config struct {
	DefaultProvider string           `mapstructure:"default_provider"`
	Providers       []ProviderConfig `mapstructure:"providers"`
}

// ProviderConfig is one entry under llm.providers.
//
// Name must be unique. Type is "mock" or "openai_compatible". The
// remaining fields are interpreted by the type's constructor (see
// openai_compatible.go for which fields it reads).
type ProviderConfig struct {
	Name    string `mapstructure:"name"`
	Type    string `mapstructure:"type"`
	Enabled bool   `mapstructure:"enabled"`

	// OpenAI-compatible specific (ignored for type=mock):
	BaseURL string `mapstructure:"base_url"`
	APIKey  string `mapstructure:"api_key"`
	Model   string `mapstructure:"model"`
	// Timeout is in seconds; 0 → use type default (60s).
	Timeout int `mapstructure:"timeout"`
}

// Manager holds a registry of Providers and routes Chat calls to the
// configured default (or an explicit name).
//
// Strategy (analogous to source.Manager):
//   - Chat / ChatWith go to the named provider first.
//   - On IsTransient(err) failure, the manager walks the registry in
//     declaration order, returning the first successful result.
//   - On permanent failure (ErrAuthFailed / ErrBadRequest / ErrNoData)
//     the primary error is returned — fallback won't help.
//
// Concurrency: Manager is safe for concurrent use. Each call uses its
// own context and the underlying Providers are expected to be
// thread-safe (the OpenAI-compatible client is — net/http.Client is).
type Manager struct {
	providers map[string]Provider
	ordered   []string // declaration order, for fallback walks
	default_  string
	log       *zap.Logger
}

// NewManager builds the registry from cfg. Disabled entries are
// silently skipped. If no enabled providers exist, NewManager returns
// an error (the app should refuse to start rather than boot without
// LLM — every Phase G10+ feature depends on it).
//
// The "mock" provider, when present, is always kept available even if
// not enabled-by-default — it lets /health report true in dev
// environments without burning API quota. (Skipped if type != mock.)
func NewManager(cfg Config, log *zap.Logger) (*Manager, error) {
	if log == nil {
		log = zap.NewNop()
	}

	m := &Manager{
		providers: make(map[string]Provider),
		log:       log,
	}

	for _, pc := range cfg.Providers {
		if !pc.Enabled {
			log.Debug("llm provider skipped (disabled)",
				zap.String("name", pc.Name),
				zap.String("type", pc.Type),
			)
			continue
		}
		var p Provider
		var err error
		switch pc.Type {
		case "mock":
			p = NewMock(MockConfig{Name: pc.Name})
		case "openai_compatible":
			p, err = NewOpenAICompatible(OpenAICompatibleConfig{
				Name:    pc.Name,
				BaseURL: pc.BaseURL,
				APIKey:  pc.APIKey,
				Model:   pc.Model,
				Timeout: pc.Timeout,
			}, log)
			if err != nil {
				return nil, fmt.Errorf("llm: init provider %q: %w", pc.Name, err)
			}
		default:
			return nil, fmt.Errorf("llm: unknown provider type %q for %q", pc.Type, pc.Name)
		}
		m.providers[pc.Name] = p
		m.ordered = append(m.ordered, pc.Name)
		log.Info("llm provider registered",
			zap.String("name", pc.Name),
			zap.String("type", pc.Type),
		)
	}

	if len(m.providers) == 0 {
		return nil, fmt.Errorf("llm: no enabled providers in config")
	}

	// Resolve default: explicit config wins; else first enabled.
	if cfg.DefaultProvider != "" {
		if _, ok := m.providers[cfg.DefaultProvider]; !ok {
			return nil, fmt.Errorf("llm: default_provider %q not in enabled set", cfg.DefaultProvider)
		}
		m.default_ = cfg.DefaultProvider
	} else {
		m.default_ = m.ordered[0]
	}

	log.Info("llm manager initialized",
		zap.String("default", m.default_),
		zap.Strings("available", m.ordered),
	)
	return m, nil
}

// NewManagerFromProviders is a direct constructor used by tests and
// by callers that need to inject pre-built providers (e.g., a custom
// mock or a plugin provider not in the config schema). Production
// wiring goes through NewManager; this exists so tests don't have to
// round-trip through Config.
//
// providers must be non-empty and contain no duplicate names. defaultName
// must name a provider in the slice (else error). Order in providers
// is preserved as the fallback chain.
func NewManagerFromProviders(providers []Provider, defaultName string, log *zap.Logger) (*Manager, error) {
	if len(providers) == 0 {
		return nil, fmt.Errorf("llm: NewManagerFromProviders requires at least one provider")
	}
	if log == nil {
		log = zap.NewNop()
	}
	m := &Manager{
		providers: make(map[string]Provider, len(providers)),
		log:       log,
	}
	seen := make(map[string]bool, len(providers))
	for _, p := range providers {
		if p == nil {
			return nil, fmt.Errorf("llm: nil provider in slice")
		}
		name := p.Name()
		if name == "" {
			return nil, fmt.Errorf("llm: provider returned empty Name()")
		}
		if seen[name] {
			return nil, fmt.Errorf("llm: duplicate provider name %q", name)
		}
		seen[name] = true
		m.providers[name] = p
		m.ordered = append(m.ordered, name)
	}
	if defaultName == "" {
		defaultName = m.ordered[0]
	}
	if _, ok := m.providers[defaultName]; !ok {
		return nil, fmt.Errorf("llm: default %q not in provider set", defaultName)
	}
	m.default_ = defaultName
	log.Info("llm manager initialized (from providers)",
		zap.String("default", m.default_),
		zap.Strings("providers", m.ordered),
	)
	return m, nil
}

// NewManagerForTest is an alias for NewManagerFromProviders. Kept as
// a distinct name so test files read clearly (vs production paths).
func NewManagerForTest(providers []Provider, defaultName string, log *zap.Logger) (*Manager, error) {
	return NewManagerFromProviders(providers, defaultName, log)
}

// Default returns the configured default provider name.
func (m *Manager) Default() string { return m.default_ }

// Providers returns the registered names in declaration order
// (read-only view).
func (m *Manager) Providers() []string {
	out := make([]string, len(m.ordered))
	copy(out, m.ordered)
	return out
}

// Get returns the Provider registered under name (or nil).
func (m *Manager) Get(name string) Provider { return m.providers[name] }

// HealthReport summarizes provider liveness — analogous to
// source.Manager.HealthReport. Useful for /api/v1/system/health.
type HealthReport struct {
	Default   string `json:"default"`
	Providers []struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
		Err  string `json:"error,omitempty"`
	} `json:"providers"`
}

// HealthReport pings every provider.
func (m *Manager) HealthReport(ctx context.Context) HealthReport {
	r := HealthReport{Default: m.default_}
	for _, name := range m.ordered {
		entry := struct {
			Name string `json:"name"`
			OK   bool   `json:"ok"`
			Err  string `json:"error,omitempty"`
		}{Name: name}
		p := m.providers[name]
		if err := p.HealthCheck(ctx); err != nil {
			entry.Err = err.Error()
		} else {
			entry.OK = true
		}
		r.Providers = append(r.Providers, entry)
	}
	return r
}

// Chat sends req using the default provider, falling back to other
// enabled providers on IsTransient(err). Latency on the returned
// response covers the whole fallback walk.
func (m *Manager) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	return m.ChatWith(ctx, m.default_, req)
}

// ChatWith sends req using the named provider first, then walks the
// registry on IsTransient(err) failures.
//
// The returned response.Provider reflects which provider actually
// served the call (matters when a fallback fired).
//
// Metrics: every observable outcome is recorded via
// core/metrics (Phase G13.6.4b). All metric emissions are
// fire-and-forget at this layer; the helpers are atomic and
// cheap, and gating them on config.metrics.enabled would add a
// branch on every call for no real win.
func (m *Manager) ChatWith(ctx context.Context, name string, req ChatRequest) (*ChatResponse, error) {
	start := time.Now()
	primary, ok := m.providers[name]
	if !ok {
		return nil, Wrap("ChatWith", ErrUnknownProvider)
	}

	resp, err := m.tryProvider(ctx, primary, req)
	if err == nil {
		elapsed := time.Since(start)
		resp.Latency = elapsed
		resp.Provider = primary.Name()
		metrics.RecordLLMCallSuccess(primary.Name(), "", elapsed)
		return resp, nil
	}
	if !IsTransient(err) {
		m.log.Warn("llm chat failed (permanent)",
			zap.String("provider", primary.Name()),
			zap.Error(err),
		)
		metrics.RecordLLMCallFailure(primary.Name())
		return nil, err
	}

	// Transient failure on primary: record it (so dashboards see
	// "primary was unreliable") then walk the fallback chain.
	metrics.RecordLLMCallTransient(primary.Name())
	m.log.Warn("llm chat failed (transient), trying fallbacks",
		zap.String("provider", primary.Name()),
		zap.Error(err),
	)
	for _, fbName := range m.ordered {
		if fbName == primary.Name() {
			continue
		}
		fb := m.providers[fbName]
		resp, fbErr := m.tryProvider(ctx, fb, req)
		if fbErr == nil {
			elapsed := time.Since(start)
			m.log.Info("llm chat succeeded via fallback",
				zap.String("from", primary.Name()),
				zap.String("to", fb.Name()),
			)
			resp.Latency = elapsed
			resp.Provider = fb.Name()
			// fromProvider != provider → fallbacks_total{from,to}++.
			metrics.RecordLLMCallSuccess(fb.Name(), primary.Name(), elapsed)
			return resp, nil
		}
		if !IsTransient(fbErr) {
			m.log.Warn("llm fallback failed (permanent)",
				zap.String("provider", fb.Name()),
				zap.Error(fbErr),
			)
			// Permanent error from fallback — still return the
			// primary's transient error so caller knows the original
			// cause. Primary's failure is already recorded.
			return nil, err
		}
		// Transient from fallback: try the next one. The primary's
		// failure was already recorded above; we deliberately do
		// NOT add a calls_total increment per transient fallback
		// tried, because that would over-count one user-perceived
		// failure as N.
	}
	return nil, err
}

func (m *Manager) tryProvider(ctx context.Context, p Provider, req ChatRequest) (*ChatResponse, error) {
	resp, err := p.Chat(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp == nil || resp.Content == "" {
		return nil, Wrap(p.Name(), ErrNoData)
	}
	return resp, nil
}
