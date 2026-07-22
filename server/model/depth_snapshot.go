package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// DepthSnapshot mirrors the `depth_snapshot` table — periodic
// 5/10-level bid/ask depth snapshots from akshare.stock_bid_ask_em
// / eastmoney push2 quotes. Complements the per-tick QuoteRealtime
// (which only stores L1 + 1-level) by capturing the full ladder.
//
// Phase G18.0 ships the schema only. The fetch + persist path
// (G18.1 source adapter, G18.3 two-tier poller) will populate it.
//
// One row per (ts_code, snapshot_time, side, level). A 5s
// snapshot of one stock produces 2 side × 10 level = 20 rows.
// Volume is in 手 (lots, 1 手 = 100 shares for A 股) — same unit
// akshare / eastmoney return.
//
// Composite index (ts_code, snapshot_time) priority 1/2 mirrors
// the G17.0 / G16.1 / G16.x convention for time-series per-code
// lookups ("latest N snapshots for this code" is the hot path).
// Side and level are query-time filters on top of this index, not
// part of the index itself — adding them would bloat the index for
// no real selectivity gain (each code has at most 20 rows per
// snapshot_time).
//
// G16.7 upgraded this to a UNIQUE composite index
// `uk_ds_code_time_side_level` on all 4 columns so the
// DepthService.InsertBatch `clause.OnConflict{DoNothing: true}`
// path (added in the same commit) has a real constraint to
// conflict against. Without the unique index, DoNothing is a
// silent no-op and a 5s re-poll of the same tuple would create
// duplicate rows.
type DepthSnapshot struct {
	ID           uint64            `gorm:"column:id;primaryKey;autoIncrement"                                                json:"id"`
	TSCode       string            `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_ds_code_time_side_level,priority:1"        json:"ts_code"`
	SnapshotTime time.Time         `gorm:"column:snapshot_time;not null;uniqueIndex:uk_ds_code_time_side_level,priority:2" json:"snapshot_time"`
	Side         string            `gorm:"column:side;size:4;not null;uniqueIndex:uk_ds_code_time_side_level,priority:3"   json:"side"` // "buy" / "sell"
	Level        int               `gorm:"column:level;not null;uniqueIndex:uk_ds_code_time_side_level,priority:4"         json:"level"`
	Price        decimal.Decimal   `gorm:"column:price;type:decimal(12,4);not null"                                          json:"price"`
	Volume       decimal.Decimal   `gorm:"column:volume;type:decimal(20,4);not null;default:0"                               json:"volume"`
	OrderCount   int               `gorm:"column:order_count;not null;default:0"                                            json:"order_count"`
	CreatedAt    time.Time         `gorm:"column:created_at;autoCreateTime"                                                 json:"created_at"`
}

func (DepthSnapshot) TableName() string { return "depth_snapshot" }
