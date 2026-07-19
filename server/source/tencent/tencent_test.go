package tencent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/source"
)

func TestToTencentSymbol(t *testing.T) {
	tests := map[string]string{
		"000001.SZ": "sz000001",
		"600519.SH": "sh600519",
		"830799.BJ": "bj830799",
		"300750.sz": "sz300750",
	}
	for input, want := range tests {
		got, err := toTencentSymbol(input)
		if err != nil {
			t.Fatalf("toTencentSymbol(%q): %v", input, err)
		}
		if got != want {
			t.Fatalf("toTencentSymbol(%q)=%q, want %q", input, got, want)
		}
	}
}

func TestToTencentSymbolRejectsMalformedCodes(t *testing.T) {
	for _, input := range []string{"", "bad", "00001.SZ", "000001.HK", "000001.SZ.extra"} {
		_, err := toTencentSymbol(input)
		if !errors.Is(err, source.ErrBadRequest) {
			t.Fatalf("toTencentSymbol(%q) err=%v, want ErrBadRequest", input, err)
		}
	}
}

func TestSourceIdentityAndDefaultConfig(t *testing.T) {
	src := New(ClientConfig{}, nil)
	if src.Name() != "tencent" {
		t.Fatalf("Name()=%q, want tencent", src.Name())
	}
	if src.client == nil || src.log == nil {
		t.Fatal("New should initialize client and logger")
	}
	if src.client.quoteBaseURL != DefaultClientConfig().QuoteBaseURL {
		t.Fatalf("quote base=%q", src.client.quoteBaseURL)
	}
	if src.client.klineBaseURL != DefaultClientConfig().KlineBaseURL {
		t.Fatalf("kline base=%q", src.client.klineBaseURL)
	}
}

func TestUnsupportedMethodsReturnErrNotImplemented(t *testing.T) {
	src := New(DefaultClientConfig(), zap.NewNop())
	ctx := context.Background()
	period := time.Date(2026, 6, 30, 0, 0, 0, 0, time.Local)

	tests := []struct {
		name string
		run  func() error
	}{
		{"FetchStockList", func() error { _, err := src.FetchStockList(ctx); return err }},
		{"FetchIndexList", func() error { _, err := src.FetchIndexList(ctx); return err }},
		{"FetchIndustryList", func() error { _, err := src.FetchIndustryList(ctx); return err }},
		{"FetchKline30M", func() error { _, err := src.FetchKline30M(ctx, "000001.SZ", period); return err }},
		{"FetchFinancialBalance", func() error { _, err := src.FetchFinancialBalance(ctx, "000001.SZ", period); return err }},
		{"FetchFinancialCashflow", func() error { _, err := src.FetchFinancialCashflow(ctx, "000001.SZ", period); return err }},
		{"FetchFinancialIncome", func() error { _, err := src.FetchFinancialIncome(ctx, "000001.SZ", period); return err }},
		{"FetchFinancialIndicator", func() error { _, err := src.FetchFinancialIndicator(ctx, "000001.SZ", period); return err }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); !errors.Is(err, source.ErrNotImplemented) {
				t.Fatalf("err=%v, want ErrNotImplemented", err)
			}
		})
	}
}

func TestHealthCheckMapsHTTPFailures(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"rate limited", http.StatusTooManyRequests, "slow down", source.ErrRateLimited},
		{"upstream unavailable", http.StatusBadGateway, "bad gateway", source.ErrSourceUnavailable},
		{"bad request", http.StatusNotFound, "missing", source.ErrBadRequest},
		{"empty body", http.StatusOK, "", source.ErrSourceUnavailable},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			src := New(ClientConfig{
				QuoteBaseURL: srv.URL,
				KlineBaseURL: srv.URL,
				Timeout:      time.Second,
			}, zap.NewNop())
			if err := src.HealthCheck(context.Background()); !errors.Is(err, tc.want) {
				t.Fatalf("err=%v, want %v", err, tc.want)
			}
		})
	}
}
