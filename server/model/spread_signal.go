package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// SpreadSignal mirrors the `spread_signal` table
// (Phase G18.10). One row per detected spread-widening
// event.
//
// What it measures:
//
//	spread_pct = (ask1_price - bid1_price) / mid
//	where mid = (ask1_price + bid1_price) / 2
//
// in the range [0, ∞); typical A 股 L1 spread is
// 0.0001 (0.01%) for active large-caps, 0.001-0.01
// (0.1-1%) for low-liquidity names. We trigger when
// the current spread_pct is ≥ 1.5x the recent rolling
// mean for that ts_code (window = 5 minutes of depth
// snapshots). This catches the "liquidity dried up"
// pattern: book is normally tight, suddenly widens.
//
// Why 1.5x threshold:
//
//   - 1.2x fires too often (every noisy tick on a
//     thinly-traded stock qualifies)
//   - 2.0x misses the gradual-but-real "spread is
//     creeping wider" pattern
//   - 1.5x is a pragmatic middle ground; future G18.x
//     follow-up can introduce a per-stock adaptive
//     threshold if 1.5x is too noisy in practice.
//
// Why this signal matters alongside cancel_signal:
//
//	- cancel_signal    = "某档位 大量撤回"
//	- spread_signal    = "全 L1 流动性收紧"
//
// A spread widening is the macro-level cousin of
// cancel: cancel says "this level emptied"; spread
// says "the whole top-of-book is less liquid". A
// sustained spread widening often precedes large
// price moves (sell pressure building without
// matching bids). Combined with imbalance (which
// says "the imbalance is mostly sell"), the analyst
// gets a clean "institutional distribution" signal.
//
// Composite index (ts_code, signal_time) priority 1/2
// mirrors the G18.0 / G18.10 imbalance schema for
// time-series per-code lookups.
//
// Retention: ~24 hours (matches cancel_signal and
// imbalance_signal; same 1h/24h/30d housekeeping scheme
// would lump these three in the G18.9 pankou_retention
// config block — see G18.9 docs).
type SpreadSignal struct {
	ID             uint64          `gorm:"column:id;primaryKey;autoIncrement"                                          json:"id"`
	TSCode         string          `gorm:"column:ts_code;size:16;not null;index:idx_ss_code_time,priority:1"      json:"ts_code"`
	SignalTime     time.Time       `gorm:"column:signal_time;not null;index:idx_ss_code_time,priority:2"      json:"signal_time"`
	Bid1           decimal.Decimal `gorm:"column:bid1;type:decimal(12,4);not null"                                     json:"bid1"`
	Ask1           decimal.Decimal `gorm:"column:ask1;type:decimal(12,4);not null"                                     json:"ask1"`
	CurrSpreadPct  decimal.Decimal `gorm:"column:curr_spread_pct;type:decimal(8,4);not null"                          json:"curr_spread_pct"`
	BaselineSpreadPct decimal.Decimal `gorm:"column:baseline_spread_pct;type:decimal(8,4);not null"                    json:"baseline_spread_pct"`
	Ratio          decimal.Decimal `gorm:"column:ratio;type:decimal(8,4);not null"                                    json:"ratio"`
	SignalType     string          `gorm:"column:signal_type;size:32;not null"                                       json:"signal_type"` // always "spread_widening" for G18.10
	WindowMinutes  int             `gorm:"column:window_minutes;not null;default:5"                                  json:"window_minutes"`
	CreatedAt      time.Time       `gorm:"column:created_at;autoCreateTime"                                          json:"created_at"`
}

func (SpreadSignal) TableName() string { return "spread_signal" }

// Well-known spread signal types. Single value for
// G18.10; the column is sized to leave room for
// "spread_narrowing" / "spread_extreme" in a future
// phase without a schema migration.
const (
	SpreadSignalWidening = "spread_widening"
)
