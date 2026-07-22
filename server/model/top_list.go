package model

import (
	"database/sql"
	"time"

	"github.com/shopspring/decimal"
)

// TopList mirrors the `top_list` table — daily 龙虎榜 (top-list) records
// from tushare.top_list (free endpoints: 东方财富 / 同花顺 / 申万).
//
// Phase G17.0 ships the schema only. The fetch + persist path
// (G17.1 source adapters, G17.2 nightly job) will populate it.
//
// One row per (ts_code, trade_date, net_buy_actor): when a single
// stock hits the top list under multiple seats (机构 / 营业部 / 沪股通
// / 深股通), tushare emits one row per actor. The actor discriminator
// lives in the NetBuyActor / NetSellActor fields below.
//
// All money / price fields use decimal.NullDecimal to mirror the
// existing KlineDaily / Financial* convention; the source adapters
// may legitimately omit any of them when an actor's net is 0 or
// when the upstream endpoint doesn't break it out per seat.
//
// G16.7 schema change: NetBuyActor is now `string` (not
// `sql.NullString`) with `default:''` to make the unique index
// on (ts_code, trade_date, net_buy_actor) work in MySQL — NULL
// is treated as distinct in MySQL UNIQUE indexes, which would
// allow duplicate "no-actor" rows. Empty string is the
// canonical "no actor info" marker. NetSellActor stays
// `sql.NullString` since it's not part of the unique key and
// can be NULL when the upstream doesn't break it out.
type TopList struct {
	ID            uint64             `gorm:"column:id;primaryKey;autoIncrement"                                          json:"id"`
	TradeDate     time.Time          `gorm:"column:trade_date;type:date;not null;uniqueIndex:uk_tl_code_date_actor,priority:3" json:"trade_date"`
	TSCode        string             `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_tl_code_date_actor,priority:1"        json:"ts_code"`
	Name          sql.NullString     `gorm:"column:name;size:64"                                                            json:"name,omitempty"`
	Close         decimal.NullDecimal `gorm:"column:close;type:decimal(12,4)"                                              json:"close,omitempty"`
	PctChange     decimal.NullDecimal `gorm:"column:pct_change;type:decimal(8,4)"                                           json:"pct_change,omitempty"`
	TurnoverRate  decimal.NullDecimal `gorm:"column:turnover_rate;type:decimal(8,4)"                                        json:"turnover_rate,omitempty"`
	Amount        decimal.NullDecimal `gorm:"column:amount;type:decimal(20,4)"                                             json:"amount,omitempty"`
	LSell         decimal.NullDecimal `gorm:"column:l_sell;type:decimal(20,4)"                                             json:"l_sell,omitempty"`
	LBuy          decimal.NullDecimal `gorm:"column:l_buy;type:decimal(20,4)"                                              json:"l_buy,omitempty"`
	LAmount       decimal.NullDecimal `gorm:"column:l_amount;type:decimal(20,4)"                                           json:"l_amount,omitempty"`
	NetAmount     decimal.NullDecimal `gorm:"column:net_amount;type:decimal(20,4)"                                         json:"net_amount,omitempty"`
	NetRate       decimal.NullDecimal `gorm:"column:net_rate;type:decimal(8,4)"                                            json:"net_rate,omitempty"`
	AmountRate    decimal.NullDecimal `gorm:"column:amount_rate;type:decimal(8,4)"                                         json:"amount_rate,omitempty"`
	FloatValues   decimal.NullDecimal `gorm:"column:float_values;type:decimal(20,4)"                                       json:"float_values,omitempty"`
	Reason        sql.NullString     `gorm:"column:reason;size:255"                                                         json:"reason,omitempty"`
	NetBuyActor   string             `gorm:"column:net_buy_actor;size:64;not null;default:'';uniqueIndex:uk_tl_code_date_actor,priority:2" json:"net_buy_actor"`
	NetSellActor  sql.NullString     `gorm:"column:net_sell_actor;size:64"                                                 json:"net_sell_actor,omitempty"`
	CreatedAt     time.Time          `gorm:"column:created_at;autoCreateTime"                                              json:"created_at"`
	UpdatedAt     time.Time          `gorm:"column:updated_at;autoUpdateTime"                                              json:"updated_at"`
}

func (TopList) TableName() string { return "top_list" }
