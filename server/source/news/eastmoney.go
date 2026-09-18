package news

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// EastMoneyConfig tunes the eastmoney HTTP fetcher.
//
// SearchHost is the eastmoney web-search endpoint host (no trailing
// slash). Path is appended verbatim — change it if eastmoney routes
// search elsewhere. The default path is the one observed in
// production for stock-keyword search.
type EastMoneyConfig struct {
	Name       string        // defaults to "eastmoney"
	SearchHost string        // defaults to "https://search-api-web.eastmoney.com"
	SearchPath string        // defaults to "/search/jsonp"
	UserAgent  string        // browser-like UA
	Timeout    time.Duration // total per-request; default 15s
}

// DefaultEastMoneyConfig returns the production-shaped defaults.
func DefaultEastMoneyConfig() EastMoneyConfig {
	return EastMoneyConfig{
		Name:       "eastmoney",
		SearchHost: "https://search-api-web.eastmoney.com",
		SearchPath: "/search/jsonp",
		UserAgent:  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
		Timeout:    15 * time.Second,
	}
}

// EastMoneyProvider fetches stock-keyword news via eastmoney's web
// search API. The API returns JSONP (callback-wrapped JSON); we strip
// the wrapper and unmarshal.
//
// Schema is documented only by observed traffic — fragile to upstream
// changes, hence the strict error path. Empty result is NOT an error.
type EastMoneyProvider struct {
	cfg  EastMoneyConfig
	http *http.Client
}

var _ Provider = (*EastMoneyProvider)(nil)

// NewEastMoney builds the provider. Applies defaults for empty fields.
func NewEastMoney(cfg EastMoneyConfig) *EastMoneyProvider {
	def := DefaultEastMoneyConfig()
	if cfg.Name == "" {
		cfg.Name = def.Name
	}
	if cfg.SearchHost == "" {
		cfg.SearchHost = def.SearchHost
	}
	if cfg.SearchPath == "" {
		cfg.SearchPath = def.SearchPath
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = def.UserAgent
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = def.Timeout
	}
	cfg.SearchHost = strings.TrimRight(cfg.SearchHost, "/")
	return &EastMoneyProvider{
		cfg: cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// Name returns the configured provider name.
func (p *EastMoneyProvider) Name() string { return p.cfg.Name }

// HealthCheck hits a tiny query (limit=1). 200 OK + parseable response
// → healthy. Network / parse failures are returned (transient).
func (p *EastMoneyProvider) HealthCheck(ctx context.Context) error {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := p.search(probeCtx, "600519", time.Time{}, 1)
	return err
}

// Fetch returns up to `limit` news items for tsCode published at/after `since`.
//
// Eastmoney doesn't filter by date server-side, so we fetch a slightly
// larger page and filter client-side. For now: just request limit
// items and trust the upstream to give us recent ones first.
func (p *EastMoneyProvider) Fetch(ctx context.Context, tsCode string, since time.Time, limit int) ([]News, error) {
	if limit <= 0 {
		limit = 20
	}
	raw, err := p.search(ctx, tsCode, since, limit)
	if err != nil {
		return nil, err
	}
	out := make([]News, 0, len(raw))
	for _, r := range raw {
		out = append(out, News{
			// G24.8: 请求里声明了 preTag/postTag=<em>，命中关键词会被
			// 高亮标签包住，原样入库后每条标题都带着 <em> 垃圾。
			Title:   stripEm(r.Title),
			URL:     r.URL,
			Source:  p.cfg.Name,
			PubTime: parsePubTime(r.Date),
			Summary: stripEm(r.Content),
		})
	}
	return out, nil
}

// stripEm removes the <em> / </em> highlight wrappers the search API
// puts around keyword hits (see the preTag/postTag request params).
func stripEm(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "<em>", ""), "</em>", "")
}

// ---- internal: HTTP + JSONP strip ----

type rawNewsItem struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
	// G24.5: 真实字段名是 date（"2026-09-17 16:34:35"，北京时间，
	// 非 RFC3339），此前写的 showTime 从不存在 → PubTime 恒为零值
	// → since 过滤把所有文章丢光，news_sync 永远 success/0 行。
	Date string `json:"date"`
}

// parsePubTime parses the eastmoney date string. Zero time on
// malformed input — callers apply the since-filter afterwards, so a
// zero would be dropped; that's acceptable for garbage rows.
func parsePubTime(date string) time.Time {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil || shanghai == nil {
		shanghai = time.Local
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, perr := time.ParseInLocation(layout, date, shanghai); perr == nil {
			return t
		}
	}
	return time.Time{}
}

type rawSearchResponse struct {
	Result struct {
		CMS []rawNewsItem `json:"cmsArticleWebOld"`
	} `json:"result"`
}

func (p *EastMoneyProvider) search(ctx context.Context, tsCode string, since time.Time, limit int) ([]rawNewsItem, error) {
	// Eastmoney expects a JSONP callback name; we use a unique one
	// and strip it on the way back. Empty callback is rejected.
	param := map[string]any{
		"uid":          "",
		"keyword":      tsCode,
		"type":         []string{"cmsArticleWebOld"},
		"client":       "web",
		"clientType":   "web",
		"clientVersion": "curr",
		"param": map[string]any{
			"cmsArticleWebOld": map[string]any{
				"searchScope": "default",
				"sort":        "default",
				"pageIndex":   1,
				"pageSize":    limit,
				"preTag":      "<em>",
				"postTag":     "</em>",
			},
		},
	}
	paramJSON, err := json.Marshal(param)
	if err != nil {
		return nil, fmt.Errorf("news eastmoney: marshal param: %w", err)
	}
	url := fmt.Sprintf("%s%s?cb=jQuery&param=%s",
		p.cfg.SearchHost, p.cfg.SearchPath, urlQueryEscape(string(paramJSON)))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("news eastmoney: new request: %w", err)
	}
	req.Header.Set("User-Agent", p.cfg.UserAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Referer", "https://so.eastmoney.com/")

	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("news eastmoney: http: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("news eastmoney: status %d: %s", resp.StatusCode, string(body))
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("news eastmoney: read body: %w", err)
	}
	// Strip JSONP wrapper "jQuery(...)" or similar.
	bodyStr := strings.TrimSpace(string(body))
	if idx := strings.Index(bodyStr, "("); idx > 0 && strings.HasSuffix(bodyStr, ")") {
		bodyStr = bodyStr[idx+1 : len(bodyStr)-1]
	}
	var parsed rawSearchResponse
	if err := json.Unmarshal([]byte(bodyStr), &parsed); err != nil {
		return nil, fmt.Errorf("news eastmoney: decode: %w", err)
	}
	// Apply since-filter client-side.
	out := make([]rawNewsItem, 0, len(parsed.Result.CMS))
	for _, n := range parsed.Result.CMS {
		if !since.IsZero() && parsePubTime(n.Date).Before(since) {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

// urlQueryEscape uses net/url's QueryEscape but is inlined here so we
// don't pull another import in this file (kept lean).
func urlQueryEscape(s string) string {
	const hex = "0123456789ABCDEF"
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9',
			c == '-' || c == '_' || c == '.' || c == '~':
			out = append(out, c)
		default:
			out = append(out, '%', hex[c>>4], hex[c&0xF])
		}
	}
	return string(out)
}