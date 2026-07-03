package indicator

import (
	"math"
	"testing"
)

// -----------------------------------------------------------------------------
// PatternEvent helpers
// -----------------------------------------------------------------------------

func TestPatternEvent_BullishBearish(t *testing.T) {
	bullish := []string{
		PatternHeadShouldersBottom, PatternDoubleBottom,
		PatternTriangleAscending, PatternTriangleSymmetric,
		PatternAscendingChannel,
	}
	bearish := []string{
		PatternHeadShouldersTop, PatternDoubleTop, PatternTriangleDescending,
	}
	neutral := []string{PatternDescendingChannel}

	for _, ty := range bullish {
		e := PatternEvent{Type: ty}
		if !e.Bullish() || e.Bearish() {
			t.Fatalf("%s should be bullish-only", ty)
		}
	}
	for _, ty := range bearish {
		e := PatternEvent{Type: ty}
		if e.Bullish() || !e.Bearish() {
			t.Fatalf("%s should be bearish-only", ty)
		}
	}
	for _, ty := range neutral {
		e := PatternEvent{Type: ty}
		if e.Bullish() || e.Bearish() {
			t.Fatalf("%s should be neither (continuation)", ty)
		}
	}
}

// -----------------------------------------------------------------------------
// findExtrema
// -----------------------------------------------------------------------------

func TestFindExtrema_BaselineWithSpikes(t *testing.T) {
	// Baseline 20 with peaks/troughs as explicit spikes.
	prices := []float64{20, 20, 20, 20, 20, 22, 20, 20, 20, 20,
		20, 20, 17, 20, 20, 20, 20, 25, 20, 20}
	exts := findExtrema(prices, 1)
	pkIdx, trIdx := -1, -1
	for _, e := range exts {
		if e.kind == "peak" && e.val == 22 {
			pkIdx = e.idx
		}
		if e.kind == "trough" && e.val == 17 {
			trIdx = e.idx
		}
	}
	if pkIdx != 5 {
		t.Fatalf("peak index = %d, want 5", pkIdx)
	}
	if trIdx != 12 {
		t.Fatalf("trough index = %d, want 12", trIdx)
	}
}

func TestFindExtrema_MinDistanceFilters(t *testing.T) {
	// Two adjacent peaks 1 bar apart — minDistance=3 should keep only one.
	prices := []float64{10, 15, 10, 15, 10}
	exts := findExtrema(prices, 3)
	peaks := 0
	for _, e := range exts {
		if e.kind == "peak" {
			peaks++
		}
	}
	if peaks != 1 {
		t.Fatalf("minDistance=3 should leave 1 peak, got %d", peaks)
	}
}

// -----------------------------------------------------------------------------
// Head and Shoulders
// -----------------------------------------------------------------------------

// constructHSTop builds a 60-bar fixture with a clean head-and-shoulders top
// at indices 10/15/20/25/30 (LS / trough / head / trough / RS) and a flat
// baseline elsewhere.
func constructHSTop() []float64 {
	p := make([]float64, 60)
	for i := range p {
		p[i] = 20
	}
	p[10] = 22 // left shoulder
	p[15] = 17 // LS trough
	p[20] = 25 // head
	p[25] = 17 // RS trough
	p[30] = 22 // right shoulder
	p[35] = 17 // post-pattern trough
	return p
}

func TestDetectHeadShoulders_Top(t *testing.T) {
	prices := constructHSTop()
	events := DetectHeadShoulders(prices, 0, 0, 0)
	if len(events) == 0 {
		t.Fatal("expected at least one H&S top event")
	}
	var hs *PatternEvent
	for i := range events {
		if events[i].Type == PatternHeadShouldersTop {
			hs = &events[i]
			break
		}
	}
	if hs == nil {
		t.Fatalf("no H&S top in %v", events)
	}
	if hs.StartIdx != 10 || hs.EndIdx != 30 {
		t.Fatalf("H&S bounds = [%d, %d], want [10, 30]", hs.StartIdx, hs.EndIdx)
	}
	if hs.Confidence <= 0 || hs.Confidence > 1 {
		t.Fatalf("H&S confidence = %v, want (0, 1]", hs.Confidence)
	}
}

func TestDetectHeadShoulders_Bottom(t *testing.T) {
	p := make([]float64, 60)
	for i := range p {
		p[i] = 20
	}
	p[10] = 18 // left shoulder trough
	p[15] = 23 // LS peak
	p[20] = 15 // head trough (deepest)
	p[25] = 23 // RS peak
	p[30] = 18 // right shoulder trough
	events := DetectHeadShoulders(p, 0, 0, 0)
	var hs *PatternEvent
	for i := range events {
		if events[i].Type == PatternHeadShouldersBottom {
			hs = &events[i]
		}
	}
	if hs == nil {
		t.Fatalf("expected inverse H&S, got %v", events)
	}
}

func TestDetectHeadShoulders_NoPatternInTrend(t *testing.T) {
	// Steady uptrend: each successive peak should be higher than the last,
	// breaking the H&S requirement that head < outer peaks are inverted.
	p := make([]float64, 40)
	for i := range p {
		p[i] = float64(i) + 10 // monotonically rising
	}
	events := DetectHeadShoulders(p, 3, 5, 3)
	for _, e := range events {
		if e.Type == PatternHeadShouldersTop || e.Type == PatternHeadShouldersBottom {
			t.Fatalf("monotonic series should not produce H&S, got %v", events)
		}
	}
}

// -----------------------------------------------------------------------------
// Double top / bottom
// -----------------------------------------------------------------------------

func TestDetectDoubleTop(t *testing.T) {
	p := make([]float64, 40)
	for i := range p {
		p[i] = 20
	}
	p[10] = 22 // first peak
	p[20] = 17 // trough
	p[30] = 22 // second peak
	events := DetectDoubleTopBottom(p, 0, 0, 0)
	var dt *PatternEvent
	for i := range events {
		if events[i].Type == PatternDoubleTop {
			dt = &events[i]
		}
	}
	if dt == nil {
		t.Fatalf("expected double top, got %v", events)
	}
	if dt.StartIdx != 10 || dt.EndIdx != 30 {
		t.Fatalf("double top bounds = [%d, %d], want [10, 30]", dt.StartIdx, dt.EndIdx)
	}
}

func TestDetectDoubleBottom(t *testing.T) {
	p := make([]float64, 40)
	for i := range p {
		p[i] = 20
	}
	p[10] = 18 // first trough
	p[20] = 23 // peak
	p[30] = 18 // second trough
	events := DetectDoubleTopBottom(p, 0, 0, 0)
	var db *PatternEvent
	for i := range events {
		if events[i].Type == PatternDoubleBottom {
			db = &events[i]
		}
	}
	if db == nil {
		t.Fatalf("expected double bottom, got %v", events)
	}
}

func TestDetectDoubleTop_HeightMismatchRejected(t *testing.T) {
	// Two peaks differ by 10% — beyond default 3% tolerance.
	p := make([]float64, 40)
	for i := range p {
		p[i] = 20
	}
	p[10] = 20
	p[20] = 17
	p[30] = 22 // 10% higher than 20
	events := DetectDoubleTopBottom(p, 0, 0, 0)
	for _, e := range events {
		if e.Type == PatternDoubleTop {
			t.Fatalf("10%% peak diff should be rejected, got %v", events)
		}
	}
}

// -----------------------------------------------------------------------------
// Triangle
// -----------------------------------------------------------------------------

func TestDetectTriangle_Symmetric(t *testing.T) {
	// Converging: peaks 22,21,20,19 (down) and troughs 12,13,14 (up).
	p := make([]float64, 24)
	for i := range p {
		p[i] = 15
	}
	p[2] = 22
	p[5] = 12
	p[8] = 21
	p[11] = 13
	p[14] = 20
	p[17] = 14
	p[20] = 19
	events := DetectTriangle(p, 24)
	if len(events) == 0 || events[0].Type != PatternTriangleSymmetric {
		t.Fatalf("expected symmetric triangle, got %v", events)
	}
}

func TestDetectTriangle_Ascending(t *testing.T) {
	// Flat peaks, rising troughs.
	p := make([]float64, 24)
	for i := range p {
		p[i] = 15
	}
	p[2] = 22
	p[8] = 22
	p[14] = 22
	p[20] = 22
	p[5] = 12
	p[11] = 13
	p[17] = 14
	events := DetectTriangle(p, 24)
	if len(events) == 0 || events[0].Type != PatternTriangleAscending {
		t.Fatalf("expected ascending triangle, got %v", events)
	}
}

func TestDetectTriangle_Descending(t *testing.T) {
	// Falling peaks, flat troughs.
	p := make([]float64, 24)
	for i := range p {
		p[i] = 18
	}
	p[2] = 22
	p[8] = 21
	p[14] = 20
	p[20] = 19
	p[5] = 14
	p[11] = 14
	p[17] = 14
	events := DetectTriangle(p, 24)
	if len(events) == 0 || events[0].Type != PatternTriangleDescending {
		t.Fatalf("expected descending triangle, got %v", events)
	}
}

func TestDetectTriangle_TooShort(t *testing.T) {
	p := []float64{1, 2, 3, 4, 5}
	if events := DetectTriangle(p, 5); events != nil {
		t.Fatalf("lookback < 10 should return nil, got %v", events)
	}
}

func TestDetectTriangle_NotEnoughExtrema(t *testing.T) {
	// Only 1 peak and 1 trough — should not classify.
	p := make([]float64, 20)
	p[5] = 22
	p[10] = 18
	if events := DetectTriangle(p, 20); events != nil {
		t.Fatalf("insufficient extrema should return nil, got %v", events)
	}
}

// -----------------------------------------------------------------------------
// Trend channel
// -----------------------------------------------------------------------------

func TestDetectTrendChannel_Ascending(t *testing.T) {
	p := make([]float64, 24)
	for i := range p {
		p[i] = 15
	}
	// Peaks rising 20→23, troughs rising 10→12 (parallel slope).
	p[2] = 20
	p[8] = 21
	p[14] = 22
	p[20] = 23
	p[5] = 10
	p[11] = 11
	p[17] = 12
	events := DetectTrendChannel(p, 24)
	if len(events) == 0 || events[0].Type != PatternAscendingChannel {
		t.Fatalf("expected ascending channel, got %v", events)
	}
}

func TestDetectTrendChannel_Descending(t *testing.T) {
	p := make([]float64, 24)
	for i := range p {
		p[i] = 22
	}
	p[2] = 30
	p[5] = 18
	p[8] = 28
	p[11] = 16
	p[14] = 26
	p[17] = 14
	p[20] = 24
	events := DetectTrendChannel(p, 24)
	if len(events) == 0 || events[0].Type != PatternDescendingChannel {
		t.Fatalf("expected descending channel, got %v", events)
	}
}

func TestDetectTrendChannel_DivergingRejected(t *testing.T) {
	// Peaks rising fast, troughs falling fast → not parallel, no channel.
	p := make([]float64, 24)
	for i := range p {
		p[i] = 15
	}
	p[2] = 18
	p[8] = 22
	p[14] = 26
	p[20] = 30
	p[5] = 14
	p[11] = 12
	p[17] = 10
	events := DetectTrendChannel(p, 24)
	if len(events) != 0 {
		t.Fatalf("diverging slopes should not form channel, got %v", events)
	}
}

// -----------------------------------------------------------------------------
// DetectAllPatterns integration
// -----------------------------------------------------------------------------

func TestDetectAllPatterns_HSTopFixture(t *testing.T) {
	prices := constructHSTop()
	all := DetectAllPatterns(prices, 60)
	found := false
	for _, e := range all {
		if e.Type == PatternHeadShouldersTop {
			found = true
		}
	}
	if !found {
		t.Fatalf("H&S top not detected by DetectAllPatterns, got %v", all)
	}
}

func TestDetectAllPatterns_EmptyOnMonotonicSeries(t *testing.T) {
	p := make([]float64, 60)
	for i := range p {
		p[i] = float64(i) + 10
	}
	all := DetectAllPatterns(p, 60)
	// Monotonic series may produce *some* pattern matches by geometry
	// (e.g. a long ascending channel), but should never produce reversal
	// patterns (H&S top, double top, descending triangle).
	for _, e := range all {
		if e.Bearish() {
			t.Fatalf("monotonic uptrend should not produce bearish patterns, got %v", e)
		}
	}
}

// -----------------------------------------------------------------------------
// Geometric sanity
// -----------------------------------------------------------------------------

func TestLinSlope_ZeroSpan(t *testing.T) {
	exts := []extremum{{idx: 5, val: 10}}
	if s := linSlope(exts); s != 0 {
		t.Fatalf("single extremum slope = %v, want 0", s)
	}
}

func TestLinSlope_PositiveAndNegative(t *testing.T) {
	up := []extremum{{idx: 0, val: 10}, {idx: 10, val: 20}}
	if s := linSlope(up); math.Abs(s-1.0) > 1e-9 {
		t.Fatalf("upward slope = %v, want 1.0", s)
	}
	dn := []extremum{{idx: 0, val: 20}, {idx: 10, val: 10}}
	if s := linSlope(dn); math.Abs(s-(-1.0)) > 1e-9 {
		t.Fatalf("downward slope = %v, want -1.0", s)
	}
}