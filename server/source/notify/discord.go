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

// DiscordConfig tunes the Discord webhook channel.
//
// WebhookURL is the full Discord webhook URL (looks like
// https://discord.com/api/webhooks/<id>/<token>).
type DiscordConfig struct {
	Name       string
	WebhookURL string
	Username   string // override bot username; defaults to "alphahunter"
	Timeout    time.Duration
}

// DiscordChannel posts via a Discord webhook (no bot user required).
//
// Request body:
//
//	{
//	  "username": "alphahunter",
//	  "content": "<title>\n\n<body>"
//	}
//
// Discord supports markdown natively (limited subset — no tables),
// so we just send plain content. If you need embeds, extend with
// {"embeds": [{"title":..., "description":..., "color":...}]}.
//
// Success: HTTP 204 No Content (or 200 with body). Discord doesn't
// return structured JSON on success, so we just check status.
type DiscordChannel struct {
	cfg  DiscordConfig
	http *http.Client
}

var _ Channel = (*DiscordChannel)(nil)

// NewDiscord builds the channel. WebhookURL required.
func NewDiscord(cfg DiscordConfig) (*DiscordChannel, error) {
	if cfg.WebhookURL == "" {
		return nil, fmt.Errorf("notify discord: WebhookURL required")
	}
	if cfg.Name == "" {
		cfg.Name = "discord"
	}
	if cfg.Username == "" {
		cfg.Username = "alphahunter"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	return &DiscordChannel{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}, nil
}

// Name returns the configured name.
func (c *DiscordChannel) Name() string { return c.cfg.Name }

// Send POSTs to the Discord webhook.
func (c *DiscordChannel) Send(ctx context.Context, msg Message) error {
	body, err := json.Marshal(map[string]string{
		"username": c.cfg.Username,
		"content":  msg.Title + "\n\n" + msg.Content,
	})
	if err != nil {
		return fmt.Errorf("notify discord: marshal: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify discord: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("notify discord: http: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("notify discord: status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}