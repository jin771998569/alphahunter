package service

import (
	"context"
	"testing"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/facts"
	"alphahunter/model"
)

func newMarketFactsTestService(t *testing.T) *MarketFactsService {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:market_facts_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.MarketFact{}, &model.MarketFactSource{}); err != nil {
		t.Fatalf("automigrate facts: %v", err)
	}
	return NewMarketFactsService(db, config.Facts{Enabled: true, MaxQueryResults: 100}, zap.NewNop())
}

func marketFactAt(subject, metric string, at time.Time) facts.Fact {
	return facts.Fact{
		Domain:         facts.DomainMarket,
		SubjectType:    facts.SubjectStock,
		SubjectID:      subject,
		Metric:         metric,
		Value:          "123.450000000000000001",
		ObservedAt:     at,
		Source:         facts.SourceQuote,
		SourceRecordID: "quote-1",
		SourceURL:      "https://example.test/quote-1",
		Freshness:      facts.FreshnessRealtime,
	}
}

func TestMarketFacts_UpsertIsIdempotentAndKeepsProvenance(t *testing.T) {
	svc := newMarketFactsTestService(t)
	ctx := context.Background()
	at := time.Date(2026, 9, 18, 9, 30, 0, 0, time.UTC)
	fact := marketFactAt("600519.SH", "close", at)
	first, err := svc.Upsert(ctx, fact)
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	fact.Value = "124.00"
	second, err := svc.Upsert(ctx, fact)
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if first.ID != second.ID || second.Value != "124.00" {
		t.Fatalf("upsert did not update one fact: first=%+v second=%+v", first, second)
	}
	var count int64
	if err := svc.db.Model(&model.MarketFact{}).Count(&count).Error; err != nil {
		t.Fatalf("count facts: %v", err)
	}
	if count != 1 {
		t.Fatalf("fact count = %d, want 1", count)
	}
	var sourceCount int64
	if err := svc.db.Model(&model.MarketFactSource{}).Count(&sourceCount).Error; err != nil {
		t.Fatalf("count sources: %v", err)
	}
	if sourceCount != 1 {
		t.Fatalf("source count = %d, want 1", sourceCount)
	}
}

func TestMarketFacts_AsOfExcludesFutureRows(t *testing.T) {
	svc := newMarketFactsTestService(t)
	ctx := context.Background()
	now := time.Date(2026, 9, 18, 10, 0, 0, 0, time.UTC)
	if _, err := svc.Upsert(ctx, marketFactAt("600519.SH", "close", now.Add(-time.Minute))); err != nil {
		t.Fatalf("past upsert: %v", err)
	}
	future := marketFactAt("600519.SH", "close", now.Add(time.Minute))
	future.SourceRecordID = "quote-future"
	if _, err := svc.Upsert(ctx, future); err != nil {
		t.Fatalf("future upsert: %v", err)
	}
	rows, err := svc.GetFacts(ctx, facts.FactQuery{SubjectID: "600519.SH", Metric: "close", AsOf: now})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%v err=%v, want one past fact", rows, err)
	}
	if !rows[0].ObservedAt.Before(now) {
		t.Fatalf("future row was not excluded: %+v", rows[0])
	}
}

func TestMarketFacts_LatestUsesTimeThenSourcePriority(t *testing.T) {
	svc := newMarketFactsTestService(t)
	ctx := context.Background()
	at := time.Date(2026, 9, 18, 10, 0, 0, 0, time.UTC)
	kline := marketFactAt("600519.SH", "close", at)
	kline.Source = facts.SourceKline
	kline.SourceRecordID = "kline-1"
	quote := marketFactAt("600519.SH", "close", at)
	quote.Source = facts.SourceQuote
	quote.SourceRecordID = "quote-2"
	quote.Value = "125.00"
	for _, fact := range []facts.Fact{kline, quote} {
		if _, err := svc.Upsert(ctx, fact); err != nil {
			t.Fatalf("upsert: %v", err)
		}
	}
	latest, err := svc.GetLatestFact(ctx, facts.FactQuery{SubjectID: "600519.SH", Metric: "close"})
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if latest == nil || latest.Source != facts.SourceQuote || latest.Value != "125.00" {
		t.Fatalf("latest did not use source priority: %+v", latest)
	}
}

func TestMarketFacts_ResultLimitAndHistoryOrdering(t *testing.T) {
	svc := newMarketFactsTestService(t)
	svc.cfg.MaxQueryResults = 2
	ctx := context.Background()
	base := time.Date(2026, 9, 18, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		fact := marketFactAt("600519.SH", "close", base.Add(time.Duration(i)*time.Minute))
		fact.SourceRecordID = "quote-" + string(rune('1'+i))
		if _, err := svc.Upsert(ctx, fact); err != nil {
			t.Fatalf("upsert %d: %v", i, err)
		}
	}
	rows, err := svc.GetFactHistory(ctx, facts.FactQuery{SubjectID: "600519.SH", Metric: "close"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("history len=%d err=%v, want 2", len(rows), err)
	}
	if !rows[0].ObservedAt.After(rows[1].ObservedAt) {
		t.Fatalf("history is not newest first: %+v", rows)
	}
}

func TestMarketFacts_GetConflictsReturnsAllSourceRecords(t *testing.T) {
	svc := newMarketFactsTestService(t)
	ctx := context.Background()
	at := time.Date(2026, 9, 18, 10, 0, 0, 0, time.UTC)
	for _, source := range []facts.SourceKind{facts.SourceQuote, facts.SourceKline} {
		fact := marketFactAt("600519.SH", "close", at)
		fact.Source = source
		fact.SourceRecordID = string(source) + "-1"
		if _, err := svc.Upsert(ctx, fact); err != nil {
			t.Fatalf("upsert %s: %v", source, err)
		}
	}
	rows, err := svc.GetConflicts(ctx, facts.FactQuery{SubjectID: "600519.SH", Metric: "close", AsOf: at})
	if err != nil {
		t.Fatalf("get conflicts: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("conflict source count = %d, want 2", len(rows))
	}
}
