package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// ChipBinRow is one row in the persisted histogram. Mirrors
// indicator.ChipBin (defined in the indicator package) so the math
// layer stays DB-free. JSON shape matches the wire format the
// frontend 筹码图 consumes.
type ChipBinRow struct {
	Price float64 `json:"price"`
	Ratio float64 `json:"ratio"`
}

// ChipDistributionResult is the persisted result of one chip-
// distribution calculation (Phase G16.1).
//
// One row per (ts_code, as_of) — i.e. one snapshot per trading day,
// overwritten when the same-day cron re-runs the calculation. AsOf
// is the trade date of the most recent bar fed into the calculation
// (typically yesterday after the post-close cache job in G16.3).
//
// BinsJSON stores the full histogram as a JSON array of
// {price, ratio}; CurrentPrice / AvgCost / ProfitRatio / MinPrice /
// MaxPrice are duplicated as plain decimal columns for fast SQL
// filtering and dashboard queries without re-parsing JSON every row.
//
// Days and Bins are recorded so we can invalidate stale rows when
// the algorithm defaults change (e.g. days=120 → 250 in a future
// phase: rows with the old days value can be recomputed on demand).
type ChipDistributionResult struct {
	ID           uint64             `gorm:"column:id;primaryKey;autoIncrement"                       json:"id"`
	TSCode       string             `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_cdr_code_asof,priority:1" json:"ts_code"`
	AsOf         time.Time          `gorm:"column:as_of;type:date;not null;uniqueIndex:uk_cdr_code_asof,priority:2" json:"as_of"`
	Days         int                `gorm:"column:days;not null;default:120"                       json:"days"`
	Bins         int                `gorm:"column:bins;not null;default:80"                        json:"bins"`
	CurrentPrice decimal.NullDecimal `gorm:"column:current_price;type:decimal(12,4)"                json:"current_price,omitempty"`
	AvgCost      decimal.NullDecimal `gorm:"column:avg_cost;type:decimal(12,4)"                     json:"avg_cost,omitempty"`
	ProfitRatio  decimal.NullDecimal `gorm:"column:profit_ratio;type:decimal(6,4)"                   json:"profit_ratio,omitempty"`
	MinPrice     decimal.NullDecimal `gorm:"column:min_price;type:decimal(12,4)"                     json:"min_price,omitempty"`
	MaxPrice     decimal.NullDecimal `gorm:"column:max_price;type:decimal(12,4)"                     json:"max_price,omitempty"`
	BinsJSON     string             `gorm:"column:bins_json;type:json"                              json:"bins_json,omitempty"`
	CreatedAt    time.Time          `gorm:"column:created_at;autoCreateTime"                        json:"created_at"`
	UpdatedAt    time.Time          `gorm:"column:updated_at;autoUpdateTime"                        json:"updated_at"`
}

func (ChipDistributionResult) TableName() string { return "chip_distribution_results" }
