package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// TelegramConfig tunes the Telegram bot channel.
//
// BotToken is the bot token from @BotFather.
// ChatID is the numeric chat id (channel / group / user).
// APIBase defaults to "https://api.telegram.org" (override for
// self-hosted bot API servers).
type TelegramConfig struct {
	Name     string
	BotToken string
	ChatID   string
	APIBase  string
	Timeout  time.Duration
}

// TelegramChannel posts messages via the official Telegram Bot API.
//
// Request (sendMessage):
//
//	POST {api_base}/bot{token}/sendMessage
//	{
//	  "chat_id": "...",
//	  "text": "...",     // markdown
//	  "parse_mode": "MarkdownV2"
//	}
//
// We deliberately avoid MarkdownV2's heavy escaping (which breaks on
// common punctuation); instead we send parse_mode="" and let Telegram
// render the text as-is. Users who want fancy markdown can wrap their
// content in <pre> / <code> tags before passing.
//
// Success: HTTP 200 + JSON {"ok":true}. Anything else → error.
type TelegramChannel struct {
	cfg  TelegramConfig
	http *http.Client
}

var _ Channel = (*TelegramChannel)(nil)

// NewTelegram builds the channel. BotToken + ChatID required.
func NewTelegram(cfg TelegramConfig) (*TelegramChannel, error) {
	if cfg.BotToken == "" {
		return nil, fmt.Errorf("notify telegram: BotToken required")
	}
	if cfg.ChatID == "" {
		return nil, fmt.Errorf("notify telegram: ChatID required")
	}
	if cfg.Name == "" {
		cfg.Name = "telegram"
	}
	if cfg.APIBase == "" {
		cfg.APIBase = "https://api.telegram.org"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	cfg.APIBase = strings.TrimRight(cfg.APIBase, "/")
	return &TelegramChannel{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}, nil
}

// Name returns the configured name.
func (c *TelegramChannel) Name() string { return c.cfg.Name }

// Send POSTs the message to Telegram.
func (c *TelegramChannel) Send(ctx context.Context, msg Message) error {
	body, err := json.Marshal(map[string]string{
		"chat_id": c.cfg.ChatID,
		"text":    msg.Title + "\n\n" + msg.Content,
	})
	if err != nil {
		return fmt.Errorf("notify telegram: marshal: %w", err)
	}
	url := fmt.Sprintf("%s/bot%s/sendMessage", c.cfg.APIBase, c.cfg.BotToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify telegram: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("notify telegram: http: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("notify telegram: status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil && !parsed.OK {
		return fmt.Errorf("notify telegram: ok=false description=%s", parsed.Description)
	}
	return nil
}