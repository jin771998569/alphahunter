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

// SlackConfig tunes the Slack incoming-webhook channel.
//
// WebhookURL is the Slack incoming-webhook URL
// (https://hooks.slack.com/services/...).
type SlackConfig struct {
	Name       string
	WebhookURL string
	Channel    string // optional override (#general, @user, etc.); "" = webhook default
	Username   string // bot display name; default "alphahunter"
	Timeout    time.Duration
}

// SlackChannel posts via a Slack incoming webhook (the simplest path;
// no OAuth / bot token dance).
//
// Request body:
//
//	{
//	  "username": "alphahunter",
//	  "channel": "#stock-alerts",     // optional
//	  "text": "<title>\n\n<body>"
//	}
//
// Slack renders text with its own markdown-like syntax (mrkdwn) —
// `*bold*`, `_italic_`, `~strike~`, `\`code\``, > blockquote. Our
// raw content passes through unchanged; operators who want fancier
// formatting can pre-format the Content before calling Send.
//
// Success: HTTP 200 + body "ok". Anything else → error.
type SlackChannel struct {
	cfg  SlackConfig
	http *http.Client
}

var _ Channel = (*SlackChannel)(nil)

// NewSlack builds the channel. WebhookURL required.
func NewSlack(cfg SlackConfig) (*SlackChannel, error) {
	if cfg.WebhookURL == "" {
		return nil, fmt.Errorf("notify slack: WebhookURL required")
	}
	if cfg.Name == "" {
		cfg.Name = "slack"
	}
	if cfg.Username == "" {
		cfg.Username = "alphahunter"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	return &SlackChannel{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}, nil
}

// Name returns the configured name.
func (c *SlackChannel) Name() string { return c.cfg.Name }

// Send POSTs to the Slack webhook.
func (c *SlackChannel) Send(ctx context.Context, msg Message) error {
	payload := map[string]string{
		"username": c.cfg.Username,
		"text":     msg.Title + "\n\n" + msg.Content,
	}
	if c.cfg.Channel != "" {
		payload["channel"] = c.cfg.Channel
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("notify slack: marshal: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify slack: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("notify slack: http: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("notify slack: status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if strings.TrimSpace(string(respBody)) != "ok" {
		return fmt.Errorf("notify slack: non-ok body: %s", strings.TrimSpace(string(respBody)))
	}
	return nil
}