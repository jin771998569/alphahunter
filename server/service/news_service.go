package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/model"
	"alphahunter/source/news"
)

// NewsService is the persistence layer for the news table
// (Phase G21.0). It bridges the source/news.Provider
// abstractions (which return on-demand, ephemeral news items)
// and the G21.1 REST API + G21.3 frontend (which need a
// persistent history of news for each stock).
//
// The service does NOT depend on the news.NewsAggregator
// (which is the prompt-context aggregator for AnalysisService).
// The two services are siblings: NewsService is the
// "row in a table" service; NewsAggregator is the
// "scored item for an LLM prompt" service. They share the
// same Provider implementations but produce different
// output shapes.
//
// Why a separate service: the existing G10.6 news flow
// is fetch-on-demand — NewsAggregator fetches from each
// provider, dedupes, scores, and returns to the caller
// in-memory. The G21 dashboard needs historical news
// across days, not just "the latest 10 fetched right now".
// Persisting into MySQL gives us indexed queries like
// "news for this code in the last 7 days" + "all news
// published today across the watchlist".
type NewsService struct {
	db  *gorm.DB
	log *zap.Logger
}

// NewNewsService wires the service. log may be nil.
func NewNewsService(db *gorm.DB, log *zap.Logger) *NewsService {
	if log == nil {
		log = zap.NewNop()
	}
	return &NewsService{db: db, log: log}
}

// NewsItemInput is what the G21.2 sync job hands the service
// after fetching + scoring. The provider returns
// source/news.News; the sync layer maps to NewsItemInput
// after sentiment-scoring (via the existing G10.6 word
// list — same scorer used by NewsAggregator).
type NewsItemInput struct {
	TSCode    string
	Title     string
	Summary   string
	URL       string
	Source    string
	Sentiment string
	Category  string
	PubTime   time.Time
}

// UpsertBatch inserts a batch of news items. ON CONFLICT
// DO NOTHING preserves the first-canonical record on
// re-fetch (re-fetches of the same article keep the
// original PubTime / Summary / URL — subsequent fetches
// are no-ops). Empty input is a no-op.
func (s *NewsService) UpsertBatch(ctx context.Context, items []model.News) error {
	if len(items) == 0 {
		return nil
	}
	// Defensive normalization — empty source / title would
	// fail the unique index with NULL semantics on MySQL
	// and crash on SQLite. Filter the slice in-place to
	// drop empty-title rows (these are upstream bugs that
	// we shouldn't propagate to the DB) and fill in
	// default values for empty source / sentiment.
	cleaned := make([]model.News, 0, len(items))
	for i := range items {
		if items[i].Title == "" {
			s.log.Warn("NewsService.UpsertBatch: empty title, dropping row",
				zap.String("ts_code", items[i].TSCode),
				zap.String("source", items[i].Source),
			)
			continue
		}
		if items[i].Source == "" {
			items[i].Source = "unknown"
		}
		if items[i].Sentiment == "" {
			items[i].Sentiment = model.NewsSentimentNeutral
		}
		cleaned = append(cleaned, items[i])
	}
	if len(cleaned) == 0 {
		return nil
	}
	// ON CONFLICT DO NOTHING on the natural key
	// (ts_code, source, title). Re-fetches of the same
	// article are no-ops. We don't update pub_time /
	// summary / url on conflict because the first write
	// is canonical — a second fetch with slightly
	// different metadata is a re-publish, not a true
	// update, and we don't want history churn.
	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&cleaned).Error; err != nil {
		return Wrap(fmt.Sprintf("NewsService.UpsertBatch: %d rows: %v", len(cleaned), err), ErrInternal)
	}
	s.log.Debug("news batch upserted",
		zap.Int("rows", len(cleaned)),
		zap.Int("dropped", len(items)-len(cleaned)),
	)
	return nil
}

// GetByCode returns news for tsCode in the last `days` days,
// newest first. days is clamped to [1, 365] (same as
// G17.4 / G18.2 mirror).
//
// Uses a date-string range query (`pub_time >= YYYY-MM-DD
// AND pub_time < +1d`) to dodge the DSN loc=Local vs UTC
// mismatch that bit G19.1 (DATE column round-trip adds a
// +08:00 suffix on read; direct time.Time equality misses).
// The pub_time column is type:datetime here (not type:date
// like ai_pick.pick_date), so we can't use the
// YYYY-MM-DD-only equality trick — need a real range.
// Both MySQL and SQLite handle `datetime >= 'YYYY-MM-DD'`
// correctly: MySQL converts the literal to a datetime for
// compare, SQLite does lexicographic prefix compare.
func (s *NewsService) GetByCode(ctx context.Context, tsCode string, days int) ([]model.News, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if days < 1 {
		days = 1
	} else if days > 365 {
		days = 365
	}
	cutoff := time.Now().AddDate(0, 0, -days).Format("2006-01-02")
	var rows []model.News
	if err := s.db.WithContext(ctx).
		Where("ts_code = ? AND pub_time >= ?", tsCode, cutoff).
		Order("pub_time desc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("NewsService.GetByCode: %v", err), ErrInternal)
	}
	return rows, nil
}

// GetByDate returns news published in the `days`-day window ENDING
// on asOf (inclusive), newest first. days=1 → 单日行为（等同旧的
// "当天"语义）。Used by the G21.3 NewsView dashboard; G24.9 起
// 前端默认拉 7 天窗口。
//
// Like GetByCode, uses a date-string range query for
// MySQL + SQLite compatibility (see GetByCode for the
// full rationale). The asOf → startOfDay normalization
// matches the G19.1 AIPickService pattern: callers can
// pass a wall-clock asOf and the service strips the
// time-of-day for the date-range compare.
func (s *NewsService) GetByDate(ctx context.Context, asOf time.Time, days int) ([]model.News, error) {
	if asOf.IsZero() {
		return nil, ErrBadRequest
	}
	if days < 1 {
		days = 1
	}
	if days > 30 {
		days = 30
	}
	// 窗口 = [asOf-(days-1), asOf+1)，字符串比较规避时区参与
	startOfDay := asOf.AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	endOfDay := asOf.AddDate(0, 0, 1).Format("2006-01-02")
	var rows []model.News
	if err := s.db.WithContext(ctx).
		Where("pub_time >= ? AND pub_time < ?", startOfDay, endOfDay).
		Order("pub_time desc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("NewsService.GetByDate: %v", err), ErrInternal)
	}
	return rows, nil
}

// GetLatestByCode returns the most recent N news items for
// tsCode, used by the G21.3 StockDetail news tab. limit is
// clamped to [1, 50].
func (s *NewsService) GetLatestByCode(ctx context.Context, tsCode string, limit int) ([]model.News, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if limit < 1 {
		limit = 1
	} else if limit > 50 {
		limit = 50
	}
	var rows []model.News
	if err := s.db.WithContext(ctx).
		Where("ts_code = ?", tsCode).
		Order("pub_time desc").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("NewsService.GetLatestByCode: %v", err), ErrInternal)
	}
	return rows, nil
}

// FromProviderItem maps a source/news.News item + scored
// sentiment to a model.News row. Used by the G21.2 sync
// job. Caller is responsible for sentiment scoring (the
// service stays a dumb persistence layer; the G10.6
// word-list scorer lives in service/news_aggregator.go
// and the G21.2 sync job imports it).
func FromProviderItem(tsCode string, n news.News, sentiment string, category string) model.News {
	if strings.TrimSpace(sentiment) == "" {
		sentiment = model.NewsSentimentNeutral
	}
	return model.News{
		TSCode:    tsCode,
		Title:     n.Title,
		Summary:   n.Summary,
		URL:       n.URL,
		Source:    n.Source,
		Sentiment: sentiment,
		Category:  category,
		PubTime:   n.PubTime,
	}
}
