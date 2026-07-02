package llm_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/source/llm"
)

// ---- mocks & helpers ----

// mockProvider is a hand-rolled test double used in this file. The
// production mock (MockProvider in mock.go) is also exercised below,
// but having a local struct lets each test pin its behavior without
// stuttering on MockConfig fields. (Unused in current tests but kept
// for symmetry with source/source_test.go's pattern.)
type mockProvider struct {
	name      string
	chatFunc  func(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error)
	healthErr error
}

func (m *mockProvider) Name() string { return m.name }
func (m *mockProvider) HealthCheck(ctx context.Context) error {
	return m.healthErr
}
func (m *mockProvider) Chat(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	if m.chatFunc == nil {
		return &llm.ChatResponse{Content: "default", Provider: m.name}, nil
	}
	return m.chatFunc(ctx, req)
}

var _ llm.Provider = (*mockProvider)(nil)

// recordingMock wraps a Provider to record call counts (used to assert
// fallback walks only happen when they should).
type recordingMock struct {
	llm.Provider
	onChat func()
}

func (r *recordingMock) Chat(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	if r.onChat != nil {
		r.onChat()
	}
	return r.Provider.Chat(ctx, req)
}

// ---- Provider / Mock tests ----

func TestMock_EchoesLastUserMessage(t *testing.T) {
	p := llm.NewMock(llm.MockConfig{})
	resp, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{
			{Role: llm.RoleSystem, Content: "you are a helper"},
			{Role: llm.RoleUser, Content: "what is AAPL's P/E?"},
			{Role: llm.RoleAssistant, Content: "..."},
			{Role: llm.RoleUser, Content: "actually, just summarize"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp.Content != "[mock] actually, just summarize" {
		t.Fatalf("unexpected echo: %q", resp.Content)
	}
	if resp.Provider != "mock" {
		t.Fatalf("unexpected provider tag: %q", resp.Provider)
	}
}

func TestMock_FixedResponse(t *testing.T) {
	p := llm.NewMock(llm.MockConfig{FixedResponse: `{"score": 75}`})
	resp, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "anything"}},
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp.Content != `{"score": 75}` {
		t.Fatalf("fixed response not honored: %q", resp.Content)
	}
}

func TestMock_NoUserMessage(t *testing.T) {
	p := llm.NewMock(llm.MockConfig{})
	resp, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleSystem, Content: "only system"}},
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !strings.Contains(resp.Content, "(no user message)") {
		t.Fatalf("expected marker, got %q", resp.Content)
	}
}

func TestMock_ChatErr(t *testing.T) {
	want := llm.Wrap("test", llm.ErrRateLimited)
	p := llm.NewMock(llm.MockConfig{ChatErr: want})
	_, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "x"}},
	})
	if !errors.Is(err, llm.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
}

func TestMock_ContextCancellation(t *testing.T) {
	p := llm.NewMock(llm.MockConfig{Delay: 200 * time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err := p.Chat(ctx, llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "x"}},
	})
	if err == nil {
		t.Fatal("expected context error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
}

func TestMock_HealthCheckCustomErr(t *testing.T) {
	want := errors.New("boom")
	p := llm.NewMock(llm.MockConfig{HealthErr: want})
	if err := p.HealthCheck(context.Background()); err != want {
		t.Fatalf("expected custom health err, got %v", err)
	}
}

// ---- Manager tests ----

func TestManager_DefaultProvider(t *testing.T) {
	m, err := llm.NewManager(llm.Config{
		DefaultProvider: "primary",
		Providers: []llm.ProviderConfig{
			{Name: "primary", Type: "mock", Enabled: true},
			{Name: "secondary", Type: "mock", Enabled: true},
		},
	}, zap.NewNop())
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if m.Default() != "primary" {
		t.Fatalf("expected default=primary, got %q", m.Default())
	}
	got := m.Providers()
	if len(got) != 2 || got[0] != "primary" || got[1] != "secondary" {
		t.Fatalf("unexpected providers order: %v", got)
	}
}

func TestManager_FallsBackOnTransient(t *testing.T) {
	// primary returns ErrRateLimited (transient); secondary succeeds.
	// Build fresh mocks and inject via the from-providers constructor
	// (config-based constructor uses MockConfig defaults which can't
	// be reconfigured per test).
	primary := llm.NewMock(llm.MockConfig{
		Name:    "primary",
		ChatErr: llm.Wrap("primary", llm.ErrRateLimited),
	})
	secondary := llm.NewMock(llm.MockConfig{Name: "secondary"})

	mgr, err := llm.NewManagerForTest([]llm.Provider{primary, secondary}, "primary", zap.NewNop())
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	resp, err := mgr.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("expected fallback success, got err: %v", err)
	}
	if resp.Provider != "secondary" {
		t.Fatalf("expected provider=secondary, got %q", resp.Provider)
	}
}

func TestManager_PermanentErrorNoFallback(t *testing.T) {
	primary := llm.NewMock(llm.MockConfig{
		Name:    "primary",
		ChatErr: llm.Wrap("primary", llm.ErrAuthFailed), // permanent
	})
	secondaryCalled := false
	secondary := &recordingMock{
		Provider: llm.NewMock(llm.MockConfig{Name: "secondary"}),
		onChat:   func() { secondaryCalled = true },
	}
	mgr, err := llm.NewManagerForTest([]llm.Provider{primary, secondary.Provider}, "primary", zap.NewNop())
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	_, err = mgr.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "x"}},
	})
	if !errors.Is(err, llm.ErrAuthFailed) {
		t.Fatalf("expected ErrAuthFailed, got %v", err)
	}
	if secondaryCalled {
		t.Fatal("secondary should not be called on permanent error")
	}
}

func TestManager_AllTransientsFail(t *testing.T) {
	p1 := llm.NewMock(llm.MockConfig{Name: "p1", ChatErr: llm.Wrap("p1", llm.ErrRateLimited)})
	p2 := llm.NewMock(llm.MockConfig{Name: "p2", ChatErr: llm.Wrap("p2", llm.ErrProviderUnavailable)})
	mgr, err := llm.NewManagerForTest([]llm.Provider{p1, p2}, "p1", zap.NewNop())
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	_, err = mgr.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "x"}},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, llm.ErrRateLimited) {
		t.Fatalf("expected wrapped ErrRateLimited (primary's error), got %v", err)
	}
}

func TestManager_NoEnabledProviders(t *testing.T) {
	_, err := llm.NewManager(llm.Config{}, zap.NewNop())
	if err == nil {
		t.Fatal("expected error when no providers")
	}
}

func TestManager_UnknownDefault(t *testing.T) {
	_, err := llm.NewManager(llm.Config{
		DefaultProvider: "ghost",
		Providers:       []llm.ProviderConfig{{Name: "real", Type: "mock", Enabled: true}},
	}, zap.NewNop())
	if err == nil {
		t.Fatal("expected error for unknown default")
	}
}

func TestManager_UnknownType(t *testing.T) {
	_, err := llm.NewManager(llm.Config{
		Providers: []llm.ProviderConfig{{Name: "x", Type: "not_a_real_type", Enabled: true}},
	}, zap.NewNop())
	if err == nil {
		t.Fatal("expected error for unknown type")
	}
}

func TestManager_HealthReport(t *testing.T) {
	ok := llm.NewMock(llm.MockConfig{Name: "ok"})
	bad := llm.NewMock(llm.MockConfig{Name: "bad", HealthErr: errors.New("down")})
	mgr, err := llm.NewManagerForTest([]llm.Provider{ok, bad}, "ok", zap.NewNop())
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	r := mgr.HealthReport(context.Background())
	if r.Default != "ok" {
		t.Fatalf("unexpected default: %q", r.Default)
	}
	if len(r.Providers) != 2 {
		t.Fatalf("expected 2 providers in report, got %d", len(r.Providers))
	}
	if !r.Providers[0].OK || r.Providers[1].OK || r.Providers[1].Err == "" {
		t.Fatalf("unexpected health states: %+v", r.Providers)
	}
}

// ---- Errors ----

func TestErrors_IsTransient(t *testing.T) {
	cases := []struct {
		err       error
		transient bool
	}{
		{llm.ErrProviderUnavailable, true},
		{llm.ErrRateLimited, true},
		{llm.ErrInvalidResponse, true},
		{llm.ErrAuthFailed, false},
		{llm.ErrBadRequest, false},
		{llm.ErrNoData, false},
		{llm.ErrUnknownProvider, false},
	}
	for _, c := range cases {
		if got := llm.IsTransient(c.err); got != c.transient {
			t.Errorf("IsTransient(%v) = %v, want %v", c.err, got, c.transient)
		}
	}
}

func TestErrors_IsRetryable(t *testing.T) {
	if !llm.IsRetryable(llm.ErrProviderUnavailable) {
		t.Error("ErrProviderUnavailable should be retryable")
	}
	if !llm.IsRetryable(llm.ErrRateLimited) {
		t.Error("ErrRateLimited should be retryable")
	}
	if llm.IsRetryable(llm.ErrBadRequest) {
		t.Error("ErrBadRequest should NOT be retryable")
	}
}

func TestErrors_Wrap(t *testing.T) {
	err := llm.Wrap("op", llm.ErrRateLimited)
	if !errors.Is(err, llm.ErrRateLimited) {
		t.Fatalf("Wrap should preserve errors.Is, got %v", err)
	}
	if !strings.Contains(err.Error(), "llm op") {
		t.Fatalf("expected op prefix, got %v", err)
	}
}

// ---- OpenAI-compatible HTTP tests ----

func TestOpenAICompatible_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("bad auth header: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "chatcmpl-test",
			"model": "gpt-test",
			"choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant", "content": "{\"score\": 80}"}}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`))
	}))
	defer srv.Close()

	p, err := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{
		Name:    "test",
		BaseURL: srv.URL,
		APIKey:  "test-key",
		Model:   "gpt-test",
		Timeout: 5,
	}, zap.NewNop())
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	resp, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "hi"}},
		JSONMode: true,
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp.Content != `{"score": 80}` {
		t.Fatalf("unexpected content: %q", resp.Content)
	}
	if resp.Usage.TotalTokens != 15 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
	if resp.RequestID != "chatcmpl-test" {
		t.Fatalf("unexpected request id: %q", resp.RequestID)
	}
}

func TestOpenAICompatible_AuthFailed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad key", http.StatusUnauthorized)
	}))
	defer srv.Close()
	p, _ := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{
		Name: "test", BaseURL: srv.URL, APIKey: "wrong", Model: "x",
	}, zap.NewNop())
	_, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "x"}},
	})
	if !errors.Is(err, llm.ErrAuthFailed) {
		t.Fatalf("expected ErrAuthFailed, got %v", err)
	}
}

func TestOpenAICompatible_RateLimited(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	p, _ := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{
		Name: "test", BaseURL: srv.URL, APIKey: "x", Model: "y",
	}, zap.NewNop())
	_, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "x"}},
	})
	if !errors.Is(err, llm.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
}

func TestOpenAICompatible_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	p, _ := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{
		Name: "test", BaseURL: srv.URL, APIKey: "x", Model: "y",
	}, zap.NewNop())
	_, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "x"}},
	})
	if !errors.Is(err, llm.ErrProviderUnavailable) {
		t.Fatalf("expected ErrProviderUnavailable, got %v", err)
	}
}

func TestOpenAICompatible_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{not json`))
	}))
	defer srv.Close()
	p, _ := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{
		Name: "test", BaseURL: srv.URL, APIKey: "x", Model: "y",
	}, zap.NewNop())
	_, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "x"}},
	})
	if !errors.Is(err, llm.ErrInvalidResponse) {
		t.Fatalf("expected ErrInvalidResponse, got %v", err)
	}
}

func TestOpenAICompatible_EmptyChoices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices": []}`))
	}))
	defer srv.Close()
	p, _ := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{
		Name: "test", BaseURL: srv.URL, APIKey: "x", Model: "y",
	}, zap.NewNop())
	_, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "x"}},
	})
	if !errors.Is(err, llm.ErrInvalidResponse) {
		t.Fatalf("expected ErrInvalidResponse, got %v", err)
	}
}

func TestOpenAICompatible_EmptyContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices": [{"message": {"role": "assistant", "content": ""}}]}`))
	}))
	defer srv.Close()
	p, _ := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{
		Name: "test", BaseURL: srv.URL, APIKey: "x", Model: "y",
	}, zap.NewNop())
	_, err := p.Chat(context.Background(), llm.ChatRequest{
		Messages: []llm.ChatMessage{{Role: llm.RoleUser, Content: "x"}},
	})
	if !errors.Is(err, llm.ErrNoData) {
		t.Fatalf("expected ErrNoData, got %v", err)
	}
}

func TestOpenAICompatible_RequiresBaseURL(t *testing.T) {
	if _, err := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{Name: "x"}, zap.NewNop()); err == nil {
		t.Fatal("expected error when BaseURL empty")
	}
	if _, err := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{Name: "", BaseURL: "http://x"}, zap.NewNop()); err == nil {
		t.Fatal("expected error when Name empty")
	}
}

func TestOpenAICompatible_HealthCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	p, _ := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{
		Name: "test", BaseURL: srv.URL, APIKey: "x", Model: "y",
	}, zap.NewNop())
	if err := p.HealthCheck(context.Background()); err != nil {
		t.Fatalf("expected healthy, got %v", err)
	}
}

func TestOpenAICompatible_HealthCheckAuthFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer srv.Close()
	p, _ := llm.NewOpenAICompatible(llm.OpenAICompatibleConfig{
		Name: "test", BaseURL: srv.URL, APIKey: "x", Model: "y",
	}, zap.NewNop())
	err := p.HealthCheck(context.Background())
	if !errors.Is(err, llm.ErrAuthFailed) {
		t.Fatalf("expected ErrAuthFailed, got %v", err)
	}
}