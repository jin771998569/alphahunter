package indicator

import (
	"math"
	"sort"
)

// ChipBin is one price bucket in a chip-distribution histogram.
//
// Price is the bucket center (in raw currency units). Ratio is the
// fraction of total chip volume assigned to this bucket, in [0, 1].
// Ratios across all bins sum to 1.0 (within float tolerance) for a
// well-formed result; the caller does not need to renormalize.
type ChipBin struct {
	Price float64 `json:"price"`
	Ratio float64 `json:"ratio"`
}

// ChipDistribution is the output of CalculateChipDistribution.
//
// It is the histogram view of "where the chips are" — i.e. the cost
// distribution of shares currently held, estimated from historical
// turnover. Used by the per-stock 筹码图 in StockDetailView (G16.4).
//
// Definitions (see also go-stock's chip_distribution.go, which this
// implementation mirrors in approach, not in code):
//
//   - Current     — last bar's close (fallback to high if close is zero).
//   - AvgCost     — weighted average of bin centers by volume, Σ(p_i·v_i)/Σv_i.
//   - ProfitRatio — fraction of chip volume at prices ≤ Current. ≥0.5
//                   means "more holders are in profit than at a loss".
//   - MinPrice    — lowest low across all bars (inclusive lower bound).
//   - MaxPrice    — highest high across all bars (inclusive upper bound).
//   - Bins        — `bins` buckets evenly split across [MinPrice, MaxPrice].
//                   Bin center = MinPrice + (i + 0.5) * width.
//
// If `bars` is empty, the function returns a zero-valued struct
// (not nil, not an error) — the caller decides what "no data" means
// in its context (e.g. a 404 response, or an empty histogram chart).
type ChipDistribution struct {
	Current     float64   `json:"current"`
	AvgCost     float64   `json:"avg_cost"`
	ProfitRatio float64   `json:"profit_ratio"`
	MinPrice    float64   `json:"min_price"`
	MaxPrice    float64   `json:"max_price"`
	Bins        []ChipBin `json:"bins"`
}

// ChipBar is the minimal input shape for one K-line. All values are
// in raw units (price as currency, volume in shares, turnover as a
// fraction in [0, 1] — NOT a percentage).
//
// Defined in this package (not as model.KlineDaily) on purpose:
// indicator/ stays free of model/ and source/ dependencies so the
// math can be unit-tested in isolation and benchmarked against
// synthetic fixtures. Conversion from model.KlineDaily happens at
// the service layer (planned in G16.1).
type ChipBar struct {
	Open     float64
	High     float64
	Low      float64
	Close    float64
	Vol      float64
	Amount   float64
	Turnover float64 // 0..1 fraction. Values outside [0, 1] are clamped.
}

// CalculateChipDistribution returns the chip-distribution histogram
// computed from `bars` split into `bins` price levels spanning
// [MinPrice, MaxPrice] across the input.
//
// Algorithm (engineering approximation, no private chip feeds):
//
//  1. Detect [MinPrice, MaxPrice] from per-bar Low / High. Bins
//     beyond that range are impossible — we never assign volume to
//     prices outside what the stock actually traded at.
//  2. For each bar in chronological order:
//     a. Decay every existing bin by (1 - Turnover): "old chips
//        that turned over today leave the pool, replaced by today's
//        traded volume".
//     b. Distribute today's Volume into bins within [Low, High]
//        using a Gaussian kernel centered on the bar's cost-center
//        (VWAP when Amount > 0, else typical price (H+L+C)/3, then
//        (H+L+O+C)/4, then midpoint of [Low, High]).
//     c. sigma of the kernel = max(span * 0.18, max(High * 1e-6, 1e-6))
//        — narrow for 一字板 (low == high) so volume concentrates in
//        a single bin, wider for normal bars.
//     d. If High == Low (一字板), fall back to a uniform single-bin
//        drop (no kernel needed).
//
//  3. After all bars, sum bin volumes. Compute AvgCost (weighted
//     average) and ProfitRatio (mass of bins with center ≤ Current).
//     Ratio in each bin is bin_vol / total_vol.
//
// `bins` is clamped to [1, 300]; the default for invalid input is
// 80. `bars` with Vol <= 0 or non-finite prices are skipped silently
// (they contribute nothing). An empty input returns the zero-value
// struct (not an error) so the caller can render an empty chart
// without special-casing.
func CalculateChipDistribution(bars []ChipBar, bins int) *ChipDistribution {
	if len(bars) == 0 {
		return &ChipDistribution{}
	}
	if bins <= 0 {
		bins = 80
	}
	if bins > 300 {
		bins = 300
	}

	minP, maxP := chipDetectRange(bars)
	if minP <= 0 || maxP <= 0 || maxP < minP {
		return &ChipDistribution{}
	}
	if maxP == minP {
		// Degenerate: all bars at the same price. Return a single-bin
		// result so the chart still has a meaningful point.
		maxP = minP * 1.001
	}
	width := (maxP - minP) / float64(bins)
	if !isFiniteF(width) || width <= 0 {
		return &ChipDistribution{}
	}

	dist := make([]float64, bins)
	for _, bar := range bars {
		if !isFiniteF(bar.Low) || !isFiniteF(bar.High) || !isFiniteF(bar.Vol) {
			continue
		}
		if bar.Vol <= 0 || bar.High <= 0 || bar.Low <= 0 {
			continue
		}
		low, high := bar.Low, bar.High
		if high < low {
			low, high = high, low
		}
		turn := bar.Turnover
		if !isFiniteF(turn) {
			turn = 0
		}
		if turn < 0 {
			turn = 0
		}
		if turn > 0.98 {
			turn = 0.98 // 100% turnover would zero all priors — guard the math.
		}

		// Step (a): decay historical chips.
		remain := 1.0 - turn
		for i := range dist {
			dist[i] *= remain
		}

		// Step (b-d): distribute today's volume.
		center := chipBarCostCenter(low, high, bar.Open, bar.Close, bar.Vol, bar.Amount)
		chipAddKernel(dist, bins, minP, width, low, high, bar.Vol, center)
	}

	cur := bars[len(bars)-1].Close
	if !isFiniteF(cur) || cur <= 0 {
		cur = bars[len(bars)-1].High
	}
	if !isFiniteF(cur) {
		cur = 0
	}

	return chipFinalize(dist, minP, width, cur)
}

// chipDetectRange returns the (min Low, max High) across bars,
// ignoring non-finite or non-positive entries.
func chipDetectRange(bars []ChipBar) (minP, maxP float64) {
	minP = math.MaxFloat64
	maxP = 0
	for _, b := range bars {
		if !isFiniteF(b.Low) || !isFiniteF(b.High) {
			continue
		}
		if b.Low > 0 && b.Low < minP {
			minP = b.Low
		}
		if b.High > 0 && b.High > maxP {
			maxP = b.High
		}
	}
	if minP == math.MaxFloat64 {
		minP = 0
	}
	return minP, maxP
}

// chipBarCostCenter picks the "central traded price" for one bar.
// Order of preference: VWAP, (H+L+C)/3, (H+L+O+C)/4, (H+L)/2.
// Returned value is always clamped into [low, high] when both are
// positive and well-ordered, so the Gaussian kernel never spreads
// volume outside the bar's actual traded range.
func chipBarCostCenter(low, high, open, close, vol, amount float64) float64 {
	if !isFiniteF(low) || !isFiniteF(high) || high < low || low <= 0 || high <= 0 {
		if isFiniteF(low) && isFiniteF(high) {
			return (low + high) / 2
		}
		return 0
	}
	if isFiniteF(amount) && amount > 0 && isFiniteF(vol) && vol > 0 {
		vwap := amount / vol
		if isFiniteF(vwap) && vwap > 0 {
			return clampF(vwap, low, high)
		}
	}
	if isFiniteF(close) && close > 0 {
		tp := (high + low + close) / 3
		if isFiniteF(tp) {
			return clampF(tp, low, high)
		}
	}
	if isFiniteF(open) && open > 0 && isFiniteF(close) && close > 0 {
		tp := (high + low + open + close) / 4
		if isFiniteF(tp) {
			return clampF(tp, low, high)
		}
	}
	return (high + low) / 2
}

// chipAddKernel places `vol` into the bins within [low, high] using a
// Gaussian kernel centered at `center`. If high == low (一字板), the
// volume is added to a single bin instead of running a kernel.
func chipAddKernel(dist []float64, bins int, minP, width, low, high, vol, center float64) {
	if vol <= 0 || low <= 0 || high <= 0 {
		return
	}
	lo, hi := low, high
	if hi < lo {
		lo, hi = hi, lo
	}
	span := hi - lo

	loIdx := int(math.Floor((lo - minP) / width))
	hiIdx := int(math.Floor((hi - minP) / width))
	if loIdx < 0 {
		loIdx = 0
	}
	if hiIdx < 0 {
		hiIdx = 0
	}
	if loIdx >= bins {
		loIdx = bins - 1
	}
	if hiIdx >= bins {
		hiIdx = bins - 1
	}
	if hiIdx < loIdx {
		return
	}

	// 一字板: span ≈ 0, drop into a single bin to avoid dividing by
	// a degenerate sigma.
	if span < 1e-9*math.Max(1, hi) {
		mid := (lo + hi) / 2
		i := int(math.Floor((mid - minP) / width))
		if i < 0 {
			i = 0
		}
		if i >= bins {
			i = bins - 1
		}
		dist[i] += vol
		return
	}

	m := center
	if !isFiniteF(m) {
		m = (lo + hi) / 2
	}
	m = clampF(m, lo, hi)
	sigma := math.Max(span*0.18, math.Max(hi*1e-6, 1e-6))

	// First pass: compute the weight sum over the affected bins so
	// the kernel sums to 1.0 (avoids leaking mass to bins outside
	// the [lo, hi] window, which would distort the histogram).
	var wsum float64
	for i := loIdx; i <= hiIdx; i++ {
		bc := minP + (float64(i)+0.5)*width
		if bc < lo || bc > hi {
			continue
		}
		d := (bc - m) / sigma
		wsum += math.Exp(-0.5 * d * d)
	}
	if !isFiniteF(wsum) || wsum <= 0 {
		// Fallback to uniform distribution if the kernel degenerates
		// (e.g. extreme sigma). Better than zeroing out the bar.
		cnt := float64(hiIdx - loIdx + 1)
		add := vol / cnt
		for i := loIdx; i <= hiIdx; i++ {
			dist[i] += add
		}
		return
	}

	for i := loIdx; i <= hiIdx; i++ {
		bc := minP + (float64(i)+0.5)*width
		if bc < lo || bc > hi {
			continue
		}
		d := (bc - m) / sigma
		w := math.Exp(-0.5 * d * d)
		dist[i] += vol * w / wsum
	}
}

// chipFinalize converts the raw bin volumes into the public struct:
// normalizes ratios, computes avg_cost and profit_ratio, and returns
// a fresh slice (caller may freely retain or mutate Bins).
func chipFinalize(dist []float64, minP, width, current float64) *ChipDistribution {
	var sum float64
	for _, v := range dist {
		sum += v
	}

	items := make([]ChipBin, len(dist))
	avgCost := 0.0
	profitVol := 0.0
	for i, v := range dist {
		center := minP + (float64(i)+0.5)*width
		ratio := 0.0
		if sum > 0 {
			ratio = v / sum
		}
		items[i] = ChipBin{Price: center, Ratio: ratio}
		avgCost += v * center
		if center <= current {
			profitVol += v
		}
	}
	if sum > 0 {
		avgCost = avgCost / sum
	}
	profitRatio := 0.0
	if sum > 0 {
		profitRatio = profitVol / sum
	}

	return &ChipDistribution{
		Current:     current,
		AvgCost:     avgCost,
		ProfitRatio: profitRatio,
		MinPrice:    minP,
		MaxPrice:    minP + width*float64(len(dist)),
		Bins:        items,
	}
}

// TopNBins returns the n bins with the highest Ratio, sorted
// descending. Returns nil if `n <= 0` or `cd` is nil or has no bins.
// Useful for "筹码峰 Top10" lists in the UI.
func (cd *ChipDistribution) TopNBins(n int) []ChipBin {
	if cd == nil || len(cd.Bins) == 0 || n <= 0 {
		return nil
	}
	cp := make([]ChipBin, len(cd.Bins))
	copy(cp, cd.Bins)
	sort.Slice(cp, func(i, j int) bool { return cp[i].Ratio > cp[j].Ratio })
	if n > len(cp) {
		n = len(cp)
	}
	return cp[:n]
}

// isFiniteF returns true when x is a real, non-NaN, non-Inf float.
func isFiniteF(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}

// clampF returns x constrained to [lo, hi].
func clampF(x, lo, hi float64) float64 {
	return math.Min(hi, math.Max(lo, x))
}
