# Tencent Market Source Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make Tencent the primary provider for realtime A-share quotes and forward-adjusted daily K-lines while preserving existing AkShare and Tushare capabilities as ordered fallbacks.

**Architecture:** Add a focused `source/tencent` implementation of the existing `source.Source` interface. Wire `source.Manager` as `tencent -> akshare -> tushare`, keep unsupported Tencent operations explicitly fall-through capable, and change the committed WebSocket default to trading-hours-only so development clients do not hammer public market APIs outside useful windows.

**Tech Stack:** Go 1.22+, `net/http`, `encoding/json`, `shopspring/decimal`, Zap, existing `source.Manager`, GORM service cache, Go `httptest`.

---

## File map

- Create `server/source/tencent/client.go`: reusable HTTP client, endpoint configuration, status/error mapping.
- Create `server/source/tencent/tencent.go`: `Source` constructor, name, health check, unsupported `Source` methods.
- Create `server/source/tencent/code.go`: tushare-code to Tencent-symbol conversion.
- Create `server/source/tencent/quote.go`: quote request batching and text response parsing.
- Create `server/source/tencent/kline.go`: qfq daily K-line request and JSON parsing.
- Create `server/source/tencent/tencent_test.go`: constructor, code mapping, stubs, health/error tests.
- Create `server/source/tencent/quote_test.go`: quote parser and HTTP behavior tests.
- Create `server/source/tencent/kline_test.go`: daily K-line parser/filter/HTTP tests.
- Modify `server/initialize/source_manager.go`: primary/fallback topology.
- Create `server/initialize/source_manager_test.go`: topology contract.
- Modify `server/config.yaml`: safe WebSocket polling default.
- Modify `server/jobs/quote_push_test.go`: non-trading-time no-fetch regression.

### Task 1: Tencent client, code mapping, and interface shell

**Files:**
- Create: `server/source/tencent/client.go`
- Create: `server/source/tencent/tencent.go`
- Create: `server/source/tencent/code.go`
- Test: `server/source/tencent/tencent_test.go`

- [ ] **Step 1: Write failing constructor, code-map, status-map, and unsupported-method tests**

```go
func TestToTencentSymbol(t *testing.T) {
    tests := map[string]string{
        "000001.SZ": "sz000001",
        "600519.SH": "sh600519",
        "830799.BJ": "bj830799",
    }
    for in, want := range tests {
        got, err := toTencentSymbol(in)
        if err != nil || got != want {
            t.Fatalf("toTencentSymbol(%q)=(%q,%v), want %q", in, got, err, want)
        }
    }
    if _, err := toTencentSymbol("bad"); !errors.Is(err, source.ErrBadRequest) {
        t.Fatalf("bad code should wrap ErrBadRequest, got %v", err)
    }
}

func TestUnsupportedMethodsReturnErrNotImplemented(t *testing.T) {
    src := New(DefaultClientConfig(), zap.NewNop())
    _, err := src.FetchStockList(context.Background())
    if !errors.Is(err, source.ErrNotImplemented) {
        t.Fatalf("FetchStockList err=%v", err)
    }
}
```

- [ ] **Step 2: Run the focused test and verify RED**

Run: `go test ./source/tencent -run 'Test(ToTencentSymbol|UnsupportedMethods)' -v`

Expected: FAIL because package/functions do not exist.

- [ ] **Step 3: Implement minimal client, source shell, code mapping, and stubs**

```go
type ClientConfig struct {
    QuoteBaseURL string
    KlineBaseURL string
    Timeout      time.Duration
    UserAgent    string
}

func DefaultClientConfig() ClientConfig {
    return ClientConfig{
        QuoteBaseURL: "https://qt.gtimg.cn",
        KlineBaseURL: "https://web.ifzq.gtimg.cn",
        Timeout: 15 * time.Second,
        UserAgent: "Mozilla/5.0",
    }
}

type Source struct {
    client *Client
    log *zap.Logger
}

var _ source.Source = (*Source)(nil)

func New(cfg ClientConfig, log *zap.Logger) *Source {
    defaults := DefaultClientConfig()
    if cfg.QuoteBaseURL == "" { cfg.QuoteBaseURL = defaults.QuoteBaseURL }
    if cfg.KlineBaseURL == "" { cfg.KlineBaseURL = defaults.KlineBaseURL }
    if cfg.Timeout <= 0 { cfg.Timeout = defaults.Timeout }
    if cfg.UserAgent == "" { cfg.UserAgent = defaults.UserAgent }
    if log == nil { log = zap.NewNop() }
    return &Source{client: NewClient(cfg, log), log: log}
}
func (s *Source) Name() string { return "tencent" }

func toTencentSymbol(tsCode string) (string, error) {
    parts := strings.Split(strings.TrimSpace(tsCode), ".")
    if len(parts) != 2 || len(parts[0]) != 6 {
        return "", source.Wrap("tencent:bad-ts-code", source.ErrBadRequest)
    }
    prefix := map[string]string{"SH":"sh", "SZ":"sz", "BJ":"bj"}[strings.ToUpper(parts[1])]
    if prefix == "" { return "", source.Wrap("tencent:bad-market", source.ErrBadRequest) }
    return prefix + parts[0], nil
}
```

Unsupported methods return `source.Wrap("<method>", source.ErrNotImplemented)`; `HealthCheck` calls the quote endpoint for `sz000001` and only validates that a non-empty body is returned.

- [ ] **Step 4: Run focused tests and verify GREEN**

Run: `go test ./source/tencent -v`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add server/source/tencent
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "feat(source): add tencent provider shell"
```

### Task 2: Realtime quote implementation

**Files:**
- Modify: `server/source/tencent/quote.go`
- Test: `server/source/tencent/quote_test.go`

- [ ] **Step 1: Write failing quote parser and batch HTTP tests**

Use a fixed ASCII-compatible wire sample:

```go
const quoteSample = `v_sz000001="51~name~000001~10.78~10.77~10.75~1075499~~~10.78~2411~~~~~~~~~10.79~1187~~~~~~~~~~20260717161451~~~10.88~10.72~~~116319";`

func TestParseQuoteLine(t *testing.T) {
    got, err := parseQuoteLine(quoteSample, map[string]string{"sz000001":"000001.SZ"})
    if err != nil { t.Fatal(err) }
    if got.TSCode != "000001.SZ" || got.Price.Decimal.String() != "10.78" {
        t.Fatalf("unexpected quote: %+v", got)
    }
}

func TestFetchQuoteRealtimeUsesTencentBatchEndpoint(t *testing.T) {
    srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.URL.Path != "/q=sz000001,sh600519" { t.Fatalf("path=%q", r.URL.Path) }
        _, _ = io.WriteString(w, quoteSample)
    }))
    defer srv.Close()
    src := New(ClientConfig{QuoteBaseURL:srv.URL, KlineBaseURL:srv.URL, Timeout:time.Second}, zap.NewNop())
    got, err := src.FetchQuoteRealtime(context.Background(), []string{"000001.SZ","600519.SH"})
    if err != nil || len(got) == 0 { t.Fatalf("got=%v err=%v", got, err) }
}
```

Add cases for missing price, malformed timestamp, partial valid rows, empty body, 429, and 5xx.

- [ ] **Step 2: Run quote tests and verify RED**

Run: `go test ./source/tencent -run 'Quote' -v`

Expected: FAIL because quote fetch/parser is missing.

- [ ] **Step 3: Implement minimal quote batching and parsing**

```go
const quoteBatchSize = 50

func (s *Source) FetchQuoteRealtime(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
    if len(tsCodes) == 0 { return nil, source.Wrap("FetchQuoteRealtime:empty", source.ErrNoData) }
    // Convert codes, chunk by 50, GET /q=<comma symbols>, parse lines,
    // preserve successful rows, and return typed errors for an all-empty result.
}

func parseQuoteLine(line string, symbols map[string]string) (model.QuoteRealtime, error) {
    // Read variable name to recover Tencent symbol, split quoted payload by '~',
    // require code + price, map field indexes from the approved design,
    // parse timestamp with Asia/Shanghai and amount 万元 -> 元.
}
```

- [ ] **Step 4: Run quote tests and verify GREEN**

Run: `go test ./source/tencent -run 'Quote' -v`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add server/source/tencent/quote.go server/source/tencent/quote_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "feat(source): fetch realtime quotes from tencent"
```

### Task 3: Forward-adjusted daily K-line implementation

**Files:**
- Create: `server/source/tencent/kline.go`
- Test: `server/source/tencent/kline_test.go`

- [ ] **Step 1: Write failing daily K-line parser and HTTP tests**

```go
const klineSample = `{"code":0,"msg":"","data":{"sz000001":{"qfqday":[["2026-07-16","10.850","10.770","10.930","10.720","800766.000"],["2026-07-17","10.750","10.780","10.880","10.720","1075499.000"]]}}}`

func TestParseKlineDaily(t *testing.T) {
    rows, err := parseKlineDaily([]byte(klineSample), "sz000001", "000001.SZ", time.Time{}, time.Time{})
    if err != nil || len(rows) != 2 { t.Fatalf("rows=%v err=%v", rows, err) }
    if rows[1].Close.Decimal.String() != "10.78" { t.Fatalf("close=%s", rows[1].Close.Decimal) }
}

func TestParseKlineDailyFiltersInclusiveDates(t *testing.T) {
    day := time.Date(2026,7,17,0,0,0,0,time.Local)
    rows, err := parseKlineDaily([]byte(klineSample), "sz000001", "000001.SZ", day, day)
    if err != nil || len(rows) != 1 { t.Fatalf("rows=%v err=%v", rows, err) }
}
```

Add cases for non-zero Tencent code, missing symbol, empty `qfqday`, malformed rows, and upstream 429/5xx.

- [ ] **Step 2: Run K-line tests and verify RED**

Run: `go test ./source/tencent -run 'Kline' -v`

Expected: FAIL because K-line fetch/parser is missing.

- [ ] **Step 3: Implement minimal daily K-line request and parser**

```go
func (s *Source) FetchKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
    symbol, err := toTencentSymbol(tsCode)
    if err != nil { return nil, err }
    limit := estimateDailyLimit(start, end)
    path := fmt.Sprintf("/appstock/app/fqkline/get?param=%s,day,,,%d,qfq", symbol, limit)
    body, err := s.client.GetKline(ctx, path)
    if err != nil { return nil, err }
    return parseKlineDaily(body, symbol, tsCode, start, end)
}
```

Parse date and decimal fields, skip malformed rows, sort ascending, filter inclusive bounds, and compute `ChangePct` only when a preceding valid close exists.

- [ ] **Step 4: Run K-line tests and verify GREEN**

Run: `go test ./source/tencent -run 'Kline' -v`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add server/source/tencent/kline.go server/source/tencent/kline_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "feat(source): fetch daily kline from tencent"
```

### Task 4: Make Tencent primary and preserve ordered fallbacks

**Files:**
- Modify: `server/initialize/source_manager.go`
- Create: `server/initialize/source_manager_test.go`

- [ ] **Step 1: Write failing topology test**

Extract a pure constructor so the topology is testable without global DB setup:

```go
func TestBuildSourceManagerTopology(t *testing.T) {
    mgr := buildSourceManager(config.Config{}, zap.NewNop())
    if mgr.Primary().Name() != "tencent" { t.Fatalf("primary=%s", mgr.Primary().Name()) }
    got := []string{mgr.Fallbacks()[0].Name(), mgr.Fallbacks()[1].Name()}
    if !reflect.DeepEqual(got, []string{"akshare","tushare"}) { t.Fatalf("fallbacks=%v", got) }
}
```

- [ ] **Step 2: Run topology test and verify RED**

Run: `go test ./initialize -run TestBuildSourceManagerTopology -v`

Expected: FAIL because the constructor/topology is missing.

- [ ] **Step 3: Implement Tencent-first topology**

```go
func buildSourceManager(cfg config.Config, log *zap.Logger) *source.Manager {
    tx := tencent.New(tencent.DefaultClientConfig(), log)
    ak := akshare.New(akshare.DefaultClientConfig(), log)
    ts := tushare.New(cfg.DataSource.TushareToken, log)
    return source.NewManager(tx, []source.Source{ak, ts}, log)
}
```

Use this constructor from `InitSourceManager`, preserve global wiring, and update comments/logged fallback names.

- [ ] **Step 4: Run initialization and source tests**

Run: `go test ./initialize ./source/... -v`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add server/initialize/source_manager.go server/initialize/source_manager_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "feat(source): make tencent primary market source"
```

### Task 5: Stop default off-hours WebSocket polling

**Files:**
- Modify: `server/config.yaml`
- Modify: `server/jobs/quote_push_test.go`

- [ ] **Step 1: Add failing committed-config regression test**

```go
func TestCommittedConfigUsesTradingHoursOnly(t *testing.T) {
    raw, err := os.ReadFile("../config.yaml")
    if err != nil { t.Fatal(err) }
    var cfg struct { WS struct { TradingHoursOnly bool `yaml:"trading_hours_only"` } `yaml:"ws"` }
    if err := yaml.Unmarshal(raw, &cfg); err != nil { t.Fatal(err) }
    if !cfg.WS.TradingHoursOnly { t.Fatal("ws.trading_hours_only must default true") }
}
```

Keep the existing ticker test that injects a Saturday time boundary; if production code cannot inject time, test `InAshareTradingHours` plus committed configuration instead of adding a clock abstraction.

- [ ] **Step 2: Run regression test and verify RED**

Run: `go test ./jobs -run 'TestCommittedConfigUsesTradingHoursOnly' -v`

Expected: FAIL because committed config is currently false.

- [ ] **Step 3: Change safe default and comments**

Set:

```yaml
ws:
  trading_hours_only: true
```

Update nearby comments to state that `config.local.yaml` may explicitly opt into off-hours polling for isolated debugging.

- [ ] **Step 4: Run job tests and verify GREEN**

Run: `go test ./jobs -v`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add server/config.yaml server/jobs/quote_push_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "fix(ws): stop default off-hours quote polling"
```

### Task 6: Full verification and local runtime regression

**Files:**
- No production file changes expected.

- [ ] **Step 1: Format and run backend verification**

Run:

```bash
gofmt -w source/tencent/*.go initialize/source_manager.go initialize/source_manager_test.go jobs/quote_push_test.go
go test ./...
go vet ./...
go build ./...
```

Expected: all exit 0.

- [ ] **Step 2: Run frontend regression verification**

Run:

```bash
npm test -- --run
npm run type-check
npm run lint -- --quiet
npm run build
```

Expected: 18 test files / 104 tests pass and all checks exit 0.

- [ ] **Step 3: Start worktree backend on an isolated port and verify APIs**

Use ignored `server/config.local.yaml` with port `8890`, the existing DB/Redis settings, and no copied secret beyond the already-local Tushare token if required. Start the backend, then run:

```bash
curl -sS 'http://127.0.0.1:8890/api/v1/stocks/quote?codes=000001.SZ'
curl -sS 'http://127.0.0.1:8890/api/v1/stocks/000001.SZ/kline?period=daily'
```

Expected: HTTP 200, quote items non-empty, K-line items non-empty.

- [ ] **Step 4: Verify the real page through the worktree backend**

Point a worktree Vite instance to port 8890 or temporarily restart the main backend after integration. Reload `/stocks/000001.SZ` and verify:

- no realtime quote failure alert;
- no K-line failure alert;
- K-line count is greater than zero;
- Level-1 fields contain values.

- [ ] **Step 5: Final clean-state checks**

Run:

```bash
git diff --check
git status --short --branch
git log --oneline --decorate -8
```

Expected: clean feature branch containing only the planned commits.
