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

// WeChatConfig tunes the WeCom custom-robot webhook channel.
//
// WebhookURL is the full robot URL (with the access-key suffix), e.g.
//   "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=xxx"
// Timeout is per-request; default 10s.
type WeChatConfig struct {
	Name       string        // defaults to "wechat"
	WebhookURL string        // required
	Timeout    time.Duration // default 10s
}

// WeChatChannel posts markdown messages to a WeCom custom robot.
//
// Request body (per WeCom docs):
//
//	{
//	  "msgtype": "markdown",
//	  "markdown": {"content": "<title>\n<body>"}
//	}
//
// Success criteria: HTTP 200 + JSON {"errcode":0,"errmsg":"ok"}.
// Anything else → ErrChannelUnreachable / ErrAuthFailed / etc. (we
// use plain fmt.Errorf for simplicity — no need to over-engineer).
type WeChatChannel struct {
	cfg  WeChatConfig
	http *http.Client
}

var _ Channel = (*WeChatChannel)(nil)

// NewWeChat builds the channel. WebhookURL required.
func NewWeChat(cfg WeChatConfig) (*WeChatChannel, error) {
	if cfg.WebhookURL == "" {
		return nil, fmt.Errorf("notify wechat: WebhookURL required")
	}
	if cfg.Name == "" {
		cfg.Name = "wechat"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	return &WeChatChannel{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}, nil
}

// Name returns the configured name.
func (c *WeChatChannel) Name() string { return c.cfg.Name }

// Send POSTs a markdown message to WeCom.
func (c *WeChatChannel) Send(ctx context.Context, msg Message) error {
	body, err := json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"content": msg.Title + "\n\n" + msg.Content,
		},
	})
	if err != nil {
		return fmt.Errorf("notify wechat: marshal: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify wechat: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("notify wechat: http: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("notify wechat: status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	// Even on HTTP 200, WeCom may return errcode != 0. Check.
	var parsed struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil && parsed.ErrCode != 0 {
		return fmt.Errorf("notify wechat: errcode=%d errmsg=%s", parsed.ErrCode, parsed.ErrMsg)
	}
	return nil
}