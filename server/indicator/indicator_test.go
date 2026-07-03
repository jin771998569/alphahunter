package indicator

import (
	"math"
	"testing"
)

// floatEq compares two floats with an absolute tolerance. NaN ==
// NaN is treated as equal (both must be NaN).
func floatEq(a, b, tol float64) bool {
	if math.IsNaN(a) && math.IsNaN(b) {
		return true
	}
	if math.IsNaN(a) || math.IsNaN(b) {
		return false
	}
	return math.Abs(a-b) <= tol
}

func sliceEq(a, b []float64, tol float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !floatEq(a[i], b[i], tol) {
			return false
		}
	}
	return true
}

// -----------------------------------------------------------------------------
// MA
// -----------------------------------------------------------------------------

func TestMA_BasicSliding(t *testing.T) {
	// [1..10], period 3 → first 2 NaN, then 2, 3, 4, ..., 9.
	in := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	want := []float64{math.NaN(), math.NaN(), 2, 3, 4, 5, 6, 7, 8, 9}
	got := MA(in, 3)
	if !sliceEq(got, want, 1e-9) {
		t.Fatalf("MA(3) = %v, want %v", got, want)
	}
}

func TestMA_PeriodLargerThanInput(t *testing.T) {
	got := MA([]float64{1, 2, 3}, 5)
	if !math.IsNaN(got[0]) || !math.IsNaN(got[2]) {
		t.Fatalf("expected all NaN, got %v", got)
	}
}

func TestMA_ZeroOrNegativePeriod(t *testing.T) {
	in := []float64{1, 2, 3, 4, 5}
	if !sliceEq(MA(in, 0), nanSlice(5), 0) {
		t.Fatal("MA period 0 should be all NaN")
	}
	if !sliceEq(MA(in, -1), nanSlice(5), 0) {
		t.Fatal("MA negative period should be all NaN")
	}
}

func TestMA_EmptyInput(t *testing.T) {
	got := MA(nil, 3)
	if len(got) != 0 {
		t.Fatalf("MA(nil) len = %d, want 0", len(got))
	}
}

func TestMA_Period1(t *testing.T) {
	in := []float64{1, 5, 9, 2}
	got := MA(in, 1)
	// MA(1) = input itself from bar 0 onward.
	if !sliceEq(got, in, 1e-9) {
		t.Fatalf("MA(1) = %v, want %v", got, in)
	}
}

// -----------------------------------------------------------------------------
// EMA
// -----------------------------------------------------------------------------

func TestEMA_FirstOutputIsSeedSMA(t *testing.T) {
	in := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	got := EMA(in, 5)
	if !math.IsNaN(got[0]) || !math.IsNaN(got[3]) {
		t.Fatalf("expected NaN through index 3, got %v", got[:4])
	}
	// Index 4 should be SMA(1..5) = 3.
	if math.Abs(got[4]-3.0) > 1e-9 {
		t.Fatalf("EMA seed = %v, want 3", got[4])
	}
}

func TestEMA_Recurrence(t *testing.T) {
	// alpha = 2/(5+1) = 0.3333. Seed = 3 (SMA 1..5).
	// EMA[5] = 0.3333*6 + 0.6667*3 = 2 + 2 = 4.0
	in := []float64{1, 2, 3, 4, 5, 6}
	got := EMA(in, 5)
	want5 := 0.3333333333333333*6.0 + 0.6666666666666666*3.0
	if math.Abs(got[5]-want5) > 1e-9 {
		t.Fatalf("EMA[5] = %v, want %v", got[5], want5)
	}
}

func TestEMA_ShortInput(t *testing.T) {
	got := EMA([]float64{1, 2, 3}, 5)
	if !math.IsNaN(got[2]) {
		t.Fatalf("EMA short input should be all NaN, got %v", got)
	}
}

// -----------------------------------------------------------------------------
// MACD
// -----------------------------------------------------------------------------

func TestMACD_Shape(t *testing.T) {
	in := make([]float64, 100)
	for i := range in {
		in[i] = 10 + float64(i)*0.1 // uptrend → DIF > 0
	}
	res := MACD(in, 12, 26, 9)
	if len(res.DIF) != 100 || len(res.DEA) != 100 || len(res.HIST) != 100 {
		t.Fatal("MACD output length mismatch")
	}
	// Before index 25 (slow-1) all should be NaN.
	for i := 0; i < 25; i++ {
		if !math.IsNaN(res.DIF[i]) {
			t.Fatalf("DIF[%d] should be NaN, got %v", i, res.DIF[i])
		}
	}
	// After warmup, in an uptrend DIF > 0 and HIST ≈ 0 (slow trend → small bar).
	if math.IsNaN(res.DIF[99]) || res.DIF[99] <= 0 {
		t.Fatalf("uptrend DIF[99] = %v, want > 0", res.DIF[99])
	}
	// |HIST| should be small but not NaN — sign can drift with very small slopes.
	if math.IsNaN(res.HIST[99]) {
		t.Fatal("uptrend HIST[99] should be defined")
	}
}

func TestMACD_FlatInput(t *testing.T) {
	flat := make([]float64, 100)
	for i := range flat {
		flat[i] = 50.0
	}
	res := MACD(flat, 12, 26, 9)
	// Flat prices → DIF = DEA = HIST = 0 from warmup onward.
	for i := 34; i < 100; i++ {
		if math.Abs(res.DIF[i]) > 1e-9 {
			t.Fatalf("flat DIF[%d] = %v, want 0", i, res.DIF[i])
		}
		if math.Abs(res.HIST[i]) > 1e-9 {
			t.Fatalf("flat HIST[%d] = %v, want 0", i, res.HIST[i])
		}
	}
}

func TestMACD_BadParams(t *testing.T) {
	in := make([]float64, 100)
	res := MACD(in, 0, 26, 9)
	if !math.IsNaN(res.DIF[50]) {
		t.Fatal("fast=0 should produce all NaN")
	}
	res = MACD(in, 26, 12, 9) // fast >= slow
	if !math.IsNaN(res.DIF[50]) {
		t.Fatal("fast >= slow should produce all NaN")
	}
}

// -----------------------------------------------------------------------------
// KDJ
// -----------------------------------------------------------------------------

func TestKDJ_Seeding(t *testing.T) {
	// First 8 outputs (period=9) should be NaN; index 8 onward defined.
	h := make([]float64, 20)
	l := make([]float64, 20)
	c := make([]float64, 20)
	for i := range c {
		h[i], l[i], c[i] = 100+float64(i), 90+float64(i), 95+float64(i)
	}
	res := KDJ(h, l, c, 9, 2, 2)
	for i := 0; i < 8; i++ {
		if !math.IsNaN(res.K[i]) || !math.IsNaN(res.D[i]) || !math.IsNaN(res.J[i]) {
			t.Fatalf("KDJ should be NaN before warmup, got K=%v D=%v J=%v at i=%d",
				res.K[i], res.D[i], res.J[i], i)
		}
	}
	if math.IsNaN(res.K[8]) {
		t.Fatal("KDJ[8] should be defined")
	}
}

func TestKDJ_OverboughtRange(t *testing.T) {
	// Strong uptrend: K / D should saturate near 100.
	h := make([]float64, 30)
	l := make([]float64, 30)
	c := make([]float64, 30)
	for i := range c {
		h[i] = float64(i + 100)
		l[i] = float64(i + 100) - 5
		c[i] = float64(i + 100) // close = high → RSV = 100
	}
	res := KDJ(h, l, c, 9, 2, 2)
	if res.K[29] < 99 || res.D[29] < 99 || res.J[29] < 99 {
		t.Fatalf("uptrend KDJ should saturate, got K=%v D=%v J=%v",
			res.K[29], res.D[29], res.J[29])
	}
}

func TestKDJ_JIs3KMinus2D(t *testing.T) {
	h := []float64{10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30}
	l := []float64{9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29}
	c := []float64{9.5, 10.5, 11.5, 12.5, 13.5, 14.5, 15.5, 16.5, 17.5, 18.5, 19.5, 20.5, 21.5, 22.5, 23.5, 24.5, 25.5, 26.5, 27.5, 28.5, 29.5}
	res := KDJ(h, l, c, 9, 2, 2)
	for i := 8; i < 21; i++ {
		wantJ := 3*res.K[i] - 2*res.D[i]
		if math.Abs(res.J[i]-wantJ) > 1e-9 {
			t.Fatalf("J[%d]=%v, want 3K-2D=%v", i, res.J[i], wantJ)
		}
	}
}

// -----------------------------------------------------------------------------
// BOLL
// -----------------------------------------------------------------------------

func TestBOLL_Symmetry(t *testing.T) {
	in := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21}
	res := BOLL(in, 20, 2.0)
	// At i=20, MA window = prices[1:21] = [2..21] → mean = (2+21)/2 = 11.5.
	if math.Abs(res.Mid[20]-11.5) > 1e-9 {
		t.Fatalf("BOLL Mid[20] = %v, want 11.5", res.Mid[20])
	}
	// Up - Mid = Mid - Dn (symmetric around Mid).
	for i := 19; i < 21; i++ {
		if math.IsNaN(res.Up[i]) || math.IsNaN(res.Mid[i]) || math.IsNaN(res.Dn[i]) {
			continue
		}
		upGap := res.Up[i] - res.Mid[i]
		dnGap := res.Mid[i] - res.Dn[i]
		if math.Abs(upGap-dnGap) > 1e-9 {
			t.Fatalf("BOLL asymmetry at %d: upGap=%v dnGap=%v", i, upGap, dnGap)
		}
	}
}

func TestBOLL_BandContainsMid(t *testing.T) {
	in := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25}
	res := BOLL(in, 20, 2.0)
	for i := 19; i < 25; i++ {
		if !(res.Dn[i] <= res.Mid[i] && res.Mid[i] <= res.Up[i]) {
			t.Fatalf("BOLL band ordering violated at %d", i)
		}
	}
}

// -----------------------------------------------------------------------------
// RSI
// -----------------------------------------------------------------------------

func TestRSI_AllGains(t *testing.T) {
	// Monotonically increasing → RSI = 100.
	in := make([]float64, 30)
	for i := range in {
		in[i] = float64(i + 1)
	}
	got := RSI(in, 14)
	if math.Abs(got[29]-100) > 1e-9 {
		t.Fatalf("all-gain RSI = %v, want 100", got[29])
	}
}

func TestRSI_AllLosses(t *testing.T) {
	// Monotonically decreasing → RSI = 0.
	in := make([]float64, 30)
	for i := range in {
		in[i] = float64(30 - i)
	}
	got := RSI(in, 14)
	if got[29] > 1e-9 {
		t.Fatalf("all-loss RSI = %v, want 0", got[29])
	}
}

func TestRSI_FlatIs50(t *testing.T) {
	in := make([]float64, 30)
	for i := range in {
		in[i] = 50
	}
	got := RSI(in, 14)
	if math.Abs(got[29]-50) > 1e-9 {
		t.Fatalf("flat RSI = %v, want 50", got[29])
	}
}

func TestRSI_ShortInput(t *testing.T) {
	got := RSI([]float64{1, 2, 3, 4, 5}, 14)
	// len(prices) <= period → all NaN.
	if !math.IsNaN(got[4]) {
		t.Fatalf("short-input RSI should be NaN, got %v", got[4])
	}
}

// -----------------------------------------------------------------------------
// stddev
// -----------------------------------------------------------------------------

func TestStddev_ConstantSeries(t *testing.T) {
	// Constant 7 → stddev = 0 from warmup onward.
	in := []float64{7, 7, 7, 7, 7, 7, 7, 7, 7, 7}
	sd := stddev(in, 5)
	if math.Abs(sd[4]) > 1e-9 || math.Abs(sd[9]) > 1e-9 {
		t.Fatalf("constant stddev should be 0, got %v / %v", sd[4], sd[9])
	}
}

func TestStddev_KnownValues(t *testing.T) {
	// [2,4,4,4,5,5,7,9] → mean=5, variance=4, stddev=2 (population).
	in := []float64{2, 4, 4, 4, 5, 5, 7, 9}
	sd := stddev(in, 8)
	want := 2.0
	if math.Abs(sd[7]-want) > 1e-9 {
		t.Fatalf("stddev = %v, want %v", sd[7], want)
	}
}

// -----------------------------------------------------------------------------
// NaN / shape sanity
// -----------------------------------------------------------------------------

func TestAllIndicators_LengthMatchesInput(t *testing.T) {
	prices := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30}
	highs := append([]float64{}, prices...)
	for i := range highs {
		highs[i] += 1
	}
	lows := append([]float64{}, prices...)
	for i := range lows {
		lows[i] -= 1
	}
	if len(MA(prices, 5)) != len(prices) {
		t.Fatal("MA length")
	}
	if len(EMA(prices, 5)) != len(prices) {
		t.Fatal("EMA length")
	}
	res := MACD(prices, 12, 26, 9)
	if len(res.DIF) != len(prices) || len(res.DEA) != len(prices) || len(res.HIST) != len(prices) {
		t.Fatal("MACD length")
	}
	kdj := KDJ(highs, lows, prices, 9, 2, 2)
	if len(kdj.K) != len(prices) || len(kdj.D) != len(prices) || len(kdj.J) != len(prices) {
		t.Fatal("KDJ length")
	}
	boll := BOLL(prices, 20, 2)
	if len(boll.Mid) != len(prices) || len(boll.Up) != len(prices) || len(boll.Dn) != len(prices) {
		t.Fatal("BOLL length")
	}
	if len(RSI(prices, 14)) != len(prices) {
		t.Fatal("RSI length")
	}
}