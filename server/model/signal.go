package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// SignalPoint is one persisted technical signal / pattern event for a
// given stock on a given trading day (Phase G11.4).
//
// `source` distinguishes indicator-driven signals ("indicator") from
// chart patterns ("pattern"). `direction` is a denormalized
// bullish / bearish / neutral tag so the frontend / LLM don't have to
// know the type taxonomy to filter sentiment.
//
// Composite index on (ts_code, trade_date) so the "recent signals for
// this stock" query is a single index range scan. No FK on ts_code —
// the catalog table `stock` is maintained by G4.3 jobs and signal
// rows can outlive a delisting (history must be queryable).
type SignalPoint struct {
	ID         uint64                `gorm:"column:id;primaryKey;autoIncrement"                                json:"id"`
	TSCode     string                `gorm:"column:ts_code;size:16;not null;index:idx_sp_code_date,priority:1" json:"ts_code"`
	TradeDate  time.Time             `gorm:"column:trade_date;type:date;not null;index:idx_sp_code_date,priority:2" json:"trade_date"`
	Source     string                `gorm:"column:source;size:16;not null"                                       json:"source"`     // "indicator" | "pattern"
	SignalType string                `gorm:"column:signal_type;size:64;not null"                                  json:"signal_type"` // indicator.Signal* / indicator.Pattern*
	Direction  string                `gorm:"column:direction;size:16;not null"                                    json:"direction"`  // "bullish" | "bearish" | "neutral"
	Strength   decimal.NullDecimal   `gorm:"column:strength;type:decimal(4,2)"                                    json:"strength,omitempty"`
	Confidence decimal.NullDecimal   `gorm:"column:confidence;type:decimal(4,2)"                                  json:"confidence,omitempty"`
	Note       string                `gorm:"column:note;size:255"                                                 json:"note,omitempty"`
	CreatedAt  time.Time             `gorm:"column:created_at;autoCreateTime"                                    json:"created_at"`
}

func (SignalPoint) TableName() string { return "signal_points" }

// TechAnalysisResult is the persisted daily snapshot of a full
// technical analysis run (Phase G11.4). One row per (ts_code, trade_date);
// re-running the same day overwrites via ON DUPLICATE KEY UPDATE so
// idempotent refreshes are safe.
//
// composite_score is the G11.2 weighted score across the trailing
// 5-bar signal window, in [-100, +100]. recommendation is the
// service's buy / hold / sell call derived from score + pattern mix.
// indicator_payload is a JSON blob holding the trailing indicator
// series so the frontend can re-render charts without re-querying
// kline + recomputing.
type TechAnalysisResult struct {
	ID               uint64          `gorm:"column:id;primaryKey;autoIncrement"                                 json:"id"`
	TSCode           string          `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_tar_code_date,priority:1" json:"ts_code"`
	TradeDate        time.Time       `gorm:"column:trade_date;type:date;not null;uniqueIndex:uk_tar_code_date,priority:2" json:"trade_date"`
	CompositeScore   decimal.NullDecimal `gorm:"column:composite_score;type:decimal(5,2)"                       json:"composite_score"`
	Recommendation   string          `gorm:"column:recommendation;size:16;not null"                             json:"recommendation"`
	SignalCount      int             `gorm:"column:signal_count;default:0"                                       json:"signal_count"`
	PatternCount     int             `gorm:"column:pattern_count;default:0"                                      json:"pattern_count"`
	LastClose        decimal.NullDecimal `gorm:"column:last_close;type:decimal(12,4)"                           json:"last_close,omitempty"`
	IndicatorPayload string          `gorm:"column:indicator_payload;type:json"                                  json:"indicator_payload,omitempty"`
	CreatedAt        time.Time       `gorm:"column:created_at;autoCreateTime"                                   json:"created_at"`
	UpdatedAt        time.Time       `gorm:"column:updated_at;autoUpdateTime"                                   json:"updated_at"`
}

func (TechAnalysisResult) TableName() string { return "tech_analysis_results" }

// Recommendation values for TechAnalysisResult. Kept as constants so
// callers don't typo them.
const (
	RecommendationBuy  = "buy"
	RecommendationHold = "hold"
	RecommendationSell = "sell"
)

// Signal source values for SignalPoint.
const (
	SignalSourceIndicator = "indicator"
	SignalSourcePattern   = "pattern"
)

// Signal direction values for SignalPoint.
const (
	DirectionBullish = "bullish"
	DirectionBearish = "bearish"
	DirectionNeutral = "neutral"
)