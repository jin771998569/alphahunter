package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// BookLockSignal mirrors the `book_lock_signal` table — fired
// when the L1 order book is in a non-tradeable state (Phase
// G18.10 cleanup). Companion to the G18.10a spread_signal
// (fires on spread widening) and orderbook_imbalance (fires
// on book tilt). The book_lock is the *deepest* anomaly: when
// bid >= ask, the L1 should be matching on the ask, not
// displaying the crossed/locked state to subscribers.
//
// Real-world causes (not all pathological):
//
//   - **Crossed book** (bid > ask, e.g. 100.05 > 100.00):
//     brief mismatch in feed delivery (eastmoney / akshare
//     push delays) that usually self-resolves within
//     seconds. Persistent crossing is a strong signal
//     of liquidity dislocation (someone is buying above
//     the displayed ask — usually a market order that
//     the feed hasn't caught up to yet).
//
//   - **Locked book** (bid == ask): common at trading
//     halts, pre-open, or around auctions. A 股 涨跌停
//     期间 is the most common case — both sides converge
//     to the limit price.
//
//   - **Data feed glitch** (bid=ask=0 or some sentinel):
//     eastmoney occasionally returns 0/0 for illiquid
//     codes. We treat as `unknown` lock_type (not a
//     tradeable state) and log a separate warn.
//
// Phase G18.10 cleanup: G18.10a spread.Compute would
// silently return `below_threshold` when bid >= ask, with
// a note "crossed/locked book" — but the operator had no
// way to see the historical pattern. This table makes
// those events first-class.
//
// Composite index (ts_code, signal_time) priority 1/2
// follows the G18.x convention (cancel_signal /
// orderbook_imbalance / spread_signal all use the same
// pattern). The hot query is "show me recent book locks
// for this code" which the index covers directly with a
// LIMIT N.
type BookLockSignal struct {
	ID         uint64          `gorm:"column:id;primaryKey;autoIncrement"                                          json:"id"`
	TSCode     string          `gorm:"column:ts_code;size:16;not null;index:idx_bls_code_time,priority:1"          json:"ts_code"`
	SignalTime time.Time       `gorm:"column:signal_time;not null;index:idx_bls_code_time,priority:2"          json:"signal_time"`
	Bid1       decimal.Decimal `gorm:"column:bid1;type:decimal(12,4);not null"                                    json:"bid1"`
	Ask1       decimal.Decimal `gorm:"column:ask1;type:decimal(12,4);not null"                                    json:"ask1"`
	// LockType is the well-known classification:
	//   - "crossed"  (bid > ask)
	//   - "locked"   (bid == ask)
	//   - "unknown"  (bid=ask=0 or unparseable; flagged but
	//                 not treated as a real lock)
	// String (not enum) for forward-compat — same pattern
	// as the G18.10a spread_signal_type / G19.0 ai_pick.action.
	LockType  string    `gorm:"column:lock_type;size:16;not null" json:"lock_type"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"  json:"created_at"`
}

func (BookLockSignal) TableName() string { return "book_lock_signal" }

// Well-known lock_type values. Kept as consts so callers
// don't have to know the wire format.
const (
	BookLockTypeCrossed = "crossed"
	BookLockTypeLocked   = "locked"
	BookLockTypeUnknown  = "unknown"
)
