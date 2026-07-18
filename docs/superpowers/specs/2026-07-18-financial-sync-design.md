# Financial Sync Registration and Incremental Backfill Design

**Date:** 2026-07-18
**Branch:** `g17-financial-sync`

## Problem

The `scheduler_jobs` table contains an enabled `financial_sync` row, but the
runtime dispatcher does not recognize that name. The admin page therefore
shows the task as unregistered and the live cron has no next-run timestamp.

The original G5 implementation exists in Git history, but restoring it
unchanged would be unsafe:

- it hands the job the AkShare primary source, whose financial methods are
  deliberately unimplemented, instead of using `source.Manager` to reach the
  Tushare fallback;
- it requests all four endpoints for every active stock on every run;
- it swallows source failures, which can record an all-failed run as success;
- its quarter-first-day schedule fires before most statements are disclosed;
- an existing DB row keeps its old cron even if `config.yaml` changes.

## Decision

Restore the financial synchronization job with incremental, bounded Tushare
backfill. Run it daily during normal disclosure months and let each execution
process a limited slice of incomplete stocks. Successful rows remain persisted
when other requests fail, while the aggregate run is marked failed whenever
an operational source error occurs. A typed `ErrNoData` response means the
statement has not been disclosed yet and remains pending rather than failing
the daily run.

The supplied Tushare token is local runtime configuration. It must never appear
in tracked files, commits, logs, test fixtures, or this document.

## Alternatives considered

### Restore the historical job unchanged

This is the smallest diff, but it can issue more than twenty thousand requests
in one execution, uses the wrong source object, and produces misleading success
logs on total upstream failure.

### Rewrite the Tushare source around bulk report-period queries

This could reduce request volume further, but it changes the source contract,
depends on account-specific Tushare API permissions, and expands the change
beyond restoring the existing scheduler capability.

### Incremental bounded restoration (selected)

This preserves the existing `source.Source`, GORM model, scheduler, Redis lock,
and job-log boundaries. It fixes registration and reliability without a broad
data-source redesign.

## Configuration

Add a typed `financial_sync` block:

```yaml
financial_sync:
  max_stocks_per_run: 300
  request_interval: 350ms
```

Defaults are applied when values are missing or invalid. A run processing 300
completely empty stocks makes at most 1,200 upstream calls and remains below the
one-hour scheduler lock TTL at the default pace.

The local Tushare token is supplied through `data_source.tushare_token` in the
ignored `server/config.local.yaml`; the tracked base configuration keeps that
value empty.

## Schedule and target periods

The default six-field cron is:

```text
0 0 1 * 1-4,7-8,10 *
```

This runs at 01:00 Asia/Shanghai every day during January-April, July-August,
and October. Target report periods are deterministic from the run date:

- January-March: previous year end (`12-31`);
- April: previous year end plus current first quarter (`03-31`);
- July-August: current half year (`06-30`);
- October: current third quarter (`09-30`).

Outside those months a manual invocation returns zero rows without upstream
requests. The old persisted quarter-first-day specs are migrated only when they
exactly match the known seeded legacy values. User-edited cron expressions are
left untouched.

## Components

### Dispatcher

Add `financial_sync` to the known job names and resolve it through:

```text
RunWithLogging -> FinancialSync(source.Manager, DB, logger, options)
```

The manager itself is passed as `source.Source`; using `Manager.Primary()`
would pin the job to AkShare and prevent the intended fallback to Tushare.

### Job

For each target period:

1. Read active stock codes in deterministic order.
2. Read the existing `(ts_code, report_date)` keys from each of the four
   financial tables into completeness sets.
3. Select at most `max_stocks_per_run` stocks that are missing at least one
   required table.
4. Request only the missing balance, cashflow, income, and indicator datasets,
   pacing calls by `request_interval`.
5. Upsert each successful response using the existing composite unique key.
6. Continue after per-stock or per-table source errors and collect concise error
   summaries without including credentials or response bodies.

The global limit applies across all target periods in one run so April does not
silently double the configured workload.

### Scheduler seed migration

The YAML seed remains an initial default. Startup migration updates only the
known legacy `financial_sync` specs to the new disclosure-window cron and does
not overwrite arbitrary admin edits. The existing enabled DB row then resolves
to a live cron entry immediately after restart.

### Frontend

Remove the text claiming `financial_sync` is a stub. When financial tables are
empty, show that the scheduled incremental synchronization may still be filling
the current disclosure period.

## Error handling and observability

- Missing Tushare credentials fail the run before stock iteration with an
  actionable error recorded in `job_log`.
- No active stocks or no missing records is a successful zero-row run.
- `source.ErrNoData` leaves the dataset incomplete for a later daily retry and
  does not fail the run.
- A partial source failure preserves successful upserts and returns an
  aggregate error so `job_log.status` is `failed` with the true affected-row
  count.
- Context cancellation and timeout stop further requests promptly.
- Redis job locking remains provided by `RunWithLogging`; no separate locking
  mechanism is added.
- Logs include target periods, selected stock count, successful row count, and
  failure count, never the token.

## Testing

Use red-green TDD for each behavior:

1. Dispatcher test: `financial_sync` is known and resolves with a manager.
2. Period tests: each disclosure month produces the expected report periods;
   other months produce none.
3. Incremental tests: complete table keys are skipped and only missing datasets
   call the source.
4. Bound test: no run selects more than `max_stocks_per_run` stocks across all
   target periods.
5. Persistence tests: four-table upserts are idempotent.
6. Failure tests: partial and total source failures return aggregate errors,
   retain successful rows, and produce a failed `job_log` entry.
7. Seed migration tests: exact legacy specs migrate; custom specs remain intact.
8. Frontend test: empty-state copy no longer describes the job as a stub.

After focused tests, run Go tests/vet/build and frontend tests/type-check/lint/
build. A live smoke check uses the local token with a one-stock limit before the
normal 300-stock configuration is restored.

## Acceptance criteria

- The scheduler API reports `financial_sync` as enabled and live with a next
  run timestamp.
- A manual one-stock smoke run reaches Tushare without exposing the token.
- Successful financial rows are visible in the four `financial_*` tables.
- Re-running the same stock and period does not create duplicates.
- Partial failures are visible as failed job logs while successful rows remain.
- Existing custom scheduler expressions are not overwritten.
- The repository contains no Tushare token.

## Out of scope

- Implementing AkShare financial endpoints.
- Redesigning `source.Source` around bulk financial APIs.
- Backfilling every historical reporting period in one execution.
- Changing Tushare account permissions or rate limits.
