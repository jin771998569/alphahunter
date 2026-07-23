package model

import (
	"time"
)

// News is one news / 公告 article for a stock (Phase G21.0).
//
// Schema design notes:
//
//   - natural key for dedup: (ts_code, source, title). Same stock +
//     same source + same headline is almost certainly the same
//     article re-fetched. Composite UNIQUE index enforces this so
//     the G21.2 sync job can re-fetch without producing duplicates.
//     Eastmoney sometimes reuses the same headline across articles
//     in a series (e.g. quarterly results "X 公布年报" then a
//     follow-up "X 解读年报"); if we hit that edge case the second
//     insert fails on the unique index — log a warn and skip. The
//     upsert path doesn't overwrite (pub_time / summary might
//     differ slightly across re-fetches; we want the first
//     canonical record).
//
//   - (ts_code, pub_time) composite index is the hot path: "give
//     me the latest news for this code" / "give me the news for
//     this code in the last 7 days" both scan this index.
//
//   - (pub_time) secondary index (single column, descending scan
//     direction) for the "today's news" / "all news in this window"
//     query used by the G21.3 dashboard.
//
//   - Sentiment is one of "positive" / "negative" / "neutral" —
//     computed by the G10.6 word-list scorer before persist. A
//     G21.x follow-up can swap to an LLM-based sentiment or an
//     ML model; the column is text for forward compat.
//
//   - Category is a free-text tag (e.g. "公司公告" / "行业新闻" /
//     "研报"). Eastmoney exposes it in some endpoints; we don't
//     enforce a taxonomy at the DB level so providers can extend
//     without a schema migration. Default empty.
type News struct {
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement"                            json:"id"`
	TSCode    string    `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_news_code_source_title,priority:1;index:idx_news_code_time,priority:1" json:"ts_code"`
	Title     string    `gorm:"column:title;size:512;not null;uniqueIndex:uk_news_code_source_title,priority:2" json:"title"`
	Summary   string    `gorm:"column:summary;type:text"                                       json:"summary,omitempty"`
	URL       string    `gorm:"column:url;type:text"                                          json:"url,omitempty"`
	Source    string    `gorm:"column:source;size:32;not null;uniqueIndex:uk_news_code_source_title,priority:3" json:"source"`
	Sentiment string    `gorm:"column:sentiment;size:16;not null;default:'neutral'"            json:"sentiment"`
	Category  string    `gorm:"column:category;size:32;not null;default:''"                   json:"category,omitempty"`
	PubTime   time.Time `gorm:"column:pub_time;not null;index:idx_news_code_time,priority:2;index:idx_news_pub_time" json:"pub_time"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"                              json:"created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"                              json:"updated_at"`
}

func (News) TableName() string { return "news" }

// Well-known sentiment values. The service layer validates news
// against this set; unknown values are still stored (forward
// compat) but logged so callers can spot drift.
const (
	NewsSentimentPositive = "positive"
	NewsSentimentNegative = "negative"
	NewsSentimentNeutral  = "neutral"
)
