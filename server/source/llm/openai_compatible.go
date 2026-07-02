package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"
)

// OpenAICompatibleConfig tunes OpenAICompatibleProvider. Mirrors the
// OpenAI Chat Completions API; works with OpenAI / Anspire / DeepSeek /
// 通义千问 / Ollama (when served behind an OpenAI shim) / etc.
type OpenAICompatibleConfig struct {
	// Name is what Name() returns. Required (becomes the registry key).
	Name string

	// BaseURL is the API root WITHOUT trailing slash. Examples:
	//   "https://api.openai.com/v1"
	//   "https://api.anspire.cn/v1"
	//   "https://api.deepseek.com/v1"
	//   "http://localhost:11434/v1"  (Ollama with OpenAI shim)
	BaseURL string

	// APIKey is the bearer token sent in Authorization header.
	// May be empty for local Ollama.
	APIKey string

	// Model is the default model name (per-request Model overrides).
	// Examples: "gpt-4o-mini", "deepseek-chat", "qwen-plus".
	Model string

	// Timeout in seconds for a single Chat call. Default 60.
	Timeout int
}

// OpenAICompatibleProvider implements Provider against the OpenAI
// Chat Completions HTTP API. Only POST /chat/completions is used.
//
// Why roll our own (vs github.com/sashabaranov/go-openai):
//   - The existing source/akshare uses net/http directly. Consistency.
//   - We need control over error mapping (the library's errors don't
//     always satisfy errors.Is against our typed sentinels).
//   - Dependency surface stays minimal — go.mod stays small.
//
// Coverage in G10.0:
//   - Chat (POST /chat/completions, Bearer auth, response_format=json_object)
//   - HealthCheck (GET /models; cheap HEAD-like probe)
//   - 4xx → typed errors (401/403 → ErrAuthFailed, 429 → ErrRateLimited,
//     other 4xx → ErrBadRequest)
//   - 5xx / network → ErrProviderUnavailable
//   - JSON parse failure → ErrInvalidResponse
//
// Deferred:
//   - Streaming (SSE) — out of scope for decision-dashboard use case
//   - Tool / function calling — separate interface when needed
//   - Retry / circuit breaker — Manager-level concern when we add it
type OpenAICompatibleProvider struct {
	cfg OpenAICompatibleConfig
	http *http.Client
	log  *zap.Logger
}

var _ Provider = (*OpenAICompatibleProvider)(nil)

// NewOpenAICompatible builds the provider. Name and BaseURL are
// required; an empty APIKey is allowed (Ollama local). Timeout ≤ 0
// defaults to 60 seconds.
func NewOpenAICompatible(cfg OpenAICompatibleConfig, log *zap.Logger) (*OpenAICompatibleProvider, error) {
	if cfg.Name == "" {
		return nil, fmt.Errorf("openai_compatible: Name is required")
	}
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("openai_compatible: BaseURL is required")
	}
	// Strip trailing slash so URL composition is predictable.
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &OpenAICompatibleProvider{
		cfg: cfg,
		http: &http.Client{
			Timeout: time.Duration(cfg.Timeout) * time.Second,
		},
		log: log,
	}, nil
}

// Name returns the configured name.
func (p *OpenAICompatibleProvider) Name() string { return p.cfg.Name }

// HealthCheck does GET {base}/models with a short sub-context. Cheap;
// we don't care about the body, just status.
//
// On any 2xx → nil. 401/403 → ErrAuthFailed. 429 → ErrRateLimited.
// Other 4xx → ErrBadRequest. 5xx / network → ErrProviderUnavailable.
func (p *OpenAICompatibleProvider) HealthCheck(ctx context.Context) error {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, p.cfg.BaseURL+"/models", nil)
	if err != nil {
		return Wrap("health-newreq", ErrProviderUnavailable)
	}
	p.setAuth(req)
	resp, err := p.http.Do(req)
	if err != nil {
		return Wrap("health-http", ErrProviderUnavailable)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return mapStatusToErr("health", resp.StatusCode)
}

// Chat POSTs /chat/completions and parses the first choice.
//
// Request body shape:
//
//	{
//	  "model": "...",
//	  "messages": [{"role": "...", "content": "..."}],
//	  "temperature": 0.7,
//	  "max_tokens": 2048,
//	  "response_format": {"type": "json_object"}  // only if req.JSONMode
//	}
//
// On 200 OK, response.choices[0].message.content is returned. On
// non-2xx, the typed sentinels (ErrAuthFailed / ErrRateLimited / etc.)
// are returned so Manager's fallback chain can react.
func (p *OpenAICompatibleProvider) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	body, err := p.buildRequestBody(req)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		p.cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, Wrap("chat-newreq", ErrProviderUnavailable)
	}
	p.setAuth(httpReq)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := p.http.Do(httpReq)
	if err != nil {
		// Network errors — context cancellation or transport-level
		// failure. Treat as transient.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, Wrap("chat-http", ErrProviderUnavailable)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Read up to 1KB of body for logging context, then discard.
		preview := make([]byte, 1024)
		n, _ := io.ReadFull(resp.Body, preview)
		p.log.Warn("openai_compatible non-2xx",
			zap.String("provider", p.cfg.Name),
			zap.Int("status", resp.StatusCode),
			zap.ByteString("preview", preview[:n]),
		)
		return nil, mapStatusToErr("chat", resp.StatusCode)
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, Wrap("chat-readbody", ErrProviderUnavailable)
	}

	var parsed openAIChatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, Wrap("chat-decode", ErrInvalidResponse)
	}
	if len(parsed.Choices) == 0 {
		return nil, Wrap("chat-empty-choices", ErrInvalidResponse)
	}
	content := parsed.Choices[0].Message.Content
	if content == "" {
		return nil, Wrap("chat-empty-content", ErrNoData)
	}

	out := &ChatResponse{
		Content:   content,
		Model:     parsed.Model,
		Provider:  p.cfg.Name,
		RequestID: parsed.ID,
		Usage: Usage{
			PromptTokens:     parsed.Usage.PromptTokens,
			CompletionTokens: parsed.Usage.CompletionTokens,
			TotalTokens:      parsed.Usage.TotalTokens,
		},
	}
	if out.Model == "" {
		out.Model = p.cfg.Model
	}
	return out, nil
}

// ---- request body ----

func (p *OpenAICompatibleProvider) buildRequestBody(req ChatRequest) ([]byte, error) {
	model := req.Model
	if model == "" {
		model = p.cfg.Model
	}
	if model == "" {
		return nil, Wrap("chat-build", ErrBadRequest)
	}

	// Map our ChatRequest → OpenAI wire format. We can't just json.Marshal
	// ChatRequest directly because we want to:
	//   - Drop zero-value optional fields (omitempty in ChatRequest handles this)
	//   - Add response_format only when JSONMode is set (omitempty-equivalent inline)
	wire := struct {
		Model          string        `json:"model"`
		Messages       []ChatMessage `json:"messages"`
		Temperature    *float64      `json:"temperature,omitempty"`
		MaxTokens      int           `json:"max_tokens,omitempty"`
		ResponseFormat  *struct {
			Type string `json:"type"`
		} `json:"response_format,omitempty"`
	}{
		Model:       model,
		Messages:    req.Messages,
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
	}
	if req.JSONMode {
		wire.ResponseFormat = &struct {
			Type string `json:"type"`
		}{Type: "json_object"}
	}

	body, err := json.Marshal(wire)
	if err != nil {
		return nil, Wrap("chat-marshal", ErrInvalidResponse)
	}
	return body, nil
}

func (p *OpenAICompatibleProvider) setAuth(req *http.Request) {
	if p.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}
}

// ---- response shape ----

type openAIChatResponse struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index        int    `json:"index"`
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

// ---- status → typed error mapping ----

// mapStatusToErr converts an HTTP status into one of the package's
// typed errors. Kept centralized so Chat + HealthCheck stay aligned.
func mapStatusToErr(op string, status int) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return Wrap(op, ErrAuthFailed)
	case status == http.StatusTooManyRequests:
		return Wrap(op, ErrRateLimited)
	case status >= 500:
		return Wrap(op, ErrProviderUnavailable)
	case status >= 400:
		return Wrap(op, ErrBadRequest)
	}
	return nil
}