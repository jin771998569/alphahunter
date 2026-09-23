# Free Data Sources Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remove Tushare and all paid data collection from runtime, add BaoStock as the free foundation source, and keep Tencent/AkShare as capability-specific fallbacks.

**Architecture:** Add a Go-native `source/baostock` adapter behind `source.Source`. Tencent remains first for realtime/daily market data, BaoStock becomes first for stock catalog, industry and daily K-line, and AkShare remains for Eastmoney-backed enhancements such as depth and per-tick data. Financial sync has no paid fallback; datasets that the free adapters do not expose are recorded as optional missing data. Delete the Tushare runtime package and token configuration.

**Tech Stack:** Go 1.26, GORM, Zap, existing `source.Manager`, BaoStock Go client, MySQL 8, Go tests.

---

## File map

Create:

- `server/source/baostock/baostock.go` — Source implementation and capability stubs.
- `server/source/baostock/client.go` — BaoStock session/client wrapper and error translation.
- `server/source/baostock/stock.go` — stock-list and basic-stock mapping.
- `server/source/baostock/industry.go` — industry mapping and stable internal codes.
- `server/source/baostock/kline.go` — daily K-line mapping.
- `server/source/baostock/*_test.go` — fixture-driven parser and source tests.

Modify:

- `server/go.mod`, `server/go.sum` — pin the pure-Go BaoStock client dependency.
- `server/initialize/source_manager.go` and its test — replace Tushare with BaoStock.
- `server/config/config.go`, `server/config.yaml` — remove Tushare token configuration.
- `server/jobs/financial_sync.go`, `server/jobs/dispatch.go`, and tests — remove credential gating and handle unsupported free fields as missing data.
- `docs/ARCHITECTURE.md`, `docs/GOTCHAS.md` — update active source and health-check documentation.

Delete:

- `server/source/tushare/client.go`
- `server/source/tushare/financial.go`
- `server/source/tushare/tushare.go`
- `server/source/tushare/tushare_test.go`

## Task 1: Add the free BaoStock adapter

**Files:** Create the files under `server/source/baostock/`; modify `server/go.mod` and `server/go.sum`; test in `server/source/baostock/*_test.go`.

- [x] **Step 1: Add parser tests first.**

Add tests for stock/industry, malformed K-line, valid K-line, quarterly balance/cashflow/income, and optional financial fields. The industry fixture must map `sh.600519` to `600519.SH`, preserve `食品饮料`, and produce the stable code `SW1:食品饮料`. The malformed-row test must expect `source.ErrInvalidResponse`. Missing financial values must remain null, never numeric zero.

- [x] **Step 2: Run the focused tests and verify RED.**

Run:

```bash
cd server
go test ./source/baostock -run 'TestMapStockIndustry|TestMapDailyKlineRejectsMalformedRows' -count=1
```

Expected: FAIL because the package and mapping functions do not exist yet.

- [x] **Step 3: Add the pure-Go client wrapper.**

Pin the Go BaoStock client dependency and wrap it behind a local interface covering `Login`, `Logout`, `QueryAllStock`, `QueryStockIndustry`, `QueryHistoryKDataPlus`, `QueryBalanceData`, `QueryCashFlowData`, `QueryProfitData`, and `QueryGrowthData`. Use a timeout, serialize login/session use, and translate empty results to `source.ErrNoData`, transport failures to `source.ErrSourceUnavailable`, and malformed fields to `source.ErrInvalidResponse`.

- [x] **Step 4: Implement catalog, industry and daily K-line mappings.**

Normalize `sh.600519` to `600519.SH` and `sz.000001` to `000001.SZ`. Populate `model.Stock`, `model.Industry`, and `model.KlineDaily`. Use `SW1:<trimmed industry name>` as the first-version internal industry code and store source/update metadata in `model.Stock.Extra`.

- [x] **Step 5: Define free-source financial capability boundaries.**

The current Go BaoStock client exposes quarterly ratio datasets, not the four raw statement shapes used by the existing tables. The adapter therefore returns `source.ErrNotImplemented` for those methods instead of guessing or writing incompatible values. Financial sync treats this as an explicit optional-data miss; a follow-up can add fixture-verified mappings when the upstream field contract is confirmed.

- [x] **Step 6: Implement unsupported capabilities explicitly.**

Return `source.ErrNotImplemented` for quote, 30-minute K-line, top-list, limit-up pool, depth, large-order, per-fill and per-tick methods unless BaoStock actually supplies the method. This preserves AkShare fallback routing.

- [x] **Step 7: Run adapter tests and commit.**

Run `cd server && gofmt -w source/baostock && go test ./source/baostock -count=1`. Expected: all adapter tests pass without network access. Commit with `git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "feat(source): add free baostock adapter"`.

## Task 2: Replace Tushare in the source topology

**Files:** Modify `server/initialize/source_manager.go` and `server/initialize/source_manager_test.go`; delete `server/source/tushare/*.go`.

- [x] **Step 1: Change the topology test first.**

Change the expected fallbacks to `[]string{"baostock", "akshare"}` and assert that no fallback name equals `tushare`.

- [x] **Step 2: Run the topology test and verify RED.**

Run `cd server && go test ./initialize -run TestBuildSourceManagerTopology -count=1`. Expected: FAIL because the current topology still constructs Tushare.

- [x] **Step 3: Wire BaoStock and delete Tushare.**

Import `alphahunter/source/baostock`, construct it with the configured timeout, and return `source.NewManager(tx, []source.Source{bao, ak}, log)`. Remove the Tushare import, token read, and paid-provider comments. Delete the old package after runtime references are gone.

- [x] **Step 4: Run and commit.**

Run `cd server && go test ./initialize ./source/... -count=1`. Expected: topology contains Tencent, BaoStock and AkShare, with no Tushare entry. Commit with `git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "refactor(source): remove tushare runtime provider"`.

## Task 3: Remove paid configuration and credential gating

**Files:** Modify `server/config/config.go`, `server/config.yaml`, `server/jobs/financial_sync.go`, `server/jobs/dispatch.go`, `server/jobs/financial_sync_test.go`, and `server/jobs/dispatch_test.go`.

- [x] **Step 1: Add the no-credential regression test.**

Replace test setup that writes `global.AH_CONFIG.DataSource.TushareToken` with a free-source setup. Assert that `financial_sync` resolves without a paid credential. Add a case where one optional financial method returns `source.ErrNotImplemented` and the job continues without another provider.

- [x] **Step 2: Run the focused tests and verify RED.**

Run `cd server && go test ./jobs -run 'TestResolveJobFunc_FinancialSync|TestFinancialSync' -count=1`. Expected: FAIL because `FinancialSyncOptions` still requires `CredentialsPresent` and dispatch reads `TushareToken`.

- [x] **Step 3: Remove the credential gate.**

Delete `CredentialsPresent` and `errFinancialCredentialsMissing`. Start the job whenever source and database are available. Treat `source.ErrNoData` and `source.ErrNotImplemented` as optional dataset misses, log the dataset/source, and continue; preserve real transport and database errors in the returned joined error.

- [x] **Step 4: Remove token configuration.**

Delete `DataSource.TushareToken`, remove the `data_source.tushare_token` YAML block, and remove any unused `strings` import. Keep financial sync limits and schedule unchanged.

- [x] **Step 5: Run and commit.**

Run `cd server && gofmt -w config/config.go jobs/dispatch.go jobs/financial_sync.go jobs/dispatch_test.go jobs/financial_sync_test.go && go test ./jobs ./config -count=1`. Commit with `git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "refactor(data): remove paid source configuration"`.

## Task 4: Update active documentation and observability

**Files:** Modify `docs/ARCHITECTURE.md`, active sections of `docs/GOTCHAS.md`, and source-health tests if a provider list is hard-coded.

- [x] **Step 1: Update active topology documentation.**

Replace active `akshare + tushare` statements with `tencent + baostock + akshare`, document per-capability routing, and state that depth/per-tick are optional enhancements. Historical design/changelog references may remain but must be labeled historical.

- [x] **Step 2: Add a no-paid-provider regression check.**

Add a source-manager assertion that fails if `tushare` is registered. Verify `rg -n "source/tushare|TushareToken|tushare.New|api.tushare.pro" server docs/ARCHITECTURE.md docs/GOTCHAS.md` finds no runtime/config references.

- [x] **Step 3: Run documentation checks and commit.**

Run `git diff --check`. Commit with `git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "docs(data): document free source topology"`.

## Task 5: Full verification and local data recovery

**Files:** No new files; use the modified worktree.

- [x] **Step 1: Run all backend checks.**

Run `cd server && go test ./... && go vet ./... && go build ./...`. Expected: all tests, vet and build pass.

- [ ] **Step 2: Restart the local backend without a paid-source token.**

Verify `/health` reports database/Redis healthy and source health lists BaoStock but not Tushare.

- [ ] **Step 3: Run the free synchronization sequence.**

Run `stock_list_sync`, `industry_sync`, `industry_snapshot_sync`, `screen_run_sync`, and `ai_pick_sync` in that order. Verify BaoStock appears in job logs, active-stock industry coverage reaches at least 90%, and AI picks include source timestamps plus missing-data warnings.

- [ ] **Step 4: Verify enhancement-source degradation.**

If AkShare remains unavailable, confirm depth, per-tick and large-order jobs report `no_data`/unavailable without failing stock-list, industry, screening or AI-pick jobs.

- [x] **Step 5: Review the final diff.**

Run `git status --short`, `git log --oneline --decorate -6`, `git diff main...HEAD --stat`, and `git diff main...HEAD --check`. Confirm no local secret, database dump or unrelated user change is included. Do not push or merge until owner review.
