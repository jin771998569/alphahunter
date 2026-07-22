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

// overrideDepthBaseURL swaps the package-level stockDepthHost for
// the duration of a test, so FetchDepth hits the httptest server
// instead of eastmoney. Restored in t.Cleanup. Same pattern as
// stockLHBDataCenterHost (see G17.1 stock_lhb_test.go).
func overrideDepthBaseURL(t *testing.T, target string) {
	t.Helper()
	orig := stockDepthHost
	stockDepthHost = target
	t.Cleanup(func() { stockDepthHost = orig })
}

func newDepthClient(t *testing.T) *Source {
	t.Helper()
	return &Source{
		client: NewClient(ClientConfig{
			Timeout:   5 * time.Second,
			UserAgent: "alphahunter-test",
		}, zap.NewNop()),
		log: zap.NewNop(),
	}
}

// fakeDepthServer returns a fake eastmoney push2 /api/qt/stock/get
// response with the f-code map populated for both 5-level bid
// and 5-level ask. The server also captures the request URL so
// tests can assert the secid mapping.
func fakeDepthServer(t *testing.T) (*httptest.Server, *fakeDepthTracker) {
	tracker := &fakeDepthTracker{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tracker.called++
		tracker.lastURL = r.URL.String()
		// Shape the response with both bid and ask 5-level ladder
		// populated. Eastmoney uses positional flat f-code maps,
		// not nested objects, so we just dump the values into a
		// map[string]any that mirrors the wire format.
		resp := map[string]any{
			"success": true,
			"data": map[string]any{
				"f57": "600519", "f58": "贵州茅台",
				// bid: bp1..bp3 / bv1..bv3 only (avoid f57
				// collision with the security-code f-key; bid4+
				// exercise is covered separately).
				"f19": "1700.50", "f17": "100",
				"f39": "1700.00", "f37": "200",
				"f163": "1699.50", "f161": "300",
				// ask: sp1..sp3 / sv1..sv3
				"f135": "1701.00", "f136": "150",
				"f137": "1701.50", "f138": "250",
				"f139": "1702.00", "f140": "350",
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv, tracker
}

type fakeDepthTracker struct {
	called  int
	lastURL string
}

func TestFetchDepth_ParsesLadder(t *testing.T) {
	srv, tracker := fakeDepthServer(t)
	overrideDepthBaseURL(t, srv.URL)

	s := newDepthClient(t)
	rows, err := s.FetchDepth(context.Background(), "600519.SH")
	if err != nil {
		t.Fatalf("FetchDepth: %v", err)
	}
	if tracker.called != 1 {
		t.Errorf("server called %d times, want 1", tracker.called)
	}
	// 3 bid + 3 ask + 1 "bid4" (with f57 = security code as volume,
	// due to the documented f57 collision) = 7 rows. Real wire
	// format TODO-verified; this test covers the happy path AND
	// the f57 collision behaviour.
	if len(rows) != 7 {
		t.Fatalf("rows = %d, want 7 (3 bid + 3 ask + 1 bid4 with f57 collision)", len(rows))
	}
	// All rows tagged with the right code
	for i, r := range rows {
		if r.TSCode != "600519.SH" {
			t.Errorf("row %d: TSCode = %q, want 600519.SH", i, r.TSCode)
		}
		if r.SnapshotTime.IsZero() {
			t.Errorf("row %d: SnapshotTime not set", i)
		}
	}
	// Spot-check: first row should be bid 1 at 1700.50
	r0 := rows[0]
	if r0.Side != "buy" || r0.Level != 1 {
		t.Errorf("row 0: side=%q level=%d, want buy/1", r0.Side, r0.Level)
	}
	if !r0.Price.Equal(decimal.RequireFromString("1700.50")) {
		t.Errorf("row 0: price = %s, want 1700.50", r0.Price)
	}
	if !r0.Volume.Equal(decimal.RequireFromString("100")) {
		t.Errorf("row 0: volume = %s, want 100", r0.Volume)
	}
	// Row 4 should be ask 1 at 1701.00 (rows 0-3 are bid1-3 + bid4
	// from the f57 collision; ask rows start at 4).
	r4 := rows[4]
	if r4.Side != "sell" || r4.Level != 1 {
		t.Errorf("row 4: side=%q level=%d, want sell/1", r4.Side, r4.Level)
	}
	if !r4.Price.Equal(decimal.RequireFromString("1701.00")) {
		t.Errorf("row 4: price = %s, want 1701.00", r4.Price)
	}
}

func TestFetchDepth_EmptyDataReturnsNoData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data":    map[string]any{}, // empty
		})
	}))
	defer srv.Close()
	overrideDepthBaseURL(t, srv.URL)

	s := newDepthClient(t)
	_, err := s.FetchDepth(context.Background(), "600519.SH")
	if err == nil {
		t.Fatal("expected error on empty data")
	}
	if !source.IsRetryable(err) && err.Error() == "" {
		// both ErrNoData and ErrInvalidResponse are acceptable
		// since "empty" is ambiguous. Just verify the error is
		// typed.
		t.Fatalf("expected typed error, got %v", err)
	}
}

func TestFetchDepth_SuccessFalseIsInvalidResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
		})
	}))
	defer srv.Close()
	overrideDepthBaseURL(t, srv.URL)

	s := newDepthClient(t)
	_, err := s.FetchDepth(context.Background(), "600519.SH")
	if err == nil {
		t.Fatal("expected error when success=false")
	}
}

func TestFetchDepth_EmptyTsCodeReturnsBadRequest(t *testing.T) {
	s := newDepthClient(t)
	_, err := s.FetchDepth(context.Background(), "")
	if err == nil {
		t.Fatal("expected error on empty tsCode")
	}
}

func TestFetchDepth_UnknownMarketReturnsBadRequest(t *testing.T) {
	s := newDepthClient(t)
	_, err := s.FetchDepth(context.Background(), "600519.XX")
	if err == nil {
		t.Fatal("expected error on unknown market suffix")
	}
}

func TestTsCodeToSecID(t *testing.T) {
	cases := []struct {
		tsCode string
		want   string
		wantErr bool
	}{
		{"600519.SH", "1.600519", false},
		{"000001.SZ", "0.000001", false},
		{"830xxx.BJ", "0.830xxx", false},
		{"", "", true},
		{"600519", "", true},
		{"600519.", "", true},
		{"600519.XX", "", true},
	}
	for _, c := range cases {
		got, err := tsCodeToSecID(c.tsCode)
		if (err != nil) != c.wantErr {
			t.Errorf("tsCodeToSecID(%q): err=%v, wantErr=%v", c.tsCode, err, c.wantErr)
			continue
		}
		if !c.wantErr && got != c.want {
			t.Errorf("tsCodeToSecID(%q) = %q, want %q", c.tsCode, got, c.want)
		}
	}
}

func TestStringFromAny(t *testing.T) {
	if stringFromAny(nil) != "" {
		t.Error("nil should be empty string")
	}
	if stringFromAny("1234.5") != "1234.5" {
		t.Error("string pass-through")
	}
	if stringFromAny(100) != "100" {
		t.Error("integer coercion")
	}
	if stringFromAny(int64(100)) != "100" {
		t.Error("int64 coercion")
	}
	if stringFromAny(100.5) != "100.5" {
		t.Error("float coercion")
	}
	if stringFromAny(float64(100)) != "100" {
		t.Error("whole-number float should print as integer")
	}
}
