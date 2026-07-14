package jobs_test

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/forecast"
	"alphahunter/jobs"
	"alphahunter/model"
	"alphahunter/service"
)

// decForecast is a local copy of the kline_sync_test.go dec helper —
// test packages can't reuse unexported helpers across files in a
// consistent way, so we redefine. Decimal literals don't depend on
// production behavior.
func decForecast(s string) decimal.NullDecimal {
	d, err := decimal.NewFromString(s)
	if err != nil {
		panic("bad decimal literal in test: " + s)
	}
	return decimal.NullDecimal{Decimal: d, Valid: true}
}

// seedForecastStock mirrors the quote_sync_test.go seedStockCatalog —
// minimal data, ts_code + symbol + name + market. RunOnce only reads
// the (ts_code, is_active) pair.
func seedForecastStock(t *testing.T, db *gorm.DB, codes ...string) {
	t.Helper()
	for _, c := range codes {
		if err := db.Create(&model.Stock{
			TSCode: c, Symbol: c, Name: c, Market: "SZ",
		}).Error; err != nil {
			t.Fatalf("seed stock %s: %v", c, err)
		}
	}
}

// seedForecastKline drops n descending-date kline rows so extractFeatures
// has the >=6 history it needs.
func seedForecastKline(t *testing.T, db *gorm.DB, code string, n int) {
	t.Helper()
	base := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		row := model.KlineDaily{
			TSCode:       code,
			TradeDate:    base.AddDate(0, 0, i),
			Close:        decForecast("10.0000"),
			Vol:          decForecast("1000.0000"),
			TurnoverRate: decForecast("1.5000"),
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed kline: %v", err)
		}
	}
}

// buildForecastService wires a ForecastService backed by a flat-result
// StaticRuntime. Tests pass the same engine to ForecastBatch so the
// job path and the inline call share the same model_name / horizon.
func buildForecastService(t *testing.T, db *gorm.DB) *service.ForecastService {
	t.Helper()
	rt := forecast.StaticRuntime{Result: forecast.Prediction{
		Direction: 1, ProbUp: 0.6, ProbDown: 0.4, Confidence: 0.6,
	}}
	engine, err := forecast.NewEngine(forecast.EngineConfig{
		ModelName:    "onnx_forecast",
		Version:      "dev",
		Horizon:      1,
		FeatureNames: []string{"return_1d", "return_5d", "ma5_gap", "ma20_gap", "vol_ratio_5d", "turnover_rate"},
	}, rt)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	return service.NewForecastService(db, engine, nil)
}

func TestForecastBatch_PopulatesPredictionTable(t *testing.T) {
	db := newTestDB(t)
	svc := buildForecastService(t, db)

	codes := []string{"000001.SZ", "000002.SZ"}
	seedForecastStock(t, db, codes...)
	for _, c := range codes {
		seedForecastKline(t, db, c, 8)
	}

	log := zap.NewNop()
	records, err := jobs.ForecastBatch(svc, log)()
	if err != nil {
		t.Fatalf("forecast_batch: %v", err)
	}
	if records != 2 {
		t.Errorf("records = %d, want 2", records)
	}

	var rowCount int64
	if err := db.Model(&model.Prediction{}).Count(&rowCount).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if rowCount != 2 {
		t.Errorf("prediction rows = %d, want 2", rowCount)
	}
}

func TestForecastBatch_NilServiceRejected(t *testing.T) {
	// A nil ForecastService is what the scheduler code path actually
	// sees when the runtime is unavailable; job should surface this as
	// a clean error (not panic) so job_log picks it up as failed.
	log := zap.NewNop()
	records, err := jobs.ForecastBatch(nil, log)()
	if err == nil {
		t.Fatal("expected error when service is nil")
	}
	if records != 0 {
		t.Errorf("records = %d, want 0 on nil svc", records)
	}
	if !strings.Contains(err.Error(), "ForecastService not wired") {
		t.Errorf("err = %v, want a 'not wired' message", err)
	}
}

func TestForecastBatch_JobLogWritten(t *testing.T) {
	db := newTestDB(t)
	svc := buildForecastService(t, db)

	seedForecastStock(t, db, "000001.SZ")
	seedForecastKline(t, db, "000001.SZ", 8)

	jobName := "test_forecast_batch_log"
	jobs.RunWithLogging(db, jobName, jobs.ForecastBatch(svc, zap.NewNop()), nil, 0)()

	var logRow model.JobLog
	if err := db.Where("job_name = ?", jobName).
		Order("started_at DESC").First(&logRow).Error; err != nil {
		t.Fatalf("query job_log: %v", err)
	}
	if logRow.Status != "success" {
		t.Errorf("expected status=success, got %q (err=%v)", logRow.Status, logRow.ErrorMessage.String)
	}
	if logRow.RecordsAffected != 1 {
		t.Errorf("expected records=1, got %d", logRow.RecordsAffected)
	}
}

// Per-code INSERT errors don't bubble up to the job (RunOnce absorbs
// them into stats.Errors). The job-level failure path is covered by
// TestForecastBatch_NilServiceRejected above. To verify the success
// path stores the right records_affected under heavy partial-failure
// we'd need to instrument deeper than is worth it for G13.4 — see
// the JobLogWritten test for the happy path.
