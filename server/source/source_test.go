package source_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"alphahunter/model"
	"alphahunter/source"
)

// mockSource is a deterministic Source for tests.
//
// Behavior is set per-method via the corresponding *Func field; if nil,
// the method returns ErrNoData. Tests can simulate transient errors
// (returns ErrSourceUnavailable, triggering fallback) and permanent
// errors (returns ErrNoData, no fallback).
type mockSource struct {
	name string

	HealthCheckFunc             func(ctx context.Context) error
	FetchStockListFunc          func(ctx context.Context) ([]model.Stock, error)
	FetchIndexListFunc          func(ctx context.Context) ([]model.IndexBasic, error)
	FetchIndustryListFunc       func(ctx context.Context) ([]model.Industry, error)
	FetchKlineDailyFunc         func(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error)
	FetchKline30MFunc           func(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error)
	FetchQuoteRealtimeFunc      func(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error)
	FetchFinancialBalanceFunc   func(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialBalance, error)
	FetchFinancialCashflowFunc  func(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialCashflow, error)
	FetchFinancialIncomeFunc    func(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIncome, error)
	FetchFinancialIndicatorFunc func(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIndicator, error)
	FetchTopListFunc            func(ctx context.Context, tradeDate time.Time) ([]model.TopList, error)
	FetchZtPoolFunc             func(ctx context.Context, tradeDate time.Time) ([]model.ZtPool, error)
	FetchDepthFunc              func(ctx context.Context, tsCode string) ([]model.DepthSnapshot, error)
	FetchLargeOrderFunc         func(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error)
	FetchPerFillFunc            func(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error)
	FetchPerTickFunc            func(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error)
}

func (m *mockSource) Name() string { return m.name }
func (m *mockSource) HealthCheck(ctx context.Context) error {
	if m.HealthCheckFunc == nil {
		return nil
	}
	return m.HealthCheckFunc(ctx)
}
func (m *mockSource) FetchStockList(ctx context.Context) ([]model.Stock, error) {
	if m.FetchStockListFunc == nil {
		return nil, source.ErrNoData
	}
	return m.FetchStockListFunc(ctx)
}
func (m *mockSource) FetchIndexList(ctx context.Context) ([]model.IndexBasic, error) {
	if m.FetchIndexListFunc == nil {
		return nil, source.ErrNoData
	}
	return m.FetchIndexListFunc(ctx)
}
func (m *mockSource) FetchIndustryList(ctx context.Context) ([]model.Industry, error) {
	if m.FetchIndustryListFunc == nil {
		return nil, source.ErrNoData
	}
	return m.FetchIndustryListFunc(ctx)
}
func (m *mockSource) FetchKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
	if m.FetchKlineDailyFunc == nil {
		return nil, source.ErrNoData
	}
	return m.FetchKlineDailyFunc(ctx, tsCode, start, end)
}
func (m *mockSource) FetchKline30M(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error) {
	if m.FetchKline30MFunc == nil {
		return nil, source.ErrNoData
	}
	return m.FetchKline30MFunc(ctx, tsCode, tradeDate)
}
func (m *mockSource) FetchQuoteRealtime(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
	if m.FetchQuoteRealtimeFunc == nil {
		return nil, source.ErrNoData
	}
	return m.FetchQuoteRealtimeFunc(ctx, tsCodes)
}
func (m *mockSource) FetchFinancialBalance(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialBalance, error) {
	if m.FetchFinancialBalanceFunc == nil {
		return nil, source.ErrNoData
	}
	return m.FetchFinancialBalanceFunc(ctx, tsCode, period)
}
func (m *mockSource) FetchFinancialCashflow(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialCashflow, error) {
	if m.FetchFinancialCashflowFunc == nil {
		return nil, source.ErrNoData
	}
	return m.FetchFinancialCashflowFunc(ctx, tsCode, period)
}
func (m *mockSource) FetchFinancialIncome(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIncome, error) {
	if m.FetchFinancialIncomeFunc == nil {
		return nil, source.ErrNoData
	}
	return m.FetchFinancialIncomeFunc(ctx, tsCode, period)
}
func (m *mockSource) FetchFinancialIndicator(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIndicator, error) {
	if m.FetchFinancialIndicatorFunc == nil {
		return nil, source.ErrNoData
	}
	return m.FetchFinancialIndicatorFunc(ctx, tsCode, period)
}
func (m *mockSource) FetchTopList(ctx context.Context, tradeDate time.Time) ([]model.TopList, error) {
	if m.FetchTopListFunc == nil {
		return nil, source.ErrNotImplemented
	}
	return m.FetchTopListFunc(ctx, tradeDate)
}
func (m *mockSource) FetchZtPool(ctx context.Context, tradeDate time.Time) ([]model.ZtPool, error) {
	if m.FetchZtPoolFunc == nil {
		return nil, source.ErrNotImplemented
	}
	return m.FetchZtPoolFunc(ctx, tradeDate)
}
func (m *mockSource) FetchDepth(ctx context.Context, tsCode string) ([]model.DepthSnapshot, error) {
	if m.FetchDepthFunc == nil {
		return nil, source.ErrNotImplemented
	}
	return m.FetchDepthFunc(ctx, tsCode)
}
func (m *mockSource) FetchLargeOrder(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	if m.FetchLargeOrderFunc == nil {
		return nil, source.ErrNotImplemented
	}
	return m.FetchLargeOrderFunc(ctx, tsCode, since)
}
func (m *mockSource) FetchPerFill(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	if m.FetchPerFillFunc == nil {
		return nil, source.ErrNotImplemented
	}
	return m.FetchPerFillFunc(ctx, tsCode, since)
}
func (m *mockSource) FetchPerTick(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	if m.FetchPerTickFunc == nil {
		return nil, source.ErrNotImplemented
	}
	return m.FetchPerTickFunc(ctx, tsCode, since)
}

// Compile-time check: mockSource implements Source.
var _ source.Source = (*mockSource)(nil)

// ---- tests ----

func TestManager_PrimarySuccess(t *testing.T) {
	primary := &mockSource{name: "primary"}
	primary.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return []model.Stock{{ID: 1, TSCode: "000001.SZ", Symbol: "000001", Name: "PingAn", Market: "SZ"}}, nil
	}
	fb := &mockSource{name: "fallback-should-not-be-called"}

	m := source.NewManager(primary, []source.Source{fb}, zap.NewNop())
	got, err := m.FetchStockList(context.Background())
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	if len(got) != 1 || got[0].TSCode != "000001.SZ" {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestManager_TransientFallback(t *testing.T) {
	primary := &mockSource{name: "primary-flaky"}
	primary.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return nil, source.ErrSourceUnavailable // transient
	}
	fb := &mockSource{name: "fallback-ok"}
	fb.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return []model.Stock{{ID: 2, TSCode: "600000.SH"}}, nil
	}

	m := source.NewManager(primary, []source.Source{fb}, zap.NewNop())
	got, err := m.FetchStockList(context.Background())
	if err != nil {
		t.Fatalf("expected fallback success, got err: %v", err)
	}
	if got[0].TSCode != "600000.SH" {
		t.Fatalf("fallback result not returned: %+v", got)
	}
}

func TestManager_NotImplementedFallbacksLogDebugWithoutWarn(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	logger := zap.New(core)

	primary := &mockSource{name: "tencent"}
	primary.FetchFinancialBalanceFunc = func(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
		return nil, source.Wrap("FetchFinancialBalance", source.ErrNotImplemented)
	}
	firstFallback := &mockSource{name: "akshare"}
	firstFallback.FetchFinancialBalanceFunc = func(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
		return nil, source.Wrap("FetchFinancialBalance", source.ErrNotImplemented)
	}
	finalFallback := &mockSource{name: "tushare"}
	finalFallback.FetchFinancialBalanceFunc = func(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
		return []model.FinancialBalance{{TSCode: "000001.SZ"}}, nil
	}

	mgr := source.NewManager(primary, []source.Source{firstFallback, finalFallback}, logger)
	rows, err := mgr.FetchFinancialBalance(context.Background(), "000001.SZ", time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC))
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	if got := logs.FilterLevelExact(zapcore.WarnLevel).Len(); got != 0 {
		t.Fatalf("warn logs=%d, want 0: %v", got, logs.FilterLevelExact(zapcore.WarnLevel).All())
	}
	if got := logs.FilterLevelExact(zapcore.DebugLevel).Len(); got != 2 {
		t.Fatalf("debug logs=%d, want 2: %v", got, logs.FilterLevelExact(zapcore.DebugLevel).All())
	}
}

func TestManager_TransientProviderFailureStillLogsWarn(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	primary := &mockSource{name: "tencent"}
	primary.FetchStockListFunc = func(context.Context) ([]model.Stock, error) {
		return nil, source.ErrSourceUnavailable
	}
	fallback := &mockSource{name: "akshare"}
	fallback.FetchStockListFunc = func(context.Context) ([]model.Stock, error) {
		return []model.Stock{{TSCode: "000001.SZ"}}, nil
	}

	mgr := source.NewManager(primary, []source.Source{fallback}, zap.New(core))
	if _, err := mgr.FetchStockList(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := logs.FilterLevelExact(zapcore.WarnLevel).Len(); got != 1 {
		t.Fatalf("warn logs=%d, want 1: %v", got, logs.FilterLevelExact(zapcore.WarnLevel).All())
	}
}

func TestManager_PermanentErrorNoFallback(t *testing.T) {
	primary := &mockSource{name: "primary-nodata"}
	primary.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return nil, source.ErrNoData // permanent
	}
	fbCalled := false
	fb := &mockSource{name: "fallback-should-not-be-called"}
	fb.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		fbCalled = true
		return nil, nil
	}

	m := source.NewManager(primary, []source.Source{fb}, zap.NewNop())
	_, err := m.FetchStockList(context.Background())
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("expected ErrNoData, got %v", err)
	}
	if fbCalled {
		t.Fatal("fallback should not be tried on permanent error")
	}
}

func TestManager_PermissionDeniedNoFallback(t *testing.T) {
	primary := &mockSource{name: "tushare"}
	primary.FetchFinancialBalanceFunc = func(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
		return nil, source.Wrap("tushare[40203]: no permission", source.ErrPermissionDenied)
	}
	fallbackCalled := false
	fallback := &mockSource{name: "fallback-should-not-be-called"}
	fallback.FetchFinancialBalanceFunc = func(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
		fallbackCalled = true
		return nil, nil
	}

	mgr := source.NewManager(primary, []source.Source{fallback}, zap.NewNop())
	_, err := mgr.FetchFinancialBalance(context.Background(), "000001.SZ", time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, source.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied, got %v", err)
	}
	if fallbackCalled {
		t.Fatal("fallback should not be tried on permission denial")
	}
}

func TestManager_AllTransientsFailReturnsLastFallbackError(t *testing.T) {
	primary := &mockSource{name: "primary-down"}
	primary.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return nil, source.ErrRateLimited
	}
	fb := &mockSource{name: "fallback-down"}
	fb.FetchStockListFunc = func(ctx context.Context) ([]model.Stock, error) {
		return nil, source.ErrSourceUnavailable
	}

	m := source.NewManager(primary, []source.Source{fb}, zap.NewNop())
	_, err := m.FetchStockList(context.Background())
	if err == nil {
		t.Fatal("expected error after all sources failed")
	}
	if !errors.Is(err, source.ErrSourceUnavailable) {
		t.Fatalf("expected wrapped fallback ErrSourceUnavailable, got %v", err)
	}
	if !strings.Contains(err.Error(), "fallback-down") {
		t.Fatalf("expected fallback source name in error, got %v", err)
	}
}

func TestManager_NilPrimaryPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic when primary is nil")
		}
	}()
	_ = source.NewManager(nil, nil, nil)
}

func TestErrors_IsRetryable(t *testing.T) {
	if !source.IsRetryable(source.ErrSourceUnavailable) {
		t.Fatal("ErrSourceUnavailable should be retryable")
	}
	if !source.IsRetryable(source.ErrRateLimited) {
		t.Fatal("ErrRateLimited should be retryable")
	}
	if source.IsRetryable(source.ErrNoData) {
		t.Fatal("ErrNoData should NOT be retryable")
	}
	if source.IsRetryable(source.ErrNotImplemented) {
		t.Fatal("ErrNotImplemented should NOT be retryable")
	}
}

func TestErrors_IsTransient(t *testing.T) {
	if !source.IsTransient(source.ErrInvalidResponse) {
		t.Fatal("ErrInvalidResponse should be transient")
	}
	if source.IsTransient(source.ErrNoData) {
		t.Fatal("ErrNoData should NOT be transient")
	}
	if source.IsTransient(source.ErrPermissionDenied) {
		t.Fatal("ErrPermissionDenied should NOT be transient")
	}
	if source.IsRetryable(source.ErrPermissionDenied) {
		t.Fatal("ErrPermissionDenied should NOT be retryable")
	}
}

func TestErrors_Wrap(t *testing.T) {
	err := source.Wrap("FetchStockList", source.ErrRateLimited)
	if !errors.Is(err, source.ErrRateLimited) {
		t.Fatalf("Wrap should preserve errors.Is, got %v", err)
	}
	if err.Error() == "" {
		t.Fatal("wrapped error should have non-empty message")
	}
}

func TestManager_HealthReport(t *testing.T) {
	primary := &mockSource{name: "primary"}
	primary.HealthCheckFunc = func(ctx context.Context) error { return source.ErrSourceUnavailable }

	fb1 := &mockSource{name: "fb1"}
	fb1.HealthCheckFunc = func(ctx context.Context) error { return nil }
	fb2 := &mockSource{name: "fb2"}
	fb2.HealthCheckFunc = func(ctx context.Context) error { return source.ErrSourceUnavailable }

	m := source.NewManager(primary, []source.Source{fb1, fb2}, zap.NewNop())
	r := m.HealthReport(context.Background())
	if r.Primary != "primary" {
		t.Fatalf("expected primary name, got %q", r.Primary)
	}
	if r.PrimaryOK {
		t.Fatal("primary should NOT be OK")
	}
	if r.PrimaryErr == "" {
		t.Fatal("primary should have an error message")
	}
	if len(r.Fallback) != 2 {
		t.Fatalf("expected 2 fallback entries, got %d", len(r.Fallback))
	}
	if !r.Fallback[0].OK {
		t.Fatal("fb1 should be OK")
	}
	if r.Fallback[1].OK {
		t.Fatal("fb2 should NOT be OK")
	}
	if r.Fallback[1].Err == "" {
		t.Fatal("fb2 should have an error message")
	}
}

// ---- G22.11 capability-aware fallback tests ----
//
// Before G22.11, ErrNotImplemented was lumped with other transient
// errors for the purpose of the final "exhausted all sources, last
// err from <X>" message. With two stubs (tencent + tushare) and
// one real source (akshare), an akshare outage produced a misleading
// "last err from tushare: not implemented" log line — the operator
// couldn't tell that the real failure was upstream.

// G22.11: a NotImplemented source must NOT contaminate the final
// "exhausted" error — the message should point at the source that
// ACTUALLY tried to serve the request. Pattern: stub → fail → stub.
func TestManager_CapabilitySkipDoesNotPolluteLastErr(t *testing.T) {
	primary := &mockSource{name: "tencent-stub"}
	primary.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
	}
	fb1 := &mockSource{name: "akshare-down"}
	fb1.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill:source http: source unavailable", source.ErrSourceUnavailable)
	}
	fb2 := &mockSource{name: "tushare-stub"}
	fb2.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
	}

	mgr := source.NewManager(primary, []source.Source{fb1, fb2}, zap.NewNop())
	_, err := mgr.FetchPerFill(context.Background(), "000001.SZ", time.Now())
	if err == nil {
		t.Fatal("expected error after all real sources failed")
	}
	// The exhausted message must point at the source that ACTUALLY
	// failed (akshare-down), not the trailing stub (tushare-stub).
	if !strings.Contains(err.Error(), "akshare-down") {
		t.Fatalf("expected 'akshare-down' in error, got: %v", err)
	}
	if strings.Contains(err.Error(), "tushare-stub") {
		t.Fatalf("'tushare-stub' should NOT be mentioned (it was a capability skip, not a real failure), got: %v", err)
	}
	// The wrapped error should still be the akshare SourceUnavailable.
	if !errors.Is(err, source.ErrSourceUnavailable) {
		t.Fatalf("expected wrapped ErrSourceUnavailable from akshare, got: %v", err)
	}
}

// G22.11: when EVERY source (primary + all fallbacks) is just a
// stub for this op, the chain has no real attempt at all. The
// final error must say so explicitly instead of "exhausted last
// err from <last stub>: not implemented" (which made it look like
// the real attempt failed when there was none).
func TestManager_AllCapabilitySkippedReturnsNoImplError(t *testing.T) {
	primary := &mockSource{name: "tencent-stub"}
	primary.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
	}
	fb1 := &mockSource{name: "akshare-stub"}
	fb1.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
	}
	fb2 := &mockSource{name: "tushare-stub"}
	fb2.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
	}

	mgr := source.NewManager(primary, []source.Source{fb1, fb2}, zap.NewNop())
	_, err := mgr.FetchPerFill(context.Background(), "000001.SZ", time.Now())
	if err == nil {
		t.Fatal("expected error when no source implements the op")
	}
	// G22.11 signature: the message is a clear "no source implements"
	// rather than the misleading "exhausted last from <stub>".
	if !strings.Contains(err.Error(), "no source implements") {
		t.Fatalf("expected 'no source implements' in error, got: %v", err)
	}
	if !strings.Contains(err.Error(), "FetchPerFill") {
		t.Fatalf("expected op name 'FetchPerFill' in error, got: %v", err)
	}
	if !errors.Is(err, source.ErrNotImplemented) {
		t.Fatalf("expected wrapped ErrNotImplemented, got: %v", err)
	}
}

// G22.11: end-to-end replica of the 21:40 cold-poll log spam
// (large_order_poll_cold: perfill fetch failed ... exhausted
// all sources, last err from tushare: source FetchPerFill:
// not implemented). The fix: lastErr must point at akshare
// (the only real implementer) when it fails transiently, not
// at tushare (a capability skip that shouldn't be in the
// "exhausted" tally).
func TestManager_PerFillColdPollExhaustedPointsAtRealFailure(t *testing.T) {
	primary := &mockSource{name: "tencent"}
	primary.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
	}
	akshare := &mockSource{name: "akshare"}
	akshare.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill:source http: source unavailable: source unavailable", source.ErrSourceUnavailable)
	}
	tushare := &mockSource{name: "tushare"}
	tushare.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
	}

	mgr := source.NewManager(primary, []source.Source{akshare, tushare}, zap.NewNop())
	_, err := mgr.FetchPerFill(context.Background(), "600499.SH", time.Now())
	if err == nil {
		t.Fatal("expected error")
	}
	// The production log line was: "source op FetchPerFill
	// exhausted all sources, last err from tushare: source
	// FetchPerFill: not implemented". After G22.11 it must
	// be: "last err from akshare: source FetchPerFill:source
	// http: source unavailable".
	if !strings.Contains(err.Error(), "last err from akshare") {
		t.Fatalf("expected 'last err from akshare' (the real failure), got: %v", err)
	}
	if strings.Contains(err.Error(), "last err from tushare") {
		t.Fatalf("'last err from tushare' is misleading (it was a capability skip), got: %v", err)
	}
}

// G22.11: a NotImplemented source must NOT log a Warn — only
// Debug. This is a regression guard: the production 21:40
// incident was visible because of Warn-level spam, and the
// fix should keep NotImplemented at Debug so operators can
// still see the routing decision on first boot without
// high-frequency noise.
func TestManager_NotImplementedLogsDebugNotWarn(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	logger := zap.New(core)

	primary := &mockSource{name: "tencent-stub"}
	primary.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
	}
	akshare := &mockSource{name: "akshare"}
	akshare.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill:source http: source unavailable", source.ErrSourceUnavailable)
	}
	tushare := &mockSource{name: "tushare-stub"}
	tushare.FetchPerFillFunc = func(context.Context, string, time.Time) ([]model.LargeOrder, error) {
		return nil, source.Wrap("FetchPerFill", source.ErrNotImplemented)
	}

	mgr := source.NewManager(primary, []source.Source{akshare, tushare}, logger)
	_, _ = mgr.FetchPerFill(context.Background(), "000001.SZ", time.Now())

	// Expected log shape:
	//   2× Debug "source op not supported, trying fallback" (tencent + tushare)
	//   1× Warn  "source op failed (transient), trying fallback" (akshare — the real failure)
	// The "exhausted" message is *not* logged here — the manager
	// returns it as the call's err, and the job layer logs it
	// via zap.Error(err). Keeping the manager silent on exhaustion
	// avoids double-logging when a job processes thousands of codes
	// per tick (e.g. large_order_poll_cold: 5400 codes × 5min).
	if got := logs.FilterLevelExact(zapcore.WarnLevel).Len(); got != 1 {
		t.Fatalf("warn logs=%d, want 1 (akshare transient; tushare/tencent stubs must NOT log Warn): %v",
			got, logs.FilterLevelExact(zapcore.WarnLevel).All())
	}
	if got := logs.FilterLevelExact(zapcore.DebugLevel).Len(); got != 2 {
		t.Fatalf("debug logs=%d, want 2 (tencent + tushare NotImpl): %v",
			got, logs.FilterLevelExact(zapcore.DebugLevel).All())
	}
}
