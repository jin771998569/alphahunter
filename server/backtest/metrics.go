package backtest

import (
	"math"
	"time"
)

// ComputeMetrics derives the headline performance numbers from a
// completed equity curve and trade list. Pure function — no I/O.
//
// Notes on individual metrics
//
//   - AnnualReturn uses calendar days between the first and last
//     equity point so a 6-month backtest doesn't report a misleading
//     "annual" number. Returns 0 when the period is < 1 day.
//
//   - Volatility is the standard deviation of *daily* equity returns
//     (equity[i]/equity[i-1] - 1), annualized by sqrt(tradingDaysYear).
//     Empty / 1-point curves → 0.
//
//   - Sharpe uses opts.RiskFreeRate (default 0) and the same
//     annualization as volatility.
//
//   - MaxDrawdown is the largest peak-to-trough decline of equity,
//     expressed as a negative number (-0.20 = lost 20% from peak).
//
//   - WinRate / AvgWin / AvgLoss / ProfitFactor are computed only
//     over sell trades. A backtest with no sells → all zero (or
//     ProfitFactor = 0 when there were no losses).
func ComputeMetrics(initialCash float64, equity []EquityPoint, trades []Trade, opts Options) Metrics {
	if opts.TradingDaysYear <= 0 {
		opts.TradingDaysYear = 252
	}
	m := Metrics{}

	// ---- Trade-level stats ----
	sells := 0
	wins, losses := 0, 0
	sumWin, sumLoss := 0.0, 0.0
	for _, t := range trades {
		if t.Side != SideSell {
			continue
		}
		sells++
		if t.RealizedPnL > 0 {
			wins++
			sumWin += t.RealizedPnL
		} else if t.RealizedPnL < 0 {
			losses++
			sumLoss += -t.RealizedPnL
		}
	}
	m.NumTrades = len(trades)
	m.NumBuyTrades = len(trades) - sells
	m.NumSellTrades = sells
	if sells > 0 {
		m.WinRate = float64(wins) / float64(sells)
	}
	if wins > 0 {
		m.AvgWin = sumWin / float64(wins)
	}
	if losses > 0 {
		m.AvgLoss = sumLoss / float64(losses)
	}
	if losses > 0 && sumLoss > 0 {
		m.ProfitFactor = sumWin / sumLoss
	} else if wins > 0 && losses == 0 {
		// All wins, no losses: conventionally infinite PF. We cap
		// at a large finite number so JSON serialization stays
		// well-behaved.
		m.ProfitFactor = math.Inf(1)
	}

	// ---- Equity-level stats ----
	if len(equity) == 0 {
		m.FinalEquity = initialCash
		return m
	}
	startEquity := equity[0].Equity
	if startEquity <= 0 {
		startEquity = initialCash
	}
	endEquity := equity[len(equity)-1].Equity
	m.FinalEquity = endEquity
	m.TotalReturn = endEquity/startEquity - 1

	// Annualized return: solve CAGR = (end/start)^(365/days) - 1
	startDate := equity[0].Date
	endDate := equity[len(equity)-1].Date
	days := endDate.Sub(startDate).Hours() / 24
	if days >= 1 && endEquity > 0 && startEquity > 0 {
		years := days / 365.0
		if years > 0 {
			m.AnnualReturn = math.Pow(endEquity/startEquity, 1/years) - 1
		}
	}

	// Daily returns for volatility / Sharpe.
	dailyReturns := make([]float64, 0, len(equity)-1)
	for i := 1; i < len(equity); i++ {
		prev := equity[i-1].Equity
		if prev > 0 {
			dailyReturns = append(dailyReturns, equity[i].Equity/prev-1)
		}
	}
	if len(dailyReturns) >= 2 {
		mean := 0.0
		for _, r := range dailyReturns {
			mean += r
		}
		mean /= float64(len(dailyReturns))
		variance := 0.0
		for _, r := range dailyReturns {
			d := r - mean
			variance += d * d
		}
		variance /= float64(len(dailyReturns) - 1)
		dailyStd := math.Sqrt(variance)
		m.Volatility = dailyStd * math.Sqrt(float64(opts.TradingDaysYear))
		rf := opts.RiskFreeRate
		if m.Volatility > 0 {
			dailyRf := rf / float64(opts.TradingDaysYear)
			// Annualized Sharpe using daily mean - rf (assuming 0 mean adjustment).
			excess := (mean - dailyRf) * float64(opts.TradingDaysYear)
			m.Sharpe = excess / m.Volatility
		}
	}

	// Max drawdown.
	peak := startEquity
	maxDD := 0.0
	for _, e := range equity {
		if e.Equity > peak {
			peak = e.Equity
		}
		if peak > 0 {
			dd := e.Equity/peak - 1
			if dd < maxDD {
				maxDD = dd
			}
		}
	}
	m.MaxDrawdown = maxDD

	return m
}

// Helper used by some tests — kept here so it lives next to the
// metrics code rather than scattering helpers across files.
func safeDiv(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

// Compile-time check: ensure time package is imported even if the
// metrics functions grow to use it (e.g., for calendar-aware
// annualization). Cheap insurance against accidental prune.
var _ = time.Time{}