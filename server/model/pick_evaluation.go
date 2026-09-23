package model

import "time"

// PickEvaluation is one realized paper result for an AI pick and horizon.
// The unique (pick_id, horizon) key makes backfills safe to repeat.
type PickEvaluation struct {
	ID              uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	PickID          uint64    `gorm:"column:pick_id;not null;uniqueIndex:uk_pick_eval_pick_horizon,priority:1;index" json:"pick_id"`
	TSCode          string    `gorm:"column:ts_code;size:16;not null;index" json:"ts_code"`
	Horizon         int       `gorm:"column:horizon;not null;uniqueIndex:uk_pick_eval_pick_horizon,priority:2" json:"horizon"`
	EntryDate       time.Time `gorm:"column:entry_date;type:date;not null" json:"entry_date"`
	EvalDate        time.Time `gorm:"column:eval_date;type:date;not null" json:"eval_date"`
	EntryClose      float64   `gorm:"column:entry_close;not null" json:"entry_close"`
	EvalClose       float64   `gorm:"column:eval_close;not null" json:"eval_close"`
	BenchmarkReturn float64   `gorm:"column:benchmark_return;not null" json:"benchmark_return"`
	ActualReturn    float64   `gorm:"column:actual_return;not null" json:"actual_return"`
	ExcessReturn    float64   `gorm:"column:excess_return;not null" json:"excess_return"`
	EvaluatedAt     time.Time `gorm:"column:evaluated_at;not null" json:"evaluated_at"`
}

func (PickEvaluation) TableName() string { return "pick_evaluation" }
