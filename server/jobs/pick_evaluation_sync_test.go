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

func TestPickEvaluationSync_ReturnsNewEvaluationCount(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:pick_evaluation_sync?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.AIPick{}, &model.KlineDaily{}, &model.PickEvaluation{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	pickDate := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	if err := db.Create(&model.AIPick{TSCode: "000001.SZ", PickDate: pickDate, Action: model.AIPickActionBuy, PickTime: pickDate}).Error; err != nil {
		t.Fatalf("seed pick: %v", err)
	}
	for _, row := range []model.KlineDaily{
		{TSCode: "000001.SZ", TradeDate: pickDate, Close: decSnapshot("10")},
		{TSCode: "000001.SZ", TradeDate: pickDate.AddDate(0, 0, 1), Close: decSnapshot("11")},
		{TSCode: "000001.SZ", TradeDate: pickDate.AddDate(0, 0, 5), Close: decSnapshot("12")},
		{TSCode: "000001.SZ", TradeDate: pickDate.AddDate(0, 0, 20), Close: decSnapshot("13")},
		{TSCode: "000300.SH", TradeDate: pickDate, Close: decSnapshot("100")},
		{TSCode: "000300.SH", TradeDate: pickDate.AddDate(0, 0, 1), Close: decSnapshot("101")},
		{TSCode: "000300.SH", TradeDate: pickDate.AddDate(0, 0, 5), Close: decSnapshot("102")},
		{TSCode: "000300.SH", TradeDate: pickDate.AddDate(0, 0, 20), Close: decSnapshot("103")},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed kline: %v", err)
		}
	}

	svc := service.NewPickEvaluationService(db, "000300.SH", zap.NewNop())
	job := PickEvaluationSync(svc, zap.NewNop())
	first, err := job()
	if err != nil {
		t.Fatalf("first job: %v", err)
	}
	second, err := job()
	if err != nil {
		t.Fatalf("second job: %v", err)
	}
	if first != 3 || second != 0 {
		t.Fatalf("counts=%d/%d, want 3/0", first, second)
	}
}
