package backtest

import "math"

// -----------------------------------------------------------------------------
// Built-in strategies
// -----------------------------------------------------------------------------
//
// Each strategy is a struct (not a closure) so it can carry state
// (e.g. cached MA values) and be inspected in tests. All strategies
// are stateless-friendly: a fresh instance behaves identically on a
// given input stream.
//
// Convention: strategies decide on each bar based on the CLOSE of
// the current bar; the engine acts on the NEXT bar's open. This is
// the standard "no look-ahead" backtest convention — the close you
// see at end-of-day T is what triggers a fill at open T+1.

// BuyAndHoldStrategy buys on bar 0 and never sells. The classic
// benchmark: any active strategy should beat this on risk-adjusted
// returns, otherwise it's not worth the trading friction.
type BuyAndHoldStrategy struct{ Bought bool }

func (s *BuyAndHoldStrategy) Name() string { return "buy_and_hold" }
func (s *BuyAndHoldStrategy) Decide(bar KlineBar, pos Position, cash float64, equity float64) Signal {
	if !s.Bought && cash > 0 {
		s.Bought = true
		return Signal{Action: ActionBuy, Reason: "buy_and_hold entry"}
	}
	return Signal{Action: ActionHold}
}

// MAStrategy enters on short-MA crossing above long-MA (golden
// cross) and exits on the reverse (death cross). Default 5/20.
// Inlined MA calculation keeps the strategy self-contained — the
// indicator package could be reused but then we'd pull all of G11
// into this package's transitive deps.
type MAStrategy struct {
	Short       int
	Long        int
	prices      []float64
}

func NewMAStrategy(short, long int) *MAStrategy {
	if short <= 0 {
		short = 5
	}
	if long <= 0 {
		long = 20
	}
	return &MAStrategy{Short: short, Long: long}
}

func (s *MAStrategy) Name() string {
	return "ma_cross"
}

func (s *MAStrategy) Decide(bar KlineBar, pos Position, cash float64, equity float64) Signal {
	s.prices = append(s.prices, bar.Close)
	if len(s.prices) < s.Long {
		return Signal{Action: ActionHold}
	}
	short := ma(s.prices, s.Short)
	long_ := ma(s.prices, s.Long)
	if math.IsNaN(short) || math.IsNaN(long_) {
		return Signal{Action: ActionHold}
	}
	prevShort := ma(s.prices[:len(s.prices)-1], s.Short)
	prevLong := ma(s.prices[:len(s.prices)-1], s.Long)
	switch {
	case prevShort <= prevLong && short > long_ && pos.Qty == 0:
		return Signal{Action: ActionBuy, Reason: "golden cross"}
	case prevShort >= prevLong && short < long_ && pos.Qty > 0:
		return Signal{Action: ActionSell, Reason: "death cross"}
	}
	return Signal{Action: ActionHold}
}

// RSIStrategy buys when RSI(14) crosses above 30 (oversold → exit)
// and sells when RSI crosses below 70 (overbought → exit). Wilder
// smoothing matching the indicator package.
type RSIStrategy struct {
	Period     int
	Overbought float64
	Oversold   float64
	prices     []float64
}

func NewRSIStrategy(period int) *RSIStrategy {
	if period <= 0 {
		period = 14
	}
	return &RSIStrategy{Period: period, Overbought: 70, Oversold: 30}
}

func (s *RSIStrategy) Name() string { return "rsi" }
func (s *RSIStrategy) Decide(bar KlineBar, pos Position, cash float64, equity float64) Signal {
	s.prices = append(s.prices, bar.Close)
	if len(s.prices) <= s.Period {
		return Signal{Action: ActionHold}
	}
	rsi := computeRSI(s.prices, s.Period)
	if math.IsNaN(rsi) {
		return Signal{Action: ActionHold}
	}
	prevRSI := computeRSI(s.prices[:len(s.prices)-1], s.Period)
	switch {
	case pos.Qty == 0 && rsi < s.Oversold:
		return Signal{Action: ActionBuy, Reason: "RSI oversold"}
	case pos.Qty > 0 && rsi > s.Overbought:
		return Signal{Action: ActionSell, Reason: "RSI overbought"}
	case prevRSI < s.Oversold && rsi >= s.Oversold && pos.Qty == 0:
		return Signal{Action: ActionBuy, Reason: "RSI exit oversold"}
	case prevRSI > s.Overbought && rsi <= s.Overbought && pos.Qty > 0:
		return Signal{Action: ActionSell, Reason: "RSI exit overbought"}
	}
	return Signal{Action: ActionHold}
}

// KDJStrategy buys on K crossing above D in oversold territory (K<20),
// sells on K crossing below D in overbought territory (K>80). Uses
// the same stochastic smoothing convention as the indicator package
// (K = 2/3*K_prev + 1/3*RSV).
type KDJStrategy struct {
	N          int
	highs      []float64
	lows       []float64
	closes     []float64
	k, d       float64
	prevK      float64
	prevD      float64
	hasPrev    bool
}

func NewKDJStrategy(n int) *KDJStrategy {
	if n <= 0 {
		n = 9
	}
	return &KDJStrategy{N: n, k: 50, d: 50}
}

func (s *KDJStrategy) Name() string { return "kdj" }
func (s *KDJStrategy) Decide(bar KlineBar, pos Position, cash float64, equity float64) Signal {
	s.highs = append(s.highs, bar.High)
	s.lows = append(s.lows, bar.Low)
	s.closes = append(s.closes, bar.Close)
	if len(s.closes) < s.N {
		return Signal{Action: ActionHold}
	}
	hh, ll := extremes(s.highs[len(s.highs)-s.N:], s.lows[len(s.lows)-s.N:])
	rsv := 0.0
	if hh != ll {
		rsv = (bar.Close - ll) / (hh - ll) * 100
	}
	if s.hasPrev {
		s.prevK, s.prevD = s.k, s.d
	}
	s.k = 2.0/3.0*s.prevK + 1.0/3.0*rsv
	s.d = 2.0/3.0*s.prevD + 1.0/3.0*s.k
	s.hasPrev = true
	switch {
	case s.prevK <= s.prevD && s.k > s.d && pos.Qty == 0 && s.k < 50:
		return Signal{Action: ActionBuy, Reason: "KDJ golden"}
	case s.prevK >= s.prevD && s.k < s.d && pos.Qty > 0 && s.k > 50:
		return Signal{Action: ActionSell, Reason: "KDJ death"}
	}
	return Signal{Action: ActionHold}
}

// BOLLStrategy buys on close breaking above upper band (momentum),
// sells on close falling below middle band (trend loss). Simple
// momentum / mean-reversion hybrid.
type BOLLStrategy struct {
	Period int
	K      float64
	prices []float64
}

func NewBOLLStrategy(period int, k float64) *BOLLStrategy {
	if period <= 0 {
		period = 20
	}
	if k <= 0 {
		k = 2
	}
	return &BOLLStrategy{Period: period, K: k}
}

func (s *BOLLStrategy) Name() string { return "boll_breakout" }
func (s *BOLLStrategy) Decide(bar KlineBar, pos Position, cash float64, equity float64) Signal {
	s.prices = append(s.prices, bar.Close)
	if len(s.prices) < s.Period {
		return Signal{Action: ActionHold}
	}
	mid := sma(s.prices, s.Period)
	sd := stddev(s.prices, s.Period)
	if math.IsNaN(mid) || math.IsNaN(sd) {
		return Signal{Action: ActionHold}
	}
	upper := mid + s.K*sd
	lower := mid - s.K*sd
	switch {
	case pos.Qty == 0 && bar.Close > upper:
		return Signal{Action: ActionBuy, Reason: "BOLL upper breakout"}
	case pos.Qty > 0 && bar.Close < mid:
		return Signal{Action: ActionSell, Reason: "BOLL below mid"}
	case pos.Qty > 0 && bar.Close < lower:
		return Signal{Action: ActionSell, Reason: "BOLL lower breakdown"}
	}
	return Signal{Action: ActionHold}
}

// -----------------------------------------------------------------------------
// Internal math helpers (kept local so the backtest package has no
// transitive dep on the indicator package — strategies can be tested
// in pure isolation).
// -----------------------------------------------------------------------------

func ma(prices []float64, period int) float64 {
	if len(prices) < period || period <= 0 {
		return math.NaN()
	}
	sum := 0.0
	for _, p := range prices[len(prices)-period:] {
		sum += p
	}
	return sum / float64(period)
}

func sma(prices []float64, period int) float64 { return ma(prices, period) }

func stddev(prices []float64, period int) float64 {
	if len(prices) < period || period <= 0 {
		return math.NaN()
	}
	window := prices[len(prices)-period:]
	mean := 0.0
	for _, p := range window {
		mean += p
	}
	mean /= float64(period)
	v := 0.0
	for _, p := range window {
		d := p - mean
		v += d * d
	}
	return math.Sqrt(v / float64(period))
}

func computeRSI(prices []float64, period int) float64 {
	if len(prices) <= period || period <= 0 {
		return math.NaN()
	}
	gain, loss := 0.0, 0.0
	for i := 1; i <= period; i++ {
		ch := prices[i] - prices[i-1]
		if ch > 0 {
			gain += ch
		} else {
			loss -= ch
		}
	}
	avgG, avgL := gain/float64(period), loss/float64(period)
	for i := period + 1; i < len(prices); i++ {
		ch := prices[i] - prices[i-1]
		g, l := 0.0, 0.0
		if ch > 0 {
			g = ch
		} else {
			l = -ch
		}
		avgG = (avgG*float64(period-1) + g) / float64(period)
		avgL = (avgL*float64(period-1) + l) / float64(period)
	}
	if avgL == 0 {
		if avgG == 0 {
			return 50
		}
		return 100
	}
	return 100 - 100/(1+avgG/avgL)
}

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