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
	DocumentID  uint64
	ChunkID     uint64
	OwnerID     int64
	Title       string
	SourceKind  string
	SourceURL   string
	Content     string
	Locator     string
	PublishedAt time.Time
	IngestedAt  time.Time
	Score       float64
}

type Searcher interface {
	Search(context.Context, SearchQuery) ([]Evidence, error)
}
