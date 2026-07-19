# Financial Permission Fail-Fast Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Stop `financial_sync` after the first explicit Tushare permission denial while preserving best-effort handling for ordinary data failures.

**Architecture:** Add a permanent source sentinel, classify the two known Tushare permission codes at the HTTP boundary, and let the Manager's existing permanent-error path return it unchanged. Give that sentinel priority inside the financial work loop so the scheduler receives one actionable failure and no later datasets or stocks are requested.

**Tech Stack:** Go 1.22+, `errors.Is`, `net/http/httptest`, GORM test database, standard `testing` package.

---

### Task 1: Define the permanent source error contract

**Files:**
- Modify: `server/source/errors.go`
- Test: `server/source/source_test.go`

- [x] **Step 1: Write failing source and Manager tests**

Extend `TestErrors_IsTransient` with:

```go
if source.IsTransient(source.ErrPermissionDenied) {
	t.Fatal("ErrPermissionDenied should NOT be transient")
}
if source.IsRetryable(source.ErrPermissionDenied) {
	t.Fatal("ErrPermissionDenied should NOT be retryable")
}
```

Add this Manager regression test:

```go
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
```

- [x] **Step 2: Run the focused tests and verify RED**

Run:

```bash
cd server
go test ./source -run 'TestErrors_IsTransient|TestManager_PermissionDeniedNoFallback' -count=1
```

Expected: compilation fails because `source.ErrPermissionDenied` is undefined.

- [x] **Step 3: Add the minimal permanent sentinel**

Add this declaration to the shared error block in `server/source/errors.go` and document it in the permanent-error section:

```go
// ErrPermissionDenied — credentials are valid enough to reach the provider,
// but the account cannot access the requested interface. Retrying or trying
// another request through the same account will not fix the configuration.
ErrPermissionDenied = errors.New("permission denied")
```

Do not add it to either `IsRetryable` or `IsTransient`.

- [x] **Step 4: Run focused tests and verify GREEN**

Run:

```bash
cd server
go test ./source -run 'TestErrors_IsTransient|TestManager_PermissionDeniedNoFallback' -count=1
```

Expected: PASS.

- [x] **Step 5: Commit the source contract**

```bash
git add server/source/errors.go server/source/source_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'feat(source): classify permission denial as permanent'
```

### Task 2: Classify explicit Tushare permission responses

**Files:**
- Modify: `server/source/tushare/client.go`
- Test: `server/source/tushare/tushare_test.go`

- [x] **Step 1: Write failing response-classification tests**

Add a table-driven HTTP-level test:

```go
func TestClient_PermissionDeniedCodes(t *testing.T) {
	for _, code := range []int{40203, 2002} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			srv := newFakeServer(map[string]func(http.ResponseWriter, apiRequest){
				"balancesheet": func(w http.ResponseWriter, _ apiRequest) {
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(errJSON(code, "no permission")))
				},
			})
			defer srv.Close()

			s := NewWithConfig(DefaultClientConfig("test-token"), zap.NewNop())
			s.client.baseURL = srv.URL
			_, err := s.client.Call(context.Background(), "balancesheet", nil, "")
			if !errors.Is(err, source.ErrPermissionDenied) {
				t.Fatalf("code %d: expected ErrPermissionDenied, got %v", code, err)
			}
			if source.IsTransient(err) {
				t.Fatalf("code %d: permission denial must be permanent", code)
			}
		})
	}
}
```

Add `errors` and `strconv` to the test imports. Strengthen `TestClient_NonZeroCode`:

```go
if !errors.Is(err, source.ErrInvalidResponse) {
	t.Fatalf("expected ErrInvalidResponse, got %v", err)
}
if !source.IsTransient(err) {
	t.Fatalf("unmapped api error should remain transient, got %v", err)
}
```

- [x] **Step 2: Run the focused tests and verify RED**

Run:

```bash
cd server
go test ./source/tushare -run 'TestClient_PermissionDeniedCodes|TestClient_NonZeroCode' -count=1
```

Expected: permission-code cases fail because they still match `ErrInvalidResponse` rather than `ErrPermissionDenied`.

- [x] **Step 3: Add the minimal Tushare classifier**

Add this helper in `server/source/tushare/client.go`:

```go
func classifyAPIError(code int) error {
	switch code {
	case 40203, 2002:
		return source.ErrPermissionDenied
	default:
		return source.ErrInvalidResponse
	}
}
```

Replace the non-zero response branch with:

```go
if apiResp.Code != 0 {
	return nil, source.Wrap(
		fmt.Sprintf("tushare[%d]: %s", apiResp.Code, apiResp.Msg),
		classifyAPIError(apiResp.Code),
	)
}
```

- [x] **Step 4: Run focused tests and verify GREEN**

Run:

```bash
cd server
go test ./source/tushare -run 'TestClient_PermissionDeniedCodes|TestClient_NonZeroCode' -count=1
```

Expected: PASS.

- [x] **Step 5: Commit the provider classification**

```bash
git add server/source/tushare/client.go server/source/tushare/tushare_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'fix(tushare): identify financial permission errors'
```

### Task 3: Stop financial synchronization on permission denial

**Files:**
- Modify: `server/jobs/financial_sync.go`
- Test: `server/jobs/financial_sync_test.go`

- [x] **Step 1: Write the failing job regression test**

Add:

```go
func TestFinancialSync_PermissionDeniedStopsImmediately(t *testing.T) {
	db := newTestDB(t)
	seedFinancialStocks(t, db, "000001.SZ", "000002.SZ")
	mock := successfulFinancialSource()
	mock.balance = func(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
		return nil, source.Wrap("tushare[40203]: no permission", source.ErrPermissionDenied)
	}

	records, err := runFinancialJob(t, mock, db)
	if !errors.Is(err, source.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied, got %v", err)
	}
	if records != 0 {
		t.Fatalf("records = %d, want 0", records)
	}
	if len(mock.calls) != 1 {
		t.Fatalf("calls = %v, want only the first balance request", mock.calls)
	}
	if want := "000001.SZ/2026-06-30/balance"; mock.calls[0] != want {
		t.Fatalf("first call = %q, want %q", mock.calls[0], want)
	}
	assertTableCounts(t, db, map[string]int64{
		"financial_balance":   0,
		"financial_cashflow":  0,
		"financial_income":    0,
		"financial_indicator": 0,
	})
}
```

- [x] **Step 2: Run the job test and verify RED**

Run:

```bash
cd server
go test ./jobs -run TestFinancialSync_PermissionDeniedStopsImmediately -count=1
```

Expected: FAIL because all four datasets and both stocks are still requested.

- [x] **Step 3: Give permission failures priority in the work loop**

Replace `appendFailure` with:

```go
recordFailure := func(code string, period time.Time, dataset string, err error) error {
	if errors.Is(err, source.ErrNoData) {
		return nil
	}
	wrapped := fmt.Errorf("%s %s %s: %w",
		code, period.Format("2006-01-02"), dataset, err)
	if errors.Is(err, source.ErrPermissionDenied) {
		return wrapped
	}
	errs = append(errs, wrapped)
	return nil
}
```

For each of balance, cashflow, income, and indicator, replace both fetch and upsert failure calls with this complete control-flow shape, using the dataset names already present in the function:

```go
if err != nil {
	if fatalErr := recordFailure(item.code, item.period, "balance", err); fatalErr != nil {
		return rowsAffected, fatalErr
	}
} else if n, upsertErr := upsertFinancialBalance(ctx, db, rows); upsertErr != nil {
	if fatalErr := recordFailure(item.code, item.period, "balance upsert", upsertErr); fatalErr != nil {
		return rowsAffected, fatalErr
	}
} else {
	rowsAffected += n
}
```

```go
if err != nil {
	if fatalErr := recordFailure(item.code, item.period, "cashflow", err); fatalErr != nil {
		return rowsAffected, fatalErr
	}
} else if n, upsertErr := upsertFinancialCashflow(ctx, db, rows); upsertErr != nil {
	if fatalErr := recordFailure(item.code, item.period, "cashflow upsert", upsertErr); fatalErr != nil {
		return rowsAffected, fatalErr
	}
} else {
	rowsAffected += n
}
```

```go
if err != nil {
	if fatalErr := recordFailure(item.code, item.period, "income", err); fatalErr != nil {
		return rowsAffected, fatalErr
	}
} else if n, upsertErr := upsertFinancialIncome(ctx, db, rows); upsertErr != nil {
	if fatalErr := recordFailure(item.code, item.period, "income upsert", upsertErr); fatalErr != nil {
		return rowsAffected, fatalErr
	}
} else {
	rowsAffected += n
}
```

```go
if err != nil {
	if fatalErr := recordFailure(item.code, item.period, "indicator", err); fatalErr != nil {
		return rowsAffected, fatalErr
	}
} else if n, upsertErr := upsertFinancialIndicator(ctx, db, rows); upsertErr != nil {
	if fatalErr := recordFailure(item.code, item.period, "indicator upsert", upsertErr); fatalErr != nil {
		return rowsAffected, fatalErr
	}
} else {
	rowsAffected += n
}
```

- [x] **Step 4: Run focused job tests and verify GREEN without changing partial-failure behavior**

Run:

```bash
cd server
go test ./jobs -run 'TestFinancialSync_(PermissionDeniedStopsImmediately|PartialFailurePersistsSuccesses|PartialFailureWritesFailedJobLog)' -count=1
```

Expected: PASS, including three persisted datasets for an ordinary source failure.

- [x] **Step 5: Commit the job behavior**

```bash
git add server/jobs/financial_sync.go server/jobs/financial_sync_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'fix(jobs): stop financial sync on permission denial'
```

### Task 4: Verify the integrated backend

**Files:**
- Modify: `docs/superpowers/plans/2026-07-19-financial-permission-failfast.md` (mark completed steps)

- [x] **Step 1: Format changed Go files**

Run:

```bash
gofmt -w server/source/errors.go server/source/source_test.go server/source/tushare/client.go server/source/tushare/tushare_test.go server/jobs/financial_sync.go server/jobs/financial_sync_test.go
```

- [x] **Step 2: Run the complete test suite**

Run:

```bash
cd server
go test ./... -count=1
```

Expected: all packages PASS.

- [x] **Step 3: Run static and build verification**

Run:

```bash
cd server
go vet ./...
go build ./...
```

Expected: both commands exit 0 with no diagnostics.

- [x] **Step 4: Verify repository hygiene and requirements**

Run:

```bash
git diff --check
git status --short
```

Expected: no whitespace errors; only the plan checkbox update may remain uncommitted.

- [x] **Step 5: Commit the completed plan record**

```bash
git add docs/superpowers/plans/2026-07-19-financial-permission-failfast.md
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'docs(source): record permission fail-fast verification'
```
