package model

import (
	"database/sql"
	"time"

	"github.com/shopspring/decimal"
)

// ZtPool mirrors the `zt_pool` table — daily 涨停板 (limit-up pool) records
// from akshare.stock_zt_pool_em (东方财富 / 同花顺 涨停股池). It complements
// the top_list table: top_list is the institutional / brokerage seat
// flow, zt_pool is the price-action / hit-rate view (who actually
// hit the 10% / 20% / 30% limit and when).
//
// Phase G17.0 ships the schema only. The fetch + persist path
// (G17.1 source adapters, G17.2 nightly job) will populate it.
//
// One row per (ts_code, trade_date) — even when a stock hits the
// limit multiple times in a day (开板回封), the 涨停板 snapshot records
// the closing state. Hit-time + consecutive-days live in
// FirstZtTime / LastZtTime / ZtDays so the UI can render the
// timeline (一字板 vs 多次封板) without a separate join.
//
// Field semantics match the common limit-up pool API shape:
//   - Price        : closing price on the limit-up day
//   - PctChange    : day-over-day change (typically 9.98% / 19.95% / 29.93%)
//   - ZtDays       : consecutive limit-up days (1 = single hit, 2 = 连板)
//   - ZtReason     : upstream "涨停原因" string (题材 / 公告 / etc.)
//   - LimitAmount  : 封单金额 (orders queued at the limit price)
//   - LimitCount   : 封单手数 (lots queued at the limit price)
type ZtPool struct {
	ID           uint64             `gorm:"column:id;primaryKey;autoIncrement"                                          json:"id"`
	TradeDate    time.Time          `gorm:"column:trade_date;type:date;not null;uniqueIndex:uk_zp_code_date,priority:2"    json:"trade_date"`
	TSCode       string             `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_zp_code_date,priority:1"        json:"ts_code"`
	Name         sql.NullString     `gorm:"column:name;size:64"                                                            json:"name,omitempty"`
	Price        decimal.NullDecimal `gorm:"column:price;type:decimal(12,4)"                                              json:"price,omitempty"`
	PctChange    decimal.NullDecimal `gorm:"column:pct_change;type:decimal(8,4)"                                           json:"pct_change,omitempty"`
	TurnoverRate decimal.NullDecimal `gorm:"column:turnover_rate;type:decimal(8,4)"                                        json:"turnover_rate,omitempty"`
	Amount       decimal.NullDecimal `gorm:"column:amount;type:decimal(20,4)"                                             json:"amount,omitempty"`
	FirstZtTime  sql.NullString     `gorm:"column:first_zt_time;size:16"                                                   json:"first_zt_time,omitempty"`
	LastZtTime   sql.NullString     `gorm:"column:last_zt_time;size:16"                                                    json:"last_zt_time,omitempty"`
	ZtDays       int                `gorm:"column:zt_days;not null;default:1"                                             json:"zt_days"`
	ZtReason     sql.NullString     `gorm:"column:zt_reason;size:512"                                                      json:"zt_reason,omitempty"`
	LimitAmount  decimal.NullDecimal `gorm:"column:limit_amount;type:decimal(20,4)"                                       json:"limit_amount,omitempty"`
	LimitCount   decimal.NullDecimal `gorm:"column:limit_count;type:decimal(20,4)"                                        json:"limit_count,omitempty"`
	CreatedAt    time.Time          `gorm:"column:created_at;autoCreateTime"                                              json:"created_at"`
	UpdatedAt    time.Time          `gorm:"column:updated_at;autoUpdateTime"                                              json:"updated_at"`
}

func (ZtPool) TableName() string { return "zt_pool" }
