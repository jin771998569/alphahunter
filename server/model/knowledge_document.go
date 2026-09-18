package model

import "time"

const (
	KnowledgeDocumentStatusPending = "pending"
	KnowledgeDocumentStatusReady   = "ready"
	KnowledgeDocumentStatusFailed  = "failed"
)

type KnowledgeDocument struct {
	ID           uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	OwnerID      int64     `gorm:"column:owner_id;not null;index:idx_kdoc_owner_status,priority:1;uniqueIndex:uk_kdoc_owner_hash,priority:1" json:"owner_id"`
	Title        string    `gorm:"column:title;size:512;not null" json:"title"`
	SourceKind   string    `gorm:"column:source_kind;size:32;not null;index:idx_kdoc_owner_status,priority:2" json:"source_kind"`
	MediaType    string    `gorm:"column:media_type;size:128;not null" json:"media_type"`
	SourceURL    string    `gorm:"column:source_url;type:text" json:"source_url,omitempty"`
	ContentHash  string    `gorm:"column:content_hash;size:64;not null;uniqueIndex:uk_kdoc_owner_hash,priority:2" json:"content_hash"`
	RawContent   string    `gorm:"column:raw_content;type:longtext;not null" json:"-"`
	PublishedAt  time.Time `gorm:"column:published_at" json:"published_at"`
	IngestedAt   time.Time `gorm:"column:ingested_at;not null;index" json:"ingested_at"`
	Status       string    `gorm:"column:status;size:16;not null;index:idx_kdoc_owner_status,priority:3" json:"status"`
	ErrorMessage string    `gorm:"column:error_message;type:text" json:"error_message,omitempty"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

func (KnowledgeDocument) TableName() string { return "knowledge_documents" }
