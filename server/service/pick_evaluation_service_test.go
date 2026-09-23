package service

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
)

func TestPickEvaluation_UsesFirstAvailableTradingDayAndIsIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:pick_evaluation_service?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.AIPick{}, &model.KlineDaily{}, &model.PickEvaluation{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	pickDate := time.Date(2026, 9, 22, 0, 0, 0, 0, time.UTC)
	if err := db.Create(&model.AIPick{TSCode: "000001.SZ", PickDate: pickDate, Action: model.AIPickActionBuy, PickTime: pickDate}).Error; err != nil {
		t.Fatalf("seed pick: %v", err)
	}
	var pick model.AIPick
	db.First(&pick)
	rows := []model.KlineDaily{
		{TSCode: "000001.SZ", TradeDate: pickDate, Close: decEval("10")},
		{TSCode: "000001.SZ", TradeDate: pickDate.AddDate(0, 0, 2), Close: decEval("11")},
		{TSCode: "000001.SZ", TradeDate: pickDate.AddDate(0, 0, 6), Close: decEval("12")},
		{TSCode: "000001.SZ", TradeDate: pickDate.AddDate(0, 0, 21), Close: decEval("13")},
		{TSCode: "000300.SH", TradeDate: pickDate, Close: decEval("100")},
		{TSCode: "000300.SH", TradeDate: pickDate.AddDate(0, 0, 2), Close: decEval("101")},
		{TSCode: "000300.SH", TradeDate: pickDate.AddDate(0, 0, 6), Close: decEval("102")},
		{TSCode: "000300.SH", TradeDate: pickDate.AddDate(0, 0, 21), Close: decEval("103")},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed klines: %v", err)
	}
	svc := NewPickEvaluationService(db, "000300.SH", nil)
	count, warnings, err := svc.Backfill(context.Background(), pickDate.AddDate(0, 0, 30))
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if count != 3 || len(warnings) != 0 {
		t.Fatalf("count=%d warnings=%v, want 3/empty", count, warnings)
	}
	count, _, err = svc.Backfill(context.Background(), pickDate.AddDate(0, 0, 30))
	if err != nil {
		t.Fatalf("second backfill: %v", err)
	}
	if count != 0 {
		t.Fatalf("second count=%d, want 0", count)
	}
	var evaluation model.PickEvaluation
	if err := db.First(&evaluation, "pick_id = ? AND horizon = ?", pick.ID, 5).Error; err != nil {
		t.Fatalf("load t+5: %v", err)
	}
	if evaluation.EvalDate.Format("2006-01-02") != "2026-09-28" || evaluation.ActualReturn <= 0 {
		t.Fatalf("evaluation=%+v, want first available date and positive return", evaluation)
	}
}

func decEval(value string) decimal.NullDecimal {
	return decimal.NewNullDecimal(decimal.RequireFromString(value))
}
