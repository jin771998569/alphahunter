package service

import (
	"testing"
	"time"

	"alphahunter/backtest"
)

// helper to build bars for strategy tests
func mkBars(prices []float64) []backtest.KlineBar {
	bars := make([]backtest.KlineBar, len(prices))
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, p := range prices {
		bars[i] = backtest.KlineBar{
			Date:  t0.AddDate(0, 0, i),
			Open:  p, High: p, Low: p, Close: p,
		}
	}
	return bars
}

func TestG11SignalStrategy_FiresOnCross(t *testing.T) {
	strategy := NewG11SignalStrategy(5, 20)
	bars := mkBars(oscillatingPrices(60))
	result := backtest.Run(strategy, bars, backtest.Options{InitialCash: 100_000})

	// The G11 detector runs on every bar; on a sufficiently
	// oscillating series it should fire at least one trade.
	if result.Metrics.NumTrades == 0 {
		t.Fatalf("expected at least one trade on oscillating series, got 0")
	}
	// We must have both a buy and a sell to count as a real run.
	if result.Metrics.NumBuyTrades == 0 || result.Metrics.NumSellTrades == 0 {
		t.Errorf("expected both buy + sell trades, got buy=%d sell=%d",
			result.Metrics.NumBuyTrades, result.Metrics.NumSellTrades)
	}
}

func TestG11SignalStrategy_NoTradesOnMonotonic(t *testing.T) {
	strategy := NewG11SignalStrategy(5, 20)
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = float64(i + 1) // monotonically rising → no cross
	}
	bars := mkBars(prices)
	result := backtest.Run(strategy, bars, backtest.Options{InitialCash: 100_000})
	if result.Metrics.NumTrades != 0 {
		t.Errorf("monotonic series should produce no crosses, got %d trades", result.Metrics.NumTrades)
	}
}

func TestG11SignalStrategy_DetectsBuyAndSellSequence(t *testing.T) {
	strategy := NewG11SignalStrategy(5, 20)
	bars := mkBars(oscillatingPrices(80))
	result := backtest.Run(strategy, bars, backtest.Options{InitialCash: 100_000})

	// Trades should alternate: buy → sell → buy → sell → ...
	// First trade is the entry, and on a series ending in an
	// uptrend the run may end while we're still holding, so we
	// don't assert on the LAST trade side — just verify the first
	// is a buy (entry) and that we see at least one full round-trip.
	if len(result.Trades) < 2 {
		t.Fatalf("expected ≥ 2 trades, got %d", len(result.Trades))
	}
	if result.Trades[0].Side != backtest.SideBuy {
		t.Errorf("first trade should be a buy, got %s", result.Trades[0].Side)
	}
	if result.Metrics.NumBuyTrades < 1 || result.Metrics.NumSellTrades < 1 {
		t.Errorf("expected both buy + sell trades, got buy=%d sell=%d",
			result.Metrics.NumBuyTrades, result.Metrics.NumSellTrades)
	}
}

// oscillatingPrices returns a strong oscillating price series
// (down → up → down → up → ...) that fires MA crosses regularly.
func oscillatingPrices(n int) []float64 {
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		switch (i / 10) % 2 {
		case 0:
			out[i] = 30 - float64(i%10) // down 30..21
		case 1:
			out[i] = 20 + float64(i%10) // up 20..29
		}
	}
	return out
}