package akshare

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/core/metrics"
	"alphahunter/source"
)

// newPerFillClient builds an akshare Source wired to the given
// httptest server base (so FetchPerFill hits the test server, not
// the real push2his). Restored via t.Cleanup via the returned func.
func newPerFillClient(t *testing.T, base string) (*Source, func()) {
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

// fakePerFillServer returns a fake eastmoney push2his kline
// (1-min) endpoint that always returns the supplied body. Tests
// can also assert the URL via the assert callback.
func fakePerFillServer(t *testing.T, status int, body string, assert func(r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if assert != nil {
			assert(r)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

// buildKlineCSV constructs one 1-min kline row in the upstream
// CSV format: date, open, close, high, low, vol, amount, [4 unused].
// `barTime` is rounded to the minute.
func buildKlineCSV(barTime time.Time, open, close, amount string) string {
	barTime = barTime.Truncate(time.Minute)
	return barTime.Format("2006-01-02 15:04") + "," +
		open + "," + close + "," + // open, close
		open + "," + close + "," + // high, low (use open/close as approximation)
		"1000," + // vol (unused for amount filter)
		amount + "," +
		"0.5,0.0,0.0,0.0" // amplitude, pct, change, turnover (unused)
}

// ---- TestPerFill_BasicSuccess ----

func TestPerFill_BasicSuccess(t *testing.T) {
	// Three 1-min bars, two above 100 万 threshold, one below.
	// Expect: 2 rows emitted (the two above-threshold bars).
	base := time.Date(2026, 7, 28, 9, 30, 0, 0, time.Local)
	body := `{"rc":0,"rt":6,"data":{"code":"600519","name":"\u8d35\u5dde\u8305\u53f0","klines":[` +
		"\"" + buildKlineCSV(base, "1290.00", "1291.50", "5000000.00") + "\"," + // 500 万 → 5m
		"\"" + buildKlineCSV(base.Add(time.Minute), "1291.00", "1290.50", "1500000.00") + "\"," + // 150 万 → 1m
		"\"" + buildKlineCSV(base.Add(2*time.Minute), "1290.00", "1290.00", "50000.00") + "\"" + // 5 万 → 跳过 (below 100 万)
		`]}}`

	srv := fakePerFillServer(t, 200, body, nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	// since=base (no bars before base) — all qualifying bars returned
	rows, err := s.FetchPerFill(context.Background(), "600519.SH", base)
	if err != nil {
		t.Fatalf("FetchPerFill: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2 (500万 + 150万 qualify, 5万 skipped)", len(rows))
	}
	if rows[0].Tier != "5m" {
		t.Errorf("rows[0].Tier = %q, want \"5m\"", rows[0].Tier)
	}
	if rows[1].Tier != "1m" {
		t.Errorf("rows[1].Tier = %q, want \"1m\"", rows[1].Tier)
	}
	if rows[0].OrderType != "1min_kline" {
		t.Errorf("OrderType = %q, want \"1min_kline\"", rows[0].OrderType)
	}
	// Side inference: first bar close > open → buy; second bar close < open → sell
	if rows[0].Side != "buy" {
		t.Errorf("rows[0].Side = %q, want \"buy\" (close 1291.50 > open 1290.00)", rows[0].Side)
	}
	if rows[1].Side != "sell" {
		t.Errorf("rows[1].Side = %q, want \"sell\" (close 1290.50 < open 1291.00)", rows[1].Side)
	}
}

// ---- TestPerFill_SinceFilter ----

func TestPerFill_SinceFilter(t *testing.T) {
	// 4 bars at 09:30, 09:31, 09:32, 09:33 — all above 100 万.
	// since=09:32 → expect 2 rows (09:30 + 09:31 dropped).
	base := time.Date(2026, 7, 28, 9, 30, 0, 0, time.Local)
	cells := []string{
		"\"" + buildKlineCSV(base, "1290.00", "1291.00", "2000000.00") + "\"",
		"\"" + buildKlineCSV(base.Add(time.Minute), "1291.00", "1292.00", "2000000.00") + "\"",
		"\"" + buildKlineCSV(base.Add(2*time.Minute), "1292.00", "1293.00", "2000000.00") + "\"",
		"\"" + buildKlineCSV(base.Add(3*time.Minute), "1293.00", "1294.00", "2000000.00") + "\"",
	}
	body := `{"rc":0,"rt":6,"data":{"code":"600519","klines":[` + strings.Join(cells, ",") + `]}}`

	srv := fakePerFillServer(t, 200, body, nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	rows, err := s.FetchPerFill(context.Background(), "600519.SH", base.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("FetchPerFill: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2 (since filter dropped first 2)", len(rows))
	}
	if !rows[0].TradeTime.Equal(base.Add(2 * time.Minute)) {
		t.Errorf("rows[0].TradeTime = %s, want %s", rows[0].TradeTime, base.Add(2*time.Minute))
	}
	if !rows[1].TradeTime.Equal(base.Add(3 * time.Minute)) {
		t.Errorf("rows[1].TradeTime = %s, want %s", rows[1].TradeTime, base.Add(3*time.Minute))
	}
}

// ---- TestPerFill_AmountBelowThreshold ----

func TestPerFill_AmountBelowThreshold(t *testing.T) {
	// All bars below 50 万 → ErrNoData (filter dropped everything).
	base := time.Date(2026, 7, 28, 9, 30, 0, 0, time.Local)
	body := `{"rc":0,"rt":6,"data":{"code":"600519","klines":[` +
		"\"" + buildKlineCSV(base, "1290.00", "1291.00", "400000.00") + "\"," + // 40 万
		"\"" + buildKlineCSV(base.Add(time.Minute), "1291.00", "1290.50", "100000.00") + "\"" + // 10 万
		`]}}`

	srv := fakePerFillServer(t, 200, body, nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	_, err := s.FetchPerFill(context.Background(), "600519.SH", base)
	if err == nil {
		t.Fatal("expected error when all bars below threshold")
	}
	if !errors.Is(err, source.ErrNoData) {
		t.Errorf("err = %v, want ErrNoData (filter dropped all)", err)
	}
}

// ---- TestPerFill_TierBoundaries ----

func TestPerFill_TierBoundaries(t *testing.T) {
	// 4 bars at exactly each tier threshold:
	//   500 万 → 5m
	//   100 万 → 1m  (boundary: >= 100 万 qualifies)
	//   50 万  → 500k
	//   19.99 万 → skipped (below 100 万 perFillMinAmount)
	base := time.Date(2026, 7, 28, 9, 30, 0, 0, time.Local)
	cells := []string{
		"\"" + buildKlineCSV(base, "100.00", "101.00", "5000000.00") + "\"",                   // 500 万
		"\"" + buildKlineCSV(base.Add(time.Minute), "100.00", "101.00", "1000000.00") + "\"",  // 100 万
		"\"" + buildKlineCSV(base.Add(2*time.Minute), "100.00", "101.00", "500000.00") + "\"", // 50 万
		"\"" + buildKlineCSV(base.Add(3*time.Minute), "100.00", "101.00", "199900.00") + "\"", // 19.99 万
	}
	body := `{"rc":0,"rt":6,"data":{"code":"600519","klines":[` + strings.Join(cells, ",") + `]}}`

	srv := fakePerFillServer(t, 200, body, nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	rows, err := s.FetchPerFill(context.Background(), "600519.SH", base)
	if err != nil {
		t.Fatalf("FetchPerFill: %v", err)
	}
	// 3 qualifying rows (500 万 / 100 万 / 50 万), 19.99 万 skipped
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3 (199.9K below threshold)", len(rows))
	}
	wantTiers := []string{"5m", "1m", "500k"}
	for i, want := range wantTiers {
		if rows[i].Tier != want {
			t.Errorf("rows[%d].Tier = %q, want %q", i, rows[i].Tier, want)
		}
	}
}

// ---- TestPerFill_ZeroSinceUsesDefault ----

func TestPerFill_ZeroSinceUsesDefault(t *testing.T) {
	// since=zero → server-side filter uses perFillSinceDefault
	// (30 min). The function doesn't error; the wire is hit
	// regardless (since is just a client-side filter). We just
	// verify no panic + at least the most recent bar comes back.
	base := time.Now().Add(-5 * time.Minute).Truncate(time.Minute)
	body := `{"rc":0,"rt":6,"data":{"code":"600519","klines":[` +
		"\"" + buildKlineCSV(base, "1290.00", "1291.00", "2000000.00") + "\"" +
		`]}}`

	srv := fakePerFillServer(t, 200, body, nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	rows, err := s.FetchPerFill(context.Background(), "600519.SH", time.Time{})
	if err != nil {
		t.Fatalf("FetchPerFill with since=zero: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("expected at least 1 row")
	}
}

// ---- TestPerFill_EmptyResponse ----

func TestPerFill_EmptyResponse(t *testing.T) {
	body := `{"rc":0,"rt":6,"data":{"code":"600519","klines":[]}}`
	srv := fakePerFillServer(t, 200, body, nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	_, err := s.FetchPerFill(context.Background(), "600519.SH", time.Time{})
	if !errors.Is(err, source.ErrNoData) {
		t.Errorf("err = %v, want ErrNoData on empty klines", err)
	}
}

// ---- TestPerFill_BadTsCode ----

func TestPerFill_BadTsCode(t *testing.T) {
	s, _ := newPerFillClient(t, "http://unused")
	_, err := s.FetchPerFill(context.Background(), "no-dot", time.Time{})
	if !errors.Is(err, source.ErrBadRequest) {
		t.Errorf("err = %v, want ErrBadRequest on malformed ts_code", err)
	}
}

// ---- TestPerFill_NonZeroRC ----

func TestPerFill_NonZeroRC(t *testing.T) {
	srv := fakePerFillServer(t, 200, `{"rc":102,"rt":1,"data":null}`, nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	_, err := s.FetchPerFill(context.Background(), "600519.SH", time.Time{})
	if !errors.Is(err, source.ErrInvalidResponse) {
		t.Errorf("err = %v, want ErrInvalidResponse on non-zero rc", err)
	}
}

// ---- TestPerFill_MalformedRowSkipped ----

func TestPerFill_MalformedRowSkipped(t *testing.T) {
	// One well-formed row, one truncated (only 3 columns).
	base := time.Date(2026, 7, 28, 9, 30, 0, 0, time.Local)
	body := `{"rc":0,"rt":6,"data":{"code":"600519","klines":[` +
		"\"" + buildKlineCSV(base, "1290.00", "1291.00", "2000000.00") + "\"," +
		`"malformed,row,only-three"` +
		`]}}`

	srv := fakePerFillServer(t, 200, body, nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	rows, err := s.FetchPerFill(context.Background(), "600519.SH", base)
	if err != nil {
		t.Fatalf("FetchPerFill: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1 (malformed row skipped)", len(rows))
	}
}

// ---- TestPerFill_HTTPFailure ----

func TestPerFill_HTTPFailure(t *testing.T) {
	srv := fakePerFillServer(t, 503, "", nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	_, err := s.FetchPerFill(context.Background(), "600519.SH", time.Time{})
	if !errors.Is(err, source.ErrSourceUnavailable) {
		t.Errorf("err = %v, want ErrSourceUnavailable on 503", err)
	}
}

// ---- TestClassifyPerFillTier + TestInferPerFillSide (unit) ----

func TestClassifyPerFillTier(t *testing.T) {
	cases := []struct {
		amount string
		want   string
	}{
		{"5000000", "5m"},  // 500 万
		{"4999999", "1m"},  // just below 500 万
		{"1000000", "1m"},  // 100 万 (boundary)
		{"999999", "500k"}, // just below 100 万
		{"500000", "500k"}, // 50 万
		{"499999", "200k"}, // just below 50 万
		{"0", "200k"},      // zero
	}
	for _, c := range cases {
		t.Run(c.amount, func(t *testing.T) {
			amt, _ := decimal.NewFromString(c.amount)
			got := classifyPerFillTier(amt)
			if got != c.want {
				t.Errorf("classifyPerFillTier(%s) = %q, want %q", c.amount, got, c.want)
			}
		})
	}
}

func TestInferPerFillSide(t *testing.T) {
	cases := []struct {
		name     string
		open     string
		close    string
		wantSide string
	}{
		{"up_bar", "100.00", "101.00", "buy"},
		{"down_bar", "101.00", "100.00", "sell"},
		{"flat_bar", "100.00", "100.00", ""},
		{"zero_zero", "0", "0", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o, _ := decimal.NewFromString(c.open)
			cl, _ := decimal.NewFromString(c.close)
			got := inferPerFillSide(o, cl)
			if got != c.wantSide {
				t.Errorf("inferPerFillSide(%s, %s) = %q, want %q", c.open, c.close, got, c.wantSide)
			}
		})
	}
}

// ---- G22.5.a: per-fill metrics tests ----

func TestPerFill_Metrics_EmittedAndFiltered(t *testing.T) {
	// Verify PerFillBarsTotal{outcome=...} gets the right
	// increments across emitted / filtered_below_threshold /
	// filtered_since / parse_error cases.
	//
	// To hit ALL four outcomes we need at least one bar
	// per outcome. Since-filter applies BEFORE threshold
	// filter (parsePerFillRows order), so a "below
	// threshold" bar must be inside the since window to
	// register as filtered_below_threshold rather than
	// filtered_since.
	metrics.PerFillBarsTotal.Reset()
	metrics.PerFillCallsTotal.Reset()
	metrics.PerFillLastBarTimestamp.Reset()

	base := time.Date(2026, 7, 28, 9, 30, 0, 0, time.Local)
	cells := []string{
		"\"" + buildKlineCSV(base, "1290.00", "1291.00", "2000000.00") + "\"",                   // filtered_since (before 09:32)
		"\"" + buildKlineCSV(base.Add(time.Minute), "1291.00", "1292.00", "500000.00") + "\"",   // emitted (09:31 >= 09:31 since; 50万 >= 50万 threshold)
		"\"" + buildKlineCSV(base.Add(2*time.Minute), "1292.00", "1293.00", "100000.00") + "\"", // filtered_below_threshold (09:32 in window but 10万 < 50万)
		`"malformed,row,only-three"`, // parse_error
	}
	body := `{"rc":0,"rt":6,"data":{"code":"600519","klines":[` + strings.Join(cells, ",") + `]}}`

	srv := fakePerFillServer(t, 200, body, nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	// since=base+1min (09:31): keeps the 09:31 + 09:32 entries.
	rows, err := s.FetchPerFill(context.Background(), "600519.SH", base.Add(time.Minute))
	if err != nil {
		t.Fatalf("FetchPerFill: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1 (09:31 emitted; 09:30 filtered_since; 09:32 filtered_below_threshold)", len(rows))
	}

	// Outcome counts:
	//   emitted:                1 (09:31 50万 bar)
	//   filtered_below_threshold: 1 (09:32 10万 bar, in window but below threshold)
	//   filtered_since:         1 (09:30 bar, before since=09:31)
	//   parse_error:            1 (malformed row)
	checks := []struct {
		outcome string
		want    float64
	}{
		{"emitted", 1},
		{"filtered_below_threshold", 1},
		{"filtered_since", 1},
		{"parse_error", 1},
	}
	for _, c := range checks {
		got := counterValue(t, metrics.PerFillBarsTotal, "akshare", c.outcome)
		if got != c.want {
			t.Errorf("PerFillBarsTotal{akshare,%s} = %v, want %v", c.outcome, got, c.want)
		}
	}
	// PerFillCallsTotal{akshare,ok} = 1 (1 call, succeeded)
	if got := counterValue(t, metrics.PerFillCallsTotal, "akshare", "ok"); got != 1 {
		t.Errorf("PerFillCallsTotal{akshare,ok} = %v, want 1", got)
	}
	// PerFillLastBarTimestamp = latest emitted bar (09:31).
	want := float64(base.Add(time.Minute).Unix())
	got := gaugeValue(t, metrics.PerFillLastBarTimestamp, "akshare")
	if got != want {
		t.Errorf("PerFillLastBarTimestamp{akshare} = %v, want %v", got, want)
	}
}

func TestPerFill_Metrics_CallFailureIncrementsError(t *testing.T) {
	// PerFillCallsTotal{status=error} fires when the
	// underlying call fails (HTTP 503, parse error, etc).
	metrics.PerFillBarsTotal.Reset()
	metrics.PerFillCallsTotal.Reset()
	metrics.PerFillLastBarTimestamp.Reset()

	srv := fakePerFillServer(t, 503, "", nil)
	defer srv.Close()
	s, restore := newPerFillClient(t, srv.URL)
	defer restore()

	_, err := s.FetchPerFill(context.Background(), "600519.SH", time.Time{})
	if !errors.Is(err, source.ErrSourceUnavailable) {
		t.Fatalf("err = %v, want ErrSourceUnavailable", err)
	}
	if got := counterValue(t, metrics.PerFillCallsTotal, "akshare", "error"); got != 1 {
		t.Errorf("PerFillCallsTotal{akshare,error} = %v, want 1", got)
	}
	// No bars emitted → PerFillBarsTotal{emitted} = 0
	if got := counterValue(t, metrics.PerFillBarsTotal, "akshare", "emitted"); got != 0 {
		t.Errorf("PerFillBarsTotal{akshare,emitted} = %v, want 0 (call failed)", got)
	}
}

// gaugeValue reads a prometheus.GaugeVec label value. Same
// pattern as counterValue but for gauges.
func gaugeValue(t *testing.T, g *prometheus.GaugeVec, labels ...string) float64 {
	t.Helper()
	m := &dto.Metric{}
	if err := g.WithLabelValues(labels...).Write(m); err != nil {
		t.Fatalf("write gauge: %v", err)
	}
	return m.Gauge.GetValue()
}

func counterValue(t *testing.T, c *prometheus.CounterVec, labels ...string) float64 {
	t.Helper()
	m := &dto.Metric{}
	if err := c.WithLabelValues(labels...).Write(m); err != nil {
		t.Fatalf("write counter: %v", err)
	}
	return m.Counter.GetValue()
}
