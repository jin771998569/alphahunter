package service_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/forecast"
	"alphahunter/model"
	"alphahunter/service"
)

func newForecastDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.KlineDaily{}, &model.Prediction{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func nd(v float64) decimal.NullDecimal {
	return decimal.NullDecimal{Decimal: decimal.NewFromFloat(v), Valid: true}
}

// seedKline inserts n descending-date rows for tsCode so extractFeatures
// (which needs >=6 rows) has enough history.
func seedKline(t *testing.T, db *gorm.DB, tsCode string, n int) {
	t.Helper()
	base := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		row := model.KlineDaily{
			TSCode:       tsCode,
			TradeDate:    base.AddDate(0, 0, i),
			Close:        nd(10 + float64(i)*0.1),
			Vol:          nd(1000 + float64(i)*10),
			TurnoverRate: nd(1.5),
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed kline: %v", err)
		}
	}
}

func staticForecastSvc(t *testing.T, db *gorm.DB, result forecast.Prediction) *service.ForecastService {
	t.Helper()
	engine, err := forecast.NewEngine(forecast.EngineConfig{
		ModelName:    "onnx_forecast",
		Version:      "dev",
		Horizon:      1,
		FeatureNames: []string{"return_1d", "return_5d", "ma5_gap", "ma20_gap", "vol_ratio_5d", "turnover_rate"},
	}, forecast.StaticRuntime{Result: result})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	return service.NewForecastService(db, engine, nil)
}

func TestForecastPredict(t *testing.T) {
	db := newForecastDB(t)
	seedKline(t, db, "000001.SZ", 8)
	want := forecast.Prediction{Direction: 1, ProbUp: 0.66, ProbDown: 0.34, Confidence: 0.66}
	svc := staticForecastSvc(t, db, want)

	res, err := svc.Predict(context.Background(), "000001.SZ", 1)
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if res.Runtime != "static" {
		t.Errorf("runtime = %q, want static", res.Runtime)
	}
	if res.FeatureCount != 6 {
		t.Errorf("feature count = %d, want 6", res.FeatureCount)
	}
	if res.Prediction.Direction != want.Direction || res.Prediction.ProbUp != want.ProbUp {
		t.Errorf("prediction = %+v, want %+v", res.Prediction, want)
	}
	if _, ok := res.Features["return_1d"]; !ok {
		t.Errorf("expected return_1d in features, got %v", res.Features)
	}
}

func TestForecastPredictNotEnoughKline(t *testing.T) {
	db := newForecastDB(t)
	seedKline(t, db, "000001.SZ", 3) // < 6
	svc := staticForecastSvc(t, db, forecast.Prediction{})

	_, err := svc.Predict(context.Background(), "000001.SZ", 1)
	if !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestForecastPredictBadHorizon(t *testing.T) {
	db := newForecastDB(t)
	seedKline(t, db, "000001.SZ", 8)
	svc := staticForecastSvc(t, db, forecast.Prediction{})

	// engine horizon is 1; asking for 5 must be rejected.
	_, err := svc.Predict(context.Background(), "000001.SZ", 5)
	if !errors.Is(err, service.ErrBadRequest) {
		t.Fatalf("err = %v, want ErrBadRequest", err)
	}
}

func TestForecastRank(t *testing.T) {
	db := newForecastDB(t)
	svc := staticForecastSvc(t, db, forecast.Prediction{})

	pd := time.Date(2024, 6, 10, 0, 0, 0, 0, time.UTC)
	td := pd.AddDate(0, 0, 1)
	up := func(f float32) *float32 { return &f }
	rows := []model.Prediction{
		{TSCode: "000001.SZ", ModelName: "onnx_forecast", PredictDate: pd, TargetDate: td, Horizon: 1, Direction: 1, ProbUp: up(0.9), ProbDown: up(0.1), Confidence: up(0.9)},
		{TSCode: "000002.SZ", ModelName: "onnx_forecast", PredictDate: pd, TargetDate: td, Horizon: 1, Direction: 1, ProbUp: up(0.6), ProbDown: up(0.4), Confidence: up(0.6)},
		{TSCode: "600000.SH", ModelName: "other_model", PredictDate: pd, TargetDate: td, Horizon: 1, Direction: -1, ProbUp: up(0.2), ProbDown: up(0.8), Confidence: up(0.8)},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatalf("seed prediction: %v", err)
		}
	}

	res, err := svc.Rank(context.Background(), 1, 10, "", "")
	if err != nil {
		t.Fatalf("Rank: %v", err)
	}
	// only onnx_forecast rows, ordered by predict_date desc, confidence desc.
	if len(res.Items) != 2 {
		t.Fatalf("items = %d, want 2 (model filter)", len(res.Items))
	}
	if res.Items[0].TSCode != "000001.SZ" {
		t.Errorf("top item = %q, want 000001.SZ (higher confidence)", res.Items[0].TSCode)
	}
}
