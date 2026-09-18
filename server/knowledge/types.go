package knowledge

import (
	"context"
	"time"
)

const (
	SourceKindPersonal = "personal"

	DocumentStatusPending = "pending"
	DocumentStatusReady   = "ready"
	DocumentStatusFailed  = "failed"
)

type SearchQuery struct {
	OwnerID int64
	Text    string
	Limit   int
	AsOf    time.Time
}

type Evidence struct {
	DocumentID   uint64    `json:"document_id"`
	ChunkID      uint64    `json:"chunk_id"`
	OwnerID      int64     `json:"owner_id"`
	Title        string    `json:"title"`
	SourceKind   string    `json:"source_kind"`
	SourceURL    string    `json:"source_url,omitempty"`
	Content      string    `json:"content"`
	Locator      string    `json:"locator"`
	PublishedAt  time.Time `json:"published_at"`
	IngestedAt   time.Time `json:"ingested_at"`
	Score        float64   `json:"score"`
	EvidenceType string    `json:"evidence_type,omitempty"`
	AsOf         time.Time `json:"as_of,omitempty"`
	Freshness    string    `json:"freshness,omitempty"`
	Confidence   float64   `json:"confidence,omitempty"`
}

type Searcher interface {
	Search(context.Context, SearchQuery) ([]Evidence, error)
}
