package model

import "time"

// MarketFactSource retains source-level provenance and lets readers inspect
// competing observations without deleting the alternatives.
type MarketFactSource struct {
	ID             uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	FactID         uint64    `gorm:"column:fact_id;not null;uniqueIndex:uk_fact_source_identity,priority:1;index:idx_fact_source_fact" json:"fact_id"`
	Source         string    `gorm:"column:source;size:32;not null;uniqueIndex:uk_fact_source_identity,priority:2" json:"source"`
	SourceRecordID string    `gorm:"column:source_record_id;size:128;not null;uniqueIndex:uk_fact_source_identity,priority:3" json:"source_record_id"`
	SourceURL      string    `gorm:"column:source_url;type:text" json:"source_url,omitempty"`
	FetchedAt      time.Time `gorm:"column:fetched_at;not null;index:idx_fact_source_fetched_at" json:"fetched_at"`
	ConflictGroup  string    `gorm:"column:conflict_group;size:128;index:idx_fact_source_conflict" json:"conflict_group,omitempty"`
	CreatedAt      time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time `gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

func (MarketFactSource) TableName() string { return "market_fact_sources" }
