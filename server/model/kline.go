package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// KlineDaily mirrors the `kline_daily` table — end-of-day OHLCV bars
// adjusted for splits/dividends via `adj_factor`. Composite index on
// (ts_code, trade_date) for the most common access pattern
// ("give me the last N days for code X").
//
// 13 columns per the Phase 1 alembic migration. Decimal types use
// shopspring/decimal to preserve full precision (decimal(20,4) for
// vol/amount is at the edge of float64 range).
type KlineDaily struct {
	ID           int                 `gorm:"column:id;primaryKey;autoIncrement"                                                       json:"id"`
	TSCode       string              `gorm:"column:ts_code;size:16;not null;index:idx_kd_code_date,priority:1"                       json:"ts_code"`
	TradeDate    time.Time           `gorm:"column:trade_date;type:date;not null;index:idx_kd_code_date,priority:2"                   json:"trade_date"`
	Open         decimal.NullDecimal `gorm:"column:open;type:decimal(12,4)"                                                           json:"open,omitempty"`
	High         decimal.NullDecimal `gorm:"column:high;type:decimal(12,4)"                                                           json:"high,omitempty"`
	Low          decimal.NullDecimal `gorm:"column:low;type:decimal(12,4)"                                                            json:"low,omitempty"`
	Close        decimal.NullDecimal `gorm:"column:close;type:decimal(12,4)"                                                          json:"close,omitempty"`
	PreClose     decimal.NullDecimal `gorm:"column:pre_close;type:decimal(12,4)"                                                      json:"pre_close,omitempty"`
	ChangePct    decimal.NullDecimal `gorm:"column:change_pct;type:decimal(8,4)"                                                      json:"change_pct,omitempty"`
	Vol          decimal.NullDecimal `gorm:"column:vol;type:decimal(20,4)"                                                            json:"vol,omitempty"`
	Amount       decimal.NullDecimal `gorm:"column:amount;type:decimal(20,4)"                                                         json:"amount,omitempty"`
	TurnoverRate decimal.NullDecimal `gorm:"column:turnover_rate;type:decimal(8,4)"                                                  json:"turnover_rate,omitempty"`
	AdjFactor    decimal.NullDecimal `gorm:"column:adj_factor;type:decimal(12,6)"                                                     json:"adj_factor,omitempty"`
}

func (KlineDaily) TableName() string { return "kline_daily" }

// Kline30M mirrors the `kline_30m` table — intraday 30-minute bars.
// No turnover_rate / adj_factor since these are short-term and
// adjustment is applied only at EOD.
//
// 9 columns per the Phase 1 alembic migration. `trade_time` is a
// datetime (not just date) since 30m bars map to specific times.
type Kline30M struct {
	ID         int                 `gorm:"column:id;primaryKey;autoIncrement"                                          json:"id"`
	TSCode     string              `gorm:"column:ts_code;size:16;not null;index:idx_k30m_code_time,priority:1"          json:"ts_code"`
	TradeTime  time.Time           `gorm:"column:trade_time;not null;index:idx_k30m_code_time,priority:2"               json:"trade_time"`
	Open       decimal.NullDecimal `gorm:"column:open;type:decimal(12,4)"                                              json:"open,omitempty"`
	High       decimal.NullDecimal `gorm:"column:high;type:decimal(12,4)"                                              json:"high,omitempty"`
	Low        decimal.NullDecimal `gorm:"column:low;type:decimal(12,4)"                                               json:"low,omitempty"`
	Close      decimal.NullDecimal `gorm:"column:close;type:decimal(12,4)"                                             json:"close,omitempty"`
	Vol        decimal.NullDecimal `gorm:"column:vol;type:decimal(20,4)"                                               json:"vol,omitempty"`
	Amount     decimal.NullDecimal `gorm:"column:amount;type:decimal(20,4)"                                            json:"amount,omitempty"`
}

func (Kline30M) TableName() string { return "kline_30m" }