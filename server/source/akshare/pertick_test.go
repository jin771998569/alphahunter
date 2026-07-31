package akshare

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/core/metrics"
	"alphahunter/source"
)

// newPerTickClient builds an akshare Source wired to the given
// httptest server base (so FetchPerTick hits the test server,
// not the real push2his). Mirrors newPerFillClient so the
// test infrastructure is symmetric across the two realtime
// endpoints.
func newPerTickClient(t *testing.T, base string) (*Source, func()) {
	t.Helper()
	s := &Source{
		client: NewClient(ClientConfig{
			Timeout:   5 * time.Second,
			UserAgent: "alphahunter-test",
		}, zap.NewNop()),
		log: zap.NewNop(),
	}
	restore := pointClientAtTestServer(t, s, base)
	return s, restore
}

// fakePerTickServer returns a fake eastmoney push2his
// details/get endpoint that always returns the supplied
// body. Tests can also assert the URL via the assert
// callback.
func fakePerTickServer(t *testing.T, status int, body string, assert func(r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if assert != nil {
			assert(r)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

// ---- URL builder tests ----

func TestPerTickPath(t *testing.T) {
	got := pertickPath("1.600519", 1000)
	// We expect path-only (no host); the client's configured
	// base supplies the host. This mirrors klinePath's
	// pattern.
	if !strings.HasPrefix(got, "/api/qt/stock/details/get?") {
		t.Errorf("path prefix wrong: %s", got)
	}
	if !strings.Contains(got, "secid=1.600519") {
		t.Errorf("missing secid: %s", got)
	}
	if !strings.Contains(got, "fields1=f1,f2,f3,f4") {
		t.Errorf("missing fields1: %s", got)
	}
	if !strings.Contains(got, "fields2=f51,f52,f53,f54,f55") {
		t.Errorf("missing fields2: %s", got)
	}
	if !strings.Contains(got, "pos=-0") {
		t.Errorf("missing pos=-0: %s", got)
	}
	if !strings.Contains(got, "lmt=1000") {
		t.Errorf("missing lmt: %s", got)
	}
}

// ---- Parser tests (parsePerTickRows) ----

// makeTickRow builds a per-tick CSV line in eastmoney's
// details/get format. cols 0..9 mirrors the upstream wire
// format; callers can override individual fields (especially
// the trailing direction field at col 6) to exercise parser
// edge cases.
func makeTickRow(time, tradeType, price, avgPrice, volume, amount string) string {
	// 9 fields total; cols 6-8 are change_rate,
	// change_amount, turnover_rate (we don't parse them).
	return time + "," + tradeType + "," + price + "," + avgPrice + "," + volume + "," + amount + ",0.5,500,0.1"
}

func TestParsePerTickRows_Basic(t *testing.T) {
	// 3 normal trades at increasing times, all above
	// threshold (10万).
	blob := strings.Join([]string{
		makeTickRow("09:30:03", "1", "1850.00", "1850.00", "1.00", "200000.00"),
		makeTickRow("09:30:06", "1", "1849.50", "1849.50", "2.00", "300000.00"),
		makeTickRow("09:30:10", "1", "1850.10", "1850.10", "0.50", "150000.00"),
	}, "\n")
	since := time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)
	rows, parseErrs := parsePerTickRows("600519.SH", blob, since)
	if parseErrs != 0 {
		t.Errorf("parseErrs = %d, want 0", parseErrs)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	// Verify the first row's fields.
	first := rows[0]
	if first.TSCode != "600519.SH" {
		t.Errorf("TSCode = %q, want 600519.SH", first.TSCode)
	}
	if first.OrderType != "per_tick" {
		t.Errorf("OrderType = %q, want per_tick", first.OrderType)
	}
	if first.Tier != "200k" {
		// 200k amount falls in the 10万-50万 band → "200k"
		// per classifyPerTickTier.
		t.Errorf("Tier = %q, want 200k (200k between 10万 and 50万)", first.Tier)
	}
	// Price should round-trip as decimal.
	expectedPrice, _ := decimal.NewFromString("1850.00")
	if !first.Price.Equal(expectedPrice) {
		t.Errorf("Price = %s, want 1850.00", first.Price.String())
	}
}

func TestParsePerTickRows_FilterBelowThreshold(t *testing.T) {
	// Mix of above + below threshold.
	blob := strings.Join([]string{
		makeTickRow("09:30:03", "1", "100.00", "100.00", "1.00", "100.00"),     // 100 元, below
		makeTickRow("09:30:06", "1", "100.00", "100.00", "2000.00", "200000.00"), // 20万, above
		makeTickRow("09:30:10", "1", "100.00", "100.00", "500.00", "50000.00"),   // 5万, below
	}, "\n")
	since := time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)
	rows, _ := parsePerTickRows("X.SH", blob, since)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 (only the 20万 row)", len(rows))
	}
	if rows[0].Amount.LessThan(decimal.RequireFromString("100000")) {
		t.Errorf("kept row below 10万: %s", rows[0].Amount.String())
	}
}

func TestParsePerTickRows_SkipCallAuctionAndCancel(t *testing.T) {
	// type=4 (call auction) and type=2 (cancel) must be
	// dropped, even when the amount would otherwise pass.
	blob := strings.Join([]string{
		makeTickRow("09:15:00", "4", "1849.00", "1849.00", "100.00", "184900.00"), // call_auction, skip
		makeTickRow("09:30:03", "1", "1850.00", "1850.00", "1.00", "185000.00"),   // normal, keep
		makeTickRow("09:30:06", "2", "1849.50", "1849.50", "2.00", "369900.00"),   // cancel, skip
	}, "\n")
	since := time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)
	rows, _ := parsePerTickRows("X.SH", blob, since)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 (only the type=1 normal trade)", len(rows))
	}
}

func TestParsePerTickRows_SinceFilter(t *testing.T) {
	// 3 rows; since=09:30:06 should drop the first.
	blob := strings.Join([]string{
		makeTickRow("09:30:03", "1", "100.00", "100.00", "1000.00", "200000.00"),
		makeTickRow("09:30:06", "1", "100.00", "100.00", "1000.00", "200000.00"),
		makeTickRow("09:30:10", "1", "100.00", "100.00", "1000.00", "200000.00"),
	}, "\n")
	since := time.Date(0, 1, 1, 9, 30, 6, 0, time.UTC)
	rows, _ := parsePerTickRows("X.SH", blob, since)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (since filter drops the 09:30:03 row)", len(rows))
	}
	if rows[0].TradeTime.Hour() != 9 || rows[0].TradeTime.Minute() != 30 || rows[0].TradeTime.Second() != 6 {
		t.Errorf("first row = %v, want 09:30:06", rows[0].TradeTime)
	}
}

func TestParsePerTickRows_SideFromDirection(t *testing.T) {
	// Build rows with explicit direction col 6 values
	// (eastmoney "1" = buy, "2" = sell). The base
	// makeTickRow pads with "0.5,500,0.1" — we need to
	// override col 6 specifically.
	blob := strings.Join([]string{
		"09:30:03,1,100.00,100.00,1000.00,200000.00,1,500,0.1",   // direction=1 → buy
		"09:30:06,1,100.00,100.00,1000.00,200000.00,2,500,0.1",   // direction=2 → sell
		"09:30:10,1,100.00,100.00,1000.00,200000.00,0,500,0.1",   // direction=0 → ""
		"09:30:14,1,100.00,100.00,1000.00,200000.00,9,500,0.1",   // direction=9 → "" (unknown)
	}, "\n")
	since := time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)
	rows, _ := parsePerTickRows("X.SH", blob, since)
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	if rows[0].Side != "buy" {
		t.Errorf("row 0 side = %q, want buy", rows[0].Side)
	}
	if rows[1].Side != "sell" {
		t.Errorf("row 1 side = %q, want sell", rows[1].Side)
	}
	if rows[2].Side != "" {
		t.Errorf("row 2 side = %q, want \"\" (neutral)", rows[2].Side)
	}
	if rows[3].Side != "" {
		t.Errorf("row 3 side = %q, want \"\" (unknown direction)", rows[3].Side)
	}
}

func TestParsePerTickRows_TierClassification(t *testing.T) {
	// 5m / 1m / 500k / 200k boundaries.
	blob := strings.Join([]string{
		makeTickRow("09:30:03", "1", "100.00", "100.00", "50000.00", "6000000.00"), // 600万 → 5m
		makeTickRow("09:30:06", "1", "100.00", "100.00", "10000.00", "1500000.00"), // 150万 → 1m
		makeTickRow("09:30:10", "1", "100.00", "100.00", "5000.00", "800000.00"),   // 80万 → 500k
		makeTickRow("09:30:14", "1", "100.00", "100.00", "1000.00", "150000.00"),   // 15万 → 200k
	}, "\n")
	since := time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)
	rows, _ := parsePerTickRows("X.SH", blob, since)
	wantTiers := []string{"5m", "1m", "500k", "200k"}
	for i, want := range wantTiers {
		if rows[i].Tier != want {
			t.Errorf("row %d tier = %q, want %q (amount %s)",
				i, rows[i].Tier, want, rows[i].Amount.String())
		}
	}
}

func TestParsePerTickRows_MalformedLines(t *testing.T) {
	// Mix of valid + malformed. parseErrs should be 2
	// (short fields + bad time); the 1 valid row should be
	// returned.
	blob := "09:30:03,1,100,100\n" + // too few fields → parseErr
		"notatime,1,100,100,1000,200000\n" + // bad time → parseErr
		"09:30:10,1,100,100,1000,200000,1,500,0.1\n" // valid
	rows, parseErrs := parsePerTickRows("X.SH", blob, time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC))
	if parseErrs != 2 {
		t.Errorf("parseErrs = %d, want 2", parseErrs)
	}
	if len(rows) != 1 {
		t.Errorf("rows = %d, want 1 (the valid one)", len(rows))
	}
}

func TestParsePerTickRows_Empty(t *testing.T) {
	rows, parseErrs := parsePerTickRows("X.SH", "", time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC))
	if len(rows) != 0 {
		t.Errorf("rows = %d, want 0", len(rows))
	}
	if parseErrs != 0 {
		t.Errorf("parseErrs = %d, want 0", parseErrs)
	}
}

func TestParseHHMMSS(t *testing.T) {
	cases := []struct {
		in     string
		h, m, s int
		ok     bool
	}{
		{"09:30:03", 9, 30, 3, true},
		{"13:00:00", 13, 0, 0, true},
		{"00:00:00", 0, 0, 0, true},
		{"23:59:59", 23, 59, 59, true},
		{"bad", 0, 0, 0, false},
		// Note: parseHHMMSS is currently lenient about
		// single-digit fields ("9:30:3" works). Eastmoney's
		// wire format is always zero-padded, so a strict
		// parser would be better — but for now we accept
		// both. If a future phase tightens this, the
		// case below will need to flip to expected=false.
		{"9:30:3", 9, 30, 3, true},
		{"24:00:00", 0, 0, 0, false},
		{"09:60:00", 0, 0, 0, false},
		{"09:30:60", 0, 0, 0, false},
		{"", 0, 0, 0, false},
		{"09:30", 0, 0, 0, false},
	}
	for _, c := range cases {
		h, m, s, ok := parseHHMMSS(c.in)
		if h != c.h || m != c.m || s != c.s || ok != c.ok {
			t.Errorf("parseHHMMSS(%q) = (%d, %d, %d, %v), want (%d, %d, %d, %v)",
				c.in, h, m, s, ok, c.h, c.m, c.s, ok)
		}
	}
}

// ---- End-to-end FetchPerTick (via httptest) ----

func TestFetchPerTick_BasicSuccess(t *testing.T) {
	// JSON's `details` field is a string with `\n`-separated
	// CSV tick rows. Use backtick-escaped \n in the test
	// fixture (not raw newlines — those would make the
	// response invalid JSON).
	blob := `{"rc":0,"data":{"code":"600519","name":"贵州茅台","details":"` +
		makeTickRow("09:30:03", "1", "1850.00", "1850.00", "1.00", "200000.00") + `\n` +
		makeTickRow("09:30:06", "1", "1849.50", "1849.50", "2.00", "300000.00") + `\n` +
		`"}}`
	srv := fakePerTickServer(t, 200, blob, func(r *http.Request) {
		if !strings.Contains(r.URL.Path, "/api/qt/stock/details/get") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if !strings.Contains(r.URL.RawQuery, "secid=1.600519") {
			t.Errorf("missing secid: %s", r.URL.RawQuery)
		}
	})
	defer srv.Close()
	s, restore := newPerTickClient(t, srv.URL)
	defer restore()

	rows, err := s.FetchPerTick(context.Background(), "600519.SH", time.Date(0, 1, 1, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("FetchPerTick: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
}

func TestFetchPerTick_AfterHoursEmpty(t *testing.T) {
	// Eastmoney returns details="" outside market hours.
	// We must surface this as ErrNoData, not ErrInvalidResponse,
	// so the poller can distinguish from transport failure.
	blob := `{"rc":0,"data":{"code":"600519","name":"","details":""}}`
	srv := fakePerTickServer(t, 200, blob, nil)
	defer srv.Close()
	s, restore := newPerTickClient(t, srv.URL)
	defer restore()

	_, err := s.FetchPerTick(context.Background(), "600519.SH", time.Time{})
	if err == nil {
		t.Fatal("expected error for empty details")
	}
	if !errIsNoData(err) {
		t.Errorf("err = %v, want ErrNoData", err)
	}
}

func TestFetchPerTick_AllFilteredBelowThreshold(t *testing.T) {
	// All rows below the 10万 threshold → ErrNoData.
	blob := `{"rc":0,"data":{"code":"X","name":"","details":"` +
		makeTickRow("09:30:03", "1", "100.00", "100.00", "100.00", "5000.00") + `\n` +
		makeTickRow("09:30:06", "1", "100.00", "100.00", "200.00", "8000.00") + `\n` +
		`"}}`
	srv := fakePerTickServer(t, 200, blob, nil)
	defer srv.Close()
	s, restore := newPerTickClient(t, srv.URL)
	defer restore()

	_, err := s.FetchPerTick(context.Background(), "X.SH", time.Date(0, 1, 1, 9, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("expected error for all-below-threshold")
	}
	if !errIsNoData(err) {
		t.Errorf("err = %v, want ErrNoData", err)
	}
}

func TestFetchPerTick_NonZeroRC(t *testing.T) {
	// Eastmoney returns rc=non-zero for transport errors
	// (auth failure, rate limit, etc.). We surface as
	// ErrInvalidResponse so the manager's trySources
	// classifies it as transient and falls back to the
	// next source.
	blob := `{"rc":403,"data":null}`
	srv := fakePerTickServer(t, 200, blob, nil)
	defer srv.Close()
	s, restore := newPerTickClient(t, srv.URL)
	defer restore()

	_, err := s.FetchPerTick(context.Background(), "X.SH", time.Time{})
	if err == nil {
		t.Fatal("expected error for non-zero rc")
	}
	if !errIsInvalidResponse(err) {
		t.Errorf("err = %v, want ErrInvalidResponse", err)
	}
}

func TestFetchPerTick_BadJSON(t *testing.T) {
	srv := fakePerTickServer(t, 200, "not-json{", nil)
	defer srv.Close()
	s, restore := newPerTickClient(t, srv.URL)
	defer restore()

	_, err := s.FetchPerTick(context.Background(), "X.SH", time.Time{})
	if err == nil {
		t.Fatal("expected error for bad JSON")
	}
	if !errIsInvalidResponse(err) {
		t.Errorf("err = %v, want ErrInvalidResponse", err)
	}
}

func TestFetchPerTick_BadTSCode(t *testing.T) {
	s, _ := newPerTickClient(t, "http://unused")
	_, err := s.FetchPerTick(context.Background(), "", time.Time{})
	if err == nil {
		t.Fatal("expected error for empty tsCode")
	}
	if !errIsBadRequest(err) {
		t.Errorf("err = %v, want ErrBadRequest", err)
	}
}

func TestFetchPerTick_TransportError(t *testing.T) {
	// Use a non-routable URL to force a transport error.
	s, _ := newPerTickClient(t, "http://127.0.0.1:1")
	_, err := s.FetchPerTick(context.Background(), "X.SH", time.Time{})
	if err == nil {
		t.Fatal("expected error for transport failure")
	}
	if !errIsSourceUnavailable(err) {
		t.Errorf("err = %v, want ErrSourceUnavailable", err)
	}
}

// ---- classifyPerTickTier boundary tests ----

func TestClassifyPerTickTier(t *testing.T) {
	cases := []struct {
		amount string
		want   string
	}{
		{"6000000", "5m"},   // 600万
		{"5000000", "5m"},   // 500万 (boundary)
		{"1000000", "1m"},   // 100万 (boundary)
		{"999999", "500k"},  // 99.99万
		{"500000", "500k"},  // 50万 (boundary)
		{"499999", "200k"},  // 49.99万
		{"100000", "200k"},  // 10万 (lowest per-tick threshold)
	}
	for _, c := range cases {
		amount, _ := decimal.NewFromString(c.amount)
		got := classifyPerTickTier(amount)
		if got != c.want {
			t.Errorf("classifyPerTickTier(%s) = %q, want %q", c.amount, got, c.want)
		}
	}
}

// ---- Metric assertions ----

func TestFetchPerTick_MetricsRecorded(t *testing.T) {
	blob := `{"rc":0,"data":{"code":"X","name":"","details":"` +
		makeTickRow("09:30:03", "1", "100.00", "100.00", "1000.00", "200000.00") + `\n` +
		`"}}`
	srv := fakePerTickServer(t, 200, blob, nil)
	defer srv.Close()
	s, restore := newPerTickClient(t, srv.URL)
	defer restore()

	// Read the before-value so we can assert the increment
	// (not the absolute value, since other tests in the
	// same suite may have incremented it).
	before := counterValue(t, metrics.PerFillCallsTotal, s.Name(), "ok")

	_, err := s.FetchPerTick(context.Background(), "X.SH", time.Date(0, 1, 1, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("FetchPerTick: %v", err)
	}
	after := counterValue(t, metrics.PerFillCallsTotal, s.Name(), "ok")
	if after-before != 1 {
		t.Errorf("PerFillCallsTotal ok delta = %v, want 1", after-before)
	}
}

// errIsXxx helpers wrap errors.Is for cleaner test asserts.
// We don't import errors here directly because the rest of
// the file is structured around the source.Source
// sentinels; this section wraps the standard errors.Is.
func errIsNoData(err error) bool            { return errors.Is(err, source.ErrNoData) }
func errIsInvalidResponse(err error) bool   { return errors.Is(err, source.ErrInvalidResponse) }
func errIsBadRequest(err error) bool        { return errors.Is(err, source.ErrBadRequest) }
func errIsSourceUnavailable(err error) bool { return errors.Is(err, source.ErrSourceUnavailable) }
