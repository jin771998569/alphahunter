package model

import "time"

// ScreenRun is one deterministic stock-screening execution for a date and
// profile. The row is the audit header for all ScreenResult rows.
type ScreenRun struct {
	ID                uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	RunDate           time.Time `gorm:"column:run_date;type:date;not null;uniqueIndex:uk_screen_run_date_profile,priority:1" json:"run_date"`
	Profile           string    `gorm:"column:profile;size:32;not null;uniqueIndex:uk_screen_run_date_profile,priority:2" json:"profile"`
	UniverseCount     int       `gorm:"column:universe_count;not null;default:0" json:"universe_count"`
	FilterPassedCount int       `gorm:"column:filter_passed_count;not null;default:0" json:"filter_passed_count"`
	TopIndustries     []byte    `gorm:"column:top_industries;type:json;serializer:json" json:"top_industries,omitempty"`
	Status            string    `gorm:"column:status;size:16;not null;index" json:"status"`
	Warnings          []byte    `gorm:"column:warnings;type:json;serializer:json" json:"warnings,omitempty"`
	Error             string    `gorm:"column:error;type:text" json:"error,omitempty"`
	CreatedAt         time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt         time.Time `gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

func (ScreenRun) TableName() string { return "screen_run" }

// ScreenResult is a ranked candidate emitted by a ScreenRun. FactorScores
// retains the evidence used to produce CompositeScore for later audit.
type ScreenResult struct {
	ID             uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	RunID          uint64    `gorm:"column:run_id;not null;index:idx_screen_result_run" json:"run_id"`
	RunDate        time.Time `gorm:"column:run_date;type:date;not null;index:idx_screen_result_date_rank,priority:1" json:"run_date"`
	TSCode         string    `gorm:"column:ts_code;size:16;not null;index" json:"ts_code"`
	IndustryCode   string    `gorm:"column:industry_code;size:32;not null;index" json:"industry_code"`
	FactorScores   []byte    `gorm:"column:factor_scores;type:json;serializer:json" json:"factor_scores,omitempty"`
	CompositeScore float64   `gorm:"column:composite_score;not null;index" json:"composite_score"`
	RankInRun      int       `gorm:"column:rank_in_run;not null;index:idx_screen_result_date_rank,priority:2" json:"rank_in_run"`
	EnteredAI      int       `gorm:"column:entered_ai;not null;default:0" json:"entered_ai"`
	AIPickID       *uint64   `gorm:"column:ai_pick_id" json:"ai_pick_id,omitempty"`
	CreatedAt      time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time `gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

func (ScreenResult) TableName() string { return "screen_result" }
