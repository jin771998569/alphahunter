package jobs

import (
	"testing"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/service"
)

func TestScreenRunSync_IsIdempotentForDateAndProfile(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:screen_run_sync?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.Stock{}, &model.KlineDaily{}, &model.TopList{}, &model.FinancialIndicator{}, &model.ChipDistributionResult{}, &model.IndustrySnapshot{}, &model.ScreenRun{}, &model.ScreenResult{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	date := time.Now().UTC().Truncate(24 * time.Hour)
	if err := db.Create(&model.Stock{TSCode: "000001.SZ", Symbol: "000001", Name: "测试银行", Market: "SZ", IsActive: 1, IndustryCode: validString("BK0001"), Industry: validString("银行")}).Error; err != nil {
		t.Fatalf("seed stock: %v", err)
	}
	if err := db.Create(&model.KlineDaily{TSCode: "000001.SZ", TradeDate: date, Amount: decSnapshot("100000000"), TurnoverRate: decSnapshot("5"), ChangePct: decSnapshot("2")}).Error; err != nil {
		t.Fatalf("seed kline: %v", err)
	}
	if err := db.Create(&model.IndustrySnapshot{IndustryCode: "BK0001", SnapshotDate: date, StrengthScore: 80}).Error; err != nil {
		t.Fatalf("seed industry: %v", err)
	}

	svc := service.NewScreenService(db, service.DefaultSelectionFilterConfig(), service.DefaultStockFactorWeights(), 50, 10, zap.NewNop())
	job := ScreenRunSync(svc, zap.NewNop())
	first, err := job()
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	second, err := job()
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if first != second {
		t.Fatalf("candidate count=%d/%d, want same", first, second)
	}
	var runs int64
	if err := db.Model(&model.ScreenRun{}).Count(&runs).Error; err != nil {
		t.Fatalf("count runs: %v", err)
	}
	if runs != 1 {
		t.Fatalf("runs=%d, want 1", runs)
	}
}
