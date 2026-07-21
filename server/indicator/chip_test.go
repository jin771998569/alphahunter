package indicator

import (
	"testing"
)

// makeUniformBars builds n bars with monotonic prices inside [lo, hi]
// at a fixed turnover and volume. Each bar covers a sub-range of the
// full [lo, hi] interval, so the resulting chip distribution should
// be roughly flat across all bins.
func makeUniformBars(n int, lo, hi, turnover, vol, amount float64) []ChipBar {
	bars := make([]ChipBar, n)
	step := (hi - lo) / float64(n)
	for i := 0; i < n; i++ {
		bars[i] = ChipBar{
			Open:   lo + step*float64(i),
			High:   lo + step*float64(i+1),
			Low:    lo + step*float64(i),
			Close:  lo + step*float64(i) + step*0.5,
			Vol:    vol,
			Amount: amount,
			Turnover: turnover,
		}
	}
	return bars
}

// -----------------------------------------------------------------------------
// Empty / degenerate inputs
// -----------------------------------------------------------------------------

func TestChipDistribution_EmptyBarsReturnsZero(t *testing.T) {
	got := CalculateChipDistribution(nil, 80)
	if got == nil {
		t.Fatal("got nil, want zero-valued struct")
	}
	if len(got.Bins) != 0 {
		t.Fatalf("expected no bins for empty input, got %d", len(got.Bins))
	}
	if got.Current != 0 || got.AvgCost != 0 || got.ProfitRatio != 0 {
		t.Fatalf("expected zero metrics, got current=%v avg=%v profit=%v",
			got.Current, got.AvgCost, got.ProfitRatio)
	}
}

func TestChipDistribution_InvalidRangeReturnsZero(t *testing.T) {
	// All zeros: Low/High/Close all 0 → detectRange returns 0,0 → bail.
	bars := []ChipBar{{Open: 0, High: 0, Low: 0, Close: 0, Vol: 1000, Turnover: 0.05}}
	got := CalculateChipDistribution(bars, 80)
	if got == nil || len(got.Bins) != 0 {
		t.Fatalf("expected zero-valued result, got %+v", got)
	}
}

func TestChipDistribution_BinsClampedToValidRange(t *testing.T) {
	bars := makeUniformBars(10, 10, 20, 0.01, 1e5, 1e6)
	// bins=0 → default 80
	got80 := CalculateChipDistribution(bars, 0)
	if len(got80.Bins) != 80 {
		t.Errorf("bins=0: got %d bins, want 80", len(got80.Bins))
	}
	// bins negative → default 80
	gotNeg := CalculateChipDistribution(bars, -5)
	if len(gotNeg.Bins) != 80 {
		t.Errorf("bins=-5: got %d bins, want 80", len(gotNeg.Bins))
	}
	// bins>300 → capped at 300
	gotBig := CalculateChipDistribution(bars, 1000)
	if len(gotBig.Bins) != 300 {
		t.Errorf("bins=1000: got %d bins, want 300", len(gotBig.Bins))
	}
}

// -----------------------------------------------------------------------------
// Single bar & 一字板 (limit-up / limit-down)
// -----------------------------------------------------------------------------

func TestChipDistribution_SingleBar(t *testing.T) {
	bars := []ChipBar{{
		Open: 10, High: 10, Low: 10, Close: 10,
		Vol: 1e6, Amount: 1e7, Turnover: 0.10,
	}}
	got := CalculateChipDistribution(bars, 20)
	if got == nil || len(got.Bins) == 0 {
		t.Fatal("expected non-empty result")
	}
	// 一字板: all 1e6 vol must land in a single bin (degenerate
	// span → single-bin drop), so exactly one bin has ratio=1.0.
	var nonzero int
	var totalRatio float64
	for _, b := range got.Bins {
		totalRatio += b.Ratio
		if b.Ratio > 0 {
			nonzero++
		}
	}
	if nonzero != 1 {
		t.Errorf("一字板: expected exactly 1 bin with chips, got %d", nonzero)
	}
	if !floatEq(totalRatio, 1.0, 1e-9) {
		t.Errorf("ratios should sum to 1.0, got %v", totalRatio)
	}
	if !floatEq(got.Current, 10.0, 1e-9) {
		t.Errorf("Current = %v, want 10.0", got.Current)
	}
}

// -----------------------------------------------------------------------------
// Flat distribution (uniform bars over the full range)
// -----------------------------------------------------------------------------

func TestChipDistribution_UniformBarsApproximatelyFlat(t *testing.T) {
	bars := makeUniformBars(40, 10, 20, 0.05, 1e5, 1e6)
	got := CalculateChipDistribution(bars, 20)
	if got == nil || len(got.Bins) == 0 {
		t.Fatal("expected non-empty result")
	}
	// Each bar covers 1/40 of the price range; uniform turnover.
	// Bins in the interior should have similar ratios; the edge bins
	// are sparser because each bar only covers part of the range.
	// We check that the ratios sum to ~1.0 and no single bin holds
	// more than 25% (sanity that the spread is real, not lopsided).
	var sum float64
	var maxR float64
	for _, b := range got.Bins {
		sum += b.Ratio
		if b.Ratio > maxR {
			maxR = b.Ratio
		}
	}
	if !floatEq(sum, 1.0, 1e-9) {
		t.Errorf("ratios should sum to 1.0, got %v", sum)
	}
	if maxR > 0.25 {
		t.Errorf("no bin should hold more than 25%%, got %v", maxR)
	}
	if !floatEq(got.MinPrice, 10.0, 1e-9) {
		t.Errorf("MinPrice = %v, want 10.0", got.MinPrice)
	}
	if !floatEq(got.MaxPrice, 20.0, 1e-9) {
		t.Errorf("MaxPrice = %v, want 20.0", got.MaxPrice)
	}
}

// -----------------------------------------------------------------------------
// High turnover erases historical chips
// -----------------------------------------------------------------------------

func TestChipDistribution_HighTurnoverDecaysHistory(t *testing.T) {
	// 30 bars at 90% turnover each. After ~5 bars, prior chips are
	// 0.1^5 = 1e-5 of original — effectively gone. Last bar dominates.
	bars := makeUniformBars(30, 10, 20, 0.90, 1e5, 1e6)
	got := CalculateChipDistribution(bars, 20)
	if got == nil || len(got.Bins) == 0 {
		t.Fatal("expected non-empty result")
	}
	// The last bar's volume covers the top of the range (step spans
	// n/30..n/30+1 of the way), so chips concentrate in the upper
	// bins. We don't check exact concentration (kernel depends on
	// sigma); just verify ratios sum to 1.0 and there IS concentration.
	var sum float64
	var maxR float64
	for _, b := range got.Bins {
		sum += b.Ratio
		if b.Ratio > maxR {
			maxR = b.Ratio
		}
	}
	if !floatEq(sum, 1.0, 1e-9) {
		t.Errorf("ratios should sum to 1.0, got %v", sum)
	}
	if maxR < 0.10 {
		t.Errorf("expected meaningful concentration from last bar, max ratio = %v", maxR)
	}
}

// -----------------------------------------------------------------------------
// Profit ratio
// -----------------------------------------------------------------------------

func TestChipDistribution_AllChipsAboveCurrentZeroProfit(t *testing.T) {
	// Bars all in [25,30]; current=20 (well below all chips) →
	// every bin center > current → ProfitRatio = 0.
	bars := make([]ChipBar, 5)
	for i := range bars {
		bars[i] = ChipBar{
			Open: 25, High: 30, Low: 25, Close: 20,
			Vol: 1e5, Amount: 27 * 1e5, Turnover: 0.05,
		}
	}
	got := CalculateChipDistribution(bars, 20)
	if got == nil {
		t.Fatal("expected non-empty result")
	}
	if got.ProfitRatio > 1e-6 {
		t.Errorf("expected ProfitRatio ~0, got %v", got.ProfitRatio)
	}
}

func TestChipDistribution_AllChipsBelowCurrentFullProfit(t *testing.T) {
	// Bars all in [5,10]; current=15 (well above all chips) →
	// every bin center ≤ current → ProfitRatio = 1.
	bars := make([]ChipBar, 5)
	for i := range bars {
		bars[i] = ChipBar{
			Open: 5, High: 10, Low: 5, Close: 15,
			Vol: 1e5, Amount: 7 * 1e5, Turnover: 0.05,
		}
	}
	got := CalculateChipDistribution(bars, 20)
	if got == nil {
		t.Fatal("expected non-empty result")
	}
	if got.ProfitRatio < 0.99 {
		t.Errorf("expected ProfitRatio ~1, got %v", got.ProfitRatio)
	}
}

// -----------------------------------------------------------------------------
// TopNBins
// -----------------------------------------------------------------------------

func TestChipDistribution_TopNBins(t *testing.T) {
	bars := makeUniformBars(20, 10, 20, 0.05, 1e5, 1e6)
	got := CalculateChipDistribution(bars, 20)
	top := got.TopNBins(3)
	if len(top) != 3 {
		t.Fatalf("TopNBins(3): got %d, want 3", len(top))
	}
	for i := 0; i < len(top)-1; i++ {
		if top[i].Ratio < top[i+1].Ratio {
			t.Fatalf("TopNBins not sorted desc: %v", top)
		}
	}
	// nil / n<=0 / empty result
	if got.TopNBins(0) != nil {
		t.Error("TopNBins(0) should be nil")
	}
	if got.TopNBins(-1) != nil {
		t.Error("TopNBins(-1) should be nil")
	}
	empty := &ChipDistribution{}
	if empty.TopNBins(3) != nil {
		t.Error("TopNBins on empty Bins should be nil")
	}
	var nilCD *ChipDistribution
	if nilCD.TopNBins(3) != nil {
		t.Error("TopNBins on nil receiver should be nil")
	}
}

// -----------------------------------------------------------------------------
// Helpers
// -----------------------------------------------------------------------------
