// Package news defines the news-source abstraction for alphahunter.
//
// A News is one article (title + url + ts + source). A Provider fetches
// News for one or more stocks. Coverage in G10.6:
//
//	eastmoney   — real HTTP, hits eastmoney's stock-search API;
//	              returns whatever the upstream exposes (often
//	              5-30 articles / stock / recent 7d). Empty slice is
//	              a valid response, not an error.
//	mock        — deterministic canned news for tests + dev.
//
// Higher layers (service/) depend on the Manager, never on a concrete
// provider. The Manager also aggregates + scores sentiment before
// handing off to AnalysisService.
package news

import (
	"context"
	"time"
)

// News is one article.
type News struct {
	Title    string    `json:"title"`
	URL      string    `json:"url,omitempty"`
	Source   string    `json:"source,omitempty"` // "eastmoney" / "sina" / "mock"
	PubTime  time.Time `json:"pub_time"`
	Summary  string    `json:"summary,omitempty"`
	Sentiment string   `json:"sentiment,omitempty"` // "positive" / "negative" / "neutral"
}

// Provider is the contract every news source must satisfy.
type Provider interface {
	Name() string
	HealthCheck(ctx context.Context) error
	Fetch(ctx context.Context, tsCode string, since time.Time, limit int) ([]News, error)
}