package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// LargeOrder mirrors the `large_order` table — large-transaction
// flow records from akshare / eastmoney 主力资金流 / 腾讯大单
// endpoints. Captures the per-trade stream of orders that exceed
// the configured amount threshold (default 100万, configurable
// per `tier`).
//
// Phase G18.0 ships the schema only. The fetch + persist path
// (G18.1 source adapter, G18.3 two-tier poller) will populate it.
//
// One row per individual large fill. Volume is in 手 (lots); amount
// is the gross turnover in 元. `tier` is a static string
// ("100k" / "500k" / "1m" / "5m") so the same source can emit
// multiple tier rows per fill without exploding the table count
// or losing the threshold context. `order_type` mirrors the
// upstream 资金流 classification (超大单 / 大单 / 中单 / 小单)
// — when the upstream doesn't break it out, leave it as
// "unknown" rather than guess.
//
// Composite index (ts_code, trade_time) priority 1/2 mirrors the
// G18.0 depth_snapshot convention. The hot query is
// "last N minutes of large orders for code X" which the index
// serves directly with a LIMIT N.
//
// Retention: ~30 days (housekeeping job prunes older rows; not
// in scope for G18.0).
type LargeOrder struct {
	ID        uint64          `gorm:"column:id;primaryKey;autoIncrement"                                          json:"id"`
	TSCode    string          `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_lo_code_time_tier,priority:1"  json:"ts_code"`
	TradeTime time.Time       `gorm:"column:trade_time;not null;uniqueIndex:uk_lo_code_time_tier,priority:2"      json:"trade_time"`
	Side      string          `gorm:"column:side;size:4;not null"                                                 json:"side"` // "buy" / "sell"
	Price     decimal.Decimal `gorm:"column:price;type:decimal(12,4);not null"                                   json:"price"`
	Volume    decimal.Decimal `gorm:"column:volume;type:decimal(20,4);not null"                                  json:"volume"`
	Amount    decimal.Decimal `gorm:"column:amount;type:decimal(20,4);not null"                                  json:"amount"`
	Tier      string          `gorm:"column:tier;size:8;not null;default:'100k';uniqueIndex:uk_lo_code_time_tier,priority:3" json:"tier"`
	OrderType string          `gorm:"column:order_type;size:16;not null;default:'unknown'"                      json:"order_type"`
	CreatedAt time.Time       `gorm:"column:created_at;autoCreateTime"                                           json:"created_at"`
	UpdatedAt time.Time       `gorm:"column:updated_at;autoUpdateTime"                                           json:"updated_at"`
}

func (LargeOrder) TableName() string { return "large_order" }

// OrderType discriminates the three large-order source paths that
// share this table (G22.1 / G22.10):
//
//   - "主力" / "大单" / "中单" / "小单" (or "unknown"): daily
//     aggregated flow rows (G18.1). Retained 30d by default.
//   - "1min_kline": per-fill rows derived from 1-minute kline
//     (G22.1). Retained 7d by default. Higher frequency
//     (240 bars/day × N codes) means the table fills much
//     faster, justifying the shorter window.
//   - "per_tick": realtime per-tick rows from eastmoney's
//     `details/get` endpoint (G22.10). Retained 1d by default
//     (TODO: explicit per-tick retention in G22.10.b; today's
//     housekeeping does not yet discriminate per-tick and
//     G22.10.a source-only commit doesn't add it). Even higher
//     frequency (hundreds of ticks/minute for hot codes)
//     than per-fill — the 1d window is the only sensible
//     default until operator signals otherwise.
//
// Centralising the magic strings as typed constants keeps the
// housekeeping discrimination (G22.1.d for daily/per-fill;
// G22.10.b for per-tick) in sync with the writers
// (source/akshare/perfill.go + source/akshare/pertick.go).
const (
	LargeOrderOrderTypePerFill = "1min_kline"
	LargeOrderOrderTypePerTick = "per_tick"
)
