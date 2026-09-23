package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// All forecast-domain tables share float (32-bit) for probabilities
// and predicted returns since precision isn't critical there.

// Prediction mirrors `prediction` (15 columns).
//
// One row per (model_name, ts_code, predict_date, horizon) tuple.
// `target_date` is the date being predicted; `direction` is a smallint
// (-1 down, 0 flat, +1 up). `is_actual_filled` flips to 1 once the
// backtest has compared prediction against the realized return.
type Prediction struct {
	ID              int       `gorm:"column:id;primaryKey;autoIncrement"                                                       json:"id"`
	TSCode          string    `gorm:"column:ts_code;size:16;not null;index:idx_pred_code_predict,priority:1"                  json:"ts_code"`
	ModelName       string    `gorm:"column:model_name;size:64;not null;index:idx_pred_model_date,priority:1"                 json:"model_name"`
	PredictDate     time.Time `gorm:"column:predict_date;type:date;not null;index:idx_pred_code_predict,priority:2;index:idx_pred_model_date,priority:2" json:"predict_date"`
	TargetDate      time.Time `gorm:"column:target_date;type:date;not null"                                                   json:"target_date"`
	Horizon         int16     `gorm:"column:horizon;not null"                                                                 json:"horizon"`
	Direction       int16     `gorm:"column:direction;not null"                                                               json:"direction"`
	ProbUp          *float32  `gorm:"column:prob_up"                                                                          json:"prob_up,omitempty"`
	ProbDown        *float32  `gorm:"column:prob_down"                                                                        json:"prob_down,omitempty"`
	PredictedReturn *float32  `gorm:"column:predicted_return"                                                                 json:"predicted_return,omitempty"`
	Confidence      *float32  `gorm:"column:confidence"                                                                       json:"confidence,omitempty"`
	Features        []byte    `gorm:"column:features;type:json;serializer:json"                                               json:"features,omitempty"`
	IsActualFilled  int       `gorm:"column:is_actual_filled;not null;default:0"                                              json:"is_actual_filled"`
	ActualReturn    *float32  `gorm:"column:actual_return"                                                                    json:"actual_return,omitempty"`
	CreatedAt       time.Time `gorm:"column:created_at;autoCreateTime"                                                        json:"created_at"`
}

func (Prediction) TableName() string { return "prediction" }

// ModelTraining mirrors `model_training` (11 columns).
//
// One row per (model_name, version) — a single training run with its
// metrics, hyperparameters, and artifact path. `status` is one of
// "running" / "success" / "failed" (free-form string in schema).
type ModelTraining struct {
	ID           int64      `gorm:"column:id;primaryKey;autoIncrement"                                                  json:"id"`
	ModelName    string     `gorm:"column:model_name;size:64;not null;index:idx_mt_model,priority:1"                    json:"model_name"`
	Version      string     `gorm:"column:version;size:32;not null;index:idx_mt_model,priority:2"                       json:"version"`
	TrainStart   *time.Time `gorm:"column:train_start;type:date"                                                         json:"train_start,omitempty"`
	TrainEnd     *time.Time `gorm:"column:train_end;type:date"                                                           json:"train_end,omitempty"`
	Metrics      []byte     `gorm:"column:metrics;type:json;serializer:json"                                            json:"metrics,omitempty"`
	Params       []byte     `gorm:"column:params;type:json;serializer:json"                                             json:"params,omitempty"`
	ArtifactPath *string    `gorm:"column:artifact_path;size:255"                                                       json:"artifact_path,omitempty"`
	Status       string     `gorm:"column:status;size:16;not null"                                                       json:"status"`
	StartedAt    time.Time  `gorm:"column:started_at;not null"                                                           json:"started_at"`
	FinishedAt   *time.Time `gorm:"column:finished_at"                                                                   json:"finished_at,omitempty"`
}

func (ModelTraining) TableName() string { return "model_training" }

// IndustrySnapshot mirrors `industry_snapshot` and stores the daily,
// auditable industry-strength input used by the screening funnel.
//
// Periodic snapshot of sector-level aggregates: valuation (pe_avg /
// pb_avg), momentum (change_pct_{1,5,20}d), capital flow (net_inflow)
// and a small basket of top_stocks (json). Composite unique on
// (industry_code, snapshot_date).
type IndustrySnapshot struct {
	ID            int64     `gorm:"column:id;primaryKey;autoIncrement"                                                   json:"id"`
	IndustryCode  string    `gorm:"column:industry_code;size:32;not null;uniqueIndex:uk_is_code_date,priority:1"          json:"industry_code"`
	SnapshotDate  time.Time `gorm:"column:snapshot_date;type:date;not null;uniqueIndex:uk_is_code_date,priority:2"       json:"snapshot_date"`
	PEAvg         *float32  `gorm:"column:pe_avg"                                                                        json:"pe_avg,omitempty"`
	PBAvg         *float32  `gorm:"column:pb_avg"                                                                        json:"pb_avg,omitempty"`
	ChangePct1D   *float32  `gorm:"column:change_pct_1d"                                                                 json:"change_pct_1d,omitempty"`
	ChangePct5D   *float32  `gorm:"column:change_pct_5d"                                                                 json:"change_pct_5d,omitempty"`
	ChangePct20D  *float32  `gorm:"column:change_pct_20d"                                                                json:"change_pct_20d,omitempty"`
	NetInflow     *float32  `gorm:"column:net_inflow"                                                                    json:"net_inflow,omitempty"`
	TopStocks     []byte    `gorm:"column:top_stocks;type:json;serializer:json"                                          json:"top_stocks,omitempty"`
	ThemeHeat     *float32  `gorm:"column:theme_heat"                                                                    json:"theme_heat,omitempty"`
	Sentiment     *float32  `gorm:"column:sentiment"                                                                    json:"sentiment,omitempty"`
	Prosperity    *float32  `gorm:"column:prosperity"                                                                   json:"prosperity,omitempty"`
	Crowding      *float32  `gorm:"column:crowding"                                                                     json:"crowding,omitempty"`
	StrengthScore float32   `gorm:"column:strength_score;not null;default:0"                                             json:"strength_score"`
	Warnings      []byte    `gorm:"column:warnings;type:json;serializer:json"                                           json:"warnings,omitempty"`
	Extra         []byte    `gorm:"column:extra;type:json;serializer:json"                                              json:"extra,omitempty"`
}

func (IndustrySnapshot) TableName() string { return "industry_snapshot" }

// decimal import kept here for symmetry with other model files; not
// used directly in this file since forecast tables use float.
var _ = decimal.NewFromInt
