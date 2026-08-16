package tencent

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	"alphahunter/source"
)

const (
	defaultQuoteBaseURL = "https://qt.gtimg.cn"
	defaultKlineBaseURL = "https://web.ifzq.gtimg.cn"
)

// ClientConfig tunes the Tencent public-market HTTP client.
type ClientConfig struct {
	QuoteBaseURL string
	KlineBaseURL string
	Timeout      time.Duration
	UserAgent    string
}

// DefaultClientConfig returns conservative production defaults.
func DefaultClientConfig() ClientConfig {
	return ClientConfig{
		QuoteBaseURL: defaultQuoteBaseURL,
		KlineBaseURL: defaultKlineBaseURL,
		Timeout:      15 * time.Second,
		UserAgent:    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
	}
}

// Client is a small, concurrency-safe wrapper around Tencent endpoints.
type Client struct {
	http         *http.Client
	quoteBaseURL string
	klineBaseURL string
	userAgent    string
	log          *zap.Logger
}

// NewClient builds a reusable Tencent client.
func NewClient(cfg ClientConfig, log *zap.Logger) *Client {
	defaults := DefaultClientConfig()
	if strings.TrimSpace(cfg.QuoteBaseURL) == "" {
		cfg.QuoteBaseURL = defaults.QuoteBaseURL
	}
	if strings.TrimSpace(cfg.KlineBaseURL) == "" {
		cfg.KlineBaseURL = defaults.KlineBaseURL
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaults.Timeout
	}
	if strings.TrimSpace(cfg.UserAgent) == "" {
		cfg.UserAgent = defaults.UserAgent
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &Client{
		http:         &http.Client{Timeout: cfg.Timeout},
		quoteBaseURL: strings.TrimRight(cfg.QuoteBaseURL, "/"),
		klineBaseURL: strings.TrimRight(cfg.KlineBaseURL, "/"),
		userAgent:    cfg.UserAgent,
		log:          log,
	}
}

func (c *Client) getQuote(ctx context.Context, path string) ([]byte, error) {
	return c.get(ctx, c.quoteBaseURL, path)
}

func (c *Client) getKline(ctx context.Context, path string) ([]byte, error) {
	return c.get(ctx, c.klineBaseURL, path)
}

func (c *Client) get(ctx context.Context, baseURL, path string) ([]byte, error) {
	return source.RetryNamed(ctx, source.DefaultRetryPolicy, "tencent", "HTTP", func(ctx context.Context) ([]byte, error) {
		return c.getOnce(ctx, baseURL, path)
	})
}

func (c *Client) getOnce(ctx context.Context, baseURL, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
	if err != nil {
		return nil, source.Wrap("tencent:new-request", source.ErrBadRequest)
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json,text/plain,*/*")
	req.Header.Set("Referer", "https://finance.qq.com/")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, source.Wrap("tencent:http", source.ErrSourceUnavailable)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, source.Wrap("tencent:rate-limited", source.ErrRateLimited)
	case resp.StatusCode >= http.StatusInternalServerError:
		return nil, source.Wrap(fmt.Sprintf("tencent:status-%d", resp.StatusCode), source.ErrSourceUnavailable)
	case resp.StatusCode >= http.StatusBadRequest:
		return nil, source.Wrap(fmt.Sprintf("tencent:status-%d", resp.StatusCode), source.ErrBadRequest)
	case resp.StatusCode != http.StatusOK:
		return nil, source.Wrap(fmt.Sprintf("tencent:status-%d", resp.StatusCode), source.ErrInvalidResponse)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, source.Wrap("tencent:read-body", source.ErrSourceUnavailable)
	}
	if len(body) == 0 {
		return nil, source.Wrap("tencent:empty-body", source.ErrSourceUnavailable)
	}
	return body, nil
}
