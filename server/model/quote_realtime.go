package model

import (
	"database/sql"
	"time"

	"github.com/shopspring/decimal"
)

// QuoteRealtime mirrors the `quote_realtime` table — periodic snapshots
// of live tick data. Composite index on (ts_code, snapshot_time) for
// the "last N ticks for code X" pattern.
//
// 14 columns per the Phase 1 alembic migration. bid1 / ask1 / *_vol
// are level-1 order book quotes from the snapshot.
type QuoteRealtime struct {
	ID           int                 `gorm:"column:id;primaryKey;autoIncrement"                                          json:"id"`
	TSCode       string              `gorm:"column:ts_code;size:16;not null;index:idx_qr_code_time,priority:1"          json:"ts_code"`
	SnapshotTime time.Time           `gorm:"column:snapshot_time;not null;index:idx_qr_code_time,priority:2"             json:"snapshot_time"`
	Price        decimal.NullDecimal `gorm:"column:price;type:decimal(12,4)"                                            json:"price,omitempty"`
	Open         decimal.NullDecimal `gorm:"column:open;type:decimal(12,4)"                                             json:"open,omitempty"`
	High         decimal.NullDecimal `gorm:"column:high;type:decimal(12,4)"                                             json:"high,omitempty"`
	Low          decimal.NullDecimal `gorm:"column:low;type:decimal(12,4)"                                              json:"low,omitempty"`
	PreClose     decimal.NullDecimal `gorm:"column:pre_close;type:decimal(12,4)"                                        json:"pre_close,omitempty"`
	Vol          decimal.NullDecimal `gorm:"column:vol;type:decimal(20,4)"                                              json:"vol,omitempty"`
	Amount       decimal.NullDecimal `gorm:"column:amount;type:decimal(20,4)"                                           json:"amount,omitempty"`
	Bid1         decimal.NullDecimal `gorm:"column:bid1;type:decimal(12,4)"                                             json:"bid1,omitempty"`
	Ask1         decimal.NullDecimal `gorm:"column:ask1;type:decimal(12,4)"                                             json:"ask1,omitempty"`
	Bid1Vol      sql.NullInt64       `gorm:"column:bid1_vol"                                                            json:"bid1_vol,omitempty"`
	Ask1Vol      sql.NullInt64       `gorm:"column:ask1_vol"                                                            json:"ask1_vol,omitempty"`
}

func (QuoteRealtime) TableName() string { return "quote_realtime" }