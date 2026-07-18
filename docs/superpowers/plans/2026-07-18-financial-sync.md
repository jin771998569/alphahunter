# Financial Sync Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Register `financial_sync` as a live scheduler job and incrementally backfill the four financial tables from Tushare during disclosure windows.

**Architecture:** Restore the G5 financial job behind the current DB-driven dispatcher, but pass `source.Manager` so AkShare's `ErrNotImplemented` falls through to Tushare. Select a bounded set of incomplete stocks from DB completeness sets, request only missing datasets, upsert successes, and aggregate operational failures into `job_log`.

**Tech Stack:** Go 1.22, GORM, robfig/cron, Zap, Viper, Tushare HTTP source, Vue 3, TypeScript, Vitest.

---

## File map

- Create `server/jobs/financial_sync.go`: disclosure-period calculation, bounded work selection, paced fetch orchestration, and aggregate error reporting.
- Create `server/jobs/financial_upsert.go`: idempotent upsert functions for balance, cashflow, income, and indicator rows.
- Create `server/jobs/financial_sync_test.go`: job behavior, completeness, limits, persistence, and failure semantics.
- Create `server/jobs/dispatch_test.go`: public dispatcher registration regression.
- Modify `server/jobs/setup_test.go`: migrate the four financial tables in isolated SQLite tests.
- Modify `server/jobs/dispatch.go`: add the known job and resolve it with `source.Manager`.
- Modify `server/config/config.go`: add typed financial-sync tuning.
- Modify `server/config.yaml`: set tuning defaults and the disclosure-window cron.
- Modify `server/initialize/seed.go`: migrate only exact legacy financial cron specs.
- Modify `server/initialize/seed_test.go`: verify legacy migration and custom-spec preservation.
- Create `frontend/tests/financial-view.test.ts`: lock the new empty-state wording.
- Modify `frontend/src/views/FinancialView.vue`: remove the obsolete stub message.
- Create ignored `server/config.local.yaml`: store the user-supplied Tushare token locally; never stage it.

### Task 1: Configuration and persisted cron migration

**Files:**
- Modify: `server/config/config.go`
- Modify: `server/config.yaml`
- Modify: `server/initialize/seed.go`
- Test: `server/initialize/seed_test.go`

- [ ] **Step 1: Write failing seed migration tests**

Add table-driven cases that seed `financial_sync` with each exact legacy spec
and assert migration to the disclosure-window spec, plus a custom spec that
must remain unchanged:

```go
func TestSeedSchedulerJobs_MigratesLegacyFinancialSpecs(t *testing.T) {
    for _, legacy := range []string{
        "0 0 1 1,4,7,10 *",
        "0 0 0 1 1,4,7,10 *",
    } {
        db := setupSeedTestDB(t)
        db.Create(&model.SchedulerJob{Name: "financial_sync", Spec: legacy, Enabled: true})
        if err := seedSchedulerJobsIfEmpty(db, nil, time.UTC); err != nil {
            t.Fatal(err)
        }
        var row model.SchedulerJob
        db.Where("name = ?", "financial_sync").First(&row)
        if row.Spec != "0 0 1 * 1-4,7-8,10 *" {
            t.Fatalf("spec = %q", row.Spec)
        }
    }
}

func TestSeedSchedulerJobs_PreservesCustomFinancialSpec(t *testing.T) {
    db := setupSeedTestDB(t)
    db.Create(&model.SchedulerJob{Name: "financial_sync", Spec: "0 30 2 * * 1", Enabled: true})
    if err := seedSchedulerJobsIfEmpty(db, nil, time.UTC); err != nil {
        t.Fatal(err)
    }
    var row model.SchedulerJob
    db.Where("name = ?", "financial_sync").First(&row)
    if row.Spec != "0 30 2 * * 1" {
        t.Fatalf("custom spec overwritten: %q", row.Spec)
    }
}
```

- [ ] **Step 2: Run the focused tests and verify RED**

Run: `cd server && go test ./initialize -run 'TestSeedSchedulerJobs_(MigratesLegacyFinancialSpecs|PreservesCustomFinancialSpec)' -count=1`

Expected: the legacy case fails because no financial migration exists; the custom preservation case passes.

- [ ] **Step 3: Add typed options and the exact migration**

Add the typed config:

```go
type FinancialSync struct {
    MaxStocksPerRun int           `mapstructure:"max_stocks_per_run"`
    RequestInterval time.Duration `mapstructure:"request_interval"`
}

type Config struct {
    // existing fields...
    FinancialSync FinancialSync `mapstructure:"financial_sync"`
}
```

Add defaults and scheduler config:

```yaml
financial_sync:
  max_stocks_per_run: 300
  request_interval: 350ms

# scheduler.jobs entry
- name: "financial_sync"
  spec: "0 0 1 * 1-4,7-8,10 *"
  enabled: true
```

Add exact-value migration constants and update:

```go
const financialDisclosureSpec = "0 0 1 * 1-4,7-8,10 *"

var legacyFinancialSpecs = []string{
    "0 0 1 1,4,7,10 *",
    "0 0 0 1 1,4,7,10 *",
}

if err := db.Model(&model.SchedulerJob{}).
    Where("name = ? AND spec IN ?", "financial_sync", legacyFinancialSpecs).
    Update("spec", financialDisclosureSpec).Error; err != nil {
    return err
}
```

- [ ] **Step 4: Run focused and package tests and verify GREEN**

Run: `cd server && go test ./initialize -count=1`

Expected: all initialize tests pass.

- [ ] **Step 5: Commit configuration and migration**

```bash
git add server/config/config.go server/config.yaml server/initialize/seed.go server/initialize/seed_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'fix(scheduler): migrate financial disclosure cron'
```

### Task 2: Incremental financial job

**Files:**
- Create: `server/jobs/financial_sync.go`
- Create: `server/jobs/financial_upsert.go`
- Create: `server/jobs/financial_sync_test.go`
- Modify: `server/jobs/setup_test.go`

- [ ] **Step 1: Extend the isolated test DB and write period tests**

Add the four models to `newTestDB`:

```go
&model.FinancialBalance{},
&model.FinancialCashflow{},
&model.FinancialIncome{},
&model.FinancialIndicator{},
```

Create period tests through an exported test seam:

```go
func TestFinancialTargetPeriods(t *testing.T) {
    cases := []struct {
        now  time.Time
        want []string
    }{
        {time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), []string{"2025-12-31"}},
        {time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), []string{"2025-12-31", "2026-03-31"}},
        {time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC), []string{"2026-06-30"}},
        {time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), []string{"2026-09-30"}},
        {time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), nil},
    }
    for _, tc := range cases {
        got := jobs.FinancialTargetPeriodsForTest(tc.now)
        // format and compare every date with tc.want
        if diff := periodStrings(got); !reflect.DeepEqual(diff, tc.want) {
            t.Fatalf("got %v want %v", diff, tc.want)
        }
    }
}

func periodStrings(periods []time.Time) []string {
    out := make([]string, len(periods))
    for i, period := range periods {
        out[i] = period.Format("2006-01-02")
    }
    return out
}
```

- [ ] **Step 2: Run period test and verify RED**

Run: `cd server && go test ./jobs -run TestFinancialTargetPeriods -count=1`

Expected: compile failure because `FinancialTargetPeriodsForTest` does not exist.

- [ ] **Step 3: Implement options and deterministic target periods**

Create these public production types and defaults:

```go
type FinancialSyncOptions struct {
    MaxStocksPerRun    int
    RequestInterval    time.Duration
    CredentialsPresent bool
    Now                func() time.Time
}

func normalizeFinancialOptions(opts FinancialSyncOptions) FinancialSyncOptions {
    if opts.MaxStocksPerRun <= 0 { opts.MaxStocksPerRun = 300 }
    if opts.RequestInterval < 0 { opts.RequestInterval = 0 }
    if opts.Now == nil { opts.Now = time.Now }
    return opts
}
```

Implement `financialTargetPeriods(now)` with the month mapping from the design
and expose only `FinancialTargetPeriodsForTest` as a thin test seam.

- [ ] **Step 4: Run period test and verify GREEN**

Run: `cd server && go test ./jobs -run TestFinancialTargetPeriods -count=1`

Expected: PASS.

- [ ] **Step 5: Write failing incremental and bound tests**

Use a `financialMockSource` whose four methods append `code/period/table` call
keys. Seed three active stocks, pre-seed selected financial rows, and assert:

```go
records, err := jobs.FinancialSync(mock, db, zap.NewNop(), jobs.FinancialSyncOptions{
    MaxStocksPerRun: 2,
    RequestInterval: 0,
    CredentialsPresent: true,
    Now: func() time.Time { return time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC) },
})()

if err != nil { t.Fatal(err) }
if mock.distinctStocksCalled() != 2 { t.Fatalf("called %d stocks", mock.distinctStocksCalled()) }
if mock.wasCalled("000001.SZ", "2026-06-30", "balance") {
    t.Fatal("complete balance dataset must be skipped")
}
if records == 0 { t.Fatal("expected persisted rows") }
```

The mock implements every `source.Source` method. Non-financial methods return
`source.ErrNotImplemented`; each financial method records its call key and
delegates to a test callback:

```go
type financialMockSource struct {
    calls []string
    balance func(context.Context, string, time.Time) ([]model.FinancialBalance, error)
    cashflow func(context.Context, string, time.Time) ([]model.FinancialCashflow, error)
    income func(context.Context, string, time.Time) ([]model.FinancialIncome, error)
    indicator func(context.Context, string, time.Time) ([]model.FinancialIndicator, error)
}

func (m *financialMockSource) call(kind, code string, period time.Time) {
    m.calls = append(m.calls, code+"/"+period.Format("2006-01-02")+"/"+kind)
}
```

Each financial method calls `m.call` before invoking its callback; a nil callback
returns `source.ErrNoData`. Add `wasCalled` and `distinctStocksCalled` helpers
that inspect `m.calls` without external mocks.

- [ ] **Step 6: Run incremental tests and verify RED**

Run: `cd server && go test ./jobs -run 'TestFinancialSync_(SkipsCompleteDatasets|BoundsStocksPerRun)' -count=1`

Expected: compile failure because `FinancialSync` and its work selection do not exist.

- [ ] **Step 7: Implement completeness selection and paced fetches**

Implement:

```go
func FinancialSync(src source.Source, db *gorm.DB, log *zap.Logger, opts FinancialSyncOptions) func() (int, error)
func selectFinancialWork(ctx context.Context, db *gorm.DB, periods []time.Time, limit int) ([]financialWork, error)
func loadFinancialCompleteness(ctx context.Context, db *gorm.DB, period time.Time) (financialCompleteness, error)
func fetchFinancialWork(ctx context.Context, src source.Source, db *gorm.DB, work []financialWork, interval time.Duration) (int, error)
```

`FinancialSync` must check `CredentialsPresent` before querying active stocks,
use a 45-minute context, return zero outside disclosure months, and use
`errors.Join` for operational failures. `source.ErrNoData` is skipped without
joining an error so undisclosed statements remain pending for the next run.

Use `time.NewTimer` between calls and always stop/drain it on context exit; tests
set the interval to zero.

- [ ] **Step 8: Write failing persistence and failure tests**

Add tests that run the same stock-period twice and assert one row per table.
Add a partial failure where balance returns `ErrSourceUnavailable` but the other
three datasets succeed:

```go
records, err := runFinancialJob(t, mock, db)
if err == nil || !errors.Is(err, source.ErrSourceUnavailable) {
    t.Fatalf("expected aggregate source error, got %v", err)
}
if records != 3 { t.Fatalf("records = %d, want 3", records) }
assertTableCounts(t, db, map[string]int64{
    "financial_balance": 0, "financial_cashflow": 1,
    "financial_income": 1, "financial_indicator": 1,
})
```

Define the test helpers with the same deterministic July run options:

```go
func runFinancialJob(t *testing.T, src source.Source, db *gorm.DB) (int, error) {
    t.Helper()
    return jobs.FinancialSync(src, db, zap.NewNop(), jobs.FinancialSyncOptions{
        MaxStocksPerRun: 300,
        RequestInterval: 0,
        CredentialsPresent: true,
        Now: func() time.Time {
            return time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC)
        },
    })()
}

func assertTableCounts(t *testing.T, db *gorm.DB, want map[string]int64) {
    t.Helper()
    for table, expected := range want {
        var got int64
        if err := db.Table(table).Count(&got).Error; err != nil {
            t.Fatalf("count %s: %v", table, err)
        }
        if got != expected {
            t.Fatalf("%s count = %d, want %d", table, got, expected)
        }
    }
}
```

Wrap the same job with `RunWithLogging`, then assert `status=failed`,
`records_affected=3`, and a non-empty error message without credentials.
Also add two focused cases:

```go
func TestFinancialSync_MissingCredentialsFailsBeforeSourceCalls(t *testing.T)
func TestFinancialSync_NoDataRemainsPendingWithoutFailure(t *testing.T)
```

The first expects an actionable non-nil error and zero mock calls. The second
returns `source.ErrNoData` from every financial callback and expects `(0, nil)`.

- [ ] **Step 9: Implement four idempotent upsert helpers**

Create one helper per model using `clause.OnConflict` on `ts_code,report_date`.
Each helper returns `RowsAffected` and updates the complete mutable column list
from `server/model/financial.go`. For example:

```go
func upsertFinancialBalance(ctx context.Context, db *gorm.DB, rows []model.FinancialBalance) (int, error) {
    if len(rows) == 0 { return 0, nil }
    res := db.WithContext(ctx).Clauses(clause.OnConflict{
        Columns: []clause.Column{{Name: "ts_code"}, {Name: "report_date"}},
        DoUpdates: clause.AssignmentColumns([]string{
            "total_assets", "total_liab", "total_equity", "equity_parent", "debt_ratio",
        }),
    }).Create(&rows)
    return int(res.RowsAffected), res.Error
}
```

Implement equivalent complete assignments for cashflow, income, and indicator.

- [ ] **Step 10: Run all financial job tests and verify GREEN**

Run: `cd server && go test ./jobs -run 'TestFinancial' -count=1`

Expected: all financial period, incremental, bound, persistence, and failure tests pass.

- [ ] **Step 11: Commit the job implementation**

```bash
git add server/jobs/financial_sync.go server/jobs/financial_upsert.go server/jobs/financial_sync_test.go server/jobs/setup_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'feat(jobs): restore incremental financial sync'
```

### Task 3: Dispatcher registration

**Files:**
- Modify: `server/jobs/dispatch.go`
- Create: `server/jobs/dispatch_test.go`

- [ ] **Step 1: Write the failing dispatcher test**

```go
func TestResolveJobFunc_FinancialSync(t *testing.T) {
    src := &financialMockSource{}
    mgr := source.NewManager(src, nil, zap.NewNop())
    db := newTestDB(t)
    global.AH_CONFIG.DataSource.TushareToken = "configured-for-test"
    t.Cleanup(func() { global.AH_CONFIG.DataSource.TushareToken = "" })

    if !jobs.KnownJobName("financial_sync") {
        t.Fatal("financial_sync must be a known job")
    }
    fn, ok := jobs.ResolveJobFunc("financial_sync", jobs.DispatchDeps{Mgr: mgr, DB: db}, nil, 0)
    if !ok || fn == nil { t.Fatal("financial_sync did not resolve") }
}
```

- [ ] **Step 2: Run dispatcher test and verify RED**

Run: `cd server && go test ./jobs -run TestResolveJobFunc_FinancialSync -count=1`

Expected: FAIL because `financial_sync` is unknown.

- [ ] **Step 3: Register the manager-backed job**

Add the map entry and switch branch:

```go
"financial_sync": {},

case "financial_sync":
    cfg := global.AH_CONFIG.FinancialSync
    return RunWithLogging(deps.DB, name,
        FinancialSync(deps.Mgr, deps.DB, global.AH_LOG, FinancialSyncOptions{
            MaxStocksPerRun: cfg.MaxStocksPerRun,
            RequestInterval: cfg.RequestInterval,
            CredentialsPresent: strings.TrimSpace(global.AH_CONFIG.DataSource.TushareToken) != "",
        }), lock, lockTTL), true
```

Guard `deps.Mgr == nil` before calling `Primary`; do not pass
`deps.Mgr.Primary()` for this case.

- [ ] **Step 4: Run dispatcher and scheduler-service tests and verify GREEN**

Run: `cd server && go test ./jobs ./service ./initialize -count=1`

Expected: all tests pass.

- [ ] **Step 5: Commit dispatcher registration**

```bash
git add server/jobs/dispatch.go server/jobs/dispatch_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'fix(scheduler): register financial sync job'
```

### Task 4: Financial empty-state copy

**Files:**
- Modify: `frontend/src/views/FinancialView.vue`
- Create: `frontend/tests/financial-view.test.ts`

- [ ] **Step 1: Write the failing view test**

Mock both financial API calls to reject with status 404, mount the view with
Element Plus stubs, flush promises, and assert:

```ts
expect(wrapper.text()).toContain('财务数据正在按披露期增量同步')
expect(wrapper.text()).not.toContain('目前是 stub')
```

- [ ] **Step 2: Run the view test and verify RED**

Run: `cd frontend && npm test -- --run tests/financial-view.test.ts`

Expected: FAIL because the current view still says the job is a stub.

- [ ] **Step 3: Replace the obsolete empty-state message**

Use this exact copy:

```vue
<span class="muted">
  财务数据正在按披露期增量同步；尚未披露或仍在队列中的报告会在后续任务中自动补齐。
</span>
```

Also update the 404 comment to describe pending incremental data rather than an
unimplemented job.

- [ ] **Step 4: Run the focused view test and verify GREEN**

Run: `cd frontend && npm test -- --run tests/financial-view.test.ts`

Expected: PASS.

- [ ] **Step 5: Commit frontend copy**

```bash
git add frontend/src/views/FinancialView.vue frontend/tests/financial-view.test.ts
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'fix(frontend): explain incremental financial data'
```

### Task 5: Local token, full verification, and live smoke

**Files:**
- Create ignored local file: `server/config.local.yaml`
- Verify tracked files and runtime only; do not stage the local file.

- [ ] **Step 1: Configure the local secret**

Create `server/config.local.yaml` containing only the `data_source.tushare_token`
value supplied by the user. Immediately verify:

```bash
git check-ignore -q server/config.local.yaml
git status --short
```

Expected: ignore check exits 0 and `config.local.yaml` is absent from status.

- [ ] **Step 2: Run formatting and full backend verification**

Run:

```bash
cd server
gofmt -w config/config.go initialize/seed.go initialize/seed_test.go jobs/dispatch.go jobs/dispatch_test.go jobs/financial_sync.go jobs/financial_upsert.go jobs/financial_sync_test.go jobs/setup_test.go
go test ./...
go vet ./...
go build ./...
```

Expected: every command exits 0.

- [ ] **Step 3: Run full frontend verification**

Run:

```bash
cd frontend
npm test -- --run
npm run type-check
npm run lint -- --quiet
npm run build
```

Expected: 18 test files including the new financial view test pass; type-check,
lint, and build exit 0.

- [ ] **Step 4: Prove no secret is tracked**

Check that no ignored local secret file is tracked and inspect the complete diff:

```bash
git ls-files --error-unmatch server/config.local.yaml
git diff --check
git status --short
```

Expected: `git ls-files` exits non-zero because the local file is untracked and
ignored, diff check exits 0, and only intentional tracked implementation files
are present before their commits; after commits the tree is clean.

- [ ] **Step 5: Run a one-stock live smoke**

Temporarily set `financial_sync.max_stocks_per_run: 1` and
`financial_sync.request_interval: 0s` in the ignored local config. Restart the
worktree backend on an unused port, verify `/health`, then invoke
`POST /api/v1/system/scheduler/run` for `financial_sync`.

Expected evidence:

- scheduler list reports `financial_sync` with `live=true` and a non-zero next run;
- logs show Tushare financial operations without printing the token;
- the latest `job_log` records the actual affected-row count and status;
- at least one financial table gains a row when the chosen report is disclosed,
  or the run cleanly reports pending `ErrNoData` without an authentication error.

- [ ] **Step 6: Restore normal local tuning and report DB counts**

Restore `max_stocks_per_run: 300` and `request_interval: 350ms` in the ignored
local config. Query counts and min/max report dates for all four tables, then
report the scheduler total/enabled/live counts. Do not push the branch.
