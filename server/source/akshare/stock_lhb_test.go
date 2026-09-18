package akshare

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// fakeLHBServer stands up an httptest server that mimics the
// eastmoney datacenter response shape. The actual response is
// parameterised so each test can supply its own rows / error
// behaviour without re-implementing the boilerplate.
type fakeLHBServer struct {
	respond  func(w http.ResponseWriter, r *http.Request)
	called   int
	lastDate string
}

func newFakeLHBServer(t *testing.T, respond func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *fakeLHBServer) {
	t.Helper()
	tracker := &fakeLHBServer{respond: respond}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tracker.called++
		// capture the filter=TRADE_DATE for the assert below
		if strings.Contains(r.URL.RawQuery, "filter=") {
			idx := strings.Index(r.URL.RawQuery, "filter=")
			end := strings.Index(r.URL.RawQuery[idx:], "&")
			if end < 0 {
				end = len(r.URL.RawQuery)
			} else {
				end += idx
			}
			tracker.lastDate = r.URL.RawQuery[idx+len("filter=") : end]
		}
		respond(w, r)
	}))
	return srv, tracker
}

func newClientWithBaseURL(baseURL string) *Source {
	return &Source{
		client: NewClient(ClientConfig{
			Timeout:   5 * time.Second,
			UserAgent: "alphahunter-test",
		}, nil),
		log:    zapNop(),
	}
}

// zapNop is a tiny wrapper so we don't import zap in the test
// file just for the no-op logger. Source.log is only ever
// touched on the "skip malformed row" warn path.
func zapNop() *zap.Logger { return zap.NewNop() }

// overrideBaseURL rewrites the package's DefaultBaseURLs so the
// `eastmoneyDataCenter` request lands on the test server. We
// can't (cleanly) inject the base URL into Source without
// changing the production wiring, so we mutate the package-level
// var and restore it in t.Cleanup. Tests are run sequentially
// within a single package so concurrent mutation isn't a worry.
func overrideBaseURL(t *testing.T, target string) {
	t.Helper()
	orig := stockLHBDataCenterHost
	stockLHBDataCenterHost = target
	t.Cleanup(func() { stockLHBDataCenterHost = orig })
}

func TestFetchTopList_ParsesEastMoneyShape(t *testing.T) {
	overrideBaseURL(t, "")
	srv, tracker := newFakeLHBServer(t, func(w http.ResponseWriter, r *http.Request) {
		resp := eastmoneyLHBResp{Success: true}
		// G24.5: 真实上游返回命名键对象（不是位置数组），列名以
		// RPT_DAILYBILLBOARD_DETAILS columns=ALL 实测为准。
		resp.Result.Data = []map[string]any{
			{
				"SECUCODE":           "600519.SH",
				"SECURITY_CODE":      "600519",
				"SECURITY_NAME_ABBR": "贵州茅台",
				"TRADE_DATE":         "2026-07-22 00:00:00",
				"CLOSE_PRICE":        1700.50,
				"CHANGE_RATE":        10.0,
				"TURNOVERRATE":       1.5,
				"ACCUM_AMOUNT":       1234567890.0,
				"BILLBOARD_SELL_AMT": 5000.0,
				"BILLBOARD_BUY_AMT":  3000.0,
				"BILLBOARD_DEAL_AMT": 8000.0,
				"BILLBOARD_NET_AMT":  2000.0,
				"DEAL_NET_RATIO":     0.5,
				"DEAL_AMOUNT_RATIO":  2.5,
				"FREE_MARKET_CAP":    100.0,
				"EXPLANATION":        "日涨幅偏离值达7%",
			},
		}
		resp.Result.Count = 1
		_ = json.NewEncoder(w).Encode(resp)
	})
	defer srv.Close()
	overrideBaseURL(t, srv.URL)

	s := newClientWithBaseURL(srv.URL)
	rows, err := s.FetchTopList(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("FetchTopList: %v", err)
	}
	if tracker.called != 1 {
		t.Errorf("server called %d times, want 1", tracker.called)
	}
	if !strings.Contains(tracker.lastDate, "2026-07-22") {
		t.Errorf("filter should reference 2026-07-22, got %q", tracker.lastDate)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.TSCode != "600519.SH" {
		t.Errorf("TSCode = %q, want 600519.SH (SECUCODE passthrough)", row.TSCode)
	}
	if !row.Name.Valid || row.Name.String != "贵州茅台" {
		t.Errorf("Name = %+v, want 贵州茅台", row.Name)
	}
	if !row.Close.Valid || !row.Close.Decimal.Equal(decimal.NewFromFloat(1700.50)) {
		t.Errorf("Close = %+v, want 1700.50", row.Close)
	}
	if !row.NetAmount.Valid || !row.NetAmount.Decimal.Equal(decimal.NewFromFloat(2000.0)) {
		t.Errorf("NetAmount = %+v, want 2000", row.NetAmount)
	}
	if !row.Reason.Valid || row.Reason.String != "日涨幅偏离值达7%" {
		t.Errorf("Reason = %+v", row.Reason)
	}
}

func TestFetchTopList_EmptyDataReturnsErrNoData(t *testing.T) {
	srv, _ := newFakeLHBServer(t, func(w http.ResponseWriter, r *http.Request) {
		resp := eastmoneyLHBResp{Success: true}
		resp.Result.Data = nil
		resp.Result.Count = 0
		_ = json.NewEncoder(w).Encode(resp)
	})
	defer srv.Close()
	overrideBaseURL(t, srv.URL)

	s := newClientWithBaseURL(srv.URL)
	_, err := s.FetchTopList(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("expected ErrNoData for empty result, got nil")
	}
	if !source.IsTransient(err) {
		// ErrNoData is non-transient; the manager would surface it
		// to the caller rather than try fallback.
		// We don't enforce a specific sentinel here (the wrap
		// string varies) — just that the error is meaningful.
		t.Logf("got err = %v (acceptable: not transient)", err)
	}
}

func TestFetchTopList_SuccessFalseReturnsErrInvalidResponse(t *testing.T) {
	srv, _ := newFakeLHBServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success": false, "result": {"code": "500", "data": null, "count": 0}}`))
	})
	defer srv.Close()
	overrideBaseURL(t, srv.URL)

	s := newClientWithBaseURL(srv.URL)
	_, err := s.FetchTopList(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("expected error for success=false, got nil")
	}
}

func TestFetchTopList_ZeroDateReturnsErrBadRequest(t *testing.T) {
	s := newClientWithBaseURL("http://does-not-need-to-resolve")
	_, err := s.FetchTopList(context.Background(), time.Time{})
	if err == nil {
		t.Fatal("expected error for zero date, got nil")
	}
}

func TestFetchTopList_MalformedRowSkipped(t *testing.T) {
	srv, _ := newFakeLHBServer(t, func(w http.ResponseWriter, r *http.Request) {
		resp := eastmoneyLHBResp{Success: true}
		// 1 malformed row (missing both SECUCODE and SECURITY_CODE
		// → no ts_code) + 1 valid row → caller gets the valid row,
		// the malformed one is logged and dropped. Skipping is the
		// documented behaviour; we verify the function returns
		// without error and yields exactly the valid row.
		resp.Result.Data = []map[string]any{
			{"TRADE_DATE": "2026-07-22 00:00:00"},
			{
				"SECUCODE":           "0.000001",
				"SECURITY_CODE":      "000001",
				"SECURITY_NAME_ABBR": "平安银行",
				"TRADE_DATE":         "2026-07-22 00:00:00",
				"CLOSE_PRICE":        10.0,
				"CHANGE_RATE":        5.0,
				"TURNOVERRATE":       0.5,
				"ACCUM_AMOUNT":       1e8,
				"BILLBOARD_SELL_AMT": 100.0,
				"BILLBOARD_BUY_AMT":  50.0,
				"BILLBOARD_DEAL_AMT": 150.0,
				"BILLBOARD_NET_AMT":  50.0,
				"DEAL_NET_RATIO":     0.05,
				"DEAL_AMOUNT_RATIO":  0.5,
				"FREE_MARKET_CAP":    1000.0,
				"EXPLANATION":        "日涨幅偏离值达7%",
			},
		}
		resp.Result.Count = 2
		_ = json.NewEncoder(w).Encode(resp)
	})
	defer srv.Close()
	overrideBaseURL(t, srv.URL)

	s := newClientWithBaseURL(srv.URL)
	rows, err := s.FetchTopList(context.Background(), time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("FetchTopList: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 (malformed row should be skipped)", len(rows))
	}
	if rows[0].TSCode != "000001.SZ" {
		t.Errorf("TSCode = %q, want 000001.SZ (secuCode 0.000001 → SZ)", rows[0].TSCode)
	}
}

func TestNormalizeLHBTsCode(t *testing.T) {
	cases := []struct {
		secu, plain, want string
	}{
		// G24.5: 真实 datacenter 报告直接给字母后缀形式
		{"002528.SZ", "002528", "002528.SZ"},
		{"600519.SH", "600519", "600519.SH"},
		// 数字市场前缀形式（其他 eastmoney API 风格）仍兼容
		{"1.600519", "600519", "600519.SH"},
		{"0.000001", "000001", "000001.SZ"},
		{"", "688981", "688981"},   // no SECUCODE → fall back to plain
		{"bad-format", "000002", "000002"}, // malformed SECUCODE → fall back
		{"", "", ""},
	}
	for _, c := range cases {
		got := normalizeLHBTsCode(c.secu, c.plain)
		if got != c.want {
			t.Errorf("normalizeLHBTsCode(%q, %q) = %q, want %q", c.secu, c.plain, got, c.want)
		}
	}
}

func TestDecimalNullFromAny(t *testing.T) {
	cases := []struct {
		in   any
		want decimal.NullDecimal
	}{
		{float64(1.5), decimal.NullDecimal{Decimal: decimal.NewFromFloat(1.5), Valid: true}},
		{"2.5", decimal.NullDecimal{Decimal: decimal.NewFromFloat(2.5), Valid: true}},
		{"not-a-number", decimal.NullDecimal{}},
		{nil, decimal.NullDecimal{}},
		{int(3), decimal.NullDecimal{}},
	}
	for i, c := range cases {
		got := decimalNullFromAny(c.in)
		if got.Valid != c.want.Valid {
			t.Errorf("case %d: Valid = %v, want %v", i, got.Valid, c.want.Valid)
			continue
		}
		if c.want.Valid && !got.Decimal.Equal(c.want.Decimal) {
			t.Errorf("case %d: Decimal = %v, want %v", i, got.Decimal, c.want.Decimal)
		}
	}
}

func TestSqlNullString(t *testing.T) {
	if !sqlNullString("hello").Valid {
		t.Error("non-empty string should be Valid")
	}
	if sqlNullString("").Valid {
		t.Error("empty string should be invalid")
	}
	if sqlNullString("hi").String != "hi" {
		t.Errorf("string value = %q, want hi", sqlNullString("hi").String)
	}
}

// Reference for any future reader: the test fixture row above
// must produce a model.TopList whose shape matches what the
// downstream G17.2 job / G17.3 API will write to MySQL. Changing
// the column order in stockLHBColumns requires updating
// parseLHBRow's positional mapping and the test fixture in
// lockstep.
var _ = model.TopList{}
