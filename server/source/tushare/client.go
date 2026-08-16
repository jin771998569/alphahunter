// Package tushare implements the alphahunter/source.Source interface
// against tushare.pro's REST API (paid).
//
// Scope in G2.3:
//   - FetchFinancialBalance / Cashflow / Income / Indicator — full
//     implementations using tushare's balancesheet / cashflow /
//     income / fina_indicator endpoints.
//   - Everything else returns source.ErrNotImplemented (akshare is the
//     primary source for market data; tushare fills the financial gap).
//
// Tushare request shape:
//
//	POST http://api.tushare.pro
//	{ "api_name": "balancesheet", "token": "...", "params": {...}, "fields": "..." }
//
// Tushare response shape:
//
//	{ "code": 0, "msg": null,
//	  "data": { "fields": [...], "items": [[...], ...] } }
package tushare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"

	"alphahunter/source"
)

// DefaultBaseURL is tushare's REST endpoint.
const DefaultBaseURL = "http://api.tushare.pro"

// ClientConfig tunes the HTTP client.
type ClientConfig struct {
	BaseURL string
	Token   string
	Timeout time.Duration
}

func DefaultClientConfig(token string) ClientConfig {
	return ClientConfig{
		BaseURL: DefaultBaseURL,
		Token:   token,
		Timeout: 30 * time.Second,
	}
}

// Client is a thin REST wrapper for tushare.pro.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
	log     *zap.Logger
}

func NewClient(cfg ClientConfig, log *zap.Logger) *Client {
	if log == nil {
		log = zap.NewNop()
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	return &Client{
		baseURL: cfg.BaseURL,
		token:   cfg.Token,
		http:    &http.Client{Timeout: cfg.Timeout},
		log:     log,
	}
}

// apiRequest is the JSON body sent to tushare.
type apiRequest struct {
	APIName string         `json:"api_name"`
	Token   string         `json:"token"`
	Params  map[string]any `json:"params"`
	Fields  string         `json:"fields,omitempty"`
}

// apiResponse is what tushare returns. Code 0 == success.
type apiResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data *struct {
		Fields []string `json:"fields"`
		Items  [][]any  `json:"items"`
	} `json:"data"`
}

// Call posts an api_name + params to tushare and returns the parsed
// response. Returns source.ErrBadRequest if token is empty (no point
// hitting the wire).
func (c *Client) Call(ctx context.Context, apiName string, params map[string]any, fields string) (*apiResponse, error) {
	if c.token == "" {
		return nil, source.Wrap("empty-token", source.ErrBadRequest)
	}

	reqBody := apiRequest{
		APIName: apiName,
		Token:   c.token,
		Params:  params,
		Fields:  fields,
	}
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, source.Wrap("marshal", source.ErrSourceUnavailable)
	}

	return source.RetryNamed(ctx, source.DefaultRetryPolicy, "tushare", "Call", func(ctx context.Context) (*apiResponse, error) {
		return c.callOnce(ctx, body)
	})
}

func (c *Client) callOnce(ctx context.Context, body []byte) (*apiResponse, error) {

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, source.Wrap("new-request", source.ErrSourceUnavailable)
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	httpReq.Header.Set("User-Agent", "alphahunter/1.0")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, source.Wrap("http", source.ErrSourceUnavailable)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, source.Wrap("rate-limited", source.ErrRateLimited)
	case resp.StatusCode >= 500:
		return nil, source.Wrap(fmt.Sprintf("status-%d", resp.StatusCode), source.ErrSourceUnavailable)
	case resp.StatusCode >= 400:
		return nil, source.Wrap(fmt.Sprintf("status-%d", resp.StatusCode), source.ErrBadRequest)
	case resp.StatusCode != http.StatusOK:
		return nil, source.Wrap(fmt.Sprintf("status-%d", resp.StatusCode), source.ErrInvalidResponse)
	}

	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, source.Wrap("read-body", source.ErrSourceUnavailable)
	}
	if len(rawBody) == 0 {
		return nil, source.Wrap("empty-body", source.ErrSourceUnavailable)
	}

	var apiResp apiResponse
	if err := json.Unmarshal(rawBody, &apiResp); err != nil {
		return nil, source.Wrap("decode", source.ErrInvalidResponse)
	}
	if apiResp.Code != 0 {
		return nil, source.Wrap(
			fmt.Sprintf("tushare[%d]: %s", apiResp.Code, apiResp.Msg),
			classifyAPIError(apiResp.Code),
		)
	}

	return &apiResp, nil
}

func classifyAPIError(code int) error {
	switch code {
	case 40203, 2002:
		return source.ErrPermissionDenied
	default:
		return source.ErrInvalidResponse
	}
}

// fieldIndex builds a name->position map from resp.Data.Fields so we
// can index items positionally. Returns ErrInvalidResponse if any of
// the required fields is missing — usually means tushare changed schema
// or our fields param doesn't match.
func fieldIndex(fields []string, required []string) (map[string]int, error) {
	idx := make(map[string]int, len(fields))
	for i, f := range fields {
		idx[f] = i
	}
	for _, r := range required {
		if _, ok := idx[r]; !ok {
			return nil, source.Wrap(fmt.Sprintf("missing-field:%s", r), source.ErrInvalidResponse)
		}
	}
	return idx, nil
}
