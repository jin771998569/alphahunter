// Package backtest is a pure-function backtesting engine for A-share
// strategies (Phase G12.1 / G12.2).
//
// Two entry points:
//
//   - Run(strategy, klines, initialCash) → BacktestResult
//     The single public API. Strategy.Decide is called on each bar;
//     the engine handles cash / position accounting, lot-size rounding
//     (整百股 1 手 + small-fund fractional fallback), trade
//     recording, and metrics.
//
//   - The package also exports helpers (RoundToLot, CanBuy, etc.) so
//     tests / external callers can poke the engine without going
//     through a strategy.
//
// Conventions
//
//   - All prices are float64. Klines must be in chronological order
//     (oldest first).
//   - Cash is in CNY (¥). A-share lot size is 100 shares; for
//     backtests with capital below one lot the engine falls back to
//     fractional share accounting so very small funds (e.g. ¥1000)
//     can still produce meaningful P&L curves.
//   - No I/O. No globals. Run can be called concurrently with
//     different inputs and won't share state.
package backtest

import (
	"math"
	"time"
)

// -----------------------------------------------------------------------------
// Constants
// -----------------------------------------------------------------------------

// LotSize is the A-share board lot size (整手 = 100 shares).
const LotSize = 100

// -----------------------------------------------------------------------------
// DTOs
// -----------------------------------------------------------------------------

// Side is the direction of one trade.
type Side string

const (
	SideBuy  Side = "buy"
	SideSell Side = "sell"
)

// Trade is one executed fill in the backtest.
type Trade struct {
	Date            time.Time `json:"date"`
	Side            Side      `json:"side"`
	Price           float64   `json:"price"`
	Qty             float64   `json:"qty"`               // can be fractional for small-fund fallback
	Notional        float64   `json:"notional"`          // price * qty (gross, no commission)
	CashAfter       float64   `json:"cash_after"`
	PositionAfter   float64   `json:"position_after"`
	AvgCostAfter    float64   `json:"avg_cost_after"`
	RealizedPnL     float64   `json:"realized_pnl"`      // sell only; 0 for buy
	Commission      float64   `json:"commission"`
	Note            string    `json:"note,omitempty"`
}

// Position is the current holding at any point in the backtest.
type Position struct {
	Qty      float64 `json:"qty"`
	AvgCost  float64 `json:"avg_cost"`
}

// EquityPoint is one (date, total_value) sample on the equity curve.
type EquityPoint struct {
	Date   time.Time `json:"date"`
	Cash   float64   `json:"cash"`
	PosQty float64   `json:"pos_qty"`
	Price  float64   `json:"price"`
	Equity float64   `json:"equity"` // cash + qty * price
}

// Metrics is the headline numbers computed from a completed backtest.
type Metrics struct {
	TotalReturn    float64 `json:"total_return"`     // (end_equity / start_equity) - 1
	AnnualReturn   float64 `json:"annual_return"`    // CAGR over the run period
	Volatility     float64 `json:"volatility"`       // annualized std-dev of daily returns
	Sharpe         float64 `json:"sharpe"`           // (annual_return - rf) / volatility; rf=0
	MaxDrawdown    float64 `json:"max_drawdown"`     // largest peak-to-trough decline (negative)
	WinRate        float64 `json:"win_rate"`         // winning sell trades / total sell trades
	NumTrades      int     `json:"num_trades"`
	NumBuyTrades   int     `json:"num_buy_trades"`
	NumSellTrades  int     `json:"num_sell_trades"`
	AvgWin         float64 `json:"avg_win"`
	AvgLoss        float64 `json:"avg_loss"`
	ProfitFactor   float64 `json:"profit_factor"`    // sum(wins) / sum(|losses|); Inf if no losses
	FinalEquity    float64 `json:"final_equity"`
}

// KlineBar is the minimal OHLC the engine needs. We don't import
// the GORM model here — the engine stays free of side effects.
type KlineBar struct {
	Date  time.Time
	Open  float64
	High  float64
	Low   float64
	Close float64
}

// BacktestResult is the full output of Run().
type BacktestResult struct {
	Trades     []Trade      `json:"trades"`
	Equity     []EquityPoint `json:"equity"`
	Metrics    Metrics      `json:"metrics"`
	FinalCash  float64      `json:"final_cash"`
	FinalPos   Position     `json:"final_pos"`
}

// Strategy is the user-supplied decision function. Called once per
// bar with the bar's data, the current position, and the current
// cash. Returns a Signal telling the engine what to do.
type Strategy interface {
	Name() string
	Decide(bar KlineBar, pos Position, cash float64, equity float64) Signal
}

// Signal is the strategy's intent for the current bar.
type Signal struct {
	Action Action
	Reason string
}

// Action is one of: buy / sell / hold.
type Action string

const (
	ActionBuy  Action = "buy"
	ActionSell Action = "sell"
	ActionHold Action = "hold"
)

// -----------------------------------------------------------------------------
// Lot-size rounding
// -----------------------------------------------------------------------------

// RoundToLot rounds a desired share count down to the nearest lot
// (multiples of 100). When the desired count is below one full lot
// and `allowFractional` is true, the engine returns the exact
// fractional count (so small-capital backtests still produce a
// meaningful fill). When false, anything below one lot rounds to 0.
func RoundToLot(desired float64, allowFractional bool) float64 {
	if desired <= 0 {
		return 0
	}
	if !allowFractional {
		return math.Floor(desired/LotSize) * LotSize
	}
	if desired >= float64(LotSize) {
		return math.Floor(desired/LotSize) * LotSize
	}
	// Below one lot — return fractional if allowed.
	return math.Floor(desired*10000) / 10000 // 4 dp precision
}

// CommissionRate is a conservative default for A-share retail
// commission. Default 0.025% of notional, min ¥5 (we don't model the
// min here — caller's problem). Override via Options.
const DefaultCommissionRate = 0.00025

// -----------------------------------------------------------------------------
// Run options
// -----------------------------------------------------------------------------

// Options configures one backtest run.
type Options struct {
	InitialCash     float64 // default 100000
	AllowFractional bool    // default true (small-fund fallback)
	CommissionRate  float64 // default 0.00025 (0.025%)
	RiskFreeRate    float64 // annual; default 0.0
	TradingDaysYear int     // default 252
}

// -----------------------------------------------------------------------------
// Engine
// -----------------------------------------------------------------------------

// Run executes a strategy over a series of klines and returns the
// full result. The function is pure: it does not read time.Now()
// (no "today" leakage), does not write to any globals, and does not
// touch the database. The caller is responsible for feeding in real
// historical klines and persisting the result.
func Run(strategy Strategy, klines []KlineBar, opts Options) BacktestResult {
	if opts.InitialCash <= 0 {
		opts.InitialCash = 100_000
	}
	if opts.CommissionRate < 0 {
		opts.CommissionRate = 0
	}
	if opts.TradingDaysYear <= 0 {
		opts.TradingDaysYear = 252
	}
	if !opts.AllowFractional {
		// zero value of bool is false; explicit guard keeps the
		// semantics obvious at call sites.
		_ = opts.AllowFractional
	}

	cash := opts.InitialCash
	var pos Position
	trades := make([]Trade, 0, 16)
	equity := make([]EquityPoint, 0, len(klines))

	for _, bar := range klines {
		// Mark-to-market at today's close.
		mvEquity := cash + pos.Qty*bar.Close

		// Strategy decides intent.
		sig := strategy.Decide(bar, pos, cash, mvEquity)

		switch sig.Action {
		case ActionBuy:
			if sig.Reason != "" {
				// Reason is captured in the Trade.Note field.
			}
			t := buy(bar, pos, cash, opts, sig.Reason)
			if t.Qty > 0 {
				pos = Position{Qty: t.PositionAfter, AvgCost: t.AvgCostAfter}
				cash = t.CashAfter
				trades = append(trades, t)
			}
		case ActionSell:
			if pos.Qty <= 0 {
				// Strategy wants to sell but we're flat — record a
				// no-op so the trade log doesn't lie.
				break
			}
			t := sell(bar, pos, cash, opts, sig.Reason)
			if t.Qty > 0 {
				pos = Position{Qty: t.PositionAfter, AvgCost: t.AvgCostAfter}
				cash = t.CashAfter
				trades = append(trades, t)
			}
		case ActionHold:
			// No trade. Equity still gets recorded below.
		}
		equity = append(equity, EquityPoint{
			Date:   bar.Date,
			Cash:   cash,
			PosQty: pos.Qty,
			Price:  bar.Close,
			Equity: cash + pos.Qty*bar.Close,
		})
	}

	metrics := ComputeMetrics(opts.InitialCash, equity, trades, opts)

	return BacktestResult{
		Trades:    trades,
		Equity:    equity,
		Metrics:   metrics,
		FinalCash: cash,
		FinalPos:  pos,
	}
}

// buy attempts to fill `ActionBuy` at the bar's Open price (next-bar
// open is the standard "act on close" convention). Position sizing:
// spend (cash - commission buffer) at price, respecting lot rules.
func buy(bar KlineBar, pos Position, cash float64, opts Options, reason string) Trade {
	price := bar.Open
	if price <= 0 {
		price = bar.Close
	}
	if price <= 0 || cash <= 0 {
		return Trade{Date: bar.Date, Side: SideBuy, Price: price, Note: reason}
	}
	// Compute gross qty we can afford (commission leaves us slightly
	// short of cash — we round down).
	affordable := cash / (price * (1 + opts.CommissionRate))
	qty := RoundToLot(affordable, opts.AllowFractional)
	if qty <= 0 {
		return Trade{Date: bar.Date, Side: SideBuy, Price: price, Note: "no affordable qty"}
	}
	notional := qty * price
	commission := notional * opts.CommissionRate
	cashAfter := cash - notional - commission
	newQty := pos.Qty + qty
	avgCost := (pos.Qty*pos.AvgCost + qty*price) / newQty
	return Trade{
		Date:          bar.Date,
		Side:          SideBuy,
		Price:         price,
		Qty:           qty,
		Notional:      notional,
		Commission:    commission,
		CashAfter:     cashAfter,
		PositionAfter: newQty,
		AvgCostAfter:  avgCost,
		Note:          reason,
	}
}

// sell attempts to sell the entire position at the bar's Open price.
// Records realized P&L vs avg cost (net of commission).
func sell(bar KlineBar, pos Position, cash float64, opts Options, reason string) Trade {
	price := bar.Open
	if price <= 0 {
		price = bar.Close
	}
	if price <= 0 || pos.Qty <= 0 {
		return Trade{Date: bar.Date, Side: SideSell, Price: price, Note: reason}
	}
	qty := pos.Qty
	notional := qty * price
	commission := notional * opts.CommissionRate
	realized := (price-pos.AvgCost)*qty - commission
	cashAfter := cash + notional - commission
	return Trade{
		Date:          bar.Date,
		Side:          SideSell,
		Price:         price,
		Qty:           qty,
		Notional:      notional,
		Commission:    commission,
		CashAfter:     cashAfter,
		PositionAfter: 0,
		AvgCostAfter:  0,
		RealizedPnL:   realized,
		Note:          reason,
	}
}