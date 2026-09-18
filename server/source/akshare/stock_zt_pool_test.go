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

	"alphahunter/model"
	"alphahunter/source"
)

// newFakeZtServer stands up a minimal mock for the ZT-pool
// endpoint. Kept separate from the LHB fake because the two
// endpoints have different response shapes (clist.diff vs
// result.data).
func newFakeZtServer(t *testing.T, respond func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(respond))
}

func newZtSourceWithBaseURL(t *testing.T, baseURL string) *Source {
	t.Helper()
	return &Source{
		client: NewClient(ClientConfig{
			Timeout:   5 * time.Second,
			UserAgent: "alphahunter-test",
		}, nil),
		log: zap.NewNop(),
	}
}

// overrideZtHost rewrites the package-level stockZtPoolHost so
// the clist call lands on the test server. The endpoint path
// stays constant.
func overrideZtHost(t *testing.T, target string) {
	t.Helper()
	orig := stockZtPoolHost
	stockZtPoolHost = target
	t.Cleanup(func() { stockZtPoolHost = orig })
}

func TestFetchZtPool_ParsesEastMoneyShape(t *testing.T) {
	srv := newFakeZtServer(t, func(w http.ResponseWriter, r *http.Request) {
		resp := eastmoneyZtPoolResp{RC: 0, RT: 1}
		resp.Data = &struct {
			Total int              `json:"total"`
			Diff  []map[string]any `json:"diff"`
		}{
			Total: 1,
			Diff: []map[string]any{
				{
					"f12": "600519", // 6 开头 → SH
					"f14": "贵州茅台",
					"f2":  1700.50,
					"f3":  10.01,
					"f5":  12345.0,
					"f6":  2.1e9,
					"f8":  0.5, // G24.5: 换手率（此前误用 f20 流通市值）
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	})
	defer srv.Close()
	overrideZtHost(t, srv.URL)

	s := newZtSourceWithBaseURL(t, srv.URL)
	rows, err := s.FetchZtPool(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("FetchZtPool: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.TSCode != "600519.SH" {
		t.Errorf("TSCode = %q, want 600519.SH (6-prefix inferred SH)", row.TSCode)
	}
	if !row.Name.Valid || row.Name.String != "贵州茅台" {
		t.Errorf("Name = %+v, want 贵州茅台", row.Name)
	}
	if !row.Price.Valid || !row.Price.Decimal.Equal(decimal.NewFromFloat(1700.50)) {
		t.Errorf("Price = %+v, want 1700.50", row.Price)
	}
	if !row.PctChange.Valid || !row.PctChange.Decimal.Equal(decimal.NewFromFloat(10.01)) {
		t.Errorf("PctChange = %+v, want 10.01", row.PctChange)
	}
	if row.ZtDays != 1 {
		t.Errorf("ZtDays = %d, want 1 (default; detail call not wired yet)", row.ZtDays)
	}
}

func TestFetchZtPool_FiltersBelowThreshold(t *testing.T) {
	// clist sorted by 涨跌幅 desc can still include a few
	// non-limit-up rows near the boundary. Defensive filter
	// requires pct_change >= 9.5%.
	srv := newFakeZtServer(t, func(w http.ResponseWriter, r *http.Request) {
		resp := eastmoneyZtPoolResp{RC: 0}
		resp.Data = &struct {
			Total int              `json:"total"`
			Diff  []map[string]any `json:"diff"`
		}{
			Diff: []map[string]any{
				{"f12": "600519", "f14": "贵州茅台", "f2": 1700.0, "f3": 9.95}, // 涨停
				{"f12": "000001", "f14": "平安银行", "f2": 10.0, "f3": 9.20}, // 不到 9.5%
				{"f12": "300750", "f14": "宁德时代", "f2": 200.0, "f3": 19.95}, // 创业板涨停 (20%)
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	})
	defer srv.Close()
	overrideZtHost(t, srv.URL)

	s := newZtSourceWithBaseURL(t, srv.URL)
	rows, err := s.FetchZtPool(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("FetchZtPool: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (filter should drop 9.20 pct)", len(rows))
	}
	// 创业板 19.95% > 9.5% → 保留
	if rows[0].TSCode != "600519.SH" {
		t.Errorf("rows[0].TSCode = %q, want 600519.SH", rows[0].TSCode)
	}
	if rows[1].TSCode != "300750.SZ" {
		t.Errorf("rows[1].TSCode = %q, want 300750.SZ (3-prefix inferred SZ)", rows[1].TSCode)
	}
}

func TestFetchZtPool_EmptyPoolReturnsErrNoData(t *testing.T) {
	srv := newFakeZtServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"rc": 0, "rt": 1, "data": {"total": 0, "diff": []}}`))
	})
	defer srv.Close()
	overrideZtHost(t, srv.URL)

	s := newZtSourceWithBaseURL(t, srv.URL)
	_, err := s.FetchZtPool(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("expected ErrNoData for empty pool, got nil")
	}
}

func TestFetchZtPool_NonZeroRCReturnsError(t *testing.T) {
	srv := newFakeZtServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"rc": 500, "rt": 1, "data": null}`))
	})
	defer srv.Close()
	overrideZtHost(t, srv.URL)

	s := newZtSourceWithBaseURL(t, srv.URL)
	_, err := s.FetchZtPool(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("expected error for rc != 0, got nil")
	}
}

func TestFetchZtPool_ZeroDateReturnsErrBadRequest(t *testing.T) {
	s := newZtSourceWithBaseURL(t, "http://does-not-resolve")
	_, err := s.FetchZtPool(context.Background(), time.Time{})
	if err == nil {
		t.Fatal("expected error for zero date")
	}
}

func TestFetchZtPool_MalformedRowSkipped(t *testing.T) {
	// A row missing f12 is dropped; the valid row still makes
	// it through.
	srv := newFakeZtServer(t, func(w http.ResponseWriter, r *http.Request) {
		resp := eastmoneyZtPoolResp{RC: 0}
		resp.Data = &struct {
			Total int              `json:"total"`
			Diff  []map[string]any `json:"diff"`
		}{
			Diff: []map[string]any{
				{"f14": "无名股", "f2": 10.0, "f3": 10.0}, // 缺 f12
				{"f12": "000001", "f14": "平安银行", "f2": 10.0, "f3": 10.0},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	})
	defer srv.Close()
	overrideZtHost(t, srv.URL)

	s := newZtSourceWithBaseURL(t, srv.URL)
	rows, err := s.FetchZtPool(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("FetchZtPool: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 (malformed row should be skipped)", len(rows))
	}
	if rows[0].TSCode != "000001.SZ" {
		t.Errorf("TSCode = %q, want 000001.SZ", rows[0].TSCode)
	}
}

func TestInferMarketFromPrefix(t *testing.T) {
	cases := []struct {
		code, want string
	}{
		{"600519", "SH"}, // 沪市主板
		{"688981", "SH"}, // 科创板
		{"900901", "SH"}, // B股
		{"000001", "SZ"}, // 深市主板
		{"002415", "SZ"}, // 中小板
		{"300750", "SZ"}, // 创业板
		{"430047", "BJ"}, // 北交所
		{"830799", "BJ"}, // 北交所
		{"510050", "SH"}, // 基金 best-effort
		{"", "SH"},       // fallback
	}
	for _, c := range cases {
		got := inferMarketFromPrefix(c.code)
		if got != c.want {
			t.Errorf("inferMarketFromPrefix(%q) = %q, want %q", c.code, got, c.want)
		}
	}
}

// Reference for any future reader: the test fixture row above
// must produce a model.ZtPool whose shape matches what the
// G17.2b service will persist. Changing the f-codes list in
// stockZtPoolPath requires updating parseZtRow's map keys and
// the test fixtures in lockstep.
var _ = model.ZtPool{}

// Keep the unused import marker so future refactors don't
// break the test imports.
var _ = source.Wrap
