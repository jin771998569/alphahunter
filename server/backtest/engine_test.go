package backtest

import (
	"math"
	"testing"
	"time"
)

// helper: build bars with monotonically increasing prices.
func trendBars(n int, start, slope float64) []KlineBar {
	bars := make([]KlineBar, n)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		p := start + float64(i)*slope
		bars[i] = KlineBar{
			Date: t0.AddDate(0, 0, i),
			Open: p, High: p + 0.1, Low: p - 0.1, Close: p,
		}
	}
	return bars
}

// helper: oscillating prices (down → up → down → up).
func oscillatingBars(n int) []KlineBar {
	bars := make([]KlineBar, n)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		var p float64
		switch {
		case i < 10:
			p = 30 - float64(i)
		case i < 20:
			p = 20 + float64(i-10)
		case i < 30:
			p = 30 - float64(i-20)
		default:
			p = 20 + float64((i-30)%10)
		}
		bars[i] = KlineBar{Date: t0.AddDate(0, 0, i), Open: p, High: p + 0.1, Low: p - 0.1, Close: p}
	}
	return bars
}

// -----------------------------------------------------------------------------
// Lot-size rounding
// -----------------------------------------------------------------------------

func TestRoundToLot_WholeLots(t *testing.T) {
	cases := []struct {
		desired float64
		want    float64
	}{
		{99, 0},
		{100, 100},
		{150, 100},
		{199, 100},
		{200, 200},
		{999, 900},
		{1000, 1000},
		{12345, 12300},
	}
	for _, c := range cases {
		if got := RoundToLot(c.desired, false); got != c.want {
			t.Errorf("RoundToLot(%v, false) = %v, want %v", c.desired, got, c.want)
		}
	}
}

func TestRoundToLot_FractionalAllowed(t *testing.T) {
	if got := RoundToLot(50, true); got != 50 {
		t.Errorf("RoundToLot(50, true) = %v, want 50 (fractional)", got)
	}
	if got := RoundToLot(99.1234, true); got != 99.1234 {
		t.Errorf("RoundToLot(99.1234, true) = %v, want 99.1234", got)
	}
	if got := RoundToLot(250, true); got != 200 {
		t.Errorf("RoundToLot(250, true) = %v, want 200 (rounded to lot)", got)
	}
}

func TestRoundToLot_NegativeOrZero(t *testing.T) {
	if got := RoundToLot(0, true); got != 0 {
		t.Errorf("RoundToLot(0) = %v, want 0", got)
	}
	if got := RoundToLot(-100, true); got != 0 {
		t.Errorf("RoundToLot(-100) = %v, want 0", got)
	}
}

// -----------------------------------------------------------------------------
// Buy-and-hold benchmark
// -----------------------------------------------------------------------------

func TestBuyAndHold_TypicalCase(t *testing.T) {
	strategy := &BuyAndHoldStrategy{}
	bars := trendBars(60, 10, 0.5) // 10 → 39.5
	res := Run(strategy, bars, Options{InitialCash: 100_000})

	if len(res.Trades) != 1 || res.Trades[0].Side != SideBuy {
		t.Fatalf("expected 1 buy trade, got %d (%+v)", len(res.Trades), res.Trades)
	}
	// ¥100,000 at ¥10/share = 10000 shares (100 full lots).
	if math.Abs(res.Trades[0].Qty-10000) > 1 {
		t.Errorf("buy qty = %v, want ~10000 shares", res.Trades[0].Qty)
	}
	if res.FinalPos.Qty != 10000 {
		t.Errorf("final pos qty = %v, want 10000", res.FinalPos.Qty)
	}
	if res.Metrics.TotalReturn <= 0 {
		t.Errorf("uptrend B&H should have positive return, got %v", res.Metrics.TotalReturn)
	}
}

func TestBuyAndHold_FlatMarket(t *testing.T) {
	strategy := &BuyAndHoldStrategy{}
	bars := trendBars(60, 10, 0) // flat
	res := Run(strategy, bars, Options{InitialCash: 100_000})

	if res.Metrics.TotalReturn < -0.01 || res.Metrics.TotalReturn > 0.01 {
		t.Errorf("flat B&H total return = %v, want ~0", res.Metrics.TotalReturn)
	}
}

// -----------------------------------------------------------------------------
// MA cross strategy
// -----------------------------------------------------------------------------

func TestMA_CrossFiresOnReversal(t *testing.T) {
	strategy := NewMAStrategy(5, 20)
	// Use a longer oscillating series so the 20-bar MA has time to
	// actually catch up to each regime change. Short fixtures may
	// produce only 1 trade because the slow MA hasn't tracked yet.
	bars := make([]KlineBar, 80)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 80; i++ {
		// Strong oscillating pattern: 10 down, 10 up, 10 down, 10 up, ...
		var p float64
		switch (i / 10) % 2 {
		case 0:
			p = 30 - float64(i%10) // down
		case 1:
			p = 20 + float64(i%10) // up
		}
		bars[i] = KlineBar{Date: t0.AddDate(0, 0, i), Open: p, High: p + 0.1, Low: p - 0.1, Close: p}
	}
	res := Run(strategy, bars, Options{InitialCash: 100_000, AllowFractional: false})

	if res.Metrics.NumTrades < 2 {
		t.Errorf("expected at least 2 trades on oscillating series, got %d", res.Metrics.NumTrades)
	}
	if res.Metrics.NumBuyTrades == 0 || res.Metrics.NumSellTrades == 0 {
		t.Errorf("expected both buys and sells, got buy=%d sell=%d",
			res.Metrics.NumBuyTrades, res.Metrics.NumSellTrades)
	}
}

// -----------------------------------------------------------------------------
// Equity curve + metrics
// -----------------------------------------------------------------------------

func TestEquityCurve_PopulatesEveryBar(t *testing.T) {
	strategy := &BuyAndHoldStrategy{}
	bars := trendBars(30, 10, 0.5)
	res := Run(strategy, bars, Options{InitialCash: 100_000})

	if len(res.Equity) != 30 {
		t.Fatalf("equity length = %d, want 30", len(res.Equity))
	}
	// First equity point: cash 0, pos ≈ 1000 shares @ ~10 → equity ≈ 10_000
	// Last equity point: cash 0, pos 1000 @ ~24.5 → equity ≈ 24_500
	if res.Equity[0].PosQty < 999 {
		t.Errorf("first bar pos qty = %v, want ~1000", res.Equity[0].PosQty)
	}
	if res.Equity[29].Equity <= res.Equity[0].Equity {
		t.Errorf("uptrend equity should grow: start=%v end=%v",
			res.Equity[0].Equity, res.Equity[29].Equity)
	}
}

func TestMetrics_MaxDrawdownOnDrawdown(t *testing.T) {
	// Custom series that goes up then down hard → max DD should be negative.
	strategy := &BuyAndHoldStrategy{}
	bars := make([]KlineBar, 40)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 40; i++ {
		var p float64
		if i < 20 {
			p = 10 + float64(i) // 10..29
		} else {
			p = 29 - float64(i-20)*0.5 // down to ~19
		}
		bars[i] = KlineBar{Date: t0.AddDate(0, 0, i), Open: p, High: p, Low: p, Close: p}
	}
	res := Run(strategy, bars, Options{InitialCash: 100_000})
	if res.Metrics.MaxDrawdown >= 0 {
		t.Errorf("drawdown series should yield negative MaxDrawdown, got %v", res.Metrics.MaxDrawdown)
	}
}

func TestMetrics_SharpeOnFlatIsZero(t *testing.T) {
	strategy := &BuyAndHoldStrategy{}
	bars := trendBars(60, 10, 0) // flat prices → zero returns → zero vol
	res := Run(strategy, bars, Options{InitialCash: 100_000})
	if math.Abs(res.Metrics.Sharpe) > 0.01 {
		t.Errorf("flat series Sharpe = %v, want ~0", res.Metrics.Sharpe)
	}
	if math.Abs(res.Metrics.Volatility) > 0.01 {
		t.Errorf("flat series volatility = %v, want ~0", res.Metrics.Volatility)
	}
}

// -----------------------------------------------------------------------------
// Trade mechanics edge cases
// -----------------------------------------------------------------------------

func TestSellFlatPositionIsNoOp(t *testing.T) {
	// Strategy that always sells — should never record a trade.
	type alwaysSell struct{}
	alwaysSellInst := alwaysSell{}
	_ = alwaysSellInst // strategy below is anonymous
	strategy := &alwaysSellStrategy{}
	bars := trendBars(20, 10, 0.5)
	res := Run(strategy, bars, Options{InitialCash: 100_000})
	if res.Metrics.NumTrades != 0 {
		t.Errorf("always-sell on flat-equivalent path produced %d trades", res.Metrics.NumTrades)
	}
}

type alwaysSellStrategy struct{}

func (s *alwaysSellStrategy) Name() string                     { return "always_sell" }
func (s *alwaysSellStrategy) Decide(_ KlineBar, _ Position, _ float64, _ float64) Signal {
	return Signal{Action: ActionSell, Reason: "always"}
}

func TestSmallFundFractionalFallback(t *testing.T) {
	strategy := &BuyAndHoldStrategy{}
	bars := trendBars(5, 100, 1)
	// Initial cash ¥500 → 5 shares @ ¥100 + commission = can't afford
	// one full lot. With AllowFractional=true, should still fill.
	res := Run(strategy, bars, Options{InitialCash: 500, AllowFractional: true})
	if res.Metrics.NumTrades != 1 {
		t.Fatalf("expected 1 fractional buy, got %d", res.Metrics.NumTrades)
	}
	qty := res.Trades[0].Qty
	if qty < 1 || qty >= 100 {
		t.Errorf("fractional qty = %v, want 1..99", qty)
	}
}

func TestSmallFundNoFillWhenFractionalDisabled(t *testing.T) {
	strategy := &BuyAndHoldStrategy{}
	bars := trendBars(5, 100, 1)
	// With AllowFractional=false and only ¥500, we can't afford a
	// full 100-share lot at ¥100.
	res := Run(strategy, bars, Options{InitialCash: 500, AllowFractional: false})
	if res.Metrics.NumTrades != 0 {
		t.Errorf("expected 0 trades (can't afford a lot), got %d", res.Metrics.NumTrades)
	}
}