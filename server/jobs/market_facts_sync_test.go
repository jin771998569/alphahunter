package jobs_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/jobs"
	"alphahunter/model"
	"alphahunter/service"
)

func newMarketFactsJobDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:market_facts_job_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.QuoteRealtime{}, &model.KlineDaily{}, &model.FinancialBalance{}, &model.FinancialCashflow{},
		&model.FinancialIncome{}, &model.FinancialIndicator{}, &model.News{},
		&model.MarketFact{}, &model.MarketFactSource{}, &model.JobLog{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestMarketFactsSync_UpsertsRowsAndWritesJobLog(t *testing.T) {
	db := newMarketFactsJobDB(t)
	at := time.Date(2026, 9, 18, 9, 30, 0, 0, time.UTC)
	if err := db.Create(&model.QuoteRealtime{
		ID: 1, TSCode: "600519.SH", SnapshotTime: at,
		Price: decimal.NewNullDecimal(decimal.RequireFromString("123.45")),
	}).Error; err != nil {
		t.Fatalf("seed quote: %v", err)
	}
	svc := service.NewMarketFactsService(db, config.Facts{Enabled: true, MaxQueryResults: 100}, zap.NewNop())
	jobName := "test_market_facts_sync"
	jobs.RunWithLogging(db, jobName, jobs.MarketFactsSync(db, svc, zap.NewNop()), nil, 0)()
	var count int64
	if err := db.Model(&model.MarketFact{}).Count(&count).Error; err != nil {
		t.Fatalf("count facts: %v", err)
	}
	if count != 1 {
		t.Fatalf("fact count = %d, want 1", count)
	}
	log := latestJobLog(t, db, jobName)
	if log.Status != "success" || log.RecordsAffected != 1 {
		t.Fatalf("unexpected job log: %+v", log)
	}
}

func TestMarketFactsSync_ContinuesAfterMalformedRow(t *testing.T) {
	db := newMarketFactsJobDB(t)
	at := time.Date(2026, 9, 18, 9, 30, 0, 0, time.UTC)
	if err := db.Create([]model.QuoteRealtime{
		{ID: 1, TSCode: "", SnapshotTime: at, Price: decimal.NewNullDecimal(decimal.RequireFromString("1"))},
		{ID: 2, TSCode: "000001.SZ", SnapshotTime: at, Price: decimal.NewNullDecimal(decimal.RequireFromString("10"))},
	}).Error; err != nil {
		t.Fatalf("seed quotes: %v", err)
	}
	svc := service.NewMarketFactsService(db, config.Facts{Enabled: true, MaxQueryResults: 100}, zap.NewNop())
	processed, err := jobs.MarketFactsSync(db, svc, zap.NewNop())()
	if err == nil {
		t.Fatal("malformed row should produce an error summary")
	}
	if processed != 1 {
		t.Fatalf("processed = %d, want 1 valid fact", processed)
	}
	var count int64
	if err := db.Model(&model.MarketFact{}).Count(&count).Error; err != nil {
		t.Fatalf("count facts: %v", err)
	}
	if count != 1 {
		t.Fatalf("fact count = %d, want 1", count)
	}
}
