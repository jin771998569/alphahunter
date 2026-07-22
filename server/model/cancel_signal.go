package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// CancelSignal mirrors the `cancel_signal` table — derived
// "cancellation" events computed from consecutive depth_snapshot
// diffs. Upstream公开源 doesn't expose real 撤单 data
// (券商 Level-2 only), so we synthesize a proxy signal by
// detecting rapid volume drops at the same (side, level, price)
// across two snapshots.
//
// Phase G18.0 ships the schema only. The compute path
// (G18.4 service.CancelSignalService) diffs consecutive depth
// snapshots and emits one row per detected event.
//
// Signal semantics:
//   - "rapid_drop"  : volume dropped ≥ 30% in ≤ 5s (most common
//     — 主力 rapid cancel)
//   - "sudden_clear" : volume went to 0 (full cancel at that
//     level)
//   - "steady"      : volume stable (control row, useful for
//     debugging false positives — usually dropped by TTL)
//
// One row per detected event. Volume fields keep before / after /
// drop so the UI can show "买家 L3 30秒内 -1200 手" without
// re-querying the depth_snapshot history.
//
// Composite index (ts_code, signal_time) priority 1/2 mirrors the
// G18.0 / G16 / G17 convention.
//
// Retention: ~24 hours (housekeeping prunes older; not in scope
// for G18.0).
type CancelSignal struct {
	ID          uint64          `gorm:"column:id;primaryKey;autoIncrement"                                          json:"id"`
	TSCode      string          `gorm:"column:ts_code;size:16;not null;index:idx_cs_code_time,priority:1"            json:"ts_code"`
	SignalTime  time.Time       `gorm:"column:signal_time;type:datetime(3);not null;index:idx_cs_code_time,priority:2" json:"signal_time"`
	Side        string          `gorm:"column:side;size:4;not null"                                                 json:"side"` // "buy" / "sell"
	Level       int             `gorm:"column:level;not null"                                                       json:"level"`
	Price       decimal.Decimal `gorm:"column:price;type:decimal(12,4);not null"                                    json:"price"`
	VolumeBefore decimal.Decimal `gorm:"column:volume_before;type:decimal(20,4);not null"                          json:"volume_before"`
	VolumeAfter decimal.Decimal `gorm:"column:volume_after;type:decimal(20,4);not null"                            json:"volume_after"`
	VolumeDrop  decimal.Decimal `gorm:"column:volume_drop;type:decimal(20,4);not null"                             json:"volume_drop"`
	SignalType  string          `gorm:"column:signal_type;size:16;not null"                                        json:"signal_type"`
	CreatedAt   time.Time       `gorm:"column:created_at;autoCreateTime"                                            json:"created_at"`
}

func (CancelSignal) TableName() string { return "cancel_signal" }
