package service

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/facts"
	"alphahunter/model"
)

func adapterDecimal(value string) decimal.NullDecimal {
	return decimal.NewNullDecimal(decimal.RequireFromString(value))
}

func TestMarketFactAdapter_QuoteFacts(t *testing.T) {
	at := time.Date(2026, 9, 18, 9, 30, 0, 0, time.UTC)
	rows := QuoteFacts(model.QuoteRealtime{
		ID:           7,
		TSCode:       "600519.SH",
		SnapshotTime: at,
		Price:        adapterDecimal("123.45"),
		Amount:       adapterDecimal("987654.3210"),
	})
	if len(rows) != 2 {
		t.Fatalf("quote facts len = %d, want 2", len(rows))
	}
	if rows[0].Metric != "price" || rows[0].Value != "123.45" || rows[0].ObservedAt != at {
		t.Fatalf("unexpected price fact: %+v", rows[0])
	}
	if rows[0].Source != facts.SourceQuote || rows[0].Freshness != facts.FreshnessRealtime || rows[0].SourceRecordID != "7" {
		t.Fatalf("quote provenance missing: %+v", rows[0])
	}
	if rows[1].Metric != "amount" || rows[1].Value != "987654.321" {
		t.Fatalf("unexpected amount fact: %+v", rows[1])
	}
}

func TestMarketFactAdapter_KlineFacts(t *testing.T) {
	tradeDate := time.Date(2026, 9, 17, 0, 0, 0, 0, time.UTC)
	rows := KlineFacts(model.KlineDaily{
		ID:        8,
		TSCode:    "000001.SZ",
		TradeDate: tradeDate,
		Close:     adapterDecimal("10.5000"),
		ChangePct: adapterDecimal("1.2500"),
	})
	if len(rows) != 2 {
		t.Fatalf("kline facts len = %d, want 2", len(rows))
	}
	if rows[0].Metric != "close" || rows[0].Value != "10.5" || rows[0].Freshness != facts.FreshnessDaily {
		t.Fatalf("unexpected close fact: %+v", rows[0])
	}
	if rows[1].Metric != "change_pct" || rows[1].Unit != "percent" || rows[1].Value != "1.25" {
		t.Fatalf("unexpected change fact: %+v", rows[1])
	}
}

func TestMarketFactAdapter_FinancialFactsUseAnnounceDateAsOf(t *testing.T) {
	reportDate := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	announceDate := time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC)
	rows := FinancialIncomeFacts(model.FinancialIncome{
		ID:           9,
		TSCode:       "600519.SH",
		ReportDate:   reportDate,
		AnnounceDate: &announceDate,
		NetProfit:    adapterDecimal("100.00"),
		EPS:          adapterDecimal("2.5000"),
	})
	if len(rows) != 2 {
		t.Fatalf("financial facts len = %d, want 2", len(rows))
	}
	if !rows[0].ObservedAt.Equal(reportDate) || !rows[0].AsOf.Equal(announceDate) {
		t.Fatalf("report/announce semantics lost: %+v", rows[0])
	}
	if rows[0].Metric != "net_profit" || rows[0].Source != facts.SourceFinancial || rows[0].Freshness != facts.FreshnessDaily {
		t.Fatalf("unexpected financial fact: %+v", rows[0])
	}
	if rows[1].Metric != "eps" || rows[1].Value != "2.5" {
		t.Fatalf("unexpected EPS fact: %+v", rows[1])
	}
}

func TestMarketFactAdapter_NewsFacts(t *testing.T) {
	pubTime := time.Date(2026, 9, 18, 8, 0, 0, 0, time.UTC)
	rows := NewsFacts(model.News{
		ID:        11,
		TSCode:    "000001.SZ",
		Title:     "Company announces results",
		Summary:   "A short summary",
		URL:       "https://example.test/news/11",
		Source:    "eastmoney",
		PubTime:   pubTime,
		Sentiment: model.NewsSentimentPositive,
	})
	if len(rows) != 2 {
		t.Fatalf("news facts len = %d, want 2", len(rows))
	}
	if rows[0].Metric != "news.title" || rows[0].Value != "Company announces results" || rows[0].SourceURL != "https://example.test/news/11" {
		t.Fatalf("unexpected news title fact: %+v", rows[0])
	}
	if !rows[0].AsOf.Equal(pubTime) || rows[1].Metric != "news.sentiment" || rows[1].Value != model.NewsSentimentPositive {
		t.Fatalf("news time/sentiment semantics lost: %+v", rows)
	}
}
