package model

import "time"

type KnowledgeChunk struct {
	ID          uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	DocumentID  uint64    `gorm:"column:document_id;not null;index:idx_kchunk_document_order;uniqueIndex:uk_kchunk_document_order,priority:1" json:"document_id"`
	ChunkIndex  int       `gorm:"column:chunk_index;not null;uniqueIndex:uk_kchunk_document_order,priority:2" json:"chunk_index"`
	Heading     string    `gorm:"column:heading;size:512" json:"heading,omitempty"`
	Content     string    `gorm:"column:content;type:text;not null" json:"content"`
	StartOffset int       `gorm:"column:start_offset;not null" json:"start_offset"`
	EndOffset   int       `gorm:"column:end_offset;not null" json:"end_offset"`
	ContentHash string    `gorm:"column:content_hash;size:64;not null" json:"content_hash"`
	Locator     string    `gorm:"column:locator;size:128;not null" json:"locator"`
	TokenCount  int       `gorm:"column:token_count;not null" json:"token_count"`
	CreatedAt   time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
}

func (KnowledgeChunk) TableName() string { return "knowledge_chunks" }
