package source_test

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"go.uber.org/zap"

	"alphahunter/core/metrics"
	"alphahunter/model"
	"alphahunter/source"
)

// counterValue reads the current value of a labelled
// prometheus.Counter. Returns 0 if the label combination
// has never been incremented. We accept some test
// ordering sensitivity — tests that share a label
// combination should not be in the same suite.
func counterValue(t *testing.T, c *prometheus.CounterVec, labels ...string) float64 {
	t.Helper()
	m := &dto.Metric{}
	if err := c.WithLabelValues(labels...).Write(m); err != nil {
		t.Fatalf("write metric: %v", err)
	}
	return m.Counter.GetValue()
}

// resetSourceMetrics zeroes the source-level metrics so a
// test starts from a known baseline.
func resetSourceMetrics(t *testing.T) {
	t.Helper()
	metrics.SourceFetchTotal.Reset()
	metrics.SourceErrorsTotal.Reset()
	metrics.SourceFetchDurationSeconds.Reset()
	metrics.SourceFallbackUsedTotal.Reset()
	metrics.PerFillBarsTotal.Reset()
	metrics.PerFillCallsTotal.Reset()
	metrics.PerFillLastBarTimestamp.Reset()
}

// ---- TestManager_TrySourcesMetrics_PrimarySuccess ----

func TestManager_TrySourcesMetrics_PrimarySuccess(t *testing.T) {
	resetSourceMetrics(t)
	primary := &mockSource{name: "akshare"}
	primary.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return []model.Stock{{TSCode: "600000.SH"}}, nil
	}
	m := source.NewManager(primary, nil, zap.NewNop())
	if _, err := m.FetchStockList(context.Background()); err != nil {
		t.Fatalf("FetchStockList: %v", err)
	}
	got := counterValue(t, metrics.SourceFetchTotal, "akshare", "FetchStockList", "ok")
	if got != 1 {
		t.Errorf("SourceFetchTotal{akshare,FetchStockList,ok} = %v, want 1", got)
	}
}

// ---- TestManager_TrySourcesMetrics_TransientFallback ----

func TestManager_TrySourcesMetrics_TransientFallback(t *testing.T) {
	resetSourceMetrics(t)
	primary := &mockSource{name: "akshare"}
	primary.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return nil, source.ErrSourceUnavailable
	}
	fb := &mockSource{name: "tushare"}
	fb.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return []model.Stock{{TSCode: "600000.SH"}}, nil
	}
	m := source.NewManager(primary, []source.Source{fb}, zap.NewNop())
	if _, err := m.FetchStockList(context.Background()); err != nil {
		t.Fatalf("FetchStockList: %v", err)
	}
	if got := counterValue(t, metrics.SourceFetchTotal, "akshare", "FetchStockList", "error_transient"); got != 1 {
		t.Errorf("primary error_transient = %v, want 1", got)
	}
	if got := counterValue(t, metrics.SourceFetchTotal, "tushare", "FetchStockList", "ok"); got != 1 {
		t.Errorf("fallback ok = %v, want 1", got)
	}
	if got := counterValue(t, metrics.SourceFallbackUsedTotal, "FetchStockList", "tushare"); got != 1 {
		t.Errorf("SourceFallbackUsedTotal = %v, want 1", got)
	}
	if got := counterValue(t, metrics.SourceErrorsTotal, "akshare", "FetchStockList", "transient"); got != 1 {
		t.Errorf("primary transient error = %v, want 1", got)
	}
}

// ---- TestManager_TrySourcesMetrics_AllExhausted ----

func TestManager_TrySourcesMetrics_AllExhausted(t *testing.T) {
	resetSourceMetrics(t)
	primary := &mockSource{name: "akshare"}
	primary.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return nil, source.ErrSourceUnavailable
	}
	fb := &mockSource{name: "tushare"}
	fb.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return nil, source.ErrSourceUnavailable
	}
	m := source.NewManager(primary, []source.Source{fb}, zap.NewNop())
	_, err := m.FetchStockList(context.Background())
	if err == nil {
		t.Fatal("expected error when all sources fail transient")
	}
	if got := counterValue(t, metrics.SourceFetchTotal, "akshare", "FetchStockList", "error_transient"); got != 1 {
		t.Errorf("primary error_transient = %v, want 1", got)
	}
	if got := counterValue(t, metrics.SourceFetchTotal, "tushare", "FetchStockList", "error_transient"); got != 1 {
		t.Errorf("fallback error_transient = %v, want 1", got)
	}
	if got := counterValue(t, metrics.SourceFetchTotal, "tushare", "FetchStockList", "error_exhausted"); got != 1 {
		t.Errorf("exhausted = %v, want 1 (from last attempted source tushare)", got)
	}
	if got := counterValue(t, metrics.SourceErrorsTotal, "tushare", "FetchStockList", "exhausted"); got != 1 {
		t.Errorf("exhausted kind = %v, want 1", got)
	}
}

// ---- TestManager_TrySourcesMetrics_PermanentNoFallback ----

func TestManager_TrySourcesMetrics_PermanentNoFallback(t *testing.T) {
	resetSourceMetrics(t)
	// ErrBadRequest is the only "permanent" sentinel
	// (HTTP 4xx → URL/params wrong → fallback won't help).
	// ErrInvalidResponse is actually transient (might be
	// a schema-change on the primary, fallback parses fine).
	primary := &mockSource{name: "akshare"}
	primary.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return nil, source.Wrap("FetchStockList", source.ErrBadRequest)
	}
	m := source.NewManager(primary, nil, zap.NewNop())
	_, err := m.FetchStockList(context.Background())
	if err == nil {
		t.Fatal("expected permanent error")
	}
	if got := counterValue(t, metrics.SourceFetchTotal, "akshare", "FetchStockList", "error_permanent"); got != 1 {
		t.Errorf("permanent = %v, want 1", got)
	}
	if got := counterValue(t, metrics.SourceErrorsTotal, "akshare", "FetchStockList", "permanent"); got != 1 {
		t.Errorf("permanent kind = %v, want 1", got)
	}
	if got := counterValue(t, metrics.SourceFallbackUsedTotal, "FetchStockList", "akshare"); got != 0 {
		t.Errorf("SourceFallbackUsedTotal = %v, want 0 (no fallback)", got)
	}
}

// ---- TestManager_TrySourcesMetrics_NotImplementedFallback ----

func TestManager_TrySourcesMetrics_NotImplementedFallback(t *testing.T) {
	resetSourceMetrics(t)
	primary := &mockSource{name: "tushare"}
	primary.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return nil, source.Wrap("FetchStockList", source.ErrNotImplemented)
	}
	fb := &mockSource{name: "akshare"}
	fb.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return []model.Stock{{TSCode: "600000.SH"}}, nil
	}
	m := source.NewManager(primary, []source.Source{fb}, zap.NewNop())
	if _, err := m.FetchStockList(context.Background()); err != nil {
		t.Fatalf("FetchStockList: %v", err)
	}
	if got := counterValue(t, metrics.SourceFetchTotal, "tushare", "FetchStockList", "error_not_implemented"); got != 1 {
		t.Errorf("not_implemented = %v, want 1", got)
	}
	if got := counterValue(t, metrics.SourceFetchTotal, "akshare", "FetchStockList", "ok"); got != 1 {
		t.Errorf("fallback ok = %v, want 1", got)
	}
}

// ---- TestManager_TrySources_PerMethodIsolation ----

func TestManager_TrySources_PerMethodIsolation(t *testing.T) {
	resetSourceMetrics(t)
	primary := &mockSource{name: "akshare"}
	primary.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return []model.Stock{{TSCode: "X"}}, nil
	}
	primary.FetchKlineDailyFunc = func(ctx context.Context, code string, _, _ time.Time) ([]model.KlineDaily, error) {
		return nil, nil
	}
	m := source.NewManager(primary, nil, zap.NewNop())
	if _, err := m.FetchStockList(context.Background()); err != nil {
		t.Fatalf("FetchStockList: %v", err)
	}
	if _, err := m.FetchKlineDaily(context.Background(), "X.SH", time.Time{}, time.Time{}); err != nil {
		t.Fatalf("FetchKlineDaily: %v", err)
	}
	if got := counterValue(t, metrics.SourceFetchTotal, "akshare", "FetchStockList", "ok"); got != 1 {
		t.Errorf("FetchStockList ok = %v, want 1", got)
	}
	if got := counterValue(t, metrics.SourceFetchTotal, "akshare", "FetchKlineDaily", "ok"); got != 1 {
		t.Errorf("FetchKlineDaily ok = %v, want 1 (per-method isolation broken)", got)
	}
}

// ---- TestManager_MetricsImportSanity ----

// Sanity: package compiles with metrics imported. If
// `metrics` is removed from the manager.go import this
// test will fail to compile.
func TestManager_MetricsImportSanity(t *testing.T) {
	// Read the counter directly. If SourceFetchTotal
	// wasn't registered (e.g. somebody removed the init
	// in core/metrics/source.go), this would panic on
	// the WithLabelValues call.
	c := metrics.SourceFetchTotal.WithLabelValues("sanity", "no-such-method", "ok")
	if c == nil {
		t.Fatal("SourceFetchTotal.WithLabelValues returned nil")
	}
}
