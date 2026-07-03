// Package indicator provides pure-function technical indicators
// operating on float64 price / volume series.
//
// Conventions
//
//   - All series-returning functions produce output of the same length
//     as the input.
//   - Positions before the indicator has enough history are filled
//     with math.NaN(); callers must skip NaN values when reading.
//   - Implementations match Chinese A-share conventions (KDJ uses the
//     "stochastic smoothing" K = 2/3*K_prev + 1/3*RSV, MACD bar is
//     multiplied by 2 to match 同花顺 / 通达信).
//   - No I/O, no GORM, no globals — every function is referentially
//     transparent so it can be benchmarked and unit-tested with
//     deterministic fixtures.
package indicator

import "math"

// -----------------------------------------------------------------------------
// Simple Moving Average
// -----------------------------------------------------------------------------

// MA returns the trailing-N simple moving average of `prices`.
// Output[i] = mean(prices[i-N+1 : i+1]) for i >= N-1, else NaN.
// If period <= 0 or len(prices) == 0 the result is all NaN.
func MA(prices []float64, period int) []float64 {
	out := nanSlice(len(prices))
	if period <= 0 || len(prices) < period {
		return out
	}
	// Sliding window sum — O(n) instead of O(n*period).
	var sum float64
	for i := 0; i < period; i++ {
		sum += prices[i]
	}
	out[period-1] = sum / float64(period)
	for i := period; i < len(prices); i++ {
		sum += prices[i] - prices[i-period]
		out[i] = sum / float64(period)
	}
	return out
}

// -----------------------------------------------------------------------------
// Exponential Moving Average
// -----------------------------------------------------------------------------

// EMA returns the exponential moving average with smoothing factor
// alpha = 2 / (period + 1). The series is seeded with prices[0]
// (so the first `period-1` entries are NaN, matching how 同花顺 plots
// EMA from bar 0 instead of leaking a forward-filled value).
func EMA(prices []float64, period int) []float64 {
	out := nanSlice(len(prices))
	if period <= 0 || len(prices) == 0 {
		return out
	}
	if len(prices) < period {
		return out
	}
	alpha := 2.0 / float64(period+1)
	// Seed with SMA over the first `period` bars (standard practice).
	var sum float64
	for i := 0; i < period; i++ {
		sum += prices[i]
	}
	out[period-1] = sum / float64(period)
	for i := period; i < len(prices); i++ {
		out[i] = alpha*prices[i] + (1-alpha)*out[i-1]
	}
	return out
}

// -----------------------------------------------------------------------------
// MACD
// -----------------------------------------------------------------------------

// MACDResult holds the three MACD series. HIST is the bar height
// (DIF - DEA) * 2, matching 同花顺 / 通达信 displays.
type MACDResult struct {
	DIF  []float64 // fast EMA - slow EMA
	DEA  []float64 // signal line (EMA of DIF)
	HIST []float64 // bar = 2 * (DIF - DEA)
}

// MACD computes the Moving Average Convergence / Divergence indicator.
// fast / slow / signal default to 12 / 26 / 9 (the canonical values).
func MACD(prices []float64, fast, slow, signal int) MACDResult {
	n := len(prices)
	res := MACDResult{
		DIF:  nanSlice(n),
		DEA:  nanSlice(n),
		HIST: nanSlice(n),
	}
	if fast <= 0 || slow <= 0 || signal <= 0 || fast >= slow || n < slow+signal {
		return res
	}
	fastEMA := EMA(prices, fast)
	slowEMA := EMA(prices, slow)
	for i := slow - 1; i < n; i++ {
		res.DIF[i] = fastEMA[i] - slowEMA[i]
	}
	// DEA = EMA of DIF (sliced from where DIF is defined).
	difValid := res.DIF[slow-1:]
	res.DEA = appendLeftNaN(EMA(difValid, signal), slow-1, n)
	for i := slow - 1; i < n; i++ {
		res.HIST[i] = 2 * (res.DIF[i] - res.DEA[i])
	}
	return res
}

// -----------------------------------------------------------------------------
// KDJ
// -----------------------------------------------------------------------------

// KDJResult holds the three KDJ lines. Chinese TA convention: K / D
// are smoothed via K = 2/3*K_prev + 1/3*RSV (rather than a plain
// moving average), seeded with K(0) = D(0) = 50.
type KDJResult struct {
	K, D, J []float64
}

// KDJ computes the stochastic oscillator.
//   - n: RSV lookback window (default 9)
//   - kSmooth / dSmooth: prior weight coefficient numerator (default 2,
//     i.e. K = 2/3 * K_prev + 1/3 * RSV).
func KDJ(highs, lows, closes []float64, n, kSmooth, dSmooth int) KDJResult {
	size := len(closes)
	res := KDJResult{
		K: nanSlice(size),
		D: nanSlice(size),
		J: nanSlice(size),
	}
	if n <= 0 || kSmooth <= 0 || dSmooth <= 0 || size < n {
		return res
	}
	var prevK, prevD float64 = 50, 50
	for i := n - 1; i < size; i++ {
		hh, ll := extremes(highs[i-n+1:i+1], lows[i-n+1:i+1])
		rsv := 0.0
		if hh != ll {
			rsv = (closes[i] - ll) / (hh - ll) * 100
		}
		k := float64(kSmooth)*prevK/float64(kSmooth+1) + rsv/float64(kSmooth+1)
		d := float64(dSmooth)*prevD/float64(dSmooth+1) + k/float64(dSmooth+1)
		j := 3*k - 2*d
		res.K[i], res.D[i], res.J[i] = k, d, j
		prevK, prevD = k, d
	}
	return res
}

// -----------------------------------------------------------------------------
// Bollinger Bands
// -----------------------------------------------------------------------------

// BOLLResult holds the three Bollinger band series.
type BOLLResult struct {
	Mid []float64 // SMA(N)
	Up  []float64 // Mid + k * StdDev(N)
	Dn  []float64 // Mid - k * StdDev(N)
}

// BOLL computes Bollinger Bands. Default period = 20, k = 2.
func BOLL(prices []float64, period int, k float64) BOLLResult {
	n := len(prices)
	res := BOLLResult{
		Mid: nanSlice(n),
		Up:  nanSlice(n),
		Dn:  nanSlice(n),
	}
	if period <= 0 || k <= 0 || n < period {
		return res
	}
	res.Mid = MA(prices, period)
	sd := stddev(prices, period)
	for i := period - 1; i < n; i++ {
		res.Up[i] = res.Mid[i] + k*sd[i]
		res.Dn[i] = res.Mid[i] - k*sd[i]
	}
	return res
}

// -----------------------------------------------------------------------------
// RSI (Wilder smoothing)
// -----------------------------------------------------------------------------

// RSI returns the Relative Strength Index using Wilder smoothing.
// First `period` entries are NaN; from `period` onward the value is
//   100 - 100 / (1 + avgGain / avgLoss)
// where avgGain / avgLoss are Wilder-smoothed (prior * (N-1)/N + current / N).
// All-zero changes → RSI = 50.
func RSI(prices []float64, period int) []float64 {
	out := nanSlice(len(prices))
	if period <= 0 || len(prices) <= period {
		return out
	}
	// Seed with the average gain / loss over the first `period` changes.
	var gain, loss float64
	for i := 1; i <= period; i++ {
		ch := prices[i] - prices[i-1]
		if ch > 0 {
			gain += ch
		} else {
			loss -= ch
		}
	}
	avgGain := gain / float64(period)
	avgLoss := loss / float64(period)
	out[period] = rsiFrom(avgGain, avgLoss)
	// Wilder smoothing thereafter.
	for i := period + 1; i < len(prices); i++ {
		ch := prices[i] - prices[i-1]
		g, l := 0.0, 0.0
		if ch > 0 {
			g = ch
		} else {
			l = -ch
		}
		avgGain = (avgGain*float64(period-1) + g) / float64(period)
		avgLoss = (avgLoss*float64(period-1) + l) / float64(period)
		out[i] = rsiFrom(avgGain, avgLoss)
	}
	return out
}

func rsiFrom(avgGain, avgLoss float64) float64 {
	if avgLoss == 0 {
		if avgGain == 0 {
			return 50
		}
		return 100
	}
	rs := avgGain / avgLoss
	return 100 - 100/(1+rs)
}

// -----------------------------------------------------------------------------
// Internal helpers
// -----------------------------------------------------------------------------

// stddev returns the trailing-N population standard deviation.
// Output[i] = NaN for i < N-1.
func stddev(prices []float64, period int) []float64 {
	out := nanSlice(len(prices))
	if period <= 0 || len(prices) < period {
		return out
	}
	for i := period - 1; i < len(prices); i++ {
		window := prices[i-period+1 : i+1]
		var sum, sumSq float64
		for _, v := range window {
			sum += v
			sumSq += v * v
		}
		mean := sum / float64(period)
		variance := sumSq/float64(period) - mean*mean
		if variance < 0 {
			variance = 0 // numerical drift guard
		}
		out[i] = math.Sqrt(variance)
	}
	return out
}

// extremes finds the highest high and lowest low over the trailing
// window. Assumes highs and lows have equal length >= 1.
func extremes(highs, lows []float64) (hh, ll float64) {
	hh = highs[0]
	ll = lows[0]
	for _, h := range highs[1:] {
		if h > hh {
			hh = h
		}
	}
	for _, l := range lows[1:] {
		if l < ll {
			ll = l
		}
	}
	return
}

// nanSlice returns a slice of NaNs of length n.
func nanSlice(n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	return out
}

// appendLeftNaN left-pads `in` with NaN so that the returned slice
// has total length `total`. Used by MACD when DEA is computed on the
// truncated DIF window.
func appendLeftNaN(in []float64, leftPad, total int) []float64 {
	out := make([]float64, total)
	for i := range out {
		out[i] = math.NaN()
	}
	copy(out[leftPad:], in)
	return out
}