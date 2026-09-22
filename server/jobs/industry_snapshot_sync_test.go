package jobs

import (
	"database/sql"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/service"
)

func TestIndustrySnapshotSync_IdempotentAndRecordsMissingDimensionWarnings(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:industry_snapshot_sync?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.Stock{}, &model.KlineDaily{}, &model.IndustrySnapshot{}, &model.TopList{}, &model.ZtPool{}, &model.News{}, &model.FinancialIncome{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	date := time.Date(2026, 9, 22, 0, 0, 0, 0, time.UTC)
	if err := db.Create([]model.Stock{
		{TSCode: "000001.SZ", Symbol: "000001", Name: "平安银行", Market: "SZ", IsActive: 1, IndustryCode: validString("BK0001"), Industry: validString("银行")},
		{TSCode: "600000.SH", Symbol: "600000", Name: "浦发银行", Market: "SH", IsActive: 1, IndustryCode: validString("BK0002"), Industry: validString("银行")},
	}).Error; err != nil {
		t.Fatalf("seed stocks: %v", err)
	}
	if err := db.Create([]model.KlineDaily{
		{TSCode: "000001.SZ", TradeDate: date, ChangePct: decSnapshot("3.2")},
		{TSCode: "600000.SH", TradeDate: date, ChangePct: decSnapshot("1.1")},
	}).Error; err != nil {
		t.Fatalf("seed klines: %v", err)
	}

	svc := service.NewIndustryStrengthService(db, service.DefaultIndustryStrengthWeights(), zap.NewNop())
	job := IndustrySnapshotSync(svc, db, zap.NewNop())
	first, err := job()
	if err != nil {
		t.Fatalf("first sync: %v", err)
	}
	second, err := job()
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if first != 2 || second != 2 {
		t.Fatalf("rows affected=%d/%d, want 2/2", first, second)
	}
	var count int64
	if err := db.Model(&model.IndustrySnapshot{}).Count(&count).Error; err != nil {
		t.Fatalf("count snapshots: %v", err)
	}
	if count != 2 {
		t.Fatalf("snapshot count=%d, want 2", count)
	}
	var snapshot model.IndustrySnapshot
	if err := db.First(&snapshot, "industry_code = ?", "BK0001").Error; err != nil {
		t.Fatalf("load snapshot: %v", err)
	}
	if len(snapshot.Warnings) == 0 {
		t.Fatal("expected warnings for missing optional dimensions")
	}
}

func TestIndustrySnapshotSync_FailsBelowIndustryCoverageGate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:industry_snapshot_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.Stock{}, &model.IndustrySnapshot{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.Create(&model.Stock{TSCode: "000001.SZ", Symbol: "000001", Name: "缺分类", Market: "SZ", IsActive: 1}).Error; err != nil {
		t.Fatalf("seed stock: %v", err)
	}
	svc := service.NewIndustryStrengthService(db, service.DefaultIndustryStrengthWeights(), zap.NewNop())
	if _, err := IndustrySnapshotSync(svc, db, zap.NewNop())(); err == nil {
		t.Fatal("expected industry coverage error")
	}
}

func validString(value string) (out sql.NullString) {
	return sql.NullString{String: value, Valid: true}
}

func decSnapshot(value string) decimal.NullDecimal {
	return decimal.NewNullDecimal(decimal.RequireFromString(value))
}
