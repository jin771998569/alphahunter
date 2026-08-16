// Package akshare is the Go-native implementation of the Source
// interface for eastmoney / sina / cls HTTP endpoints that the Python
// akshare SDK wraps. We don't depend on akshare Python — we reimplement
// the HTTP calls directly so the alphahunter server stays pure Go.
//
// Coverage in G2.2:
//   - FetchStockList — full A-share catalog via push2.clist
//   - All other Fetch* methods return source.ErrNotImplemented (G2.3+)
//
// Endpoints used (no official docs; reference is akshare's own
// requests + reverse-engineered from network captures):
//
//	stock list: https://82.push2.eastmoney.com/api/qt/clist/get
//	indices list, kline, quote: implemented in later phases
package akshare

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"

	"alphahunter/source"
)

// DefaultBaseURLs lists eastmoney push2 hosts we rotate through.
// Multiple hosts because some are geo-blocked at certain times;
// rotating gives simple fault-tolerance without retry complexity.
var DefaultBaseURLs = []string{
	"https://82.push2.eastmoney.com",
	"https://push2.eastmoney.com",
	"https://84.push2.eastmoney.com",
}

// DefaultHistoryBaseURLs is separate because Eastmoney serves K-line
// history from push2his; the normal push2 hosts may accept the path but
// close the connection without a response.
var DefaultHistoryBaseURLs = []string{
	"https://push2his.eastmoney.com",
}

// ClientConfig tunes the HTTP client.
type ClientConfig struct {
	Timeout   time.Duration // total per-request timeout
	UserAgent string        // sent on every request
}

func DefaultClientConfig() ClientConfig {
	return ClientConfig{
		Timeout:   15 * time.Second,
		UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
	}
}

// Client is a thin HTTP wrapper around eastmoney's push2 endpoints.
//
// Implements host-rotation for fault tolerance and maps HTTP status
// codes to the typed errors in alphahunter/source so the Manager's
// fallback chain can react.
type Client struct {
	http         *http.Client
	bases        []string
	historyBases []string
	ua           string
	log          *zap.Logger
}

// NewClient builds a Client. log may be nil (noop).
func NewClient(cfg ClientConfig, log *zap.Logger) *Client {
	if log == nil {
		log = zap.NewNop()
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 15 * time.Second
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = DefaultClientConfig().UserAgent
	}
	return &Client{
		http:         &http.Client{Timeout: cfg.Timeout},
		bases:        DefaultBaseURLs,
		historyBases: DefaultHistoryBaseURLs,
		ua:           cfg.UserAgent,
		log:          log,
	}
}

// Get issues GET path (relative to one of the base URLs), trying each
// base in order until one succeeds. Returns the response body.
//
// Errors:
//   - source.ErrSourceUnavailable on network failure / 5xx
//   - source.ErrRateLimited on HTTP 429
//   - source.ErrInvalidResponse on non-200 / 4xx other than 429
func (c *Client) Get(ctx context.Context, path string) ([]byte, error) {
	return c.getFromBases(ctx, c.bases, path)
}

// GetURL issues a GET against an absolute URL, bypassing the base
// rotation. Used by endpoints that don't share the eastmoney push2
// host pool (G17.1: datacenter / 龙虎榜; future: tushare-style REST
// APIs that own their base URL). Same error semantics as Get.
func (c *Client) GetURL(ctx context.Context, fullURL string) ([]byte, error) {
	return source.RetryNamed(ctx, source.DefaultRetryPolicy, "akshare", "GetURL", func(ctx context.Context) ([]byte, error) {
		return c.attempt(ctx, fullURL)
	})
}

// GetHistory issues a GET against Eastmoney's dedicated push2his
// hosts. Keeping this separate prevents history paths from being sent
// to the catalog/quote host rotation.
func (c *Client) GetHistory(ctx context.Context, path string) ([]byte, error) {
	return c.getFromBases(ctx, c.historyBases, path)
}

func (c *Client) getFromBases(ctx context.Context, bases []string, path string) ([]byte, error) {
	var lastErr error
	for i, base := range bases {
		url := base + path
		body, err := source.RetryNamed(ctx, source.DefaultRetryPolicy, "akshare", "Get", func(ctx context.Context) ([]byte, error) {
			return c.attempt(ctx, url)
		})
		if err == nil {
			return body, nil
		}
		lastErr = err
		c.log.Debug("eastmoney base failed",
			zap.String("base", base),
			zap.Int("idx", i),
			zap.Error(err),
		)
		// Don't try further bases on permanent errors.
		if !source.IsTransient(err) {
			return nil, err
		}
	}
	if lastErr == nil {
		return nil, source.Wrap("no-base-urls", source.ErrSourceUnavailable)
	}
	return nil, lastErr
}

func (c *Client) attempt(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, source.Wrap("new-request", source.ErrSourceUnavailable)
	}
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Accept", "application/json,text/plain,*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Referer", "https://quote.eastmoney.com/")

	resp, err := c.http.Do(req)
	if err != nil {
		// network errors — usually transient
		return nil, source.Wrap("http", source.ErrSourceUnavailable)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, source.Wrap("rate-limited", source.ErrRateLimited)
	case resp.StatusCode >= 500:
		return nil, source.Wrap(fmt.Sprintf("status-%d", resp.StatusCode), source.ErrSourceUnavailable)
	case resp.StatusCode >= 400:
		// 4xx (other than 429 above): wrong URL / bad params. Another
		// source won't fix it — permanent.
		return nil, source.Wrap(fmt.Sprintf("status-%d", resp.StatusCode), source.ErrBadRequest)
	case resp.StatusCode != http.StatusOK:
		return nil, source.Wrap(fmt.Sprintf("status-%d", resp.StatusCode), source.ErrInvalidResponse)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, source.Wrap("read-body", source.ErrSourceUnavailable)
	}
	if len(body) == 0 {
		// Empty body from a normally-populated endpoint is suspicious —
		// treat as transient (fallback source might have data).
		return nil, source.Wrap("empty-body", source.ErrSourceUnavailable)
	}
	return body, nil
}

// jsonDecode is a thin wrapper around encoding/json that returns
// source.ErrInvalidResponse on failure (since "got bytes but they
// don't parse" usually means upstream changed schema).
func jsonDecode(data []byte, v any) error {
	if err := json.Unmarshal(data, v); err != nil {
		return source.Wrap("decode", source.ErrInvalidResponse)
	}
	return nil
}
