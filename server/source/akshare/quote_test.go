package akshare

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// fakeQuoteServer mocks eastmoney push2 ulist.np.
func fakeQuoteServer(t *testing.T, status int, body string, assert func(r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if assert != nil {
			assert(r)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

// ---- FetchQuoteRealtime ----

func TestSource_FetchQuoteRealtime_Success(t *testing.T) {
	// 1 SH + 1 SZ. Prices in bps (f43=8910 means 89.10 yuan).
	body := `{
		"rc": 0, "rt": 6,
		"data": {
			"total": 2,
			"diff": [
				{
					"f12": "600000", "f14": "\u6d66\u53d1\u94f6\u884c",
					"f43": 8910, "f44": 9050, "f45": 8880, "f46": 8950,
					"f47": 1234567, "f48": 10987654.0,
					"f50": 100, "f51": 200,
					"f60": 8900, "f86": 1700000000,
					"f107": 1, "f168": 0.11, "f170": 8905, "f171": 8910
				},
				{
					"f12": "000001", "f14": "\u5e73\u5b89\u94f6\u884c",
					"f43": 1234, "f44": 1240, "f45": 1220, "f46": 1230,
					"f47": 987654, "f48": 9876543.0,
					"f50": 50, "f51": 60,
					"f60": 1200, "f86": 1700000000,
					"f107": 0, "f168": 2.83, "f170": 1230, "f171": 1234
				}
			]
		}
	}`

	var seenSecids string
	srv := fakeQuoteServer(t, 200, body, func(r *http.Request) {
		seenSecids = r.URL.Query().Get("secids")
	})
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	quotes, err := s.FetchQuoteRealtime(context.Background(), []string{"600000.SH", "000001.SZ"})
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(quotes) != 2 {
		t.Fatalf("expected 2 quotes, got %d", len(quotes))
	}
	if seenSecids != "1.600000,0.000001" {
		t.Errorf("expected secids=1.600000,0.000001, got %q", seenSecids)
	}

	// Verify SH quote (first by tsCode order; but row order may vary
	// since eastmoney sometimes shuffles). Build a map by tsCode.
	byCode := make(map[string]model.QuoteRealtime, len(quotes))
	for _, q := range quotes {
		byCode[q.TSCode] = q
	}

	sh := byCode["600000.SH"]
	if sh.TSCode != "600000.SH" {
		t.Errorf("sh ts_code wrong: %q", sh.TSCode)
	}
	// Price is /100 — f43=8910 → 89.10.
	if !sh.Price.Valid || sh.Price.Decimal.String() != "89.1" {
		t.Errorf("sh price wrong (want 89.1): %+v", sh.Price)
	}
	if !sh.PreClose.Valid || sh.PreClose.Decimal.String() != "89" {
		t.Errorf("sh pre_close wrong (want 89): %+v", sh.PreClose)
	}
	if !sh.Vol.Valid || sh.Vol.Decimal.String() != "1234567" {
		t.Errorf("sh vol wrong (want 1234567 手): %+v", sh.Vol)
	}
	if !sh.Bid1Vol.Valid || sh.Bid1Vol.Int64 != 100 {
		t.Errorf("sh bid1_vol wrong: %+v", sh.Bid1Vol)
	}
	if !sh.Ask1Vol.Valid || sh.Ask1Vol.Int64 != 200 {
		t.Errorf("sh ask1_vol wrong: %+v", sh.Ask1Vol)
	}
	if sh.SnapshotTime.IsZero() {
		t.Error("sh snapshot_time should be set (either f86 or now)")
	}

	sz := byCode["000001.SZ"]
	if !sz.Price.Valid || sz.Price.Decimal.String() != "12.34" {
		t.Errorf("sz price wrong (want 12.34): %+v", sz.Price)
	}
}

func TestSource_FetchQuoteRealtime_EmptyInput(t *testing.T) {
	s := New(DefaultClientConfig(), zap.NewNop())
	_, err := s.FetchQuoteRealtime(context.Background(), nil)
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("expected ErrNoData for empty input, got %v", err)
	}
}

func TestSource_FetchQuoteRealtime_BadTsCode(t *testing.T) {
	s := New(DefaultClientConfig(), zap.NewNop())
	_, err := s.FetchQuoteRealtime(context.Background(), []string{"600000.SH", "garbage"})
	if !errors.Is(err, source.ErrBadRequest) {
		t.Fatalf("expected ErrBadRequest, got %v", err)
	}
}

func TestSource_FetchQuoteRealtime_Empty(t *testing.T) {
	srv := fakeQuoteServer(t, 200, `{"rc":0,"rt":6,"data":{"total":0,"diff":[]}}`, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchQuoteRealtime(context.Background(), []string{"600000.SH"})
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("expected ErrNoData on empty diff, got %v", err)
	}
}

func TestSource_FetchQuoteRealtime_NonZeroRC(t *testing.T) {
	srv := fakeQuoteServer(t, 200, `{"rc":99,"rt":6}`, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchQuoteRealtime(context.Background(), []string{"600000.SH"})
	if !source.IsTransient(err) {
		t.Fatalf("expected transient on rc=99, got %v", err)
	}
}

func TestSource_FetchQuoteRealtime_GarbageJSON(t *testing.T) {
	srv := fakeQuoteServer(t, 200, "not json", nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchQuoteRealtime(context.Background(), []string{"600000.SH"})
	if !source.IsTransient(err) {
		t.Fatalf("expected transient on bad JSON, got %v", err)
	}
}

func TestSource_FetchQuoteRealtime_429RateLimited(t *testing.T) {
	srv := fakeQuoteServer(t, http.StatusTooManyRequests, "", nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchQuoteRealtime(context.Background(), []string{"600000.SH"})
	if !source.IsRetryable(err) {
		t.Fatalf("expected retryable on 429, got %v", err)
	}
}

func TestSource_FetchQuoteRealtime_Batches(t *testing.T) {
	// Requesting 75 codes should produce 2 HTTP calls (50 + 25).
	// We use a counter handler to verify.
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		// Return one row per call (just to make sure parsing doesn't crash).
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rc":0,"rt":6,"data":{"total":0,"diff":[]}}`))
	}))
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	codes := make([]string, 75)
	for i := range codes {
		// alternate SH / SZ so we have variety
		if i%2 == 0 {
			codes[i] = "600000.SH"
		} else {
			codes[i] = "000001.SZ"
		}
	}
	// Will return ErrNoData because we always return empty diff,
	// but the batch logic should still be exercised.
	_, err := s.FetchQuoteRealtime(context.Background(), codes)
	if !errors.Is(err, source.ErrNoData) {
		// Some responses may decode (we get empty rows -> no quotes ->
		// ErrNoData). Anything else is unexpected.
		t.Fatalf("expected ErrNoData, got %v", err)
	}
	if calls != 2 {
		t.Fatalf("expected 2 batched HTTP calls (50+25), got %d", calls)
	}
}

// guard: keep imports needed elsewhere in the file.
var _ = strings.TrimSpace
var _ = time.Second
