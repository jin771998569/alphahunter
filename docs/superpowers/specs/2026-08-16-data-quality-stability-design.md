# Data Quality and Source Stability Design

Date: 2026-08-16  
Scope: Phase A — basic market data and financial data  
Branch: `g24-data-quality-stability`

## Goal

Make the existing Tencent → AkShare → Tushare ingestion path safer to operate by:

- retrying transient upstream failures with bounded backoff;
- refusing malformed or contaminated rows before persistence;
- exposing accepted/rejected data and retry behavior through low-cardinality metrics;
- making source health checks report the actual primary-source state.

The change must preserve the current fallback model and existing database schema.

## In scope

### Sources

- Tencent: daily K-line and realtime quotes.
- AkShare: stock catalog, index catalog, industry catalog, daily/intraday market data and fallback market data.
- Tushare: the four financial datasets.

News, LLM, notification, depth, large-order and per-tick providers are out of scope.

### Sync paths

- `stock_list_sync`
- `index_list_sync`
- `industry_sync`
- `kline_sync`
- `quote_sync`
- `financial_sync`

## Design

### 1. Shared transient retry

Add one small retry helper in the `source` package and reuse it from the existing HTTP clients. The helper will:

- make at most three attempts by default;
- retry only source-unavailable, rate-limited and invalid-response errors;
- use bounded exponential delays between attempts;
- stop immediately for context cancellation, bad requests, no-data, not-implemented and permission errors;
- return the final typed source error unchanged so `source.Manager` can still select fallbacks.

The helper will not add a circuit breaker or background state. That keeps recovery deterministic and avoids hiding a provider after a short outage.

### 2. Response quality gates

Quality gates run before the existing upsert calls. Invalid rows are counted and dropped; if a response is empty or has an excessive invalid-row ratio, the operation returns an error and writes nothing from that response.

#### Catalog data

- Validate stock codes and required identity fields.
- Validate index and industry keys required by their unique constraints.
- Deduplicate rows by their natural key before persistence.
- Reject an entirely empty or entirely invalid response.

#### Daily K-line

- Match the requested stock code.
- Require a non-zero trade date inside the requested window.
- Require positive OHLC values with `low <= open/close <= high`.
- Require non-negative volume and amount when present.
- Deduplicate by `(ts_code, trade_date)`.

#### Realtime quotes

- Accept only codes requested by the caller.
- Require a valid code and a usable price snapshot.
- Deduplicate by code within one response.
- Treat an empty response as no-write and an error for the sync job.

#### Financial data

- Match the requested `ts_code` and report period.
- Reject future report dates.
- Deduplicate by `(ts_code, report_date)`.
- Preserve nullable financial fields; missing optional ratios are not themselves invalid.
- Keep the existing fail-fast behavior when the Tushare token is missing.

The quality layer will operate on typed model slices and will not introduce a new audit table.

### 3. Metrics

Add bounded Prometheus counters for:

- source retry attempts, labeled by source and operation;
- rows accepted, labeled by sync/domain;
- rows rejected, labeled by sync/domain and a small fixed reason set.

Existing source latency, fallback and error metrics remain the source of truth for upstream health. No stock code or provider response text is used as a metric label.

### 4. Source health

Extend the source health report so the primary provider is actually pinged and its result is returned. Existing API fields remain compatible; the scheduler diagnostic endpoint will stop assuming the primary is always healthy.

### 5. Persistence behavior

- Valid rows continue using the existing GORM upsert paths.
- Invalid rows never reach `Create`, `CreateInBatches` or `Save`.
- Existing rows are never deleted because a provider returns a partial catalog.
- Partial per-stock K-line progress remains persisted, while the job log retains a failure when any stock failed.
- Retries happen inside the source client before fallback selection, so fallback still represents provider-level degradation rather than an individual transient packet loss.

## Testing strategy

Tests are written before production changes for each behavior:

1. Retry succeeds after transient failures and stops at the attempt limit.
2. Permanent and non-retryable errors are not retried.
3. Primary source health is checked and reported accurately.
4. Catalog validators drop malformed and duplicate rows.
5. K-line validators reject impossible price relationships and out-of-window dates.
6. Quote validators reject codes outside the request set and duplicate snapshots.
7. Financial validators reject mismatched periods and codes while allowing nullable fields.
8. Existing job persistence tests continue to pass with accepted rows only.

Verification commands:

```bash
cd server
GOCACHE=/private/tmp/alphahunter-gocache go test ./... -count=1
go vet ./...
go build ./...

cd ../frontend
npm run type-check
npm test -- --run
```

The pre-existing `service/TestDepth_Aggregate_PartialCurrentBucketExcluded` failure will be reported separately and is not part of this design.

## Non-goals

- No new data provider.
- No database migration or audit table.
- No frontend changes.
- No historical cleanup or backfill command.
- No circuit breaker.
- No changes to depth, large-order or per-tick ingestion.

## Acceptance criteria

- A transient upstream outage causes bounded retries and then normal fallback behavior.
- Malformed rows cannot be written to the six in-scope ingestion paths.
- The metrics endpoint exposes retries and quality rejection counts without unbounded labels.
- `/api/v1/system/scheduler` reports the real primary-source health.
- Existing valid data synchronization and all existing API contracts remain intact.
