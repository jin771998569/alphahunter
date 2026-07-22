package akshare

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/source"
)

// overrideFundFlowBaseURL swaps the package-level stockFundFlowHost
// for the duration of a test. Same pattern as stockLHBDataCenterHost.
func overrideFundFlowBaseURL(t *testing.T, target string) {
	t.Helper()
	orig := stockFundFlowHost
	stockFundFlowHost = target
	t.Cleanup(func() { stockFundFlowHost = orig })
}

func newFundFlowClient(t *testing.T) *Source {
	t.Helper()
	return &Source{
		client: NewClient(ClientConfig{
			Timeout:   5 * time.Second,
			UserAgent: "alphahunter-test",
		}, zap.NewNop()),
		log: zap.NewNop(),
	}
}

func TestFetchLargeOrder_ParsesTiers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Simulate the four-tier fund-flow response. Each tier
		// gets (净额, 成交额) as f51..f54 (net) and f61..f64 (amount).
		resp := map[string]any{
			"success": true,
			"data": map[string]any{
				"f1": "2026-07-22",
				// 主力 (super)
				"f51": "5000000", "f61": "10000000", // 净额 500万, 成交 1000万
				// 大单 (large)
				"f52": "-200000", "f62": "3000000", // 净额 -20万, 成交 300万
				// 中单 (mid)
				"f53": "100000", "f63": "500000", // 净额 10万, 成交 50万
				// 小单 (small)
				"f54": "0", "f64": "200000", // 净额 0, 成交 20万
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()
	overrideFundFlowBaseURL(t, srv.URL)

	s := newFundFlowClient(t)
	rows, err := s.FetchLargeOrder(context.Background(), "600519.SH", time.Time{})
	if err != nil {
		t.Fatalf("FetchLargeOrder: %v", err)
	}
	// 4 rows (one per tier). 小单 amount 20万 classifies as 200k
	// but the amount field comes from f64 = 200000.
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4 (one per tier)", len(rows))
	}
	// Row 0: 主力, net 500万 positive → buy, amount 1000万 ≥ 5m → "5m"
	r0 := rows[0]
	if r0.TSCode != "600519.SH" {
		t.Errorf("row 0: TSCode = %q, want 600519.SH", r0.TSCode)
	}
	if r0.OrderType != "主力" {
		t.Errorf("row 0: OrderType = %q, want 主力", r0.OrderType)
	}
	if r0.Tier != "5m" {
		t.Errorf("row 0: Tier = %q, want 5m (amount >= 5m)", r0.Tier)
	}
	if r0.Side != "buy" {
		t.Errorf("row 0: Side = %q, want buy (net positive)", r0.Side)
	}
	if !r0.Amount.Equal(decimal.RequireFromString("10000000")) {
		t.Errorf("row 0: Amount = %s, want 10000000", r0.Amount)
	}
	// Row 1: 大单, net -20万 negative → sell, amount 300万 ≥ 1m → "1m"
	r1 := rows[1]
	if r1.OrderType != "大单" {
		t.Errorf("row 1: OrderType = %q, want 大单", r1.OrderType)
	}
	if r1.Tier != "1m" {
		t.Errorf("row 1: Tier = %q, want 1m (amount >= 1m)", r1.Tier)
	}
	if r1.Side != "sell" {
		t.Errorf("row 1: Side = %q, want sell (net negative)", r1.Side)
	}
}

func TestFetchLargeOrder_EmptyDataReturnsNoData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data":    map[string]any{},
		})
	}))
	defer srv.Close()
	overrideFundFlowBaseURL(t, srv.URL)

	s := newFundFlowClient(t)
	_, err := s.FetchLargeOrder(context.Background(), "600519.SH", time.Time{})
	if err == nil {
		t.Fatal("expected error on empty data")
	}
}

func TestFetchLargeOrder_SuccessFalseIsInvalid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
		})
	}))
	defer srv.Close()
	overrideFundFlowBaseURL(t, srv.URL)

	s := newFundFlowClient(t)
	_, err := s.FetchLargeOrder(context.Background(), "600519.SH", time.Time{})
	if err == nil {
		t.Fatal("expected error on success=false")
	}
}

func TestFetchLargeOrder_EmptyTsCodeReturnsBadRequest(t *testing.T) {
	s := newFundFlowClient(t)
	_, err := s.FetchLargeOrder(context.Background(), "", time.Time{})
	if err == nil {
		t.Fatal("expected error on empty tsCode")
	}
}

func TestClassifyTier(t *testing.T) {
	cases := []struct {
		label  string
		amount string
		want   string
	}{
		// 主力
		{"主力", "5000000", "5m"},   // exactly 5m
		{"主力", "10000000", "5m"},  // 10m
		{"主力", "4999999", "1m"},   // just under 5m
		{"主力", "1000000", "1m"},   // exactly 1m
		{"主力", "100", "1m"},       // tiny
		// 大单
		{"大单", "1000000", "1m"},   // exactly 1m
		{"大单", "999999", "500k"},  // just under
		{"大单", "500000", "500k"},  // exactly 500k
		{"大单", "100", "500k"},
		// 中单
		{"中单", "500000", "500k"},  // exactly 500k
		{"中单", "499999", "200k"},  // just under
		{"中单", "100", "200k"},
		// 小单
		{"小单", "1000000", "200k"}, // even large = 200k
		{"小单", "100", "200k"},
		// unknown label
		{"unknown", "1000000", "200k"},
	}
	for _, c := range cases {
		amount, _ := decimal.NewFromString(c.amount)
		got := classifyTier(c.label, amount)
		if got != c.want {
			t.Errorf("classifyTier(%q, %s) = %q, want %q", c.label, c.amount, got, c.want)
		}
	}
}

func TestInferSideFromNet(t *testing.T) {
	cases := []struct {
		net  string
		want string
	}{
		{"100", "buy"},
		{"0.01", "buy"},
		{"-100", "sell"},
		{"0", ""},
		{"-0.01", "sell"},
	}
	for _, c := range cases {
		net, _ := decimal.NewFromString(c.net)
		got := inferSideFromNet(net)
		if got != c.want {
			t.Errorf("inferSideFromNet(%s) = %q, want %q", c.net, got, c.want)
		}
	}
}

func TestParseFundFlowDate(t *testing.T) {
	data := map[string]any{"f1": "2026-07-22"}
	t1, err := parseFundFlowDate(data)
	if err != nil {
		t.Fatalf("parseFundFlowDate: %v", err)
	}
	if t1.Format("2006-01-02") != "2026-07-22" {
		t.Errorf("date = %s, want 2026-07-22", t1.Format("2006-01-02"))
	}
	// Empty / missing keys should not panic, fall back to today
	t2, err := parseFundFlowDate(map[string]any{})
	if err != nil {
		t.Fatalf("empty parseFundFlowDate: %v", err)
	}
	if t2.IsZero() {
		t.Error("fallback date should not be zero")
	}
	// Silence unused import lint
	_ = source.ErrNoData
}
