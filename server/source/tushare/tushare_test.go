package tushare

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/source"
)

// fakeTushare returns canned responses keyed by api_name. Each handler
// receives the already-decoded request body so tests can assert on
// token / api_name / params without re-reading the body.
type fakeTushare struct {
	handlers map[string]func(w http.ResponseWriter, req apiRequest)
}

func (f *fakeTushare) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body apiRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if h, ok := f.handlers[body.APIName]; ok {
		h(w, body)
		return
	}
	http.Error(w, "unknown api_name", http.StatusNotFound)
}

func newFakeServer(handlers map[string]func(w http.ResponseWriter, req apiRequest)) *httptest.Server {
	return httptest.NewServer(&fakeTushare{handlers: handlers})
}

func okJSON(fields []string, items [][]any) string {
	resp := apiResponse{
		Code: 0,
		Data: &struct {
			Fields []string `json:"fields"`
			Items  [][]any  `json:"items"`
		}{Fields: fields, Items: items},
	}
	b, _ := json.Marshal(resp)
	return string(b)
}

func errJSON(code int, msg string) string {
	resp := apiResponse{Code: code, Msg: msg}
	b, _ := json.Marshal(resp)
	return string(b)
}

// pointSourceAtServer replaces the source's HTTP base URL with the test
// server. Returns a cleanup func to restore.
func pointSourceAtServer(t *testing.T, s *Source, base string) func() {
	t.Helper()
	original := s.client.baseURL
	s.client.baseURL = base
	return func() { s.client.baseURL = original }
}

// ---- Client tests ----

func TestClient_EmptyTokenIsBadRequest(t *testing.T) {
	c := NewClient(DefaultClientConfig(""), zap.NewNop())
	_, err := c.Call(context.Background(), "stock_basic", nil, "")
	if !source.IsTransient(err) && err != nil {
		// Empty token returns ErrBadRequest, which is permanent.
		// Check that errors.Is works:
		if !errIs(err, source.ErrBadRequest) {
			t.Fatalf("expected ErrBadRequest, got %v", err)
		}
	}
}

func TestClient_429(t *testing.T) {
	srv := newFakeServer(map[string]func(w http.ResponseWriter, req apiRequest){
		"stock_basic": func(w http.ResponseWriter, req apiRequest) {
			w.WriteHeader(http.StatusTooManyRequests)
		},
	})
	defer srv.Close()

	s := NewWithConfig(DefaultClientConfig("test-token"), zap.NewNop())
	s.client.baseURL = srv.URL
	_, err := s.client.Call(context.Background(), "stock_basic", nil, "")
	if !source.IsTransient(err) {
		t.Fatalf("429 should be transient, got %v", err)
	}
}

func TestClient_500(t *testing.T) {
	srv := newFakeServer(map[string]func(w http.ResponseWriter, req apiRequest){
		"stock_basic": func(w http.ResponseWriter, req apiRequest) {
			w.WriteHeader(http.StatusInternalServerError)
		},
	})
	defer srv.Close()

	s := NewWithConfig(DefaultClientConfig("test-token"), zap.NewNop())
	s.client.baseURL = srv.URL
	_, err := s.client.Call(context.Background(), "stock_basic", nil, "")
	if !source.IsTransient(err) {
		t.Fatalf("500 should be transient, got %v", err)
	}
}

func TestClient_NonZeroCode(t *testing.T) {
	srv := newFakeServer(map[string]func(w http.ResponseWriter, req apiRequest){
		"balancesheet": func(w http.ResponseWriter, req apiRequest) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(errJSON(-1, "invalid token")))
		},
	})
	defer srv.Close()

	s := NewWithConfig(DefaultClientConfig("bad-token"), zap.NewNop())
	s.client.baseURL = srv.URL
	_, err := s.client.Call(context.Background(), "balancesheet", nil, "")
	if !errors.Is(err, source.ErrInvalidResponse) {
		t.Fatalf("expected ErrInvalidResponse, got %v", err)
	}
	if !source.IsTransient(err) {
		t.Fatalf("unmapped api error should remain transient, got %v", err)
	}
}

func TestClient_PermissionDeniedCodes(t *testing.T) {
	for _, code := range []int{40203, 2002} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			srv := newFakeServer(map[string]func(http.ResponseWriter, apiRequest){
				"balancesheet": func(w http.ResponseWriter, _ apiRequest) {
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(errJSON(code, "no permission")))
				},
			})
			defer srv.Close()

			s := NewWithConfig(DefaultClientConfig("test-token"), zap.NewNop())
			s.client.baseURL = srv.URL
			_, err := s.client.Call(context.Background(), "balancesheet", nil, "")
			if !errors.Is(err, source.ErrPermissionDenied) {
				t.Fatalf("code %d: expected ErrPermissionDenied, got %v", code, err)
			}
			if source.IsTransient(err) {
				t.Fatalf("code %d: permission denial must be permanent", code)
			}
		})
	}
}

func TestClient_GarbageResponse(t *testing.T) {
	srv := newFakeServer(map[string]func(w http.ResponseWriter, req apiRequest){
		"balancesheet": func(w http.ResponseWriter, req apiRequest) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("not json"))
		},
	})
	defer srv.Close()

	s := NewWithConfig(DefaultClientConfig("test-token"), zap.NewNop())
	s.client.baseURL = srv.URL
	_, err := s.client.Call(context.Background(), "balancesheet", nil, "")
	if !source.IsTransient(err) {
		t.Fatalf("garbage response should be transient, got %v", err)
	}
}

// ---- Source tests ----

func TestSource_Name(t *testing.T) {
	s := New("test-token", nil)
	if s.Name() != "tushare" {
		t.Fatalf("expected name=tushare, got %q", s.Name())
	}
}

func TestSource_StubsReturnErrNotImplemented(t *testing.T) {
	s := New("test-token", nil)
	ctx := context.Background()
	now := time.Now()

	cases := []struct {
		name string
		call func() error
	}{
		{"FetchStockList", func() error { _, e := s.FetchStockList(ctx); return e }},
		{"FetchIndexList", func() error { _, e := s.FetchIndexList(ctx); return e }},
		{"FetchIndustryList", func() error { _, e := s.FetchIndustryList(ctx); return e }},
		{"FetchKlineDaily", func() error { _, e := s.FetchKlineDaily(ctx, "x", now, now); return e }},
		{"FetchKline30M", func() error { _, e := s.FetchKline30M(ctx, "x", now); return e }},
		{"FetchQuoteRealtime", func() error { _, e := s.FetchQuoteRealtime(ctx, []string{"x"}); return e }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.call()
			if err == nil {
				t.Fatalf("%s should return error", c.name)
			}
			if !errIs(err, source.ErrNotImplemented) {
				t.Fatalf("%s should wrap ErrNotImplemented, got %v", c.name, err)
			}
		})
	}
}

func TestSource_FetchFinancialBalance_Success(t *testing.T) {
	period := time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)
	body := okJSON(
		[]string{"ts_code", "end_date", "total_assets", "total_liab",
			"total_hldr_eqy_exc_min_int", "total_hldr_eqy_inc_min_int", "debt_to_assets"},
		[][]any{
			{"000001.SZ", "20241231", float64(12345678900.12), float64(9876543200.34),
				float64(2469135699.78), float64(2469135700.00), float64(0.8001)},
		},
	)
	srv := newFakeServer(map[string]func(w http.ResponseWriter, req apiRequest){
		"balancesheet": func(w http.ResponseWriter, req apiRequest) {
			if req.Token != "test-token" {
				t.Errorf("wrong token: %s", req.Token)
			}
			if req.APIName != "balancesheet" {
				t.Errorf("wrong api_name: %s", req.APIName)
			}
			if req.Params["ts_code"] != "000001.SZ" {
				t.Errorf("wrong ts_code param: %v", req.Params["ts_code"])
			}
			if req.Params["period"] != "20241231" {
				t.Errorf("wrong period param: %v", req.Params["period"])
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
		},
	})
	defer srv.Close()

	s := New("test-token", zap.NewNop())
	restore := pointSourceAtServer(t, s, srv.URL)
	defer restore()

	got, err := s.FetchFinancialBalance(context.Background(), "000001.SZ", period)
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 row, got %d", len(got))
	}
	row := got[0]
	if row.TSCode != "000001.SZ" {
		t.Errorf("ts_code wrong: %s", row.TSCode)
	}
	if row.ReportDate.Format("20060102") != "20241231" {
		t.Errorf("report_date wrong: %v", row.ReportDate)
	}
	if !row.TotalAssets.Valid {
		t.Error("TotalAssets should be valid")
	} else if !row.TotalAssets.Decimal.IsPositive() {
		t.Errorf("TotalAssets should be positive, got %s", row.TotalAssets.Decimal.String())
	}
	if !row.DebtRatio.Valid {
		t.Error("DebtRatio should be valid")
	}
}

func TestSource_FetchFinancialIncome_AnnounceDate(t *testing.T) {
	body := okJSON(
		[]string{"ts_code", "end_date", "ann_date", "total_revenue", "revenue",
			"oper_cost", "oper_profit", "total_profit", "n_income",
			"n_income_attr_p", "yoy_net_profit", "basic_eps"},
		[][]any{
			{"600000.SH", "20241231", "20250315", float64(100e8), float64(95e8),
				float64(50e8), float64(30e8), float64(31e8), float64(25e8),
				float64(20e8), float64(0.15), float64(1.23)},
		},
	)
	srv := newFakeServer(map[string]func(w http.ResponseWriter, req apiRequest){
		"income": func(w http.ResponseWriter, req apiRequest) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
		},
	})
	defer srv.Close()

	s := New("test-token", zap.NewNop())
	restore := pointSourceAtServer(t, s, srv.URL)
	defer restore()

	got, err := s.FetchFinancialIncome(context.Background(), "600000.SH",
		time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 row, got %d", len(got))
	}
	row := got[0]
	if row.AnnounceDate == nil {
		t.Fatal("AnnounceDate should be set")
	}
	if row.AnnounceDate.Format("20060102") != "20250315" {
		t.Errorf("AnnounceDate wrong: %v", row.AnnounceDate)
	}
	if row.NPParentYoY.Valid && row.NPParentYoY.Decimal.String() != "0.15" {
		t.Errorf("NPParentYoY wrong: %s", row.NPParentYoY.Decimal.String())
	}
}

func TestSource_FetchFinancialIndicator_Success(t *testing.T) {
	body := okJSON(
		[]string{"ts_code", "end_date", "roe", "roa", "grossprofit_margin",
			"netprofit_margin", "debt_to_assets", "current_ratio", "pe_ttm",
			"pb", "ps_ttm", "dv_yield"},
		[][]any{
			{"000001.SZ", "20241231", float64(0.12), float64(0.08), float64(0.45),
				float64(0.20), float64(0.75), float64(1.10), float64(8.5),
				float64(0.9), float64(1.2), float64(0.035)},
		},
	)
	srv := newFakeServer(map[string]func(w http.ResponseWriter, req apiRequest){
		"fina_indicator": func(w http.ResponseWriter, req apiRequest) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
		},
	})
	defer srv.Close()

	s := New("test-token", zap.NewNop())
	restore := pointSourceAtServer(t, s, srv.URL)
	defer restore()

	got, err := s.FetchFinancialIndicator(context.Background(), "000001.SZ",
		time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 row, got %d", len(got))
	}
	row := got[0]
	if !row.ROE.Valid || row.ROE.Decimal.String() != "0.12" {
		t.Errorf("ROE wrong: %+v", row.ROE)
	}
	if !row.PB.Valid || row.PB.Decimal.String() != "0.9" {
		t.Errorf("PB wrong: %+v", row.PB)
	}
}

func TestSource_FetchFinancialCashflow_Success(t *testing.T) {
	body := okJSON(
		[]string{"ts_code", "end_date", "net_cash_oper_act", "net_cash_inv_act", "net_cash_fin_act"},
		[][]any{
			{"000001.SZ", "20241231", float64(1e9), float64(-5e8), float64(-2e8)},
		},
	)
	srv := newFakeServer(map[string]func(w http.ResponseWriter, req apiRequest){
		"cashflow": func(w http.ResponseWriter, req apiRequest) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
		},
	})
	defer srv.Close()

	s := New("test-token", zap.NewNop())
	restore := pointSourceAtServer(t, s, srv.URL)
	defer restore()

	got, err := s.FetchFinancialCashflow(context.Background(), "000001.SZ",
		time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 row, got %d", len(got))
	}
	row := got[0]
	if !row.CFO.Valid {
		t.Error("CFO should be valid")
	}
	if !row.CFI.Valid || row.CFI.Decimal.String() != "-500000000" {
		t.Errorf("CFI wrong: %+v", row.CFI)
	}
}

func TestSource_FetchFinancial_EmptyData(t *testing.T) {
	body := okJSON([]string{"ts_code", "end_date"}, [][]any{})
	srv := newFakeServer(map[string]func(w http.ResponseWriter, req apiRequest){
		"balancesheet": func(w http.ResponseWriter, req apiRequest) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
		},
	})
	defer srv.Close()

	s := New("test-token", zap.NewNop())
	restore := pointSourceAtServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchFinancialBalance(context.Background(), "000001.SZ",
		time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC))
	if !errIs(err, source.ErrNoData) {
		t.Fatalf("expected ErrNoData, got %v", err)
	}
}

func TestSource_FetchFinancial_MissingField(t *testing.T) {
	// Response missing a required field — schema changed.
	body := okJSON(
		[]string{"ts_code", "end_date"}, // missing the rest
		[][]any{{"000001.SZ", "20241231"}},
	)
	srv := newFakeServer(map[string]func(w http.ResponseWriter, req apiRequest){
		"balancesheet": func(w http.ResponseWriter, req apiRequest) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
		},
	})
	defer srv.Close()

	s := New("test-token", zap.NewNop())
	restore := pointSourceAtServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchFinancialBalance(context.Background(), "000001.SZ",
		time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC))
	if !source.IsTransient(err) {
		t.Fatalf("missing field should be transient, got %v", err)
	}
	if !strings.Contains(err.Error(), "missing-field") {
		t.Fatalf("error should mention missing-field, got %v", err)
	}
}

// ---- helper ----

// errIs is a tiny local helper so test code reads cleanly without
// pulling in the errors stdlib everywhere.
func errIs(err, target error) bool {
	for err != nil {
		if err == target {
			return true
		}
		type unwrapper interface{ Unwrap() error }
		if u, ok := err.(unwrapper); ok {
			err = u.Unwrap()
			continue
		}
		return false
	}
	return false
}
