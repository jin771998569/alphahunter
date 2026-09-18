package service

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/indicator"
	"alphahunter/model"
)

// makeNullDecimal is a tiny helper to wrap a shopspring decimal into
// the NullDecimal shape KlineBar uses. The package does not expose a
// constructor on the value type so we wrap by hand.
func makeNullDecimal(v float64) decimal.NullDecimal {
	return decimal.NullDecimal{Decimal: decimal.NewFromFloat(v), Valid: true}
}

// makeBars builds a synthetic KlineBar series with linearly varying
// closes plus flat high/low/amount fields. Index 0 is the oldest bar.
func makeBars(startValue, slope float64, n int, code string) []KlineBar {
	bars := make([]KlineBar, n)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		price := startValue + float64(i)*slope
		bars[i] = KlineBar{
			TSCode:    code,
			Period:    "daily",
			TradeTime: t0.AddDate(0, 0, i),
			Open:      makeNullDecimal(price - 0.1),
			High:      makeNullDecimal(price + 0.2),
			Low:       makeNullDecimal(price - 0.2),
			Close:     makeNullDecimal(price),
			Vol:       makeNullDecimal(1000),
			Amount:    makeNullDecimal(price * 1000),
		}
	}
	return bars
}

// makeBarsWithPattern builds bars with a known pattern. The pattern
// is a double top at indices peak1Idx and peak2Idx with a trough at
// troughIdx in between. Baseline is `base`.
func makeBarsWithPattern(base float64, peak1, trough, peak2 float64, peak1Idx, troughIdx, peak2Idx int, code string) []KlineBar {
	n := peak2Idx + 5
	bars := make([]KlineBar, n)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		var p float64
		switch {
		case i == peak1Idx:
			p = peak1
		case i == troughIdx:
			p = trough
		case i == peak2Idx:
			p = peak2
		default:
			p = base
		}
		bars[i] = KlineBar{
			TSCode:    code,
			Period:    "daily",
			TradeTime: t0.AddDate(0, 0, i),
			Open:      makeNullDecimal(p),
			High:      makeNullDecimal(p + 0.1),
			Low:       makeNullDecimal(p - 0.1),
			Close:     makeNullDecimal(p),
		}
	}
	return bars
}

// -----------------------------------------------------------------------------
// RunPipeline
// -----------------------------------------------------------------------------

func TestRunPipeline_ShortInputRejected(t *testing.T) {
	svc := newTechSvcForTest(t)
	bars := makeBars(10, 0.1, 10, "000001.SZ") // < 30
	if _, err := svc.RunPipeline(bars); err == nil {
		t.Fatal("expected error for short input")
	}
}

func TestRunPipeline_HasIndicatorTail(t *testing.T) {
	svc := newTechSvcForTest(t)
	bars := makeBars(10, 0.1, 60, "000001.SZ")
	r, err := svc.RunPipeline(bars)
	if err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	if r.IndicatorTail == nil {
		t.Fatal("indicator tail should not be nil")
	}
	if len(r.IndicatorTail.MA5) != 60 {
		t.Fatalf("MA5 length = %d, want 60", len(r.IndicatorTail.MA5))
	}
	if r.IndicatorTail.MACD == nil || r.IndicatorTail.KDJ == nil ||
		r.IndicatorTail.BOLL == nil {
		t.Fatal("sub-indicator tails missing")
	}
}

func TestRunPipeline_StrongUptrendHasNonZeroScore(t *testing.T) {
	svc := newTechSvcForTest(t)
	bars := makeBars(10, 0.5, 60, "000001.SZ") // strong uptrend
	r, err := svc.RunPipeline(bars)
	if err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	// A monotonic uptrend fires RSI overbought repeatedly; the
	// G11.2 indicator pipeline treats overbought as a bearish
	// (mean-reversion) signal, so the score may go either way. We
	// just verify it's non-zero and clamped to the score range.
	if r.CompositeScore == 0 {
		t.Fatalf("expected non-zero score for strong trend, got 0")
	}
	if r.CompositeScore < -100 || r.CompositeScore > 100 {
		t.Fatalf("score = %v, want in [-100, +100]", r.CompositeScore)
	}
}

func TestRunPipeline_StrongDowntrendHasNonZeroScore(t *testing.T) {
	svc := newTechSvcForTest(t)
	bars := makeBars(50, -0.5, 60, "000001.SZ") // strong downtrend
	r, err := svc.RunPipeline(bars)
	if err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	// Same reasoning as uptrend: RSI oversold repeatedly → bullish
	// score is expected, but a bearish reversal is also valid. Just
	// verify non-zero + clamped.
	if r.CompositeScore == 0 {
		t.Fatalf("expected non-zero score for strong trend, got 0")
	}
	if r.CompositeScore < -100 || r.CompositeScore > 100 {
		t.Fatalf("score = %v, want in [-100, +100]", r.CompositeScore)
	}
}

func TestRunPipeline_DoubleTopPatternDetected(t *testing.T) {
	svc := newTechSvcForTest(t)
	bars := makeBarsWithPattern(20, 22, 17, 22, 10, 20, 30, "000001.SZ")
	r, err := svc.RunPipeline(bars)
	if err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	found := false
	for _, p := range r.Patterns {
		if p.Type == indicator.PatternDoubleTop {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected double-top pattern, got %v", r.Patterns)
	}
}

func TestRunPipeline_PopulatesLastClose(t *testing.T) {
	svc := newTechSvcForTest(t)
	bars := makeBars(10, 0.1, 60, "000001.SZ")
	r, err := svc.RunPipeline(bars)
	if err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	if r.LastClose == nil {
		t.Fatal("LastClose should be set")
	}
	want := 10.0 + 0.1*59 // last bar's close
	if math.Abs(*r.LastClose-want) > 0.01 {
		t.Fatalf("LastClose = %v, want ~%v", *r.LastClose, want)
	}
}

func TestRunPipeline_TradeDateMatchesLastBar(t *testing.T) {
	svc := newTechSvcForTest(t)
	bars := makeBars(10, 0.1, 60, "000001.SZ")
	r, err := svc.RunPipeline(bars)
	if err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	want := bars[59].TradeTime
	if !r.TradeDate.Equal(want) {
		t.Fatalf("TradeDate = %v, want %v", r.TradeDate, want)
	}
}

// -----------------------------------------------------------------------------
// Recommend
// -----------------------------------------------------------------------------

func TestRecommend_BullishScore(t *testing.T) {
	if got := Recommend(50, nil); got != model.RecommendationBuy {
		t.Fatalf("score 50 → %s, want buy", got)
	}
}

func TestRecommend_BearishScore(t *testing.T) {
	if got := Recommend(-50, nil); got != model.RecommendationSell {
		t.Fatalf("score -50 → %s, want sell", got)
	}
}

func TestRecommend_HoldOnMildScore(t *testing.T) {
	if got := Recommend(10, nil); got != model.RecommendationHold {
		t.Fatalf("score 10 → %s, want hold", got)
	}
	if got := Recommend(-10, nil); got != model.RecommendationHold {
		t.Fatalf("score -10 → %s, want hold", got)
	}
	if got := Recommend(0, nil); got != model.RecommendationHold {
		t.Fatalf("score 0 → %s, want hold", got)
	}
}

func TestRecommend_BearishPatternOverridesMildlyPositive(t *testing.T) {
	// Score +30 would normally be buy, but a bearish pattern demotes to hold.
	if got := Recommend(30, []string{model.DirectionBearish}); got != model.RecommendationHold {
		t.Fatalf("bearish pattern with mild positive → %s, want hold", got)
	}
}

func TestRecommend_BearishPatternReinforcesNegative(t *testing.T) {
	// Score -10 would be hold, but bearish pattern forces sell.
	if got := Recommend(-10, []string{model.DirectionBearish}); got != model.RecommendationSell {
		t.Fatalf("bearish pattern with negative score → %s, want sell", got)
	}
}

func TestRecommend_BullishPatternDoesNotDemote(t *testing.T) {
	// Bullish pattern + negative score → still hold (pattern doesn't promote to buy).
	if got := Recommend(-20, []string{model.DirectionBullish}); got != model.RecommendationHold {
		t.Fatalf("bullish pattern with negative → %s, want hold", got)
	}
}

// -----------------------------------------------------------------------------
// ExtractOHLC
// -----------------------------------------------------------------------------

func TestExtractOHLC_PopulatesArrays(t *testing.T) {
	bars := makeBars(10, 1, 5, "000001.SZ")
	closes, highs, lows, lastDate, lastClose := ExtractOHLC(bars)
	if len(closes) != 5 || len(highs) != 5 || len(lows) != 5 {
		t.Fatal("OHLC array length mismatch")
	}
	for i := range closes {
		if closes[i] <= 0 {
			t.Fatalf("closes[%d] = %v", i, closes[i])
		}
	}
	if !lastDate.Equal(bars[4].TradeTime) {
		t.Fatalf("lastDate = %v, want %v", lastDate, bars[4].TradeTime)
	}
	if lastClose == nil {
		t.Fatal("lastClose should be set")
	}
}

func TestExtractOHLC_HandlesInvalidDecimal(t *testing.T) {
	bars := makeBars(10, 1, 3, "000001.SZ")
	bars[1].Close.Valid = false // null out one close
	closes, _, _, _, _ := ExtractOHLC(bars)
	if closes[1] != 0 {
		t.Fatalf("invalid decimal should yield 0, got %v", closes[1])
	}
}

// -----------------------------------------------------------------------------
// roundTo
// -----------------------------------------------------------------------------

func TestRoundTo_Basic(t *testing.T) {
	if got := roundTo(3.14159, 2); math.Abs(got-3.14) > 1e-9 {
		t.Fatalf("roundTo(3.14159, 2) = %v, want 3.14", got)
	}
}

func TestRoundTo_NaN(t *testing.T) {
	if got := roundTo(math.NaN(), 2); !math.IsNaN(got) {
		t.Fatalf("roundTo(NaN, 2) = %v, want NaN", got)
	}
}

// -----------------------------------------------------------------------------
// Test wiring helper
// -----------------------------------------------------------------------------

// newTechSvcForTest returns a TechAnalysisService with a nil db so
// any code path that touches the DB will panic — which is fine for
// pure RunPipeline / Recommend / ExtractOHLC tests since they never
// touch db. We bypass NewTechAnalysisService's nil-panic guard by
// building the struct directly (same package, so private fields are
// accessible). Keep the panic surface obvious so future tests that
// need a real DB don't accidentally reuse this builder.
func newTechSvcForTest(t *testing.T) *TechAnalysisService {
	t.Helper()
	return &TechAnalysisService{}
}

// G24.4 regression: MA warmup bars carry NaN, and encoding/json
// refuses to marshal NaN. The HTTP handler once returned 200 with an
// EMPTY body because c.JSON failed after the status was written.
// The tail's Series type must render NaN as null so the response —
// and the indicator_payload DB column — stay valid JSON.
func TestRunPipeline_ResultJSONSerializable(t *testing.T) {
	bars := makeBars(100, 0.5, 60, "600519.SH")
	svc := newTechSvcForTest(t)
	result, err := svc.RunPipeline(bars)
	if err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal result: %v (NaN must serialize as null)", err)
	}
	var probe struct {
		IndicatorTail struct {
			MA5  json.RawMessage `json:"ma5"`
			MA20 json.RawMessage `json:"ma20"`
		} `json:"indicator_tail"`
	}
	if err := json.Unmarshal(payload, &probe); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// MA20 前 19 根是 warmup，必须序列化成 null 而不是数字或报错。
	var ma20 []any
	if err := json.Unmarshal(probe.IndicatorTail.MA20, &ma20); err != nil {
		t.Fatalf("ma20 not valid JSON: %v", err)
	}
	if len(ma20) != 60 {
		t.Fatalf("ma20 len = %d, want 60", len(ma20))
	}
	for i := 0; i < 19; i++ {
		if ma20[i] != nil {
			t.Fatalf("ma20[%d] = %v, want null (warmup bar)", i, ma20[i])
		}
	}
	if ma20[19] == nil {
		t.Fatalf("ma20[19] = null, want a number (warmup ends at index 19)")
	}
}