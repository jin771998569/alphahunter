# G16 Data Sync Repair Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Repair alphahunter's recurring market-data path, populate a usable A-share catalog and recent daily bars, and render the synchronized data on the stock page.

**Architecture:** Keep the existing `source.Manager -> jobs -> GORM -> Gin -> Vue` flow. Harden each boundary with bounded pagination, dedicated history transport, truthful job outcomes, stable API adapters, and independently settled page requests; use the existing scheduler manual-run endpoint for the final backfill.

**Tech Stack:** Go 1.22+, Gin, GORM, robfig/cron, httptest, Vue 3, TypeScript, Axios, Vitest, MySQL 8

---

## File map

- `frontend/tests/setup.ts`: bind jsdom storage into the Node 26 global test environment.
- `frontend/tests/setup.test.ts`: regression proof for the storage binding.
- `server/source/akshare/client.go`: separate catalog/quote hosts from history hosts.
- `server/source/akshare/stock.go`: bounded catalog pagination, deduplication, Beijing classification.
- `server/source/akshare/kline.go`: history request parameters and dedicated history transport.
- `server/source/akshare/{akshare,kline}_test.go`: upstream contract regressions.
- `server/jobs/kline_sync.go`: 180-day lookback, pacing, and aggregated fetch errors.
- `server/jobs/kline_sync_test.go`: all-failed and partial-failed outcomes.
- `server/core/scheduler.go`: prevent overlapping executions of the same cron entry.
- `server/initialize/seed.go`: normalize the persisted legacy per-second quote spec.
- `server/initialize/seed_test.go`: quote-spec migration regression.
- `server/config.yaml`: correct the initial quote schedule.
- `server/router/router.go`: mount scheduler CRUD routes unconditionally.
- `server/router/router_test.go`: prove the route exists and returns 503 before service wiring.
- `frontend/src/api/market.ts`: adapt current Go response/query shapes for existing UI consumers.
- `frontend/tests/market-api.test.ts`: request and response contract tests.
- `frontend/src/views/StockDetailView.vue`: first-symbol selection and independent section loading.
- `frontend/tests/stock-detail.test.ts`: no-code and partial-failure page behavior.
- `docs/GOTCHAS.md`: record pagination caps, truthful partial failures, and six-field cron semantics.

### Task 1: Restore the Node 26 frontend test baseline

**Files:**
- Create: `frontend/tests/setup.test.ts`
- Modify: `frontend/tests/setup.ts`

- [ ] **Step 1: Write the failing storage regression test**

```ts
import { describe, expect, it } from 'vitest'

describe('test environment', () => {
  it('binds jsdom localStorage to globalThis', () => {
    expect(globalThis.localStorage).toBe(window.localStorage)
    localStorage.setItem('g16-probe', 'ok')
    expect(localStorage.getItem('g16-probe')).toBe('ok')
    localStorage.removeItem('g16-probe')
  })
})
```

- [ ] **Step 2: Run the regression and confirm RED**

Run: `cd frontend && npm test -- --run tests/setup.test.ts`

Expected: FAIL because Node 26 exposes no usable `globalThis.localStorage` without `--localstorage-file`.

- [ ] **Step 3: Bind jsdom storage in the shared setup**

Append after the Vue Test Utils configuration:

```ts
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: window.localStorage,
})
Object.defineProperty(globalThis, 'sessionStorage', {
  configurable: true,
  value: window.sessionStorage,
})
```

- [ ] **Step 4: Confirm GREEN across the full frontend baseline**

Run: `cd frontend && npm test -- --run`

Expected: 97 existing tests plus the new setup regression pass; no `localStorage.clear` failures.

- [ ] **Step 5: Commit the independent baseline fix**

```bash
git add frontend/tests/setup.ts frontend/tests/setup.test.ts
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "test(frontend): restore jsdom storage on Node 26"
```

### Task 2: Repair AkShare catalog and history transport

**Files:**
- Modify: `server/source/akshare/client.go`
- Modify: `server/source/akshare/akshare.go`
- Modify: `server/source/akshare/stock.go`
- Modify: `server/source/akshare/kline.go`
- Modify: `server/source/akshare/akshare_test.go`
- Modify: `server/source/akshare/kline_test.go`

- [ ] **Step 1: Add failing source tests**

Add tests that serve capped pages by `pn`, return `data.total=205`, and assert three requests at page size 100 produce 205 unique stocks. Add a Beijing row with `f13=0,f12=920001` and assert `920001.BJ`. Add a history server assertion for `ut`, `klt=101`, `fqt=1`, and the dedicated history base.

```go
func TestSource_FetchStockList_ContinuesAfterCappedPage(t *testing.T) {
    // handler returns 100, 100, then 5 rows while total stays 205
    // assert len(stocks)==205 and pages == []string{"1", "2", "3"}
}

func TestMapStockRow_BJPrefixWhenMarketCodeIsZero(t *testing.T) {
    got, ok := mapStockRow(map[string]any{"f12":"920001", "f13":float64(0), "f14":"北交测试"})
    if !ok || got.TSCode != "920001.BJ" { t.Fatalf("got %+v", got) }
}

func TestSource_FetchKlineDaily_UsesHistoryTransport(t *testing.T) {
    srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.URL.Query().Get("ut") != eastmoneyUT { t.Errorf("missing ut") }
        if r.URL.Query().Get("klt") != "101" { t.Errorf("klt=%s", r.URL.Query().Get("klt")) }
        _, _ = w.Write([]byte(`{"rc":0,"data":{"klines":["2026-07-17,1,1,1,1,1,1,0,0,0,0"]}}`))
    }))
    defer srv.Close()
    s := New(DefaultClientConfig(), zap.NewNop())
    s.client.bases = []string{"http://127.0.0.1:1"}
    s.client.historyBases = []string{srv.URL}
    if _, err := s.FetchKlineDaily(context.Background(), "600519.SH", time.Time{}, time.Time{}); err != nil {
        t.Fatal(err)
    }
}
```

- [ ] **Step 2: Run source tests and confirm RED**

Run: `cd server && go test ./source/akshare -run 'FetchStockList_Continues|BJPrefix|HistoryBase' -v`

Expected: FAIL because pagination stops after a short first response, BJ uses `.SZ`, and history shares push2 bases.

- [ ] **Step 3: Implement bounded pagination and dedicated history requests**

Use `pageSize=100`; continue until the accumulated raw rows reach `data.total` or a page is empty; deduplicate by `ts_code`; fail on an empty page before the reported total. Classify `4xxxxx`, `8xxxxx`, and `92xxxx` symbols as BJ when `f13=0`. Add `historyBases` and `GetHistory`, with default `https://push2his.eastmoney.com`, and include:

```go
const eastmoneyUT = "7eea3edcaed734bea9cbfc24409ed989"
q += "&ut=" + eastmoneyUT
body, err := s.client.GetHistory(ctx, klinePath(...))
```

The shared request helper becomes:

```go
func (c *Client) getFromBases(ctx context.Context, bases []string, path string) ([]byte, error) {
    var lastErr error
    for _, base := range bases {
        body, err := c.attempt(ctx, base+path)
        if err == nil { return body, nil }
        lastErr = err
        if !source.IsTransient(err) { return nil, err }
    }
    return nil, lastErr
}

func (c *Client) GetHistory(ctx context.Context, path string) ([]byte, error) {
    return c.getFromBases(ctx, c.historyBases, path)
}
```

- [ ] **Step 4: Run the complete source suite**

Run: `cd server && go test ./source/akshare -v`

Expected: PASS.

- [ ] **Step 5: Commit source repairs**

```bash
git add server/source/akshare
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "fix(source): repair A-share catalog and history fetch"
```

### Task 3: Make K-line sync paced and truthful

**Files:**
- Modify: `server/jobs/kline_sync.go`
- Modify: `server/jobs/kline_sync_test.go`

- [ ] **Step 1: Change tests to require aggregated partial errors**

```go
records, err := jobs.KlineSync(mock, db, log)()
if err == nil || !strings.Contains(err.Error(), "1/3 symbols failed") {
    t.Fatalf("expected partial failure, got records=%d err=%v", records, err)
}
if records != 2 { t.Fatalf("records=%d", records) }
```

Add an all-failed test expecting `records=0` and a non-nil error. Capture `start/end` and assert the lookback is at least 180 calendar days.

- [ ] **Step 2: Run job tests and confirm RED**

Run: `cd server && go test ./jobs -run 'TestKlineSync_(PartialFailureContinues|AllFailed|Lookback)' -v`

Expected: FAIL because current per-code errors are discarded and the lookback is 30 days.

- [ ] **Step 3: Return fetch statistics and aggregate errors**

Replace `fetchKlineForBatch`'s bare slice result with:

```go
type klineFetchResult struct {
    rows []model.KlineDaily
    succeeded int
    failed int
    firstErr error
}
```

Set `klineLookbackDays=180`, wait 150ms between upstream calls with a context-aware timer, persist every successful batch, and after all batches return:

```go
if totalFailed > 0 {
    return totalUpserted, fmt.Errorf("kline_sync: %d/%d symbols failed: %w", totalFailed, len(codes), firstErr)
}
```

- [ ] **Step 4: Run job tests**

Run: `cd server && go test ./jobs -v`

Expected: PASS, including `RunWithLogging` recording partial rows with failed status.

- [ ] **Step 5: Commit truthful K-line synchronization**

```bash
git add server/jobs/kline_sync.go server/jobs/kline_sync_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "fix(jobs): report partial K-line sync failures"
```

### Task 4: Correct scheduler safety and route availability

**Files:**
- Modify: `server/core/scheduler.go`
- Modify: `server/core/scheduler_test.go`
- Modify: `server/config.yaml`
- Modify: `server/initialize/seed.go`
- Modify: `server/initialize/seed_test.go`
- Modify: `server/router/router.go`
- Create: `server/router/router_test.go`

- [ ] **Step 1: Write failing cron and route tests**

Assert `PromoteCronSpec("* * 9-15 * * 1-5", ...)` returns `0 * 9-15 * * 1-5`. Build the router with `AH_SCHED_CFG_SVC=nil`, request `/api/v1/system/scheduler/jobs`, and expect 503 rather than 404. Register a slow function on a per-second schedule and assert it never overlaps itself.

```go
func TestSchedulerJobsRouteAlwaysMounted(t *testing.T) {
    global.AH_SCHED_CFG_SVC = nil
    r := router.InitRouter()
    w := httptest.NewRecorder()
    req := httptest.NewRequest(http.MethodGet, "/api/v1/system/scheduler/jobs", nil)
    r.ServeHTTP(w, req)
    if w.Code != http.StatusServiceUnavailable { t.Fatalf("status=%d", w.Code) }
}

func TestPromoteCronSpec_NormalizesLegacyQuoteEverySecond(t *testing.T) {
    if got := PromoteCronSpec("* * 9-15 * * 1-5", time.UTC); got != "0 * 9-15 * * 1-5" {
        t.Fatalf("got %q", got)
    }
}
```

- [ ] **Step 2: Run focused tests and confirm RED**

Run: `cd server && go test ./initialize ./router ./core -run 'Quote|SchedulerJobsRoute|NoOverlap' -v`

Expected: FAIL for legacy quote normalization, missing conditional route, and overlapping scheduler executions.

- [ ] **Step 3: Implement scheduler guards**

Change the seed/config quote spec to `0 * 9-15 * * 1-5`, normalize the exact legacy six-field value, mount scheduler CRUD routes without the global-service conditional, and construct cron with:

```go
cron.WithChain(cron.SkipIfStillRunning(cron.VerbosePrintfLogger(log.Sugar())))
```

- [ ] **Step 4: Run scheduler-related packages**

Run: `cd server && go test ./initialize ./router ./core -v`

Expected: PASS.

- [ ] **Step 5: Commit scheduler repair**

```bash
git add server/core server/config.yaml server/initialize/seed.go server/initialize/seed_test.go server/router
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "fix(scheduler): prevent overlapping market syncs"
```

### Task 5: Align the frontend market API contract

**Files:**
- Modify: `frontend/src/api/market.ts`
- Create: `frontend/tests/market-api.test.ts`

- [ ] **Step 1: Write failing Axios adapter tests**

Mock `http.get` and assert quote `{items:[quote]}` becomes `{codes:[code],quotes:[quote]}`. Assert K-line `{period:'daily',items:[bar]}` becomes `{freq:'daily',points:[bar]}` and the request uses `period`, `start`, and `end`, not `freq`.

```ts
vi.spyOn(http, 'get').mockResolvedValueOnce({
  data: { items: [{ ts_code: '600519.SH', price: 1500 }], total: 1 },
} as never)
expect(await fetchRealtime(['600519.SH'])).toMatchObject({
  codes: ['600519.SH'], quotes: [{ ts_code: '600519.SH', price: 1500 }],
})

vi.spyOn(http, 'get').mockResolvedValueOnce({
  data: { ts_code: '600519.SH', period: 'daily', items: [{ trade_time: '2026-07-17', close: 1500 }] },
} as never)
const result = await fetchKLine('600519.SH', { freq: 'daily', start: '2026-01-01', end: '2026-07-18', limit: 120 })
expect(result.freq).toBe('daily')
expect(result.points).toHaveLength(1)
```

- [ ] **Step 2: Run tests and confirm RED**

Run: `cd frontend && npm test -- --run tests/market-api.test.ts`

Expected: FAIL because the current functions only cast legacy types.

- [ ] **Step 3: Implement explicit wire DTO adapters**

Define private `QuoteWireResponse` and `KLineWireResponse` interfaces using the Go field names. Map them to the existing public UI types and update stock-list pagination to `limit/offset`. Preserve `limit` as a client-side final slice only.

```ts
interface QuoteWireResponse { items: Quote[]; total: number; skipped?: string[] }
interface KLineWireResponse { ts_code: string; period: 'daily' | '30m'; items: KLinePoint[] }

export async function fetchRealtime(codes: string[]): Promise<QuoteListResp> {
  const raw = await get<QuoteWireResponse>('/v1/stocks/quote', { params: { codes: codes.join(',') } })
  return { codes: raw.items.map((item) => item.ts_code), quotes: raw.items }
}

export async function fetchKLine(tsCode: string, params: KLineParams): Promise<KLineListResp> {
  const { freq = 'daily', limit, ...range } = params
  const raw = await get<KLineWireResponse>(`/v1/stocks/${encodeURIComponent(tsCode)}/kline`, {
    params: { period: freq, ...range },
  })
  return { ts_code: raw.ts_code, freq: raw.period, adj: params.adj ?? 'qfq', points: limit ? raw.items.slice(-limit) : raw.items }
}
```

- [ ] **Step 4: Run frontend API and market tests**

Run: `cd frontend && npm test -- --run tests/market-api.test.ts tests/sparkline.test.ts tests/stores/market.test.ts`

Expected: PASS.

- [ ] **Step 5: Commit API alignment**

```bash
git add frontend/src/api/market.ts frontend/tests/market-api.test.ts
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "fix(frontend): align market API with Go responses"
```

### Task 6: Make the stock page self-selecting and fault tolerant

**Files:**
- Modify: `frontend/src/views/StockDetailView.vue`
- Create: `frontend/tests/stock-detail.test.ts`

- [ ] **Step 1: Write failing component tests**

Mock an empty route code plus `fetchStocks` returning `000524.SZ`; assert `router.replace('/stocks/000524.SZ')`. For a concrete code, resolve detail and K-line while rejecting quote; assert the name and K-line count remain rendered.

```ts
it('selects the first active stock when route has no code', async () => {
  mockedRoute.params = {}
  vi.mocked(fetchStocks).mockResolvedValue({ items: [{ ts_code: '000524.SZ' }], total: 1, limit: 1, offset: 0 } as never)
  mount(StockDetailView, { global: { plugins: [pinia] } })
  await flushPromises()
  expect(replace).toHaveBeenCalledWith('/stocks/000524.SZ')
})

it('keeps detail and K-line data when quote loading fails', async () => {
  mockedRoute.params = { code: '000524.SZ' }
  vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '000524.SZ', name: '岭南控股' } as never)
  vi.mocked(fetchRealtime).mockRejectedValue(new Error('quote unavailable'))
  vi.mocked(fetchKLine).mockResolvedValue({ points: [{ trade_time: '2026-07-17', close: 10 }] } as never)
  const wrapper = mount(StockDetailView)
  await flushPromises()
  expect(wrapper.text()).toContain('岭南控股')
  expect(wrapper.text()).toContain('1 根')
})
```

- [ ] **Step 2: Run tests and confirm RED**

Run: `cd frontend && npm test -- --run tests/stock-detail.test.ts`

Expected: FAIL because no-code returns immediately and `Promise.all` discards partial success.

- [ ] **Step 3: Implement selection and independent loading**

Use `useRouter`, fetch the first active stock with `limit:1`, and replace the route. Replace `Promise.all` with independent settled requests; assign each successful section immediately and retain a visible section-specific warning for failures.

```ts
async function loadSnapshot() {
  if (!code.value) {
    const first = await fetchStocks({ is_active: 1, limit: 1, offset: 0 })
    if (first.items[0]) await router.replace(`/stocks/${first.items[0].ts_code}`)
    return
  }
  const [stockResult, quoteResult, klineResult] = await Promise.allSettled([
    fetchStockDetail(code.value), fetchRealtime([code.value]), fetchKLine(code.value, klineParams()),
  ])
  if (stockResult.status === 'fulfilled') detail.value = stockResult.value
  if (quoteResult.status === 'fulfilled') quote.value = quoteResult.value.quotes[0] ?? null
  if (klineResult.status === 'fulfilled') klines.value = klineResult.value.points
}
```

- [ ] **Step 4: Run the full frontend suite and build**

Run: `cd frontend && npm test -- --run && npm run type-check && npm run build`

Expected: PASS.

- [ ] **Step 5: Commit page behavior**

```bash
git add frontend/src/views/StockDetailView.vue frontend/tests/stock-detail.test.ts
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "fix(frontend): load a usable stock detail by default"
```

### Task 7: Document, verify, restart, and synchronize

**Files:**
- Modify: `docs/GOTCHAS.md`

- [ ] **Step 1: Document operational constraints**

Record the upstream page cap, dedicated history host/UT parameter, 150ms request pacing, partial-failure job semantics, and six-field cron rule with `second=0` for minute cadence.

- [ ] **Step 2: Run complete static verification**

Run: `cd server && gofmt -w source/akshare jobs core initialize router && go test ./... && go vet ./... && go build ./...`

Run: `cd frontend && npm test -- --run && npm run type-check && npm run lint && npm run build`

Expected: every command exits 0.

- [ ] **Step 3: Commit documentation**

```bash
git add docs/GOTCHAS.md
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "docs(data): record market sync guardrails"
```

- [ ] **Step 4: Restart the backend from the G16 worktree**

Stop only the currently identified alphahunter backend PID, start `go run .` from the G16 `server/` directory, and verify `/health` returns HTTP 200.

- [ ] **Step 5: Run synchronization in dependency order**

POST manual runs for `stock_list_sync`, `index_list_sync`, `industry_sync`, `kline_sync`, then `quote_sync`. Do not retry an upstream-unavailable failure more than once in the same run.

- [ ] **Step 6: Query persisted coverage**

```sql
SELECT COUNT(*) FROM stock;
SELECT COUNT(*), COUNT(DISTINCT ts_code), MIN(trade_date), MAX(trade_date) FROM kline_daily;
SELECT COUNT(*), COUNT(DISTINCT ts_code), MAX(snapshot_time) FROM quote_realtime;
SELECT job_name,status,records_affected,error_message FROM job_log ORDER BY id DESC LIMIT 10;
```

Expected: report exact values without claiming completion when upstream is unavailable.

- [ ] **Step 7: Verify the original UI symptom**

Open `/stocks`, confirm it resolves to a concrete symbol, and verify stock identity plus available K-line/quote sections render without the all-placeholder screen.
