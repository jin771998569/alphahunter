package indicator

import (
	"math"
	"testing"
)

// -----------------------------------------------------------------------------
// SignalEvent helpers
// -----------------------------------------------------------------------------

func TestSignalEvent_BullishBearishHelpers(t *testing.T) {
	bullish := []string{
		SignalGoldenCross, SignalMACDBotDiv,
		SignalBOLLBreakUp, SignalKDJGolden,
		SignalKDJOversold, SignalRSIOversold,
	}
	bearish := []string{
		SignalDeathCross, SignalMACDTopDiv,
		SignalBOLLBreakDn, SignalKDJDeath,
		SignalKDJOverbought, SignalRSIOverbought,
	}
	for _, ty := range bullish {
		e := SignalEvent{Type: ty}
		if !e.Bullish() || e.Bearish() {
			t.Fatalf("%s should be bullish-only", ty)
		}
	}
	for _, ty := range bearish {
		e := SignalEvent{Type: ty}
		if e.Bullish() || !e.Bearish() {
			t.Fatalf("%s should be bearish-only", ty)
		}
	}
	if e := (SignalEvent{Type: "unknown"}); e.Bullish() || e.Bearish() {
		t.Fatal("unknown type should be neither bullish nor bearish")
	}
}

// -----------------------------------------------------------------------------
// cross helper
// -----------------------------------------------------------------------------

func TestCrossUp_Basic(t *testing.T) {
	a := []float64{1, 2, 3, 4}
	b := []float64{4, 3, 2, 1}
	// Cross happens at i=2: at i=1 a<b, at i=2 a>b.
	if !cross(a, b, 2, CrossUp) {
		t.Fatal("expected cross up at index 2")
	}
	if cross(a, b, 3, CrossUp) {
		t.Fatal("no new cross at i=3 once a is already above b")
	}
}

func TestCrossUp_NoCross(t *testing.T) {
	a := []float64{1, 2, 3, 4}
	b := []float64{5, 6, 7, 8}
	if cross(a, b, 3, CrossUp) {
		t.Fatal("a always below b, no cross up")
	}
}

func TestCross_NaNGuarded(t *testing.T) {
	a := []float64{1, math.NaN(), 3}
	b := []float64{4, 3, 2}
	// NaN at i-1=1 → false even if i=2 satisfies condition.
	if cross(a, b, 2, CrossUp) {
		t.Fatal("cross should refuse NaN input")
	}
}

func TestCross_OutOfRange(t *testing.T) {
	a := []float64{1, 2, 3}
	b := []float64{3, 2, 1}
	if cross(a, b, 0, CrossUp) {
		t.Fatal("i=0 should not fire")
	}
	if cross(a, b, 3, CrossUp) {
		t.Fatal("i=len should not fire")
	}
}

// -----------------------------------------------------------------------------
// MA crossover
// -----------------------------------------------------------------------------

func TestMACross_GoldenOnUptrend(t *testing.T) {
	// 10 days of 9.0, then jump to 11.0 → MA5 crosses above MA10.
	prices := make([]float64, 20)
	for i := 0; i < 10; i++ {
		prices[i] = 9.0
	}
	for i := 10; i < 20; i++ {
		prices[i] = 11.0
	}
	events := MACross(prices, 5, 10)
	if len(events) == 0 {
		t.Fatal("expected at least one crossover event")
	}
	golden := 0
	for _, e := range events {
		if e.Type == SignalGoldenCross {
			golden++
		}
	}
	if golden == 0 {
		t.Fatalf("expected golden cross in uptrend, got %v", events)
	}
}

func TestMACross_DeathOnDowntrend(t *testing.T) {
	prices := make([]float64, 20)
	for i := 0; i < 10; i++ {
		prices[i] = 11.0
	}
	for i := 10; i < 20; i++ {
		prices[i] = 9.0
	}
	events := MACross(prices, 5, 10)
	death := 0
	for _, e := range events {
		if e.Type == SignalDeathCross {
			death++
		}
	}
	if death == 0 {
		t.Fatalf("expected death cross in downtrend, got %v", events)
	}
}

func TestMACross_BadParams(t *testing.T) {
	prices := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	if events := MACross(prices, 10, 5); events != nil {
		t.Fatal("short >= long should return nil")
	}
	if events := MACross(prices, 0, 5); events != nil {
		t.Fatal("zero short should return nil")
	}
}

// -----------------------------------------------------------------------------
// MACD divergence
// -----------------------------------------------------------------------------

func TestMACDDivergence_TopDivergence(t *testing.T) {
	// Two price peaks with the second HIGHER but DIF LOWER.
	prices := make([]float64, 25)
	dif := make([]float64, 25)
	// First peak (index 5): price 15, DIF 0.5
	for i := 0; i <= 5; i++ {
		prices[i] = 10 + float64(i)
		dif[i] = float64(i) / 10
	}
	// Dip
	prices[6], prices[7] = 14, 13
	dif[6], dif[7] = 0.6, 0.7
	// Second peak (index 13): price 19, DIF 0.2 (decreasing momentum)
	for i := 8; i <= 13; i++ {
		prices[i] = 14 + float64(i-8)
		dif[i] = 0.8 - float64(i-8)*0.1
	}
	// Trough
	prices[14], prices[15] = 18, 17
	dif[14], dif[15] = 0.1, 0.05
	// Trailing flat
	for i := 16; i < 25; i++ {
		prices[i] = 17
		dif[i] = 0.0
	}

	events := MACDDivergence(prices, dif, 25)
	found := false
	for _, e := range events {
		if e.Type == SignalMACDTopDiv {
			found = true
			if e.Strength <= 0 || e.Strength > 1 {
				t.Fatalf("top-div strength = %v, want (0,1]", e.Strength)
			}
		}
	}
	if !found {
		t.Fatalf("expected top divergence, got %v", events)
	}
}

func TestMACDDivergence_NoDivergenceWhenAligned(t *testing.T) {
	// Both peaks rising in step — no divergence.
	prices := make([]float64, 20)
	dif := make([]float64, 20)
	for i := 0; i < 5; i++ {
		prices[i] = 10 + float64(i)
		dif[i] = float64(i) / 10
	}
	prices[6], prices[7] = 14, 13
	dif[6], dif[7] = 0.6, 0.7
	for i := 8; i <= 13; i++ {
		prices[i] = 14 + float64(i-8) + 1 // even higher peak
		dif[i] = 0.8 + float64(i-8)*0.1   // DIF also higher
	}
	for i := 14; i < 20; i++ {
		prices[i] = 19
		dif[i] = 1.5
	}
	events := MACDDivergence(prices, dif, 20)
	for _, e := range events {
		if e.Type == SignalMACDTopDiv || e.Type == SignalMACDBotDiv {
			t.Fatalf("aligned peaks should not diverge, got %v", events)
		}
	}
}

func TestMACDDivergence_ShortLookback(t *testing.T) {
	prices := []float64{1, 2, 3, 4, 5}
	dif := []float64{0, 0, 0, 0, 0}
	if events := MACDDivergence(prices, dif, 3); events != nil {
		t.Fatal("lookback < 5 should return nil")
	}
}

// -----------------------------------------------------------------------------
// BOLL breakout
// -----------------------------------------------------------------------------

func TestBOLLSignals_BreakoutUp(t *testing.T) {
	// 20 bars at 10 (BOLL warmup) then one spike to 20 at the last bar.
	prices := []float64{
		10, 10, 10, 10, 10, 10, 10, 10, 10, 10,
		10, 10, 10, 10, 10, 10, 10, 10, 10, 10,
		20,
	}
	boll := BOLL(prices, 20, 2.0)
	events := BOLLSignals(prices, boll)
	upCount := 0
	for _, e := range events {
		if e.Type == SignalBOLLBreakUp {
			upCount++
			if e.Index != 20 {
				t.Fatalf("expected BreakUp at index 20, got %d", e.Index)
			}
		}
	}
	if upCount == 0 {
		t.Fatalf("expected at least one BreakUp, got %v", events)
	}
}

func TestBOLLSignals_NoBreakoutInsideBand(t *testing.T) {
	// Tight range — should not break.
	prices := []float64{10, 11, 12, 11, 10, 11, 12, 13, 12, 11, 10, 11, 12, 13, 12, 11, 10, 11, 12, 13, 12}
	boll := BOLL(prices, 20, 2.0)
	events := BOLLSignals(prices, boll)
	for _, e := range events {
		if e.Type == SignalBOLLBreakUp || e.Type == SignalBOLLBreakDn {
			t.Fatalf("tight range should not trigger breakout, got %v", events)
		}
	}
}

// -----------------------------------------------------------------------------
// KDJ
// -----------------------------------------------------------------------------

func TestKDJSignals_GoldenAndDeathCross(t *testing.T) {
	// Down → up → down so K / D cross at least once in each direction.
	h := make([]float64, 30)
	l := make([]float64, 30)
	c := make([]float64, 30)
	for i := 0; i < 10; i++ {
		c[i] = 30 - float64(i) // 30 → 21
		h[i], l[i] = c[i]+0.5, c[i]-0.5
	}
	for i := 10; i < 20; i++ {
		c[i] = 21 + float64(i-10) // 21 → 30
		h[i], l[i] = c[i]+0.5, c[i]-0.5
	}
	for i := 20; i < 30; i++ {
		c[i] = 30 - float64(i-20) // 30 → 21
		h[i], l[i] = c[i]+0.5, c[i]-0.5
	}
	res := KDJ(h, l, c, 9, 2, 2)
	events := KDJSignals(res)
	golden, death := 0, 0
	for _, e := range events {
		if e.Type == SignalKDJGolden {
			golden++
		}
		if e.Type == SignalKDJDeath {
			death++
		}
	}
	if golden == 0 || death == 0 {
		t.Fatalf("expected both golden and death, got golden=%d death=%d", golden, death)
	}
}

func TestKDJSignals_JOverboughtBoundary(t *testing.T) {
	h := make([]float64, 30)
	l := make([]float64, 30)
	c := make([]float64, 30)
	// Persistent uptrend forces K → 100, D → 100, J → 100.
	// To push J > 100 we need K / D decoupling — use KDJ with mild smoothing
	// (kSmooth=1) so J can spike above 100.
	for i := range c {
		c[i] = float64(i + 1)
		h[i] = c[i] + 0.1
		l[i] = c[i] - 0.1
	}
	res := KDJ(h, l, c, 9, 1, 1)
	events := KDJSignals(res)
	obFound := false
	for _, e := range events {
		if e.Type == SignalKDJOverbought {
			obFound = true
			if e.Strength <= 0 || e.Strength > 1 {
				t.Fatalf("J-overbought strength = %v, want (0,1]", e.Strength)
			}
		}
	}
	if !obFound {
		t.Fatalf("expected J overbought, got %v", events)
	}
}

// -----------------------------------------------------------------------------
// RSI
// -----------------------------------------------------------------------------

func TestRSISignals_OverboughtThreshold(t *testing.T) {
	prices := make([]float64, 30)
	for i := range prices {
		prices[i] = 10 + float64(i)*0.5 // steady uptrend → RSI ≈ 100
	}
	rsi := RSI(prices, 14)
	events := RSISignals(rsi)
	ob := 0
	for _, e := range events {
		if e.Type == SignalRSIOverbought {
			ob++
		}
	}
	if ob == 0 {
		t.Fatalf("uptrend RSI should be overbought, got %v", events)
	}
}

func TestRSISignals_OversoldThreshold(t *testing.T) {
	prices := make([]float64, 30)
	for i := range prices {
		prices[i] = 30 - float64(i)*0.5 // steady downtrend → RSI ≈ 0
	}
	rsi := RSI(prices, 14)
	events := RSISignals(rsi)
	os := 0
	for _, e := range events {
		if e.Type == SignalRSIOversold {
			os++
		}
	}
	if os == 0 {
		t.Fatalf("downtrend RSI should be oversold, got %v", events)
	}
}

func TestRSISignals_NoSignalInRange(t *testing.T) {
	// Choppy around 50 — should stay in 30-70.
	prices := []float64{10, 10.2, 9.8, 10.1, 9.9, 10.3, 9.7, 10.2, 9.8, 10.0, 10.1, 9.9, 10.2, 9.8, 10.0}
	rsi := RSI(prices, 14)
	events := RSISignals(rsi)
	for _, e := range events {
		if e.Type == SignalRSIOverbought || e.Type == SignalRSIOversold {
			t.Fatalf("choppy series should not trigger RSI extremes, got %v", events)
		}
	}
}

// -----------------------------------------------------------------------------
// DetectAll integration
// -----------------------------------------------------------------------------

func TestDetectAll_SortedByIndex(t *testing.T) {
	// Construct a series that produces signals from multiple detectors.
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = 10 + float64(i)*0.2 // uptrend with some noise
	}
	highs := append([]float64{}, prices...)
	for i := range highs {
		highs[i] += 0.3
	}
	lows := append([]float64{}, prices...)
	for i := range lows {
		lows[i] -= 0.3
	}
	events := DetectAll(prices, highs, lows, 5, 20)
	for i := 1; i < len(events); i++ {
		if events[i].Index < events[i-1].Index {
			t.Fatalf("events not sorted: index %d after %d", events[i].Index, events[i-1].Index)
		}
	}
}

func TestDetectAll_DefaultParams(t *testing.T) {
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = 10 + float64(i)
	}
	highs := append([]float64{}, prices...)
	lows := append([]float64{}, prices...)
	events := DetectAll(prices, highs, lows, 0, 0)
	if len(events) == 0 {
		t.Fatal("default params should still produce some events on a 60-bar trend")
	}
}

// -----------------------------------------------------------------------------
// Composite score
// -----------------------------------------------------------------------------

func TestCompositeScore_BullishDominant(t *testing.T) {
	events := []SignalEvent{
		{Index: 9, Type: SignalGoldenCross, Strength: 1.0},
		{Index: 9, Type: SignalKDJGolden, Strength: 1.0},
		{Index: 8, Type: SignalKDJOversold, Strength: 1.0},
		{Index: 9, Type: SignalRSIOversold, Strength: 1.0},
	}
	score := CompositeScore(events, 9, 5)
	if score <= 0 {
		t.Fatalf("bullish-dominant events should produce positive score, got %v", score)
	}
}

func TestCompositeScore_BearishDominant(t *testing.T) {
	events := []SignalEvent{
		{Index: 9, Type: SignalDeathCross, Strength: 1.0},
		{Index: 9, Type: SignalKDJDeath, Strength: 1.0},
		{Index: 8, Type: SignalKDJOverbought, Strength: 1.0},
		{Index: 9, Type: SignalRSIOverbought, Strength: 1.0},
	}
	score := CompositeScore(events, 9, 5)
	if score >= 0 {
		t.Fatalf("bearish-dominant events should produce negative score, got %v", score)
	}
}

func TestCompositeScore_Empty(t *testing.T) {
	if score := CompositeScore(nil, 0, 5); score != 0 {
		t.Fatalf("empty events should yield 0, got %v", score)
	}
}

func TestCompositeScore_WindowExcludesOld(t *testing.T) {
	events := []SignalEvent{
		// 10 bars ago — should be ignored with window=5.
		{Index: 0, Type: SignalGoldenCross, Strength: 1.0},
		// Right at the boundary — included.
		{Index: 5, Type: SignalGoldenCross, Strength: 1.0},
	}
	score := CompositeScore(events, 5, 5)
	if score <= 0 {
		t.Fatalf("event at idx 5 with window 5 should count, got %v", score)
	}
}

func TestCompositeScore_Clamped(t *testing.T) {
	// Sum of weights = 25+30+15+10+10+25 = 115 → must clamp at 100.
	events := []SignalEvent{
		{Index: 9, Type: SignalGoldenCross, Strength: 1.0},
		{Index: 9, Type: SignalMACDBotDiv, Strength: 1.0},
		{Index: 9, Type: SignalBOLLBreakUp, Strength: 1.0},
		{Index: 9, Type: SignalKDJGolden, Strength: 1.0},
		{Index: 9, Type: SignalRSIOversold, Strength: 1.0},
		{Index: 9, Type: SignalGoldenCross, Strength: 1.0},
	}
	score := CompositeScore(events, 9, 5)
	if score != 100 {
		t.Fatalf("score should clamp at 100, got %v", score)
	}
}

func TestCompositeScore_UnknownTypeIgnored(t *testing.T) {
	events := []SignalEvent{
		{Index: 9, Type: "future_signal_type", Strength: 1.0},
	}
	score := CompositeScore(events, 9, 5)
	if score != 0 {
		t.Fatalf("unknown signal type should be ignored, got %v", score)
	}
}