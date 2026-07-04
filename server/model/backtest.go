package model

import (
	"database/sql"
	"time"

	"github.com/shopspring/decimal"
)

// BacktestRun status values (Phase G13.1).
//
// "success" / "failed" are the terminal states; "pending" and
// "running" only appear for rows written by the async path
// (RunAsync). Sync runs leave Status at its DEFAULT_BT_STATUS
// ('success') so historical rows remain queryable.
//
// The synchronous POST /backtest/run handler writes a finished row
// directly (status="success"), so the column's default intentionally
// matches the synchronous happy path — no migration script needed
// when G13.1 lands on an existing DB.
const (
	BTStatusPending = "pending"
	BTStatusRunning = "running"
	BTStatusSuccess = "success"
	BTStatusFailed  = "failed"
)

// BacktestRun is one persisted backtest execution (Phase G12.3 +
// G13.1 async path).
//
// `strategy` is one of the strategy IDs the engine supports
// (buy_and_hold / ma_cross / rsi / kdj / boll_breakout /
// g11_signal). `start_date` / `end_date` bracket the kline window
// used as input. `metrics` is a JSON-encoded backtest.Metrics blob
// so the row holds the headline numbers; the full trade list lives
// in `backtest_trades` as a child table.
//
// Status / StartedAt / ErrorMessage are populated by the async
// path; synchronous runs leave them at zero values so the JSON
// omitempty tags suppress them.
//
// Composite index on (ts_code, id desc) so the "recent backtests
// for this stock" query is a single index range scan.
type BacktestRun struct {
	ID           uint64          `gorm:"column:id;primaryKey;autoIncrement"                                   json:"id"`
	TSCode       string          `gorm:"column:ts_code;size:16;not null;index:idx_br_code_id,priority:1"        json:"ts_code"`
	Strategy     string          `gorm:"column:strategy;size:32;not null"                                       json:"strategy"`
	StartDate    time.Time       `gorm:"column:start_date;type:date;not null"                                   json:"start_date"`
	EndDate      time.Time       `gorm:"column:end_date;type:date;not null"                                     json:"end_date"`
	InitialCash  decimal.NullDecimal `gorm:"column:initial_cash;type:decimal(18,2)"                             json:"initial_cash,omitempty"`
	AllowFractional bool         `gorm:"column:allow_fractional;default:1"                                     json:"allow_fractional"`
	FinalEquity  decimal.NullDecimal `gorm:"column:final_equity;type:decimal(18,4)"                             json:"final_equity,omitempty"`
	Metrics      string          `gorm:"column:metrics;type:json"                                               json:"metrics,omitempty"`
	EquityCurve  string          `gorm:"column:equity_curve;type:json"                                          json:"equity_curve,omitempty"`
	Status       string          `gorm:"column:status;size:16;not null;default:'success'"                       json:"status,omitempty"`
	StartedAt    *time.Time      `gorm:"column:started_at"                                                      json:"started_at,omitempty"`
	FinishedAt   *time.Time      `gorm:"column:finished_at"                                                     json:"finished_at,omitempty"`
	ErrorMessage sql.NullString  `gorm:"column:error_message;type:text"                                         json:"error_message,omitempty"`
	CreatedAt    time.Time       `gorm:"column:created_at;autoCreateTime"                                       json:"created_at"`
}

func (BacktestRun) TableName() string { return "backtest_runs" }

// BacktestTrade is one executed fill, child of a BacktestRun.
// Composite index on (run_id, date) keeps the "trades for this run"
// query cheap.
type BacktestTrade struct {
	ID            uint64          `gorm:"column:id;primaryKey;autoIncrement"                                  json:"id"`
	RunID         uint64          `gorm:"column:run_id;not null;index:idx_bt_run_date,priority:1"             json:"run_id"`
	TradeDate     time.Time       `gorm:"column:trade_date;type:date;not null;index:idx_bt_run_date,priority:2" json:"trade_date"`
	Side          string          `gorm:"column:side;size:8;not null"                                           json:"side"`
	Price         decimal.NullDecimal `gorm:"column:price;type:decimal(12,4)"                                  json:"price,omitempty"`
	Qty           decimal.NullDecimal `gorm:"column:qty;type:decimal(18,4)"                                   json:"qty,omitempty"`
	Notional      decimal.NullDecimal `gorm:"column:notional;type:decimal(18,4)"                              json:"notional,omitempty"`
	Commission    decimal.NullDecimal `gorm:"column:commission;type:decimal(12,4)"                            json:"commission,omitempty"`
	CashAfter     decimal.NullDecimal `gorm:"column:cash_after;type:decimal(18,2)"                            json:"cash_after,omitempty"`
	PositionAfter decimal.NullDecimal `gorm:"column:position_after;type:decimal(18,4)"                         json:"position_after,omitempty"`
	AvgCostAfter  decimal.NullDecimal `gorm:"column:avg_cost_after;type:decimal(12,4)"                         json:"avg_cost_after,omitempty"`
	RealizedPnL   decimal.NullDecimal `gorm:"column:realized_pnl;type:decimal(18,4)"                           json:"realized_pnl,omitempty"`
	Note          string          `gorm:"column:note;size:255"                                                  json:"note,omitempty"`
}

func (BacktestTrade) TableName() string { return "backtest_trades" }

// Strategy names — kept as constants so handlers / callers don't
// typo them. Add new strategies in the backtest package and mirror
// the constant here.
const (
	StrategyBuyAndHold    = "buy_and_hold"
	StrategyMACross       = "ma_cross"
	StrategyRSI           = "rsi"
	StrategyKDJ           = "kdj"
	StrategyBOLlBreakout  = "boll_breakout"
	StrategyG11Signal     = "g11_signal"
)