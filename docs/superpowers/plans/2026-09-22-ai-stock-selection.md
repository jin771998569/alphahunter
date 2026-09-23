# AI Stock Selection Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a MySQL/GORM-backed AI stock-selection pipeline that first ranks industries, then ranks stocks within those industries, produces auditable LLM explanations, and feeds a paper portfolio for 5–20 trading-day validation.

**Architecture:** Add a deterministic screening funnel before the existing `ai_pick` LLM service. The funnel persists each run and result, while industry snapshots provide reusable daily aggregates. The LLM receives only structured, timestamped evidence and produces explanations; it does not calculate scores or place real orders. A separate evaluation job fills T+1/T+5/T+20 realized and excess returns.

**Tech Stack:** Go 1.22+, Gin, GORM, MySQL 8, existing source/jobs/scheduler patterns, Vue 3 + TypeScript, Vitest, SQLite test fixtures, existing `llm.Manager`, existing paper-trade attribution.

---

## Scope decisions

- Initial universe: all active A-share stocks after the industry-code data-quality gate.
- Industry granularity:申万一级, approximately 31 industries; select the top 10 per run.
- Stock horizon: `swing`, targeting 5–20 trading days. The schema keeps a `horizon`/`profile` field for future short and medium sleeves.
- Candidate cap: 50 stocks per run before LLM review.
- Frontend: add a `/screener` research workbench; keep `/ai-pick` as the historical LLM-pick view.
- Data gaps: industry-code absence is fatal for a run; missing finance/news/capital dimensions are recorded as warnings and cause proportional weight redistribution.
- Capital-flow fallback: use existing `top_list.net_amount` first; a persisted per-fill source is a later enhancement, not a dependency for the first end-to-end pipeline.
- All jobs are disabled by default until a paper run has been reviewed.

## File map

### Create

- `server/model/screen_run.go` — GORM models for `screen_run` and `screen_result`.
- `server/model/pick_evaluation.go` — GORM model for realized pick evaluation.
- `server/service/industry_strength_service.go` — pure industry scoring and persistence orchestration.
- `server/service/screen_service.go` — hard filters, factor scoring, ranking, and run persistence.
- `server/service/pick_evaluation_service.go` — T+N evaluation and aggregate metrics.
- `server/jobs/industry_snapshot_sync.go` — daily industry snapshot job.
- `server/jobs/screen_run_sync.go` — daily screening job.
- `server/jobs/pick_evaluation_sync.go` — evaluation backfill job.
- `server/api/v1/screener.go` — screening run and result endpoints.
- `frontend/src/api/screener.ts` — screener API client and response types.
- `frontend/src/views/ScreenerView.vue` — industry ranking and candidate workbench.
- `server/service/industry_strength_service_test.go` — industry scoring tests.
- `server/service/screen_service_test.go` — filter and factor tests.
- `server/service/pick_evaluation_service_test.go` — T+N evaluation tests.
- `server/jobs/industry_snapshot_sync_test.go` — industry job tests.
- `server/jobs/screen_run_sync_test.go` — screen job tests.
- `server/jobs/pick_evaluation_sync_test.go` — evaluation job tests.
- `server/api/v1/screener_test.go` — endpoint contract tests.
- `frontend/tests/screener.test.ts` — frontend API/view tests.

### Modify

- `server/model/stock.go` — preserve and index the industry fields during stock upsert.
- `server/model/forecast.go` — extend `IndustrySnapshot` with factor scores and warning metadata.
- `server/model/automigrate.go` — register new models.
- `server/source/akshare/stock.go` — request and map Eastmoney industry fields.
- `server/jobs/stock_list_sync.go` — update industry columns during upsert and add backfill helper.
- `server/config.yaml` — add `ai_selection` profile, weights, filters, and disabled schedules.
- `server/service/ai_pick_service.go` — accept an optional structured context and enrich the prompt.
- `server/jobs/ai_pick_sync.go` — consume `screen_result` candidates when a screening run exists.
- `server/router/router.go` — register screener routes.
- `server/main.go` — wire the new services and jobs.
- `server/jobs/dispatch.go` — register the three new job names.
- `frontend/src/router/index.ts` — register `/screener`.
- `frontend/src/components.d.ts` — update only if automatic component generation requires it.

---

### Task 1: Make industry classification available and auditable

**Files:**
- Modify: `server/source/akshare/stock.go`
- Modify: `server/jobs/stock_list_sync.go`
- Modify: `server/model/stock.go`
- Create: `server/source/akshare/stock_test.go`
- Create: `server/jobs/stock_list_sync_test.go`

- [ ] **Step 1: Write the failing source-mapping test**

Add a fixture row containing `f12`, `f13`, `f14`, `f100` (industry code), and `f101` (industry name). Assert `mapStockRow` returns valid `IndustryCode` and `Industry` values while retaining the existing TS code and market mapping.

- [ ] **Step 2: Run the focused test and verify it fails**

Run:

```bash
cd server
go test ./source/akshare -run TestMapStockRow_Industry -count=1
```

Expected: FAIL because the mapped `Stock` has invalid/empty industry fields.

- [ ] **Step 3: Implement the minimal mapping and upsert change**

Request `f100,f101` in `stockListPath`, map them to `sql.NullString{String: value, Valid: value != ""}`, and add `industry` plus `industry_code` to `StockListSync` and `StockListSyncOnce` `AssignmentColumns`.

- [ ] **Step 4: Add the backfill quality test**

Seed two stocks, one with a valid source classification and one with a missing classification. Assert the backfill updates only the valid row and returns a warning count for the missing row; it must not overwrite an existing valid classification with empty values.

- [ ] **Step 5: Run source and job tests**

Run:

```bash
cd server
go test ./source/akshare ./jobs -run 'Test(MapStockRow_Industry|StockListSync)' -count=1
```

Expected: PASS with no database error.

- [ ] **Step 6: Commit the task**

```bash
git add server/source/akshare/stock.go server/source/akshare/stock_test.go server/jobs/stock_list_sync.go server/jobs/stock_list_sync_test.go server/model/stock.go
git commit -m "feat(selection): persist stock industry classification"
```

### Task 2: Add industry snapshots and deterministic industry scoring

**Files:**
- Modify: `server/model/forecast.go`
- Modify: `server/model/automigrate.go`
- Create: `server/service/industry_strength_service.go`
- Create: `server/service/industry_strength_service_test.go`
- Create: `server/jobs/industry_snapshot_sync.go`
- Create: `server/jobs/industry_snapshot_sync_test.go`
- Modify: `server/config.yaml`

- [ ] **Step 1: Define the scoring contract and failing pure-function tests**

Create test fixtures for four industries and assert:

```go
type IndustryStrengthInput struct {
    Momentum, ThemeHeat, Capital, Sentiment, Prosperity, Crowding *float64
}
```

The tests must verify: scores are in `[0,100]`, missing dimensions redistribute the remaining weights proportionally, high crowding lowers the score, and equal inputs produce equal scores.

- [ ] **Step 2: Run the tests and verify the expected failure**

```bash
cd server
go test ./service -run TestIndustryStrength -count=1
```

Expected: FAIL because the scoring function and service do not exist.

- [ ] **Step 3: Implement robust normalization and scoring**

Add pure helpers for median/MAD normalization, `[0,100]` mapping, proportional weight redistribution, and the configured formula:

```text
0.35*momentum + 0.20*theme + 0.15*capital
+ 0.10*sentiment + 0.20*prosperity - 0.15*crowding
```

Return a score, per-dimension values, ranking, and warnings. Do not call an LLM from this service.

- [ ] **Step 4: Extend the snapshot model**

Add nullable `ThemeHeat`, `Sentiment`, `Prosperity`, `Crowding`, `StrengthScore`, and JSON `Extra` fields to `IndustrySnapshot`. Register it through the existing `MigrateAll` path; do not use hand-written production DDL.

- [ ] **Step 5: Implement the snapshot job**

Aggregate only data with `trade_date`/`snapshot_date <= runDate`. Group by `stock.industry_code`, calculate 1d/5d/20d relative momentum, breadth, zt/theme heat, top-list capital fallback, news sentiment, finance coverage, and crowding. Write one idempotent snapshot per industry/date using GORM `OnConflict`.

If `stock.industry_code` coverage is zero or below the configured quality gate, return an error and do not write a partial successful run. For individual missing dimensions, record warnings and redistribute weights.

- [ ] **Step 6: Add job tests for idempotency and degradation**

Test one complete fixture, a duplicate run, missing news/finance rows, and the empty industry-code fail-fast case. Assert duplicate execution does not create extra snapshots.

- [ ] **Step 7: Add disabled configuration**

Add `ai_selection.industry` weights and `industry_snapshot_sync` schedule with `enabled: false`; keep all defaults explicit so a missing section cannot silently activate a new job.

- [ ] **Step 8: Run and commit**

```bash
cd server
go test ./service -run TestIndustryStrength -count=1
go test ./jobs -run TestIndustrySnapshotSync -count=1
git diff --check
git add server/model/forecast.go server/model/automigrate.go server/service/industry_strength_service.go server/service/industry_strength_service_test.go server/jobs/industry_snapshot_sync.go server/jobs/industry_snapshot_sync_test.go server/config.yaml
git commit -m "feat(selection): rank industries with auditable snapshots"
```

### Task 3: Build the stock screening funnel

**Files:**
- Create: `server/model/screen_run.go`
- Modify: `server/model/automigrate.go`
- Create: `server/service/screen_service.go`
- Create: `server/service/screen_service_test.go`
- Create: `server/jobs/screen_run_sync.go`
- Create: `server/jobs/screen_run_sync_test.go`
- Modify: `server/config.yaml`

- [ ] **Step 1: Write failing filter and factor tests**

Use fixture stocks that cover ST exclusion, insufficient listing age, low liquidity, invalid turnover, missing financial data, strong industry-relative momentum, and high crowding. Assert hard filters return a reason code and valid rows receive factor scores.

- [ ] **Step 2: Verify the tests fail**

```bash
cd server
go test ./service -run TestScreen -count=1
```

Expected: FAIL because `ScreenService` and the persisted run/result models do not exist.

- [ ] **Step 3: Add run/result models**

Create `ScreenRun` with `RunDate`, `Profile`, `UniverseCount`, `FilterPassedCount`, JSON `TopIndustries`, `Status`, JSON `Warnings`, and `Error`. Create `ScreenResult` with `RunID`, `RunDate`, `TSCode`, `IndustryCode`, JSON `FactorScores`, `CompositeScore`, `RankInRun`, `EnteredAI`, and nullable `AIPickID`. Add indexes on `(run_id)` and `(run_date, rank_in_run)` and register both models in `MigrateAll`.

- [ ] **Step 4: Implement deterministic hard filters**

Expose a pure function:

```go
func ApplyStockFilter(stock StockScreenInput, cfg SelectionFilterConfig) (bool, string)
```

Return explicit reasons such as `st`, `new_listing`, `low_amount_20d`, `turnover_out_of_range`, and `financial_red_flag`. Missing optional finance values pass with a warning; missing industry classification fails the run before per-stock filtering.

- [ ] **Step 5: Implement factor scoring within industry**

Calculate normalized `trend`, `rel_strength`, `chip`, `capital`, and `fund` values only among the same industry. Use the initial weights `0.35/0.20/0.15/0.15/0.15`, subtract `chase_high` penalty, and preserve raw values in `FactorScores`. Do not use future rows, and use the latest record whose timestamp is no later than `runDate`.

- [ ] **Step 6: Implement the run transaction and ranking**

`ScreenService.Run(ctx, runDate, profile)` must:

1. create a `running` row;
2. verify industry coverage;
3. load active stocks and count the universe;
4. apply hard filters;
5. load the top configured industries from `IndustrySnapshot`;
6. score only their members;
7. rank deterministically by score, TS code as tie-breaker;
8. persist no more than `candidates_max` results;
9. mark the run `done`, or mark it `failed` with the error and warning JSON.

Use a database transaction so a failed run cannot leave a `done` header with partial results.

- [ ] **Step 7: Test the job wrapper**

Assert the job returns the candidate count, writes a job log through the existing wrapper, is idempotent for `(run_date, profile)`, and does not report success when industry coverage fails.

- [ ] **Step 8: Run and commit**

```bash
cd server
go test ./service -run TestScreen -count=1
go test ./jobs -run TestScreenRunSync -count=1
git diff --check
git add server/model/screen_run.go server/model/automigrate.go server/service/screen_service.go server/service/screen_service_test.go server/jobs/screen_run_sync.go server/jobs/screen_run_sync_test.go server/config.yaml
git commit -m "feat(selection): add industry-aware stock screening"
```

### Task 4: Enrich LLM review with industry and factor evidence

**Files:**
- Modify: `server/service/ai_pick_service.go`
- Modify: `server/service/ai_pick_service_test.go`
- Modify: `server/jobs/ai_pick_sync.go`
- Modify: `server/jobs/ai_pick_sync_test.go`
- Modify: `server/model/screen_run.go`
- Modify: `server/config.yaml`

- [ ] **Step 1: Add failing prompt-context tests**

Add a `PickContext` fixture containing industry stage, industry score, factor scores, two drivers, two risks, and three evidence items. Assert the generated prompt includes all supplied evidence and does not invent fields not present in the context. Assert an empty context keeps the current two-line behavior for compatibility.

- [ ] **Step 2: Verify prompt tests fail**

```bash
cd server
go test ./service -run 'TestAIPick.*Context|TestBuildPickPrompt' -count=1
```

Expected: FAIL because `PickInput` has no context and `buildPickPrompt` does not render it.

- [ ] **Step 3: Implement typed prompt context**

Add typed fields for `IndustryReview`, `FactorScores`, `NewsEvidence`, and `DataEvidence`. Keep the prompt builder deterministic and bounded: cap text lengths, sort evidence by timestamp, and include the `as_of` cutoff. The system prompt must require JSON-only output, Chinese reason text of at most 120 characters, and evidence-only reasoning.

- [ ] **Step 4: Add the industry-review call boundary**

Create a small service method that accepts the top industry snapshots and returns structured `stance`, `drivers`, `risks`, and `narrative`. Parse into typed JSON, persist raw response, and return a non-fatal warning when the provider fails. The stock review must still run with an absent industry narrative.

- [ ] **Step 5: Switch the cron candidate source**

When a completed `screen_run` exists for the target date, `AIPickSync` must read its top `screen_result` rows instead of `watchlist ∪ hot_codes`. Preserve the existing per-code failure semantics and keep the old fallback only when screening is disabled.

- [ ] **Step 6: Test mock end-to-end behavior**

Assert the mock provider receives enriched context, `ai_pick` stores the structured action/confidence/reason, `screen_result.ai_pick_id` is populated, and an industry-review provider failure still allows per-stock picks.

- [ ] **Step 7: Run and commit**

```bash
cd server
go test ./service -run 'TestAIPick.*' -count=1
go test ./jobs -run 'TestAIPickSync' -count=1
git diff --check
git add server/service/ai_pick_service.go server/service/ai_pick_service_test.go server/jobs/ai_pick_sync.go server/jobs/ai_pick_sync_test.go server/model/screen_run.go server/model/automigrate.go server/config.yaml
git commit -m "feat(selection): enrich ai picks with industry evidence"
```

### Task 5: Add paper-pick evaluation and attribution

**Files:**
- Create: `server/model/pick_evaluation.go`
- Modify: `server/model/automigrate.go`
- Create: `server/service/pick_evaluation_service.go`
- Create: `server/service/pick_evaluation_service_test.go`
- Create: `server/jobs/pick_evaluation_sync.go`
- Create: `server/jobs/pick_evaluation_sync_test.go`
- Modify: `server/config.yaml`

- [ ] **Step 1: Write failing T+N evaluation tests**

Seed a pick date, entry close, future closes, and benchmark closes. Assert T+1, T+5, and T+20 use the first available trading-day close at or after the target horizon, calculate actual and benchmark returns, and write no duplicate `(pick_id, horizon)` rows.

- [ ] **Step 2: Verify the tests fail**

```bash
cd server
go test ./service -run TestPickEvaluation -count=1
```

Expected: FAIL because the model and evaluation service do not exist.

- [ ] **Step 3: Add the evaluation model and service**

Create `PickEvaluation` with `PickID`, `TSCode`, `Horizon`, `EntryClose`, `EvalClose`, `ActualReturn`, `BenchmarkReturn`, `ExcessReturn`, and `EvaluatedAt`; add the unique key `(pick_id, horizon)`. Use GORM `OnConflict{DoNothing:true}` for idempotent writes.

- [ ] **Step 4: Implement the evaluation job**

Query unevaluated picks whose target date is available, evaluate only the 1/5/20 trading-day horizons, and continue per pick when a stock or benchmark price is missing. Record warnings and return the number of newly written evaluations.

- [ ] **Step 5: Add aggregate metrics**

Expose pure aggregation for win rate, average excess return, median excess return, maximum adverse excursion proxy, and sample count split by action, profile, industry, and confidence bucket. Require a minimum sample count before showing a comparative conclusion.

- [ ] **Step 6: Run and commit**

```bash
cd server
go test ./service -run TestPickEvaluation -count=1
go test ./jobs -run TestPickEvaluationSync -count=1
git diff --check
git add server/model/pick_evaluation.go server/model/automigrate.go server/service/pick_evaluation_service.go server/service/pick_evaluation_service_test.go server/jobs/pick_evaluation_sync.go server/jobs/pick_evaluation_sync_test.go server/config.yaml
git commit -m "feat(selection): evaluate ai pick outcomes"
```

### Task 6: Add screener API and research workbench

**Files:**
- Create: `server/api/v1/screener.go`
- Create: `server/api/v1/screener_test.go`
- Modify: `server/router/router.go`
- Modify: `server/main.go`
- Modify: `server/jobs/dispatch.go`
- Create: `frontend/src/api/screener.ts`
- Create: `frontend/src/views/ScreenerView.vue`
- Modify: `frontend/src/router/index.ts`
- Create: `frontend/tests/screener.test.ts`

- [ ] **Step 1: Write failing API contract tests**

Test authenticated requests for:

```text
GET /api/v1/screen/runs?date=YYYY-MM-DD
GET /api/v1/screen/runs/:id
GET /api/v1/screen/industries?date=YYYY-MM-DD
GET /api/v1/screen/results?run_id=:id
```

Assert the response exposes run status, warning messages, industry rank/stage/score, candidate factor scores, and AI review fields without exposing raw provider secrets.

- [ ] **Step 2: Verify the API tests fail**

```bash
cd server
go test ./api/v1 -run TestScreener -count=1
```

Expected: FAIL because the handlers and routes are not registered.

- [ ] **Step 3: Implement read-only handlers and routes**

Follow existing `mustXxxSvc` and error-mapping patterns. Return `401` for missing auth, `400` for malformed dates/IDs, `404` for absent runs, and `503` when the screening service is not wired. Keep all query limits bounded.

- [ ] **Step 4: Wire services and jobs**

Construct services in `main.go`, register model migrations, add `industry_snapshot_sync`, `screen_run_sync`, and `pick_evaluation_sync` to `dispatch.go`, and keep each new scheduler entry disabled by default.

- [ ] **Step 5: Build the research workbench**

Create a Vue page with:

1. date/profile selector and refresh state;
2. market-status banner;
3. industry ranking table with stage, score, breadth, drivers, and risks;
4. candidate table with industry rank, composite score, factor chips, confidence, and signal;
5. detail drawer showing evidence and AI reason;
6. empty, loading, warning, and failed-run states;
7. a link to `/ai-pick` for historical generated picks.

Use the existing Axios instance and UI components; do not import Axios directly in the view.

- [ ] **Step 6: Add frontend tests**

Mock the API client and assert the page renders the industry ranking, candidate score, warning state, and empty state. Verify a failed API call does not leave stale rows visible.

- [ ] **Step 7: Run all focused verification**

```bash
cd server
go test ./api/v1 -run TestScreener -count=1
go test ./service -run 'Test(IndustryStrength|Screen|AIPick|PickEvaluation)' -count=1
go test ./jobs -run 'Test(IndustrySnapshotSync|ScreenRunSync|AIPickSync|PickEvaluationSync)' -count=1
cd ../frontend
npm test -- --run tests/screener.test.ts
npm run type-check
npm run build
```

- [ ] **Step 8: Commit the end-to-end task**

```bash
git add server/api/v1/screener.go server/api/v1/screener_test.go server/router/router.go server/main.go server/jobs/dispatch.go frontend/src/api/screener.ts frontend/src/views/ScreenerView.vue frontend/src/router/index.ts frontend/tests/screener.test.ts
git commit -m "feat(selection): expose ai screening workbench"
```

---

## Final verification and rollout

- [ ] Run `git diff --check` and confirm the worktree contains only intentional changes.
- [ ] Run the focused Go and frontend tests from every task.
- [ ] Run `go test ./...`; if an unrelated pre-existing test fails, record the exact package and failure without hiding it.
- [ ] Run `npm test` and `npm run build`.
- [ ] Start MySQL 8 and Redis, migrate through the normal Go bootstrap, and manually trigger jobs in this order: industry snapshot, screening, AI review, evaluation.
- [ ] Verify the database has one idempotent run for the selected date/profile, no future-dated inputs, and auditable warning JSON.
- [ ] Verify `/screener` shows industry and candidate data while `/ai-pick` retains historical LLM picks.
- [ ] Keep real orders disabled; only the existing paper-trade attribution may consume the generated signal.
- [ ] Review at least 100 evaluated paper signals before changing weights. Do not promote the strategy beyond `draft` until out-of-sample and paper-trade criteria are met.

## Commit sequence

```text
feat(selection): persist stock industry classification
feat(selection): rank industries with auditable snapshots
feat(selection): add industry-aware stock screening
feat(selection): enrich ai picks with industry evidence
feat(selection): evaluate ai pick outcomes
feat(selection): expose ai screening workbench
```
