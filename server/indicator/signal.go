package indicator

import "math"

// -----------------------------------------------------------------------------
// Signal types
// -----------------------------------------------------------------------------

// Canonical signal type identifiers. Strings (rather than iota) so they
// serialize cleanly to JSON / DB / LLM prompts without an extra mapping
// table on either end.
const (
	SignalGoldenCross    = "ma_golden_cross"
	SignalDeathCross     = "ma_death_cross"
	SignalMACDTopDiv     = "macd_top_divergence"
	SignalMACDBotDiv     = "macd_bottom_divergence"
	SignalBOLLBreakUp    = "boll_break_up"
	SignalBOLLBreakDn    = "boll_break_down"
	SignalKDJGolden      = "kdj_golden"
	SignalKDJDeath       = "kdj_death"
	SignalKDJOverbought  = "kdj_overbought"
	SignalKDJOversold    = "kdj_oversold"
	SignalRSIOverbought  = "rsi_overbought"
	SignalRSIOversold    = "rsi_oversold"
)

// SignalEvent is a single detected signal at a specific bar.
type SignalEvent struct {
	Index    int     // bar index in the input series (0-based, last bar = len-1)
	Type     string  // one of the Signal* constants
	Strength float64 // 0..1, signal-specific confidence
	Note     string  // optional human-readable hint
}

// Bullish returns true if the signal type is a buy-side hint.
func (s SignalEvent) Bullish() bool {
	switch s.Type {
	case SignalGoldenCross, SignalMACDBotDiv,
		SignalBOLLBreakUp, SignalKDJGolden,
		SignalKDJOversold, SignalRSIOversold:
		return true
	}
	return false
}

// Bearish returns true if the signal type is a sell-side hint.
func (s SignalEvent) Bearish() bool {
	switch s.Type {
	case SignalDeathCross, SignalMACDTopDiv,
		SignalBOLLBreakDn, SignalKDJDeath,
		SignalKDJOverbought, SignalRSIOverbought:
		return true
	}
	return false
}

// -----------------------------------------------------------------------------
// Cross detection helper
// -----------------------------------------------------------------------------

// CrossDir is the direction a cross should fire.
type CrossDir int

const (
	CrossUp   CrossDir = iota // a crosses above b
	CrossDown                  // a crosses below b
)

// cross returns true if a / b cross at index i in the requested direction.
// Returns false if either side at i or i-1 is NaN.
func cross(a, b []float64, i int, dir CrossDir) bool {
	if i <= 0 || i >= len(a) || i >= len(b) {
		return false
	}
	if math.IsNaN(a[i]) || math.IsNaN(b[i]) || math.IsNaN(a[i-1]) || math.IsNaN(b[i-1]) {
		return false
	}
	switch dir {
	case CrossUp:
		return a[i-1] <= b[i-1] && a[i] > b[i]
	case CrossDown:
		return a[i-1] >= b[i-1] && a[i] < b[i]
	}
	return false
}

// -----------------------------------------------------------------------------
// MA crossover
// -----------------------------------------------------------------------------

// MACross scans short-MA vs long-MA crossovers and emits a GoldenCross
// / DeathCross event on each. Strength is set to 1.0 for clean crossovers;
// a fractional adjustment could be added later based on the gap between
// the two MAs at the cross point.
func MACross(prices []float64, short, long int) []SignalEvent {
	if short <= 0 || long <= 0 || short >= long {
		return nil
	}
	fast := MA(prices, short)
	slow := MA(prices, long)
	var events []SignalEvent
	for i := 1; i < len(prices); i++ {
		switch {
		case cross(fast, slow, i, CrossUp):
			events = append(events, SignalEvent{
				Index: i, Type: SignalGoldenCross, Strength: 1.0,
				Note: "MA short crossed above MA long",
			})
		case cross(fast, slow, i, CrossDown):
			events = append(events, SignalEvent{
				Index: i, Type: SignalDeathCross, Strength: 1.0,
				Note: "MA short crossed below MA long",
			})
		}
	}
	return events
}

// -----------------------------------------------------------------------------
// MACD divergence
// -----------------------------------------------------------------------------

// MACDDivergence scans the trailing `lookback` bars for top / bottom
// divergence between price and DIF. A top divergence (bearish) fires when
// the most recent local price peak is higher than the previous peak but
// the corresponding DIF peak is lower. A bottom divergence (bullish) is
// the mirror.
//
// Strength is bounded by the relative price gap (5% → 1.0 strength).
func MACDDivergence(prices []float64, dif []float64, lookback int) []SignalEvent {
	n := len(prices)
	if lookback < 5 || n < lookback {
		return nil
	}
	start := n - lookback
	if start < 1 {
		start = 1
	}
	// Collect local extrema (interior bars only).
	var peaks, troughs []int
	for i := start + 1; i < n-1; i++ {
		switch {
		case prices[i] > prices[i-1] && prices[i] > prices[i+1]:
			peaks = append(peaks, i)
		case prices[i] < prices[i-1] && prices[i] < prices[i+1]:
			troughs = append(troughs, i)
		}
	}
	var events []SignalEvent
	if len(peaks) >= 2 {
		p1, p2 := peaks[len(peaks)-2], peaks[len(peaks)-1]
		if !math.IsNaN(dif[p1]) && !math.IsNaN(dif[p2]) &&
			prices[p2] > prices[p1] && dif[p2] < dif[p1] {
			str := math.Min(1.0, (prices[p2]-prices[p1])/prices[p1]*20)
			events = append(events, SignalEvent{
				Index: n - 1, Type: SignalMACDTopDiv, Strength: str,
				Note: "price HH but DIF LH",
			})
		}
	}
	if len(troughs) >= 2 {
		t1, t2 := troughs[len(troughs)-2], troughs[len(troughs)-1]
		if !math.IsNaN(dif[t1]) && !math.IsNaN(dif[t2]) &&
			prices[t2] < prices[t1] && dif[t2] > dif[t1] {
			str := math.Min(1.0, (prices[t1]-prices[t2])/prices[t2]*20)
			events = append(events, SignalEvent{
				Index: n - 1, Type: SignalMACDBotDiv, Strength: str,
				Note: "price LL but DIF HL",
			})
		}
	}
	return events
}

// -----------------------------------------------------------------------------
// BOLL breakout
// -----------------------------------------------------------------------------

// BOLLSignals emits a BreakUp event when close > upper band and BreakDn
// when close < lower band. Re-entries after a sustained inside-band run
// are common, so multiple events in a row are intentional.
func BOLLSignals(prices []float64, boll BOLLResult) []SignalEvent {
	var events []SignalEvent
	for i := 0; i < len(prices); i++ {
		if math.IsNaN(boll.Up[i]) || math.IsNaN(boll.Dn[i]) || math.IsNaN(prices[i]) {
			continue
		}
		switch {
		case prices[i] > boll.Up[i]:
			events = append(events, SignalEvent{
				Index: i, Type: SignalBOLLBreakUp, Strength: 1.0,
				Note: "close above upper band",
			})
		case prices[i] < boll.Dn[i]:
			events = append(events, SignalEvent{
				Index: i, Type: SignalBOLLBreakDn, Strength: 1.0,
				Note: "close below lower band",
			})
		}
	}
	return events
}

// -----------------------------------------------------------------------------
// KDJ
// -----------------------------------------------------------------------------

// KDJSignals emits K/D golden / death crosses and J-value overbought /
// oversold events. J > 100 → overbought; J < 0 → oversold. Strength for
// J extremes scales with distance from the boundary (50 points away → 1.0).
func KDJSignals(kdj KDJResult) []SignalEvent {
	var events []SignalEvent
	for i := 1; i < len(kdj.K); i++ {
		switch {
		case cross(kdj.K, kdj.D, i, CrossUp):
			events = append(events, SignalEvent{
				Index: i, Type: SignalKDJGolden, Strength: 1.0,
				Note: "K crossed above D",
			})
		case cross(kdj.K, kdj.D, i, CrossDown):
			events = append(events, SignalEvent{
				Index: i, Type: SignalKDJDeath, Strength: 1.0,
				Note: "K crossed below D",
			})
		}
		if math.IsNaN(kdj.J[i]) {
			continue
		}
		switch {
		case kdj.J[i] > 100:
			str := math.Min(1.0, (kdj.J[i]-100)/50)
			events = append(events, SignalEvent{
				Index: i, Type: SignalKDJOverbought, Strength: str,
				Note: "J overbought",
			})
		case kdj.J[i] < 0:
			str := math.Min(1.0, (0-kdj.J[i])/50)
			events = append(events, SignalEvent{
				Index: i, Type: SignalKDJOversold, Strength: str,
				Note: "J oversold",
			})
		}
	}
	return events
}

// -----------------------------------------------------------------------------
// RSI
// -----------------------------------------------------------------------------

// RSISignals emits overbought (RSI > 70) and oversold (RSI < 30) events.
// Strength scales linearly with distance from the threshold
// (15 points → 1.0).
func RSISignals(rsi []float64) []SignalEvent {
	var events []SignalEvent
	for i := 0; i < len(rsi); i++ {
		if math.IsNaN(rsi[i]) {
			continue
		}
		switch {
		case rsi[i] > 70:
			str := math.Min(1.0, (rsi[i]-70)/15)
			events = append(events, SignalEvent{
				Index: i, Type: SignalRSIOverbought, Strength: str,
				Note: "RSI overbought",
			})
		case rsi[i] < 30:
			str := math.Min(1.0, (30-rsi[i])/15)
			events = append(events, SignalEvent{
				Index: i, Type: SignalRSIOversold, Strength: str,
				Note: "RSI oversold",
			})
		}
	}
	return events
}

// -----------------------------------------------------------------------------
// Convenience: detect ALL signals for a complete price series
// -----------------------------------------------------------------------------

// DetectAll runs every detector over the inputs and returns a merged,
// time-sorted event stream. Inputs must be aligned (same length, oldest
// first). `shortMA` / `longMA` default to 5 / 20 if non-positive.
func DetectAll(prices, highs, lows []float64, shortMA, longMA int) []SignalEvent {
	if shortMA <= 0 {
		shortMA = 5
	}
	if longMA <= 0 {
		longMA = 20
	}
	maEvents := MACross(prices, shortMA, longMA)
	macdRes := MACD(prices, 12, 26, 9)
	macdDiv := MACDDivergence(prices, macdRes.DIF, 30)
	bollRes := BOLL(prices, 20, 2)
	bollEvents := BOLLSignals(prices, bollRes)
	kdjRes := KDJ(highs, lows, prices, 9, 2, 2)
	kdjEvents := KDJSignals(kdjRes)
	rsiRes := RSI(prices, 14)
	rsiEvents := RSISignals(rsiRes)

	all := make([]SignalEvent, 0,
		len(maEvents)+len(macdDiv)+len(bollEvents)+len(kdjEvents)+len(rsiEvents))
	all = append(all, maEvents...)
	all = append(all, macdDiv...)
	all = append(all, bollEvents...)
	all = append(all, kdjEvents...)
	all = append(all, rsiEvents...)
	// Sort by index ascending; stable order across same-index events is
	// detector order (MA → MACD → BOLL → KDJ → RSI).
	for i := 1; i < len(all); i++ {
		for j := i; j > 0 && all[j-1].Index > all[j].Index; j-- {
			all[j-1], all[j] = all[j], all[j-1]
		}
	}
	return all
}

// -----------------------------------------------------------------------------
// Composite score
// -----------------------------------------------------------------------------

// signalWeights are the per-type score contributions used by CompositeScore.
// Weights are tuned so a single strong crossover alone is meaningful but
// does not saturate the [-100, +100] range.
var signalWeights = map[string]float64{
	SignalGoldenCross:   25,
	SignalDeathCross:    -25,
	SignalMACDBotDiv:    30,
	SignalMACDTopDiv:    -30,
	SignalBOLLBreakUp:   15,
	SignalBOLLBreakDn:   -15,
	SignalKDJGolden:     10,
	SignalKDJDeath:      -10,
	SignalKDJOverbought: -8,
	SignalKDJOversold:   8,
	SignalRSIOverbought: -10,
	SignalRSIOversold:   10,
}

// CompositeScore aggregates events from the trailing `window` bars
// (default 5) into a single [-100, +100] bullish / bearish score for the
// bar at `idx`. Bullish events contribute positive weight × strength,
// bearish events contribute negative. The result is clamped.
func CompositeScore(events []SignalEvent, idx, window int) float64 {
	if window <= 0 {
		window = 5
	}
	var score float64
	for _, e := range events {
		if e.Index > idx || idx-e.Index >= window {
			continue
		}
		w, ok := signalWeights[e.Type]
		if !ok {
			continue
		}
		score += w * e.Strength
	}
	if score > 100 {
		score = 100
	} else if score < -100 {
		score = -100
	}
	return score
}