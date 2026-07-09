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
	if err := db.AutoMigrate(&model.Stock{}, &model.KlineDaily{}, &model.Prediction{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// seedActiveStocks inserts is_active=1 rows (the catalog RunOnce reads).
// Names / symbols are set to the same value as the ts_code — only
// RunOnce cares that the row exists, not what's on the non-key columns.
func seedActiveStocks(t *testing.T, db *gorm.DB, codes ...string) {
	t.Helper()
	for _, c := range codes {
		if err := db.Create(&model.Stock{
			TSCode: c, Symbol: c, Name: c, Market: "SZ",
		}).Error; err != nil {
			t.Fatalf("seed stock %s: %v", c, err)
		}
	}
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

// ---- Phase G13.4 batch persistence tests ----

// staticForecastEngine lets us swap the runtime result per-call so a
// single test can flip a code from "successful Predict" to "engine
// error" without rebuilding the service.
func staticForecastEngine(result forecast.Prediction, err error) forecast.Runtime {
	return &staticForecastRuntime{result: result, err: err}
}

type staticForecastRuntime struct {
	result forecast.Prediction
	err    error
}

func (s *staticForecastRuntime) Name() string { return "static" }
func (s *staticForecastRuntime) Predict(_ context.Context, _ forecast.FeatureVector) (forecast.Prediction, error) {
	if s.err != nil {
		return forecast.Prediction{}, s.err
	}
	return s.result, nil
}
func (s *staticForecastRuntime) Close() error { return nil }

func TestRunOnce_ProcessesActiveStocks(t *testing.T) {
	db := newForecastDB(t)
	want := forecast.Prediction{Direction: 1, ProbUp: 0.7, ProbDown: 0.3, Confidence: 0.7}

	// Build an engine pointing at staticForecastEngine for direct result control.
	engine, err := forecast.NewEngine(forecast.EngineConfig{
		ModelName: "onnx_forecast",
		Version:   "dev",
		Horizon:   1,
	}, staticForecastEngine(want, nil))
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	svc := service.NewForecastService(db, engine, nil)

	codes := []string{"000001.SZ", "000002.SZ", "600000.SH"}
	seedActiveStocks(t, db, codes...)
	for _, c := range codes {
		seedKline(t, db, c, 8)
	}

	stats, err := svc.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if stats.Total != 3 {
		t.Errorf("stats.Total = %d, want 3", stats.Total)
	}
	if stats.Processed != 3 {
		t.Errorf("stats.Processed = %d, want 3", stats.Processed)
	}
	if stats.Skipped != 0 || stats.Errors != 0 {
		t.Errorf("stats = %+v, want zero skipped/errors", stats)
	}

	var rows []model.Prediction
	if err := db.Order("ts_code asc").Find(&rows).Error; err != nil {
		t.Fatalf("query prediction: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("prediction rows = %d, want 3", len(rows))
	}
	for _, row := range rows {
		if row.ModelName != "onnx_forecast" {
			t.Errorf("row %s model = %q, want onnx_forecast", row.TSCode, row.ModelName)
		}
		if row.Direction != want.Direction {
			t.Errorf("row %s direction = %d, want %d", row.TSCode, row.Direction, want.Direction)
		}
		if row.Confidence == nil || *row.Confidence != want.Confidence {
			t.Errorf("row %s confidence = %v, want %v", row.TSCode, row.Confidence, want.Confidence)
		}
		if len(row.Features) == 0 {
			t.Errorf("row %s features blob empty", row.TSCode)
		}
	}
}

func TestRunOnce_SkipsShortKlineCatalog(t *testing.T) {
	db := newForecastDB(t)
	engine, err := forecast.NewEngine(forecast.EngineConfig{}, staticForecastEngine(forecast.Prediction{}, nil))
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	svc := service.NewForecastService(db, engine, nil)

	// 1 catalog entry, only 3 kline rows (<6) → should land in Skipped.
	seedActiveStocks(t, db, "000001.SZ")
	seedKline(t, db, "000001.SZ", 3)

	stats, err := svc.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if stats.Processed != 0 {
		t.Errorf("Processed = %d, want 0", stats.Processed)
	}
	if stats.Skipped != 1 {
		t.Errorf("Skipped = %d, want 1", stats.Skipped)
	}
	if stats.Errors != 0 {
		t.Errorf("Errors = %d, want 0", stats.Errors)
	}

	var rowCount int64
	if err := db.Model(&model.Prediction{}).Count(&rowCount).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if rowCount != 0 {
		t.Errorf("prediction rows = %d, want 0", rowCount)
	}
}

func TestRunOnce_PerCodeEngineErrorDoesNotStopRun(t *testing.T) {
	db := newForecastDB(t)
	want := forecast.Prediction{Direction: 1, ProbUp: 0.7, ProbDown: 0.3, Confidence: 0.7}

	// Engine that errors for one ts_code and succeeds for others — but
	// the engine doesn't know the code; simplest model is "fail the
	// first call, succeed thereafter".
	calls := 0
	flakyEngine := &flakyForecastEngine{
		failFirst: 1,
		result:    want,
	}
	engine, err := forecast.NewEngine(forecast.EngineConfig{}, flakyEngine)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	svc := service.NewForecastService(db, engine, nil)

	codes := []string{"000001.SZ", "000002.SZ"}
	seedActiveStocks(t, db, codes...)
	for _, c := range codes {
		seedKline(t, db, c, 8)
	}

	stats, err := svc.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if stats.Total != 2 {
		t.Errorf("Total = %d, want 2", stats.Total)
	}
	// Exactly one row written (the 2nd code), one error.
	if stats.Processed != 1 {
		t.Errorf("Processed = %d, want 1", stats.Processed)
	}
	if stats.Errors != 1 {
		t.Errorf("Errors = %d, want 1", stats.Errors)
	}
	_ = calls
}

type flakyForecastEngine struct {
	failFirst int
	calls     int
	result    forecast.Prediction
}

func (f *flakyForecastEngine) Name() string { return "flaky" }
func (f *flakyForecastEngine) Predict(_ context.Context, _ forecast.FeatureVector) (forecast.Prediction, error) {
	f.calls++
	if f.calls <= f.failFirst {
		return forecast.Prediction{}, errors.New("simulated engine failure")
	}
	return f.result, nil
}
func (f *flakyForecastEngine) Close() error { return nil }

func TestRecordOne_HorizonMismatchIsBadRequest(t *testing.T) {
	db := newForecastDB(t)
	engine, err := forecast.NewEngine(forecast.EngineConfig{Horizon: 1}, staticForecastEngine(forecast.Prediction{}, nil))
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	svc := service.NewForecastService(db, engine, nil)

	err = svc.RecordOne(context.Background(), "000001.SZ", 5, "onnx_forecast",
		time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 6, 2, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, service.ErrBadRequest) {
		t.Fatalf("err = %v, want ErrBadRequest", err)
	}
}

func TestRecordOne_SameDayReplacesPreviousRow(t *testing.T) {
	db := newForecastDB(t)
	want := forecast.Prediction{Direction: 1, ProbUp: 0.7, ProbDown: 0.3, Confidence: 0.7}
	engine, err := forecast.NewEngine(forecast.EngineConfig{Horizon: 1}, staticForecastEngine(want, nil))
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	svc := service.NewForecastService(db, engine, nil)

	seedKline(t, db, "000001.SZ", 8)

	pd := time.Date(2024, 6, 10, 0, 0, 0, 0, time.UTC)
	td := pd.AddDate(0, 0, 1)
	for i := 0; i < 3; i++ {
		if err := svc.RecordOne(context.Background(), "000001.SZ", 1, "onnx_forecast", pd, td); err != nil {
			t.Fatalf("RecordOne iter %d: %v", i, err)
		}
	}

	var rowCount int64
	if err := db.Model(&model.Prediction{}).Count(&rowCount).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if rowCount != 1 {
		t.Errorf("prediction rows after 3 same-day calls = %d, want 1 (idempotent delete-then-insert)", rowCount)
	}
}

func TestRecordOne_ReplacesPreviousDayRow(t *testing.T) {
	db := newForecastDB(t)
	want := forecast.Prediction{Direction: 1, ProbUp: 0.7, ProbDown: 0.3, Confidence: 0.7}
	engine, err := forecast.NewEngine(forecast.EngineConfig{Horizon: 1}, staticForecastEngine(want, nil))
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	svc := service.NewForecastService(db, engine, nil)

	seedKline(t, db, "000001.SZ", 8)

	day1 := time.Date(2024, 6, 10, 0, 0, 0, 0, time.UTC)
	day2 := time.Date(2024, 6, 11, 0, 0, 0, 0, time.UTC)
	if err := svc.RecordOne(context.Background(), "000001.SZ", 1, "onnx_forecast", day1, day1.AddDate(0, 0, 1)); err != nil {
		t.Fatalf("RecordOne day1: %v", err)
	}
	if err := svc.RecordOne(context.Background(), "000001.SZ", 1, "onnx_forecast", day2, day2.AddDate(0, 0, 1)); err != nil {
		t.Fatalf("RecordOne day2: %v", err)
	}

	var rows []model.Prediction
	if err := db.Order("predict_date asc").Find(&rows).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("prediction rows = %d, want 2 (one per day)", len(rows))
	}
}
