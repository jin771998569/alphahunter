// Package service — news aggregator.
//
// Aggregator implements service.NewsProvider by walking its registered
// providers (typically: eastmoney + future sina / etc.), deduplicating
// on (Title + PubTime), scoring sentiment with a small word-list, and
// returning the top-N newest items.
//
// Sentiment scoring is intentionally crude (Phase G10.6 MVP):
//
//	positive_score = count(positive words in title+summary)
//	negative_score = count(negative words in title+summary)
//
//	score > 0 → "positive"
//	score < 0 → "negative"
//	score == 0 → "neutral"
//
// Future: switch to a small LLM call, or to the news-specific ML model
// the reference project uses. For now the word-list runs in <1ms per
// headline and is debuggable.
package service

import (
	"context"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"

	"alphahunter/service/prompt"
	"alphahunter/source/news"
)

// NewAggregator builds the aggregator. providers may be empty (returns
// empty results, not error).
func NewAggregator(providers []news.Provider, log *zap.Logger) *NewsAggregator {
	if log == nil {
		log = zap.NewNop()
	}
	names := make([]string, 0, len(providers))
	for _, p := range providers {
		names = append(names, p.Name())
	}
	log.Info("news aggregator wired", zap.Strings("providers", names))
	return &NewsAggregator{providers: providers, log: log}
}

// NewsAggregator collects + scores news.
type NewsAggregator struct {
	providers []news.Provider
	log       *zap.Logger
}

// RecentNews fetches news for tsCode, dedupes, scores, sorts newest-first,
// and returns up to limit. On any provider error, logs and continues
// (best-effort across sources).
func (a *NewsAggregator) RecentNews(ctx context.Context, tsCode string, since time.Time, limit int) ([]prompt.NewsItem, error) {
	if limit <= 0 {
		limit = 10
	}
	seen := make(map[string]struct{})
	all := make([]prompt.NewsItem, 0)
	for _, p := range a.providers {
		items, err := p.Fetch(ctx, tsCode, since, limit*2)
		if err != nil {
			a.log.Warn("news provider fetch failed; continuing",
				zap.String("provider", p.Name()),
				zap.Error(err),
			)
			continue
		}
		for _, n := range items {
			dedupKey := strings.ToLower(strings.TrimSpace(n.Title)) + "|" + n.PubTime.UTC().Format(time.RFC3339)
			if _, dup := seen[dedupKey]; dup {
				continue
			}
			seen[dedupKey] = struct{}{}
			all = append(all, prompt.NewsItem{
				Title:     n.Title,
				URL:       n.URL,
				Source:    n.Source,
				PubTime:   n.PubTime.Format(time.RFC3339),
				Sentiment: scoreSentiment(n.Title + " " + n.Summary),
			})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].PubTime > all[j].PubTime
	})
	if len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

// ---- sentiment word list (MVP) ----

// positiveWords / negativeWords are short Chinese stems used for crude
// scoring. Conservative on purpose — false positives mislead the LLM
// downstream.
//
// Extend as we see new patterns. Keep lowercase (Chinese characters
// are case-invariant) and avoid punctuation.
var positiveWords = []string{
	"增长", "上涨", "突破", "盈利", "超预期", "利好", "提升",
	"新高", "扩张", "中标", "签约", "订单", "回购", "增持",
	"扭亏", "改善", "增长", "复苏", "受益", "提振",
}

var negativeWords = []string{
	"下跌", "亏损", "下滑", "下调", "利空", "减持", "减仓",
	"跌停", "新低", "违规", "处罚", "诉讼", "退市", "风险",
	"暴跌", "降幅", "亏损", "受阻", "下挫", "压力", "承压",
}

func scoreSentiment(text string) string {
	if strings.TrimSpace(text) == "" {
		return "neutral"
	}
	pos, neg := 0, 0
	for _, w := range positiveWords {
		if strings.Contains(text, w) {
			pos++
		}
	}
	for _, w := range negativeWords {
		if strings.Contains(text, w) {
			neg++
		}
	}
	switch {
	case pos > neg:
		return "positive"
	case neg > pos:
		return "negative"
	default:
		return "neutral"
	}
}

// ScoreSentiment exposes the G10.6 word-list scorer for
// reuse by the G21.2 news_sync job (and any future
// caller that needs sentiment without going through the
// full aggregator flow). Same signature as the internal
// scoreSentiment; the public name avoids the awkward
// "ForTest" suffix for production callers.
//
// The old ScoreSentimentForTest alias is kept for
// backward compatibility with the existing test file
// (news_aggregator_test.go) — no behavior change.
func ScoreSentiment(text string) string { return scoreSentiment(text) }

// ScoreSentimentForTest is a backward-compat alias for
// ScoreSentiment. The original name suggested the
// function was test-only, but the G21.2 job calls it
// in production now.
func ScoreSentimentForTest(text string) string { return ScoreSentiment(text) }

// Providers returns the underlying provider list. Used by the
// G21.2 news_sync job which needs raw news.News items (not
// the scored prompt.NewsItem shape) to persist via the G21.0
// NewsService. Aggregator's RecentNews() returns the prompt
// shape (PubTime as RFC3339 string, no Summary field) which
// is the wrong shape for persistence — the G21.2 job fetches
// directly from the providers and scores + persists in one
// pass.
func (a *NewsAggregator) Providers() []news.Provider {
	out := make([]news.Provider, len(a.providers))
	copy(out, a.providers)
	return out
}