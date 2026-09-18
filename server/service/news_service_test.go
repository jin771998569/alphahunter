package service

import (
	"context"
	"testing"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/source/news"
)

// newsServiceTestDB spins up an in-memory sqlite with the
// news table migrated. Per-test isolation via unique DSN.
func newsServiceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:news_service_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.News{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestNewsService_UpsertBatch_EmptyNoop(t *testing.T) {
	db := newsServiceTestDB(t)
	svc := NewNewsService(db, zap.NewNop())
	if err := svc.UpsertBatch(context.Background(), nil); err != nil {
		t.Errorf("empty batch should be a no-op: %v", err)
	}
	var n int64
	db.Model(&model.News{}).Count(&n)
	if n != 0 {
		t.Errorf("rows = %d, want 0", n)
	}
}

func TestNewsService_UpsertBatch_HappyPath(t *testing.T) {
	db := newsServiceTestDB(t)
	svc := NewNewsService(db, zap.NewNop())
	now := time.Now()
	items := []model.News{
		{TSCode: "600519.SH", Title: "贵州茅台 公布年报", Source: "eastmoney", Sentiment: "positive", PubTime: now},
		{TSCode: "600519.SH", Title: "贵州茅台 重大合同", Source: "eastmoney", Sentiment: "neutral", PubTime: now.Add(-1 * time.Hour)},
		{TSCode: "000001.SZ", Title: "平安银行 分红公告", Source: "eastmoney", Sentiment: "positive", PubTime: now.Add(-2 * time.Hour)},
	}
	if err := svc.UpsertBatch(context.Background(), items); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}
	var n int64
	db.Model(&model.News{}).Count(&n)
	if n != 3 {
		t.Errorf("rows = %d, want 3", n)
	}
}

func TestNewsService_UpsertBatch_DuplicateTitleDeduped(t *testing.T) {
	// Re-fetching the same article (same ts_code + source + title)
	// must be a no-op via the unique index. ON CONFLICT DO NOTHING.
	db := newsServiceTestDB(t)
	svc := NewNewsService(db, zap.NewNop())
	now := time.Now()
	first := []model.News{
		{TSCode: "600519.SH", Title: "公告", Source: "eastmoney", Sentiment: "positive", PubTime: now},
	}
	if err := svc.UpsertBatch(context.Background(), first); err != nil {
		t.Fatalf("first: %v", err)
	}
	// Second batch tries to re-insert the same title with a
	// different summary / URL — must be a no-op.
	second := []model.News{
		{TSCode: "600519.SH", Title: "公告", Source: "eastmoney", Summary: "updated", URL: "http://x", Sentiment: "negative", PubTime: now},
	}
	if err := svc.UpsertBatch(context.Background(), second); err != nil {
		t.Fatalf("second: %v", err)
	}
	// Should still have 1 row with the FIRST batch's data
	// (positive sentiment, no summary / url).
	var got model.News
	if err := db.Where("ts_code = ? AND source = ? AND title = ?",
		"600519.SH", "eastmoney", "公告").First(&got).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if got.Sentiment != "positive" {
		t.Errorf("sentiment = %q, want positive (first write wins)", got.Sentiment)
	}
	if got.Summary != "" {
		t.Errorf("summary = %q, want empty (first write wins)", got.Summary)
	}
}

func TestNewsService_UpsertBatch_EmptyTitleSkipped(t *testing.T) {
	db := newsServiceTestDB(t)
	svc := NewNewsService(db, zap.NewNop())
	items := []model.News{
		{TSCode: "600519.SH", Title: "", Source: "eastmoney", Sentiment: "positive"},
		{TSCode: "600519.SH", Title: "valid", Source: "eastmoney", Sentiment: "positive"},
	}
	if err := svc.UpsertBatch(context.Background(), items); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}
	var n int64
	db.Model(&model.News{}).Count(&n)
	if n != 1 {
		t.Errorf("rows = %d, want 1 (empty title skipped)", n)
	}
}

func TestNewsService_UpsertBatch_EmptySourceReplaced(t *testing.T) {
	db := newsServiceTestDB(t)
	svc := NewNewsService(db, zap.NewNop())
	items := []model.News{
		{TSCode: "600519.SH", Title: "t", Source: "", Sentiment: "positive"},
	}
	if err := svc.UpsertBatch(context.Background(), items); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}
	var got model.News
	if err := db.First(&got).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if got.Source != "unknown" {
		t.Errorf("source = %q, want 'unknown' (empty source replaced)", got.Source)
	}
}

func TestNewsService_GetByCode_OrdersByPubTimeDesc(t *testing.T) {
	db := newsServiceTestDB(t)
	svc := NewNewsService(db, zap.NewNop())
	now := time.Now()
	// days=7 → cutoff = now - 168h. Rows at -0/-2/-4h are in
	// window; -200h is out (200h > 168h).
	for i, hoursAgo := range []int{0, 2, 4, 200} {
		_ = i
		row := model.News{
			TSCode: "600519.SH", Title: "t" + string(rune('A'+i)),
			Source: "eastmoney", Sentiment: "neutral",
			PubTime: now.Add(-time.Duration(hoursAgo) * time.Hour),
		}
		db.Create(&row)
	}
	rows, err := svc.GetByCode(context.Background(), "600519.SH", 7)
	if err != nil {
		t.Fatalf("GetByCode: %v", err)
	}
	// 3 in-window (0/2/4 hours), 1 out (200h)
	if len(rows) != 3 {
		t.Errorf("rows = %d, want 3 (200h excluded)", len(rows))
	}
	// First row should be the most recent
	if !rows[0].PubTime.Equal(now) {
		t.Errorf("first row pub_time = %v, want now", rows[0].PubTime)
	}
	// Descending order
	for i := 1; i < len(rows); i++ {
		if rows[i-1].PubTime.Before(rows[i].PubTime) {
			t.Errorf("rows not in desc order at %d: %v < %v", i, rows[i-1].PubTime, rows[i].PubTime)
		}
	}
}

func TestNewsService_GetByCode_ClampsDays(t *testing.T) {
	db := newsServiceTestDB(t)
	svc := NewNewsService(db, zap.NewNop())
	now := time.Now()
	for _, d := range []int{3, 30, 100} {
		row := model.News{
			TSCode: "600519.SH", Title: "t" + string(rune('A'+d)),
			Source: "eastmoney", Sentiment: "neutral",
			PubTime: now.AddDate(0, 0, -d),
		}
		db.Create(&row)
	}
	got10, _ := svc.GetByCode(context.Background(), "600519.SH", 10)
	if len(got10) != 1 {
		t.Errorf("days=10 returned %d, want 1 (only -3d within 10d)", len(got10))
	}
	got999, _ := svc.GetByCode(context.Background(), "600519.SH", 999)
	if len(got999) != 3 {
		t.Errorf("days=999 (clamped 365) returned %d, want 3", len(got999))
	}
}

func TestNewsService_GetByDate(t *testing.T) {
	db := newsServiceTestDB(t)
	svc := NewNewsService(db, zap.NewNop())
	now := time.Now()
	asOf := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for i, code := range []string{"600519.SH", "000001.SZ", "601318.SH"} {
		_ = i
		row := model.News{
			TSCode: code, Title: "t" + code, Source: "eastmoney",
			Sentiment: "neutral", PubTime: asOf.Add(time.Duration(i+1) * time.Hour),
		}
		db.Create(&row)
	}
	// Yesterday — must NOT appear with days=1, MUST appear with days=7
	db.Create(&model.News{
		TSCode: "999999.SH", Title: "yesterday", Source: "eastmoney",
		Sentiment: "neutral", PubTime: asOf.AddDate(0, 0, -1).Add(12 * time.Hour),
	})
	// 8 days ago — outside even the 7-day window
	db.Create(&model.News{
		TSCode: "888888.SH", Title: "old", Source: "eastmoney",
		Sentiment: "neutral", PubTime: asOf.AddDate(0, 0, -8).Add(12 * time.Hour),
	})
	got, err := svc.GetByDate(context.Background(), asOf, 1)
	if err != nil {
		t.Fatalf("GetByDate(days=1): %v", err)
	}
	if len(got) != 3 {
		t.Errorf("days=1 returned %d, want 3 (only asOf)", len(got))
	}
	got7, err := svc.GetByDate(context.Background(), asOf, 7)
	if err != nil {
		t.Fatalf("GetByDate(days=7): %v", err)
	}
	if len(got7) != 4 {
		t.Errorf("days=7 returned %d, want 4 (asOf + yesterday)", len(got7))
	}
}

func TestNewsService_GetLatestByCode_ClampsLimit(t *testing.T) {
	db := newsServiceTestDB(t)
	svc := NewNewsService(db, zap.NewNop())
	now := time.Now()
	for i := 0; i < 5; i++ {
		db.Create(&model.News{
			TSCode: "600519.SH", Title: "t" + string(rune('A'+i)),
			Source: "eastmoney", Sentiment: "neutral",
			PubTime: now.Add(-time.Duration(i) * time.Hour),
		})
	}
	got, _ := svc.GetLatestByCode(context.Background(), "600519.SH", 3)
	if len(got) != 3 {
		t.Errorf("limit=3 returned %d, want 3", len(got))
	}
	got999, _ := svc.GetLatestByCode(context.Background(), "600519.SH", 999)
	if len(got999) != 5 {
		t.Errorf("limit=999 (clamped 50) returned %d, want 5", len(got999))
	}
}

func TestNewsService_GetLatestByCode_EmptyTSCode(t *testing.T) {
	db := newsServiceTestDB(t)
	svc := NewNewsService(db, zap.NewNop())
	_, err := svc.GetLatestByCode(context.Background(), "", 5)
	if err != ErrBadRequest {
		t.Errorf("err = %v, want ErrBadRequest", err)
	}
}

func TestFromProviderItem_NormalizesSentiment(t *testing.T) {
	row := FromProviderItem("600519.SH", news.News{
		Title:   "公告",
		Source:  "eastmoney",
		PubTime: time.Now(),
	}, "", "公司公告") // empty sentiment
	if row.Sentiment != model.NewsSentimentNeutral {
		t.Errorf("sentiment = %q, want neutral (empty input)", row.Sentiment)
	}
	if row.Category != "公司公告" {
		t.Errorf("category = %q, want 公司公告", row.Category)
	}
}
