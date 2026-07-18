package akshare

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/source"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// fakeKlineServer mocks the eastmoney push2his kline endpoint.
//
// The handler is configured with a body and status; tests can also
// assert the URL path / secid if they want.
func fakeKlineServer(t *testing.T, status int, body string, assert func(r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if assert != nil {
			assert(r)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

// ---- tsCodeToSecid (table-driven) ----

func TestTsCodeToSecid(t *testing.T) {
	cases := []struct {
		tsCode string
		want   string
		err    bool
	}{
		{"600000.SH", "1.600000", false},
		{"000001.SZ", "0.000001", false},
		{"830799.BJ", "0.830799", false},
		{"000300.SH", "1.000300", false}, // index
		{"no-dot", "", true},
		{"600000.", "", true},
		{"600000.XX", "", true},
	}
	for _, c := range cases {
		t.Run(c.tsCode, func(t *testing.T) {
			got, err := tsCodeToSecid(c.tsCode)
			if c.err {
				if err == nil {
					t.Fatalf("expected error for %q, got %q", c.tsCode, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

// ---- FetchKlineDaily ----

func TestSource_FetchKlineDaily_Success(t *testing.T) {
	body := `{
		"rc": 0, "rt": 6,
		"data": {
			"code": "600000",
			"name": "\u6d66\u53d1\u94f6\u884c",
			"klines": [
				"2024-01-02,8.50,8.55,8.45,8.52,1234567,105234567.00,3.45,1.23,0.10,0.85",
				"2024-01-03,8.55,8.60,8.50,8.58,1500000,128000000.00,1.18,0.58,0.05,0.92"
			]
		}
	}`
	var seenSecid, seenKlt, seenUT string
	srv := fakeKlineServer(t, 200, body, func(r *http.Request) {
		seenSecid = r.URL.Query().Get("secid")
		seenKlt = r.URL.Query().Get("klt")
		seenUT = r.URL.Query().Get("ut")
	})
	defer srv.Close()

	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC)
	rows, err := s.FetchKlineDaily(context.Background(), "600000.SH", start, end)
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	if seenSecid != "1.600000" {
		t.Errorf("expected secid=1.600000, got %q", seenSecid)
	}
	if seenKlt != "101" {
		t.Errorf("expected klt=101 (daily), got %q", seenKlt)
	}
	if seenUT != "7eea3edcaed734bea9cbfc24409ed989" {
		t.Errorf("expected current eastmoney ut, got %q", seenUT)
	}

	r0 := rows[0]
	if r0.TSCode != "600000.SH" {
		t.Errorf("ts_code wrong: %q", r0.TSCode)
	}
	if r0.TradeDate.Format("2006-01-02") != "2024-01-02" {
		t.Errorf("trade_date wrong: %v", r0.TradeDate)
	}
	if !r0.Open.Valid || r0.Open.Decimal.String() != "8.5" {
		t.Errorf("open wrong: %+v", r0.Open)
	}
	if !r0.ChangePct.Valid || r0.ChangePct.Decimal.String() != "1.23" {
		t.Errorf("change_pct wrong: %+v", r0.ChangePct)
	}
	// pre_close = close - change = 8.55 - 0.10 = 8.45
	if !r0.PreClose.Valid || r0.PreClose.Decimal.String() != "8.45" {
		t.Errorf("pre_close wrong: %+v", r0.PreClose)
	}
	if !r0.TurnoverRate.Valid || r0.TurnoverRate.Decimal.String() != "0.85" {
		t.Errorf("turnover_rate wrong: %+v", r0.TurnoverRate)
	}
}

func TestSource_FetchKlineDaily_UsesHistoryHost(t *testing.T) {
	body := `{"rc":0,"rt":6,"data":{"code":"600000","klines":["2024-01-02,8.50,8.55,8.45,8.52,123,1052,3.45,1.23,0.10,0.85"]}}`
	var seenHost string
	s := New(DefaultClientConfig(), zap.NewNop())
	s.client.http.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		seenHost = req.URL.Host
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    req,
		}, nil
	})

	if _, err := s.FetchKlineDaily(context.Background(), "600000.SH", time.Time{}, time.Time{}); err != nil {
		t.Fatalf("FetchKlineDaily: %v", err)
	}
	if seenHost != "push2his.eastmoney.com" {
		t.Fatalf("history host=%q, want push2his.eastmoney.com", seenHost)
	}
}

func TestSource_FetchKlineDaily_BadTsCode(t *testing.T) {
	s := New(DefaultClientConfig(), zap.NewNop())
	_, err := s.FetchKlineDaily(context.Background(), "no-dot", time.Now(), time.Now())
	if !errors.Is(err, source.ErrBadRequest) {
		t.Fatalf("expected ErrBadRequest, got %v", err)
	}
}

func TestSource_FetchKlineDaily_Empty(t *testing.T) {
	srv := fakeKlineServer(t, 200, `{"rc":0,"rt":6,"data":{"code":"600000","klines":[]}}`, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchKlineDaily(context.Background(), "600000.SH", time.Now(), time.Now())
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("expected ErrNoData, got %v", err)
	}
}

func TestSource_FetchKlineDaily_NonZeroRC(t *testing.T) {
	srv := fakeKlineServer(t, 200, `{"rc":1,"rt":6}`, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchKlineDaily(context.Background(), "600000.SH", time.Now(), time.Now())
	if !source.IsTransient(err) {
		t.Fatalf("expected transient error on rc=1, got %v", err)
	}
}

func TestSource_FetchKlineDaily_GarbageJSON(t *testing.T) {
	srv := fakeKlineServer(t, 200, "not json", nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchKlineDaily(context.Background(), "600000.SH", time.Now(), time.Now())
	if !source.IsTransient(err) {
		t.Fatalf("expected transient on bad JSON, got %v", err)
	}
}

func TestSource_FetchKlineDaily_5xxTransient(t *testing.T) {
	srv := fakeKlineServer(t, 503, "", nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchKlineDaily(context.Background(), "600000.SH", time.Now(), time.Now())
	if !source.IsRetryable(err) {
		t.Fatalf("expected retryable on 503, got %v", err)
	}
}

func TestSource_FetchKlineDaily_MalformedRowSkipped(t *testing.T) {
	// One good row, one too-short. Good row should survive; bad row skipped.
	body := `{"rc":0,"rt":6,"data":{"code":"600000","klines":[
		"2024-01-02,8.50,8.55,8.45,8.52,1234567,105234567.00,3.45,1.23,0.10,0.85",
		"malformed,row"
	]}}`
	srv := fakeKlineServer(t, 200, body, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	rows, err := s.FetchKlineDaily(context.Background(), "600000.SH", time.Now(), time.Now())
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row (bad skipped), got %d", len(rows))
	}
}

// ---- FetchKline30M ----

func TestSource_FetchKline30M_Success(t *testing.T) {
	body := `{"rc":0,"rt":6,"data":{"code":"600000","klines":[
		"2024-01-02 09:30:00,8.50,8.55,8.50,8.55,50000,4275000.00",
		"2024-01-02 10:00:00,8.55,8.60,8.55,8.60,60000,5160000.00",
		"2024-01-02 10:30:00,8.60,8.58,8.55,8.58,40000,3440000.00"
	]}}`
	var seenKlt string
	srv := fakeKlineServer(t, 200, body, func(r *http.Request) {
		seenKlt = r.URL.Query().Get("klt")
	})
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	tradeDate := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	rows, err := s.FetchKline30M(context.Background(), "600000.SH", tradeDate)
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if seenKlt != "30" {
		t.Errorf("expected klt=30, got %q", seenKlt)
	}
	// First bar: 9:30 open.
	if !rows[0].TradeTime.Equal(time.Date(2024, 1, 2, 9, 30, 0, 0, time.UTC)) {
		t.Errorf("first bar time wrong: %v", rows[0].TradeTime)
	}
	if !rows[0].Open.Valid || rows[0].Open.Decimal.String() != "8.5" {
		t.Errorf("first bar open wrong: %+v", rows[0].Open)
	}
}

func TestSource_FetchKline30M_DateOnlyFallback(t *testing.T) {
	// Some eastmoney responses use "YYYY-MM-DD" only for intraday;
	// we should still parse them and treat as midnight.
	body := `{"rc":0,"rt":6,"data":{"code":"600000","klines":[
		"2024-01-02,8.50,8.55,8.50,8.55,50000,4275000.00"
	]}}`
	srv := fakeKlineServer(t, 200, body, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	rows, err := s.FetchKline30M(context.Background(), "600000.SH", time.Now())
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
}

func TestSource_FetchKline30M_Empty(t *testing.T) {
	srv := fakeKlineServer(t, 200, `{"rc":0,"rt":6,"data":{"code":"600000","klines":[]}}`, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchKline30M(context.Background(), "600000.SH", time.Now())
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("expected ErrNoData, got %v", err)
	}
}

func TestSource_FetchKline30M_BadTsCode(t *testing.T) {
	s := New(DefaultClientConfig(), zap.NewNop())
	_, err := s.FetchKline30M(context.Background(), "nope", time.Now())
	if !errors.Is(err, source.ErrBadRequest) {
		t.Fatalf("expected ErrBadRequest, got %v", err)
	}
}

// shared sanity: ensure decimalFromString behavior is sane.
func TestDecimalFromString(t *testing.T) {
	cases := []struct {
		in     string
		valid  bool
		approx string // expected value (when valid)
	}{
		{"", false, ""},
		{"-", false, ""},
		{"null", false, ""},
		{"12.34", true, "12.34"},
		{"0", true, "0"},
		{"abc", false, ""},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			nd := decimalFromString(c.in)
			if nd.Valid != c.valid {
				t.Fatalf("valid: got %v, want %v", nd.Valid, c.valid)
			}
			if c.valid && nd.Decimal.String() != c.approx {
				t.Fatalf("value: got %s, want %s", nd.Decimal.String(), c.approx)
			}
		})
	}
}

// guard against the test file accidentally losing the package import.
var _ = strings.Split
