package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// OrderBookImbalance mirrors the `orderbook_imbalance` table
// (Phase G18.10). One row per detected imbalance event.
//
// What it measures:
//
//	imbalance = (bid_total - ask_total) / (bid_total + ask_total)
//
// in the range [-1, +1]:
//   - +1.0 means 100% bid volume, 0 ask volume (full buy pressure)
//   - -1.0 means 0 bid volume, 100% ask volume (full sell pressure)
//   -  0.0 means equal bid and ask volume (balanced)
//
// We sum across all 5 (or 10, future) levels of the L1-L5
// depth_snapshot rows for one (ts_code, snapshot_time). A
// single depth_snapshot time has 10 rows (5 bid + 5 ask);
// summing Volume across them gives the bid_total / ask_total.
//
// Threshold semantics:
//
//	| imbalance | >= 0.7  → "imbalance_buy_extreme"  (strong buy pressure)
//	| imbalance | >= 0.7  → "imbalance_sell_extreme" (strong sell pressure)
//
// The 0.7 threshold is a heuristic — calibrated to fire
// only on clearly lopsided books. Lowering to 0.5 fires too
// often (most active stocks alternate ±0.4 every few ticks).
//
// Why this signal matters alongside cancel_signal:
//
//	- cancel_signal    = "买家/卖家 volume 突缩" (事后)
//	- imbalance_signal = "当前 买卖盘 不对称" (即时)
//
// cancel is reactive (someone withdrew); imbalance is
// structural (the book is currently tilted). Together
// they give the analyst a fuller picture: was this a
// reactive pullback (cancel) or a structural shift
// (imbalance) that preceded a price move?
//
// G18.10 design choices:
//
//   - no FK to depth_snapshot — the depth rows age out
//     (1h retention), but imbalance signals live 24h+
//     for the dashboard. The signal time + ts_code is
//     the analytical key, not a hard FK.
//   - append-only (no updates): the (ts_code, signal_time,
//     signal_type) tuple is unique on intent but we
//     don't enforce it — back-to-back snapshots at 10s
//     tick can legitimately both fire the same signal
//     type (the imbalance persisted). The dedup path
//     is in the service layer (G18.10a Compute) which
//     checks "signal already exists in the last 30s"
//     before inserting.
//   - decimal(8,4) for imbalance_pct — fixed-point
//     avoids float round-trip issues when summing lots
//     of 0.0001 differences.
type OrderBookImbalance struct {
	ID            uint64          `gorm:"column:id;primaryKey;autoIncrement"                                          json:"id"`
	TSCode        string          `gorm:"column:ts_code;size:16;not null;index:idx_obi_code_time,priority:1"      json:"ts_code"`
	SignalTime    time.Time       `gorm:"column:signal_time;not null;index:idx_obi_code_time,priority:2"      json:"signal_time"`
	BidTotal      decimal.Decimal `gorm:"column:bid_total;type:decimal(20,4);not null"                              json:"bid_total"`
	AskTotal      decimal.Decimal `gorm:"column:ask_total;type:decimal(20,4);not null"                              json:"ask_total"`
	ImbalancePct  decimal.Decimal `gorm:"column:imbalance_pct;type:decimal(8,4);not null"                            json:"imbalance_pct"`
	SignalType    string          `gorm:"column:signal_type;size:32;not null"                                       json:"signal_type"` // "imbalance_buy_extreme" / "imbalance_sell_extreme"
	LevelsUsed    int             `gorm:"column:levels_used;not null;default:5"                                     json:"levels_used"`
	CreatedAt     time.Time       `gorm:"column:created_at;autoCreateTime"                                          json:"created_at"`
}

func (OrderBookImbalance) TableName() string { return "orderbook_imbalance" }

// Well-known imbalance signal types. The service layer
// validates the SignalType against this set; unknown
// values are still stored (forward compat) but flagged
// in logs so callers can spot drift.
const (
	ImbalanceSignalBuyExtreme  = "imbalance_buy_extreme"
	ImbalanceSignalSellExtreme = "imbalance_sell_extreme"
)
