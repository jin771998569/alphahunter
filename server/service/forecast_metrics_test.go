package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"alphahunter/core/metrics"
	"alphahunter/forecast"
	"alphahunter/service"
)

// snapshotForecast reads the current value of all five forecast
// series. The integration tests in this file use delta-based
// assertions because the underlying Counter / Histogram are
// package-level singletons with no Reset() method.
func snapshotForecast() (batches, processed, skipped, errs float64) {
	batches = testutil.ToFloat64(metrics.ForecastBatchesTotal)
	processed = testutil.ToFloat64(metrics.ForecastRecordsProcessedTotal)
	skipped = testutil.ToFloat64(metrics.ForecastRecordsSkippedTotal)
	errs = testutil.ToFloat64(metrics.ForecastRecordsErrorTotal)
	return
}

// errorOnNthCallRuntime is a tiny forecast.Runtime that errors
// on a specific call index. The mixed-outcomes test depends
// on the catalog order being ts_code asc and on 000003.SZ
// being the 3rd code in the alphabet — both of which the test
// seeds explicitly.
type errorOnNthCallRuntime struct {
	errOnCall int
	calls     int
	success   forecast.Prediction
}

func (r *errorOnNthCallRuntime) Name() string { return "errorOnNthCall" }
func (r *errorOnNthCallRuntime) Predict(_ context.Context, _ forecast.FeatureVector) (forecast.Prediction, error) {
	r.calls++
	if r.calls == r.errOnCall {
		return forecast.Prediction{}, errors.New("runtime boom")
	}
	return r.success, nil
}
func (r *errorOnNthCallRuntime) Close() error { return nil }

// TestForecastMetricsWiring_AllProcessed runs a 3-codes batch
// where every record succeeds. Expected deltas:
//
//	forecast_batches_total             = 1
//	forecast_records_processed_total   = 3
//	forecast_records_skipped_total     = 0
//	forecast_records_error_total       = 0
func TestForecastMetricsWiring_AllProcessed(t *testing.T) {
	bb, bp, bs, be := snapshotForecast()

	db := newForecastDB(t)
	want := forecast.Prediction{Direction: 1, ProbUp: 0.7, ProbDown: 0.3, Confidence: 0.7}
	engine, err := forecast.NewEngine(forecast.EngineConfig{Horizon: 1}, staticForecastEngine(want, nil))
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	svc := service.NewForecastService(db, engine, nil)

	codes := []string{"000001.SZ", "000002.SZ", "600000.SH"}
	seedActiveStocks(t, db, codes...)
	for _, c := range codes {
		seedKline(t, db, c, 8)
	}

	if _, err := svc.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	ab, ap, as, ae := snapshotForecast()
	if d := ab - bb; d != 1 {
		t.Errorf("forecast_batches_total delta = %v, want 1", d)
	}
	if d := ap - bp; d != 3 {
		t.Errorf("forecast_records_processed_total delta = %v, want 3", d)
	}
	if d := as - bs; d != 0 {
		t.Errorf("forecast_records_skipped_total delta = %v, want 0", d)
	}
	if d := ae - be; d != 0 {
		t.Errorf("forecast_records_error_total delta = %v, want 0", d)
	}
}

// TestForecastMetricsWiring_MixedOutcomes runs a 4-codes batch
// with one of each outcome:
//
//   - 000001.SZ (call 1, kline=8)         → processed
//   - 000002.SZ (call 2, kline=3 < 6)     → skipped
//   - 000003.SZ (call 3, kline=8, errors) → error
//   - 000004.SZ (call 4, kline=8)         → processed
//
// Expected deltas: 2 processed, 1 skipped, 1 error, 1 batch.
func TestForecastMetricsWiring_MixedOutcomes(t *testing.T) {
	bb, bp, bs, be := snapshotForecast()

	db := newForecastDB(t)
	runtime := &errorOnNthCallRuntime{
		errOnCall: 3,
		success:   forecast.Prediction{Direction: 1, ProbUp: 0.7, ProbDown: 0.3, Confidence: 0.7},
	}
	engine, err := forecast.NewEngine(forecast.EngineConfig{Horizon: 1}, runtime)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	svc := service.NewForecastService(db, engine, nil)

	codes := []string{"000001.SZ", "000002.SZ", "000003.SZ", "000004.SZ"}
	seedActiveStocks(t, db, codes...)
	seedKline(t, db, "000001.SZ", 8)
	seedKline(t, db, "000002.SZ", 3) // short → skipped
	seedKline(t, db, "000003.SZ", 8) // engine error
	seedKline(t, db, "000004.SZ", 8)

	if _, err := svc.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	ab, ap, as, ae := snapshotForecast()
	if d := ab - bb; d != 1 {
		t.Errorf("forecast_batches_total delta = %v, want 1", d)
	}
	if d := ap - bp; d != 2 {
		t.Errorf("forecast_records_processed_total delta = %v, want 2", d)
	}
	if d := as - bs; d != 1 {
		t.Errorf("forecast_records_skipped_total delta = %v, want 1", d)
	}
	if d := ae - be; d != 1 {
		t.Errorf("forecast_records_error_total delta = %v, want 1", d)
	}
}

// TestForecastMetricsWiring_EmptyCatalog runs a batch against
// an empty catalog. The batch still counts; per-record
// counters stay at 0.
func TestForecastMetricsWiring_EmptyCatalog(t *testing.T) {
	bb, bp, bs, be := snapshotForecast()

	db := newForecastDB(t)
	engine, err := forecast.NewEngine(forecast.EngineConfig{Horizon: 1}, staticForecastEngine(forecast.Prediction{}, nil))
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	svc := service.NewForecastService(db, engine, nil)

	if _, err := svc.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	ab, ap, as, ae := snapshotForecast()
	if d := ab - bb; d != 1 {
		t.Errorf("forecast_batches_total delta = %v, want 1 (empty catalog is still a batch)", d)
	}
	if d := ap - bp; d != 0 {
		t.Errorf("forecast_records_processed_total delta = %v, want 0", d)
	}
	if d := as - bs; d != 0 {
		t.Errorf("forecast_records_skipped_total delta = %v, want 0", d)
	}
	if d := ae - be; d != 0 {
		t.Errorf("forecast_records_error_total delta = %v, want 0", d)
	}
}
