# G16 Data Sync Repair Design

## Goal

Restore an end-to-end local market-data path so alphahunter can populate a valid Shanghai/Shenzhen/Beijing A-share catalog, retain roughly 120 trading days of daily K-line data, expose current quote data, and render that data on the stock detail page.

## Context and confirmed failures

- MySQL currently contains 198 stocks, 0 daily K-line rows, and 0 quote rows.
- The Eastmoney catalog endpoint reports a much larger universe but caps the returned page below the requested `pz=5000`; the current client treats that short page as the end and stops.
- `kline_sync` discards every per-symbol fetch error and then records `success, 0 rows`.
- `quote_sync` is stored as `* * 9-15 * * 1-5`, which means every second with the scheduler's six-field parser, not every minute.
- The router is built before the scheduler configuration service, so `/api/v1/system/scheduler/jobs` is not mounted.
- The frontend expects legacy `quotes`/`points`/`freq` fields while the Go API returns `items`/`period`.
- `/stocks` has no selected symbol, so the stock page sends no data requests.
- On 2026-07-18, Eastmoney began returning empty connections from this machine. AkShare's current documentation still identifies `stock_zh_a_hist` as its Shanghai/Shenzhen/Beijing A-share history interface, while upstream issue reports document temporary IP blocking after frequent access. The repair therefore must be rate-limited and must report upstream unavailability honestly rather than recording false success.

## Approaches considered

### 1. Repair the existing Go source and scheduler path (selected)

Keep the existing `source.Manager -> jobs -> GORM -> API -> Vue` architecture. Correct pagination, host selection, rate control, error reporting, API contracts, and page selection. This produces a maintainable recurring sync and follows the repository's pure-Go constraint.

Trade-off: a complete first backfill can take tens of minutes, and an upstream IP block can still delay completion.

### 2. Add a one-off import script

Bypass scheduler jobs and insert downloaded rows directly into MySQL. This can be faster for one seed but duplicates parsing/upsert rules, is difficult to audit, and leaves recurring sync broken.

Rejected because the user needs the application to keep syncing after the initial load.

### 3. Switch primary market data to Tushare

Use Tushare for the catalog, K-line, and quote domains. This avoids Eastmoney-specific instability but requires a token and sufficient API points; the current installation has no token.

Deferred as a future fallback, not required for G16.

## Scope

### Included

1. Restore the frontend test baseline under Node 26 by explicitly binding jsdom's `window.localStorage` in the global test setup.
2. Correct A-share catalog pagination using bounded page sizes accepted by the upstream response, deduplicate by symbol, and classify Beijing symbols correctly.
3. Route history requests to a dedicated history host and include the parameters used by current AkShare history requests.
4. Make the initial K-line backfill cover 180 calendar days, which safely contains at least 120 recent trading sessions under normal calendars.
5. Add conservative pacing between per-symbol history requests and prevent overlapping scheduled runs.
6. Mark the K-line job failed when no symbols succeed, and return partial-success counts plus an aggregated error when only some symbols fail.
7. Correct quote scheduling to minute cadence and retain quote snapshots in MySQL through `quote_sync`.
8. Mount scheduler CRUD routes unconditionally and resolve the scheduler service inside each handler, so boot ordering cannot make the APIs disappear.
9. Align the Vue market API adapter with the Go response shapes and query names.
10. Give `/stocks` a deterministic usable entry: select the first active catalog symbol, update the route, then load detail/K-line/quote data independently so one unavailable source does not blank the entire page.
11. Run manual sync in dependency order and report exact row counts and coverage dates.

### Excluded

- Financial statement synchronization.
- A new paid provider or user-supplied Tushare token.
- Intraday K-line history beyond current real-time quote snapshots.
- Exchange-holiday calendar work.
- Unrelated UI redesign or scheduler feature expansion.

## Architecture and data flow

```text
manual run / cron
  -> stock_list_sync
       -> Eastmoney catalog pages
       -> validate + deduplicate + upsert stock
  -> kline_sync
       -> active stock codes from MySQL
       -> paced history requests (180 calendar days)
       -> per-code upsert into kline_daily
       -> success/partial/failed JobLog outcome
  -> quote_sync
       -> active stock codes
       -> chunked quote request
       -> append quote_realtime snapshots

Vue /stocks/:code
  -> stock detail from MySQL
  -> K-line API (DB first, upstream only on complete miss)
  -> quote API (live source)
  -> WebSocket subscription for subsequent quote updates
```

The database remains the read-side source of truth. WebSocket quote broadcasts remain ephemeral and do not substitute for the scheduled quote snapshot job.

## Error handling

- Catalog sync fails if a page cannot be fetched before the reported total is reached; it must not silently persist a partial universe as a successful full sync.
- K-line sync records per-symbol failures. Any run with one or more upstream symbol failures returns an aggregated error after persisting the successful rows, so `job_log` marks the run failed while retaining its real `records_affected` count. A zero-row all-failed run is always failed.
- Upstream rate limiting and unavailable responses are surfaced in `job_log.error_message` with success/failure counts.
- Frontend detail, K-line, and quote requests settle independently. K-line or quote failure shows an empty/error state without discarding a successfully loaded stock identity.
- Actual data synchronization is not claimed complete until catalog count, distinct K-line symbol count, date coverage, and latest quote snapshot are queried from MySQL.

## Testing strategy

- Frontend baseline regression: `localStorage` works through the existing test setup on Node 26.
- Source unit tests: pagination continues when upstream caps a page; Beijing classification; history URL uses the history base and required parameters.
- Job unit tests: all-symbol failure produces a job error; partial results persist; lookback covers 180 calendar days; quote cron normalization is minute-based.
- Initialization/router test: scheduler CRUD routes are present after normal boot wiring.
- Frontend API tests: response mapping uses `items`, `period`, and `trade_time`; request query uses `period/start/end`.
- Stock page test: `/stocks` selects an available symbol and independent request failures do not blank successful sections.
- Full verification: Go tests/vet/build, frontend tests/type-check/build, manual API smoke tests, and MySQL coverage queries.

## Data synchronization runbook

After tests and builds pass:

1. Restart the repaired backend.
2. Run `stock_list_sync` manually and verify the catalog is complete enough for the upstream-reported A-share universe.
3. Run `index_list_sync` and `industry_sync`.
4. Run `kline_sync`; if Eastmoney is still blocking the IP, stop and report the external blocker rather than retrying aggressively.
5. Run `quote_sync` only when the upstream returns live snapshots.
6. Query MySQL counts, distinct symbols, min/max trade dates, and latest snapshot time.
7. Open a concrete route such as `/stocks/600519.SH` only if that symbol exists in the synchronized catalog; otherwise use the first active symbol.

## Acceptance criteria

- The full frontend test baseline passes under the current Node runtime.
- Scheduler admin list and manual-run endpoints return non-404 responses.
- `quote_sync` runs at most once per minute during configured hours.
- A zero-row K-line run caused by upstream failures is recorded as failed, not successful.
- Frontend and backend market contracts agree without unsafe field assertions.
- `/stocks` resolves to a concrete valid symbol or shows an explicit empty-catalog state.
- Final report states exact persisted counts and dates; if upstream remains unavailable, it states that synchronization is blocked and preserves the last valid database state.
