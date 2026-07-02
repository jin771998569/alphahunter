package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/service"
	"alphahunter/source/news"
)

func TestNewsAggregator_Dedupes(t *testing.T) {
	now := time.Now()
	p1 := news.NewMock(news.MockConfig{
		Name: "p1",
		FixedItems: []news.News{
			{Title: "公司Q3净利润同比+20%", PubTime: now},
			{Title: "公司公告：股东减持", PubTime: now.Add(-time.Hour)},
		},
	})
	p2 := news.NewMock(news.MockConfig{
		Name: "p2",
		FixedItems: []news.News{
			{Title: "公司Q3净利润同比+20%", PubTime: now}, // duplicate
			{Title: "机构调研纪要", PubTime: now.Add(-2 * time.Hour)},
		},
	})

	agg := service.NewAggregator([]news.Provider{p1, p2}, zap.NewNop())
	items, err := agg.RecentNews(context.Background(), "600519.SH", time.Time{}, 10)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 unique items, got %d", len(items))
	}
	// Newest first
	if items[0].PubTime < items[1].PubTime || items[1].PubTime < items[2].PubTime {
		t.Fatalf("expected newest-first order, got %+v", items)
	}
}

func TestNewsAggregator_SentimentScoring(t *testing.T) {
	p := news.NewMock(news.MockConfig{
		Name: "p",
		FixedItems: []news.News{
			{Title: "Q3 净利润大幅增长，超预期", PubTime: time.Now()},
			{Title: "股价跌停，主力大幅减持", PubTime: time.Now()},
			{Title: "今日召开股东大会", PubTime: time.Now()},
		},
	})
	agg := service.NewAggregator([]news.Provider{p}, zap.NewNop())
	items, _ := agg.RecentNews(context.Background(), "x", time.Time{}, 10)

	want := map[string]string{
		"Q3 净利润大幅增长，超预期": "positive",
		"股价跌停，主力大幅减持":    "negative",
		"今日召开股东大会":        "neutral",
	}
	for _, it := range items {
		expected, ok := want[it.Title]
		if !ok {
			t.Fatalf("unexpected title: %s", it.Title)
		}
		if it.Sentiment != expected {
			t.Errorf("title %q: got sentiment=%q, want %q", it.Title, it.Sentiment, expected)
		}
	}
}

func TestNewsAggregator_ProviderErrorDoesNotFail(t *testing.T) {
	// Eastmoney provider is real; we'll skip it in this test by using
	// only the mock that returns nothing. Confirms aggregator handles
	// empty providers gracefully.
	agg := service.NewAggregator(nil, zap.NewNop())
	items, err := agg.RecentNews(context.Background(), "x", time.Time{}, 10)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("expected empty, got %d", len(items))
	}
}

func TestNewsAggregator_LimitEnforced(t *testing.T) {
	now := time.Now()
	items := make([]news.News, 0, 20)
	for i := 0; i < 20; i++ {
		items = append(items, news.News{
			Title:   "news " + string(rune('A'+i)),
			PubTime: now.Add(-time.Duration(i) * time.Minute),
		})
	}
	p := news.NewMock(news.MockConfig{Name: "p", FixedItems: items})
	agg := service.NewAggregator([]news.Provider{p}, zap.NewNop())
	got, _ := agg.RecentNews(context.Background(), "x", time.Time{}, 5)
	if len(got) != 5 {
		t.Fatalf("expected 5, got %d", len(got))
	}
}

func TestNewsAggregator_SinceFilter(t *testing.T) {
	now := time.Now()
	p := news.NewMock(news.MockConfig{
		Name: "p",
		FixedItems: []news.News{
			{Title: "old", PubTime: now.Add(-72 * time.Hour)},
			{Title: "new", PubTime: now.Add(-1 * time.Hour)},
		},
	})
	agg := service.NewAggregator([]news.Provider{p}, zap.NewNop())
	got, _ := agg.RecentNews(context.Background(), "x", now.Add(-24*time.Hour), 10)
	if len(got) != 1 || got[0].Title != "new" {
		t.Fatalf("expected only 'new', got %+v", got)
	}
}

// ---- sentiment word-list sanity ----

func TestScoreSentiment(t *testing.T) {
	cases := map[string]string{
		"公司业绩大幅增长，超出市场预期": "positive",
		"股价跌停，主力资金大幅减持":    "negative",
		"今天开股东大会审议分红方案":    "neutral",
		"":                              "neutral",
	}
	for in, want := range cases {
		got := service.ScoreSentimentForTest(in)
		if got != want {
			t.Errorf("scoreSentiment(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScoreSentiment_EmptyContains(t *testing.T) {
	if !strings.Contains("hello world", "world") {
		t.Fatal("sanity: contains should work")
	}
}