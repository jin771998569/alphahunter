package akshare

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/source"
)

// fakeEastmoney mocks the eastmoney push2.clist endpoint with canned JSON.
func fakeEastmoney(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Light request assertions so we catch URL builder regressions.
		if !strings.HasPrefix(r.URL.Path, "/api/qt/clist/get") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("User-Agent"); got == "" {
			t.Error("User-Agent header missing")
		}
		if got := r.Header.Get("Referer"); !strings.Contains(got, "eastmoney.com") {
			t.Errorf("Referer header unexpected: %q", got)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

// pointClientAtTestServer replaces the client's base URLs with the
// httptest server, returning a function that restores the original bases
// after the test. We use a closure pattern to keep tests parallel-safe.
func pointClientAtTestServer(t *testing.T, s *Source, base string) func() {
	t.Helper()
	original := s.client.bases
	originalHistory := s.client.historyBases
	s.client.bases = []string{base}
	s.client.historyBases = []string{base}
	return func() {
		s.client.bases = original
		s.client.historyBases = originalHistory
	}
}

// ---- Client tests ----

func TestClient_Get_Success(t *testing.T) {
	srv := fakeEastmoney(t, 200, `{"rc":0,"rt":6}`)
	defer srv.Close()
	c := NewClient(DefaultClientConfig(), zap.NewNop())
	c.bases = []string{srv.URL}
	body, err := c.Get(context.Background(), "/api/qt/clist/get")
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if !strings.Contains(string(body), `"rc":0`) {
		t.Fatalf("unexpected body: %s", body)
	}
}

func TestClient_Get_RetriesTransientResponse(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"rc":0}`))
	}))
	defer srv.Close()

	c := NewClient(DefaultClientConfig(), zap.NewNop())
	c.bases = []string{srv.URL}
	body, err := c.Get(context.Background(), "/api/qt/clist/get")
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if string(body) != `{"rc":0}` {
		t.Fatalf("body = %s, want success response", body)
	}
	if got := requests.Load(); got != 3 {
		t.Fatalf("requests = %d, want 3", got)
	}
}

func TestClient_Get_429RateLimited(t *testing.T) {
	srv := fakeEastmoney(t, http.StatusTooManyRequests, "")
	defer srv.Close()
	c := NewClient(DefaultClientConfig(), zap.NewNop())
	c.bases = []string{srv.URL}
	_, err := c.Get(context.Background(), "/api/qt/clist/get")
	if err == nil {
		t.Fatal("expected rate limit error")
	}
	if !source.IsRetryable(err) {
		t.Fatalf("429 should be retryable, got %v", err)
	}
}

func TestClient_Get_500Transient(t *testing.T) {
	srv := fakeEastmoney(t, 500, "")
	defer srv.Close()
	c := NewClient(DefaultClientConfig(), zap.NewNop())
	c.bases = []string{srv.URL}
	_, err := c.Get(context.Background(), "/api/qt/clist/get")
	if err == nil {
		t.Fatal("expected 500 error")
	}
	if !source.IsTransient(err) {
		t.Fatalf("500 should be transient, got %v", err)
	}
}

func TestClient_Get_404Permanent(t *testing.T) {
	srv := fakeEastmoney(t, 404, "not found")
	defer srv.Close()
	c := NewClient(DefaultClientConfig(), zap.NewNop())
	c.bases = []string{srv.URL}
	_, err := c.Get(context.Background(), "/api/qt/clist/get")
	if source.IsTransient(err) {
		t.Fatalf("404 should be permanent, got %v", err)
	}
}

func TestClient_Get_EmptyBody(t *testing.T) {
	srv := fakeEastmoney(t, 200, "")
	defer srv.Close()
	c := NewClient(DefaultClientConfig(), zap.NewNop())
	c.bases = []string{srv.URL}
	_, err := c.Get(context.Background(), "/api/qt/clist/get")
	if !source.IsRetryable(err) {
		t.Fatalf("empty body should be retryable (might be a fluke), got %v", err)
	}
}

func TestClient_Get_HostRotation(t *testing.T) {
	// First base returns 500, second succeeds.
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	defer badSrv.Close()
	goodSrv := fakeEastmoney(t, 200, `{"rc":0}`)
	defer goodSrv.Close()

	c := NewClient(DefaultClientConfig(), zap.NewNop())
	c.bases = []string{badSrv.URL, goodSrv.URL}
	body, err := c.Get(context.Background(), "/api/qt/clist/get")
	if err != nil {
		t.Fatalf("expected rotation to succeed, got %v", err)
	}
	if !strings.Contains(string(body), `"rc":0`) {
		t.Fatalf("unexpected body: %s", body)
	}
}

func TestClient_Get_AllHostsFail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	defer srv.Close()
	c := NewClient(DefaultClientConfig(), zap.NewNop())
	c.bases = []string{srv.URL}
	_, err := c.Get(context.Background(), "/api/qt/clist/get")
	if err == nil {
		t.Fatal("expected error after all hosts fail")
	}
}

// ---- Source tests ----

func TestSource_FetchStockList_Success(t *testing.T) {
	body := `{
		"rc": 0,
		"rt": 6,
		"data": {
			"total": 2,
			"diff": [
				{"f12": "000001", "f13": 0,  "f14": "平安银行", "f3": 12.34},
				{"f12": "600000", "f13": 1,  "f14": "浦发银行", "f3": 8.91}
			]
		}
	}`
	srv := fakeEastmoney(t, 200, body)
	defer srv.Close()

	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	stocks, err := s.FetchStockList(context.Background())
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(stocks) != 2 {
		t.Fatalf("expected 2 stocks, got %d", len(stocks))
	}

	if stocks[0].TSCode != "000001.SZ" || stocks[0].Name != "平安银行" || stocks[0].Market != "SZ" {
		t.Errorf("first stock wrong: %+v", stocks[0])
	}
	if stocks[1].TSCode != "600000.SH" || stocks[1].Name != "浦发银行" || stocks[1].Market != "SH" {
		t.Errorf("second stock wrong: %+v", stocks[1])
	}
	if stocks[0].IsActive != 1 {
		t.Errorf("expected is_active=1, got %d", stocks[0].IsActive)
	}
	if stocks[0].CreatedAt.IsZero() {
		t.Error("CreatedAt should be set")
	}
}

func TestStockListPath_EncodesAshareUniverse(t *testing.T) {
	u, err := url.Parse(stockListPath(1, 100))
	if err != nil {
		t.Fatalf("parse path: %v", err)
	}
	want := "m:0+t:6,m:0+t:80,m:1+t:2,m:1+t:23,m:0+t:81+s:2048"
	if got := u.Query().Get("fs"); got != want {
		t.Fatalf("fs=%q, want %q", got, want)
	}
}

func TestSource_FetchStockList_ContinuesAfterCappedPage(t *testing.T) {
	const total = 205
	var (
		mu    sync.Mutex
		pages []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pageRaw := r.URL.Query().Get("pn")
		page, err := strconv.Atoi(pageRaw)
		if err != nil || page < 1 {
			t.Errorf("invalid page %q", pageRaw)
			http.Error(w, "bad page", http.StatusBadRequest)
			return
		}
		mu.Lock()
		pages = append(pages, pageRaw)
		mu.Unlock()

		start := (page - 1) * 100
		end := start + 100
		if end > total {
			end = total
		}
		_, _ = fmt.Fprintf(w, `{"rc":0,"rt":6,"data":{"total":%d,"diff":[`, total)
		for i := start; i < end; i++ {
			if i > start {
				_, _ = w.Write([]byte(","))
			}
			_, _ = fmt.Fprintf(w,
				`{"f12":"%06d","f13":0,"f14":"测试%d","f3":1}`,
				i, i,
			)
		}
		_, _ = w.Write([]byte(`]}}`))
	}))
	defer srv.Close()

	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	stocks, err := s.FetchStockList(context.Background())
	if err != nil {
		t.Fatalf("FetchStockList: %v", err)
	}
	if len(stocks) != total {
		t.Fatalf("stocks=%d, want %d", len(stocks), total)
	}
	mu.Lock()
	gotPages := strings.Join(pages, ",")
	mu.Unlock()
	if gotPages != "1,2,3" {
		t.Fatalf("pages=%s, want 1,2,3", gotPages)
	}
}

func TestSource_FetchStockList_DeduplicatesOverlappingPages(t *testing.T) {
	page := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page++
		rows := `{"f12":"000001","f13":0,"f14":"平安银行","f3":1}`
		if page == 1 {
			rows += `,{"f12":"600000","f13":1,"f14":"浦发银行","f3":1}`
		}
		_, _ = fmt.Fprintf(w, `{"rc":0,"rt":6,"data":{"total":3,"diff":[%s]}}`, rows)
	}))
	defer srv.Close()

	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	stocks, err := s.FetchStockList(context.Background())
	if err != nil {
		t.Fatalf("FetchStockList: %v", err)
	}
	if len(stocks) != 2 {
		t.Fatalf("stocks=%d, want 2 unique rows", len(stocks))
	}
}

func TestSource_FetchStockList_BJMarket(t *testing.T) {
	body := `{"rc":0,"rt":6,"data":{"total":1,"diff":[
		{"f12": "830799", "f13": 2, "f14": "测试BJ股", "f3": 5.55}
	]}}`
	srv := fakeEastmoney(t, 200, body)
	defer srv.Close()

	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	stocks, err := s.FetchStockList(context.Background())
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(stocks) != 1 {
		t.Fatalf("expected 1 stock, got %d", len(stocks))
	}
	if stocks[0].Market != "BJ" {
		t.Errorf("expected market=BJ, got %q", stocks[0].Market)
	}
	if stocks[0].TSCode != "830799.BJ" {
		t.Errorf("expected ts_code=830799.BJ, got %q", stocks[0].TSCode)
	}
}

func TestMapStockRow_BJPrefixWhenMarketCodeIsZero(t *testing.T) {
	stock, ok := mapStockRow(map[string]any{
		"f12": "920001",
		"f13": float64(0),
		"f14": "北交测试",
		"f3":  float64(10),
	})
	if !ok {
		t.Fatal("expected row to map")
	}
	if stock.Market != "BJ" || stock.TSCode != "920001.BJ" {
		t.Fatalf("stock=%+v, want 920001.BJ", stock)
	}
}

func TestSource_FetchStockList_MissingName(t *testing.T) {
	// Row missing f14 should be skipped silently.
	body := `{"rc":0,"rt":6,"data":{"total":2,"diff":[
		{"f12": "000001", "f13": 0, "f14": "OK", "f3": 1.0},
		{"f12": "000002", "f13": 0, "f3": 2.0}
	]}}`
	srv := fakeEastmoney(t, 200, body)
	defer srv.Close()

	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	stocks, err := s.FetchStockList(context.Background())
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(stocks) != 1 {
		t.Fatalf("expected 1 stock (the bad row should be skipped), got %d", len(stocks))
	}
	if stocks[0].TSCode != "000001.SZ" {
		t.Errorf("wrong surviving stock: %+v", stocks[0])
	}
}

func TestSource_FetchStockList_Empty(t *testing.T) {
	srv := fakeEastmoney(t, 200, `{"rc":0,"rt":6,"data":{"total":0,"diff":[]}}`)
	defer srv.Close()

	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchStockList(context.Background())
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("expected ErrNoData on empty list, got %v", err)
	}
}

func TestSource_FetchStockList_NonZeroRC(t *testing.T) {
	srv := fakeEastmoney(t, 200, `{"rc":1,"rt":6}`)
	defer srv.Close()

	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchStockList(context.Background())
	if err == nil {
		t.Fatal("expected error on rc=1")
	}
}

func TestSource_FetchStockList_GarbageJSON(t *testing.T) {
	srv := fakeEastmoney(t, 200, `not json at all`)
	defer srv.Close()

	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchStockList(context.Background())
	if !source.IsTransient(err) {
		t.Fatalf("expected transient (invalid JSON) error, got %v", err)
	}
}

func TestSource_HealthCheck(t *testing.T) {
	srv := fakeEastmoney(t, 200, `{"rc":0,"rt":6,"data":{"total":0,"diff":[]}}`)
	defer srv.Close()

	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	if err := s.HealthCheck(context.Background()); err != nil {
		t.Fatalf("health check failed: %v", err)
	}
}

func TestSource_StubsReturnErrNotImplemented(t *testing.T) {
	s := New(DefaultClientConfig(), zap.NewNop())
	ctx := context.Background()
	now := time.Now()

	// As of Phase G4.1 only the four financial_* methods remain
	// unimplemented (tushare is the expected fallback for those in
	// Phase G5). The five market-data fetches (kline/quote/index/
	// industry/stock list) are all real implementations.
	cases := []struct {
		name string
		call func() error
	}{
		{"FetchFinancialBalance", func() error { _, e := s.FetchFinancialBalance(ctx, "x", now); return e }},
		{"FetchFinancialCashflow", func() error { _, e := s.FetchFinancialCashflow(ctx, "x", now); return e }},
		{"FetchFinancialIncome", func() error { _, e := s.FetchFinancialIncome(ctx, "x", now); return e }},
		{"FetchFinancialIndicator", func() error { _, e := s.FetchFinancialIndicator(ctx, "x", now); return e }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.call()
			if err == nil {
				t.Fatalf("%s should return error", c.name)
			}
			if !errors.Is(err, source.ErrNotImplemented) {
				t.Fatalf("%s should wrap ErrNotImplemented, got %v", c.name, err)
			}
			// G3.1: ErrNotImplemented is transient (Manager falls back to
			// tushare when akshare can't do a method). So these stubs
			// should now trigger fallback behavior.
			if !source.IsTransient(err) {
				t.Fatalf("%s should be TRANSIENT (so Manager falls back), got %v", c.name, err)
			}
		})
	}
}

func TestSource_Name(t *testing.T) {
	s := New(DefaultClientConfig(), nil)
	if s.Name() != "akshare" {
		t.Fatalf("expected name=akshare, got %q", s.Name())
	}
}
