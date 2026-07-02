// Package llm defines the LLM-provider abstraction for alphahunter.
//
// A Provider is anything that can serve chat completions for the AI
// decision dashboard (Phase G10.x): a real HTTP backend (OpenAI /
// Anspire / DeepSeek / Ollama — all share the OpenAI-compatible
// /chat/completions schema), or a deterministic mock for tests.
//
// Higher layers (service/, jobs/, api/) depend on the Manager (and
// indirectly on the Provider interface), never on a concrete provider
// — that lets us swap models without touching business logic.
//
// Coverage in G10.0:
//   - Provider  — Name / HealthCheck / Chat
//   - Manager   — registry + default + fallback chain (analogous to source.Manager)
//   - Mock      — deterministic echo provider for tests + dev when no API key set
//   - OpenAI-compatible — real HTTP client (POST /chat/completions,
//     Bearer auth, response_format=json_object for JSON mode)
//
// Coverage deferred to later phases:
//   - Per-provider retry policy / circuit breaker
//   - Streaming responses (Provider.Chat returns the full body)
//   - Tool/function calling
//   - Embeddings (a separate interface; out of scope here)
package llm

import (
	"context"
	"time"
)

// Role is the speaker in a chat message. OpenAI-compatible APIs accept
// "system" / "user" / "assistant" verbatim; some clones also accept
// "tool" but we don't model that yet.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// ChatMessage is one turn in a multi-turn conversation.
//
// Kept deliberately small — just role + content. Tool calls, function
// arguments, image attachments, etc. are deferred to later phases.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest is the unified input to Provider.Chat.
//
// Model / Temperature / MaxTokens are optional; the provider falls
// back to its own defaults when zero.
//
// JSONMode is a hint that the caller wants a JSON object back. OpenAI
// and Anspire honor it via `response_format: {"type": "json_object"}`;
// providers that don't support it should ignore the hint (the
// downstream parser still does its best with whatever comes back).
type ChatRequest struct {
	Model       string    `json:"model,omitempty"`
	Messages    []Message `json:"messages"`
	Temperature *float64  `json:"temperature,omitempty"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	JSONMode    bool      `json:"json_mode,omitempty"`
}

// Message is an alias to keep the import block symmetric with how the
// type is referenced in tests and helpers. (Could be ChatMessage
// directly; alias avoids any future split between request/response
// shapes.)
type Message = ChatMessage

// Usage tracks token consumption for billing / observability. Most
// OpenAI-compatible APIs populate this; some cheap clones return zeros.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ChatResponse is the unified output of Provider.Chat.
//
// Content is the assistant message verbatim — callers parse JSON out
// of it themselves when JSONMode is set. Provider / Model are echoed
// back so logs / DB rows can attribute which backend served the call
// (matters when Manager walks a fallback chain).
//
// Latency is set by the Manager (after Provider.Chat returns), not by
// the provider, so retry / fallback cost is included.
type ChatResponse struct {
	Content   string        `json:"content"`
	Usage     Usage         `json:"usage"`
	Model     string        `json:"model"`
	Provider  string        `json:"provider"`
	Latency   time.Duration `json:"-"`
	RequestID string        `json:"request_id,omitempty"`
}

// Provider is the contract every LLM backend must satisfy.
//
// Chat is the only required method for now. All other LLM concerns
// (embeddings, vision, audio, tool calls) live behind their own
// interfaces when we need them.
//
// HealthCheck should be cheap — a no-op or a quick HEAD against the
// API root. Do NOT issue a real completion for a health check.
type Provider interface {
	// Name returns a short identifier (e.g. "mock", "openai_compatible").
	Name() string

	// HealthCheck pings the upstream and returns nil if reachable.
	// Cheap; should not perform any heavy inference.
	HealthCheck(ctx context.Context) error

	// Chat sends req to the model and returns the assistant reply.
	// Implementations must respect ctx cancellation / timeout.
	// Errors should be wrapped with the typed sentinels in this
	// package (ErrProviderUnavailable, ErrRateLimited, etc.) so
	// the Manager's fallback chain can react.
	Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error)
}

// ---- compile-time hints (no real providers here; checked in impl files) ----

// _ keeps context imported even if Provider doesn't use it directly —
// impls will.
var _ = context.Background