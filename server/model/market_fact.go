package model

import "time"

// MarketFact is a normalized, provenance-aware observation used by the
// read-side research layer. It is intentionally a fact record, not a signal
// or an order instruction.
type MarketFact struct {
	ID             uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Domain         string    `gorm:"column:domain;size:32;not null;index:idx_fact_domain_subject" json:"domain"`
	SubjectType    string    `gorm:"column:subject_type;size:32;not null;uniqueIndex:uk_fact_observation,priority:1;index:idx_fact_domain_subject,priority:1" json:"subject_type"`
	SubjectID      string    `gorm:"column:subject_id;size:64;not null;uniqueIndex:uk_fact_observation,priority:2;index:idx_fact_domain_subject,priority:2;index:idx_fact_subject_metric,priority:1" json:"subject_id"`
	Metric         string    `gorm:"column:metric;size:128;not null;uniqueIndex:uk_fact_observation,priority:3;index:idx_fact_subject_metric,priority:2" json:"metric"`
	Value          string    `gorm:"column:value;type:text;not null" json:"value"`
	NumericValue   string    `gorm:"column:numeric_value;size:128" json:"numeric_value,omitempty"`
	Unit           string    `gorm:"column:unit;size:32" json:"unit,omitempty"`
	ObservedAt     time.Time `gorm:"column:observed_at;not null;uniqueIndex:uk_fact_observation,priority:4;index:idx_fact_subject_metric,priority:3" json:"observed_at"`
	AsOf           time.Time `gorm:"column:as_of;index:idx_fact_as_of" json:"as_of,omitempty"`
	Source         string    `gorm:"column:source;size:32;not null;uniqueIndex:uk_fact_observation,priority:5;index:idx_fact_source_record,priority:1" json:"source"`
	SourceRecordID string    `gorm:"column:source_record_id;size:128;index:idx_fact_source_record,priority:2" json:"source_record_id,omitempty"`
	SourceURL      string    `gorm:"column:source_url;type:text" json:"source_url,omitempty"`
	Freshness      string    `gorm:"column:freshness;size:32;not null;index:idx_fact_freshness" json:"freshness"`
	Confidence     float64   `gorm:"column:confidence;type:decimal(6,5)" json:"confidence,omitempty"`
	CreatedAt      time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time `gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

func (MarketFact) TableName() string { return "market_facts" }
