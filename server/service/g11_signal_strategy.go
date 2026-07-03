package service

import (
	"math"

	"alphahunter/backtest"
	"alphahunter/indicator"
)

// G11SignalStrategy is a backtest strategy driven by the G11
// indicator pipeline (Phase G12.5).
//
// On each bar it:
//
//   - appends Close to an internal price buffer
//   - runs indicator.MACross(prices, 5, 20) which returns the full
//     list of historical cross events
//   - inspects the LAST event: golden_cross → buy (if flat),
//     death_cross → sell (if holding), else hold
//
// This is deliberately a thin wrapper around the G11 detector so
// any future improvement to the signal logic (e.g. weighting by
// RSI or filtering by KDJ) flows through automatically.
//
// Lives in the service package (not backtest/) so the backtest
// package keeps zero external deps — strategies can either stay
// pure (BuyAndHold, MA, RSI, KDJ, BOLL) or pull in G11 here.
type G11SignalStrategy struct {
	short int
	long  int
	prices []float64
}

func NewG11SignalStrategy(short, long int) *G11SignalStrategy {
	if short <= 0 {
		short = 5
	}
	if long <= 0 {
		long = 20
	}
	return &G11SignalStrategy{short: short, long: long}
}

func (s *G11SignalStrategy) Name() string { return "g11_signal" }

func (s *G11SignalStrategy) Decide(bar backtest.KlineBar, pos backtest.Position, cash float64, equity float64) backtest.Signal {
	s.prices = append(s.prices, bar.Close)
	if len(s.prices) < s.long+1 {
		return backtest.Signal{Action: backtest.ActionHold}
	}
	// Run the G11 detector over the full window so far. The detector
	// is pure + cheap (one full MA pass per call); at 60 bars it
	// runs in microseconds.
	events := indicator.MACross(s.prices, s.short, s.long)
	if len(events) == 0 {
		return backtest.Signal{Action: backtest.ActionHold}
	}
	last := events[len(events)-1]
	// The detector emits events at the cross bar's index, but the
	// engine acts on the NEXT bar's open. We don't need to wait —
	// the engine itself applies the "act on next bar" convention
	// uniformly across all strategies.
	if last.Index != len(s.prices)-1 {
		// Last event is not at the most recent bar — no fresh
		// signal to act on this tick.
		return backtest.Signal{Action: backtest.ActionHold}
	}
	// Skip NaN-tainted events (warmup bars).
	if math.IsNaN(bar.Close) || bar.Close <= 0 {
		return backtest.Signal{Action: backtest.ActionHold}
	}
	switch last.Type {
	case indicator.SignalGoldenCross:
		if pos.Qty == 0 {
			return backtest.Signal{Action: backtest.ActionBuy, Reason: "G11 MA golden cross"}
		}
	case indicator.SignalDeathCross:
		if pos.Qty > 0 {
			return backtest.Signal{Action: backtest.ActionSell, Reason: "G11 MA death cross"}
		}
	}
	return backtest.Signal{Action: backtest.ActionHold}
}

// Guard against the indicator package being unused at compile time
// in odd build configs. (Compile-time use is via indicator.MACross
// above; this is defensive in case someone refactors the body out.)
var _ = math.NaN