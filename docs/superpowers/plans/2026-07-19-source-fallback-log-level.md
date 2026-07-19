# Source Fallback Log Level Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Stop expected `ErrNotImplemented` capability hand-offs from producing WARN logs while preserving fallback behavior and WARN visibility for real provider failures.

**Architecture:** Keep `source.Manager` and `IsTransient` unchanged. Add one private logging helper in `manager.go` that selects DEBUG for wrapped `ErrNotImplemented` and WARN for other transient failures, then use it for both primary and fallback attempts.

**Tech Stack:** Go 1.22+, Zap, `zaptest/observer`, standard `errors.Is`, Go testing.

---

### Task 1: Specify log-level behavior with Manager tests

**Files:**
- Modify: `server/source/source_test.go:1-191`

- [ ] **Step 1: Import the Zap observer test utilities**

Add `go.uber.org/zap/zapcore` and `go.uber.org/zap/zaptest/observer` beside the existing Zap import.

- [ ] **Step 2: Add a failing expected-capability-routing test**

Add a test that exercises the same three-provider shape as financial synchronization:

```go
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
```

- [ ] **Step 3: Add a real transient failure visibility test**

```go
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
```

- [ ] **Step 4: Run the focused tests and confirm RED**

Run:

```bash
cd server
go test ./source -run 'TestManager_(NotImplementedFallbacksLogDebugWithoutWarn|TransientProviderFailureStillLogsWarn)' -v
```

Expected: `TestManager_NotImplementedFallbacksLogDebugWithoutWarn` fails because the current primary path emits one WARN and no DEBUG records; the real transient test passes.

### Task 2: Implement capability-aware transient logging

**Files:**
- Modify: `server/source/manager.go:1-156`
- Modify: `server/source/errors.go:10-80`
- Test: `server/source/source_test.go`

- [ ] **Step 1: Add the private transient fallback logger**

Import standard `errors` in `manager.go`, then add:

```go
func logTransientFallback(log *zap.Logger, opName string, src Source, idx int, err error) {
	fields := []zap.Field{
		zap.String("op", opName),
		zap.String("source", src.Name()),
		zap.Error(err),
	}
	if idx >= 0 {
		fields = append(fields, zap.Int("idx", idx))
	}
	if errors.Is(err, ErrNotImplemented) {
		log.Debug("source op not supported, trying fallback", fields...)
		return
	}
	log.Warn("source op failed (transient), trying fallback", fields...)
}
```

- [ ] **Step 2: Use the helper for primary and fallback transient failures**

Replace the primary transient WARN block with:

```go
logTransientFallback(log, opName, primary, -1, err)
```

After a fallback returns a transient error and before updating `lastSource`, add:

```go
logTransientFallback(log, opName, fb, i, err)
```

Do not change permanent-error returns, success logging, or last-error tracking.

- [ ] **Step 3: Correct comments that classify `ErrNotImplemented` as permanent**

Update `manager.go` return documentation to say “first non-transient error” and update the package error classification in `errors.go` so `ErrNotImplemented` is described as a capability-routing signal: non-retryable on the same provider but transient for Manager fallback.

- [ ] **Step 4: Run focused tests and confirm GREEN**

Run:

```bash
cd server
go test ./source -run 'TestManager_(NotImplementedFallbacksLogDebugWithoutWarn|TransientProviderFailureStillLogsWarn|AllTransientsFailReturnsLastFallbackError)' -v
```

Expected: all selected tests pass; the existing last-fallback test still proves final error propagation.

- [ ] **Step 5: Run the source package suite**

Run: `go test ./source/...`

Expected: all source packages pass.

- [ ] **Step 6: Commit the behavior change**

```bash
git add server/source/manager.go server/source/errors.go server/source/source_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "fix(source): quiet expected capability fallbacks" -m "Unsupported provider operations are normal routing decisions, while real upstream failures still need warning-level visibility."
```

### Task 3: Verify the complete backend

**Files:**
- Verify only

- [ ] **Step 1: Format and check the diff**

Run:

```bash
gofmt -w server/source/manager.go server/source/errors.go server/source/source_test.go
git diff --check
```

Expected: no output from `git diff --check`.

- [ ] **Step 2: Run full verification**

Run:

```bash
cd server
go test ./...
go vet ./...
go build ./...
```

Expected: all commands exit 0.

- [ ] **Step 3: Confirm clean branch state**

Run: `git status --short`

Expected: no output.
