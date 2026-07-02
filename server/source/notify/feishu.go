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

// FeishuConfig tunes the Feishu custom-robot webhook channel.
type FeishuConfig struct {
	Name       string
	WebhookURL string
	Timeout    time.Duration
}

// FeishuChannel posts interactive-card messages to Feishu custom robots.
//
// Feishu's modern webhook format (msg_type=interactive):
//
//	{
//	  "msg_type": "interactive",
//	  "card": {
//	    "header": {"title": {"tag": "plain_text", "content": "<title>"}},
//	    "elements": [
//	      {"tag": "markdown", "content": "<body>"}
//	    ]
//	  }
//	}
//
// Success: HTTP 200 + JSON {"StatusCode":0,"StatusMessage":"success"}.
// Extra: Feishu signs requests with a secret (HMAC-SHA256 + timestamp)
// when configured; that's a follow-up enhancement, not in MVP.
type FeishuChannel struct {
	cfg  FeishuConfig
	http *http.Client
}

var _ Channel = (*FeishuChannel)(nil)

// NewFeishu builds the channel. WebhookURL required.
func NewFeishu(cfg FeishuConfig) (*FeishuChannel, error) {
	if cfg.WebhookURL == "" {
		return nil, fmt.Errorf("notify feishu: WebhookURL required")
	}
	if cfg.Name == "" {
		cfg.Name = "feishu"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	return &FeishuChannel{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}, nil
}

// Name returns the configured name.
func (c *FeishuChannel) Name() string { return c.cfg.Name }

// Send POSTs the message to Feishu.
func (c *FeishuChannel) Send(ctx context.Context, msg Message) error {
	body, err := json.Marshal(map[string]any{
		"msg_type": "interactive",
		"card": map[string]any{
			"header": map[string]any{
				"title": map[string]string{
					"tag":     "plain_text",
					"content": msg.Title,
				},
			},
			"elements": []map[string]string{
				{"tag": "markdown", "content": msg.Content},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("notify feishu: marshal: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify feishu: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("notify feishu: http: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("notify feishu: status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed struct {
		StatusCode    int    `json:"StatusCode"`
		StatusMessage string `json:"StatusMessage"`
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil && parsed.StatusCode != 0 {
		return fmt.Errorf("notify feishu: StatusCode=%d StatusMessage=%s", parsed.StatusCode, parsed.StatusMessage)
	}
	return nil
}