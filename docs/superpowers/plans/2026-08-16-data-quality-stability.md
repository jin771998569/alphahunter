# Data Quality and Source Stability Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox syntax for tracking.

**Goal:** Make basic market and financial ingestion resilient to transient upstream failures and prevent malformed rows from reaching MySQL.

**Architecture:** Add one bounded retry helper in the source package, one typed quality-validation unit in jobs, and one metrics unit in core/metrics. Existing providers, fallback ordering, GORM models, and database schema remain unchanged. Sync jobs validate before their current upsert calls and preserve partial K-line progress.

**Tech Stack:** Go 1.22+, net/http, errors.Is, GORM, Prometheus client, Go testing.

---

## File map

- Create server/source/retry.go and server/source/retry_test.go: bounded retry policy and tests.
- Modify server/source/akshare/client.go, server/source/tencent/client.go, and server/source/tushare/client.go: route HTTP attempts through the retry helper.
- Modify server/source/manager.go, server/source/manager_test.go, and server/api/v1/scheduler.go: report primary health instead of assuming it is healthy.
- Create server/core/metrics/quality.go and server/core/metrics/quality_test.go: accepted/rejected/retry counters.
- Create server/jobs/quality.go and server/jobs/quality_test.go: catalog, K-line, quote, and financial validators.
- Modify the six sync jobs and their existing tests to validate before persistence.
- Modify docker/monitoring/rules/source.yml: alert on sustained source failures and quality rejection rate.

## Task 1: Add the retry helper

Files:
- Create server/source/retry.go
- Test server/source/retry_test.go

- [ ] Step 1: Write failing retry tests.

Cover these exact behaviors:

~~~go
func TestRetryEventuallySucceeds(t *testing.T) {
    // Return ErrSourceUnavailable twice, then a value.
    // Assert the value is returned and attempts == 3.
}

func TestRetryDoesNotRetryPermanentErrors(t *testing.T) {
    // Return ErrBadRequest and assert attempts == 1.
}

func TestRetryStopsAtMaxAttempts(t *testing.T) {
    // Always return ErrRateLimited with MaxAttempts=3.
    // Assert attempts == 3 and the final error is ErrRateLimited.
}

func TestRetryHonorsContextCancellation(t *testing.T) {
    // Cancel before the second delay.
    // Assert the operation is not called again and ctx.Err() is returned.
}
~~~

Use a zero-delay policy in tests.

- [ ] Step 2: Run the focused tests and verify they fail.

Run:

~~~bash
cd server
GOCACHE=/private/tmp/alphahunter-gocache go test ./source -run 'TestRetry' -count=1
~~~

Expected: compile failure because RetryPolicy and Retry do not exist.

- [ ] Step 3: Implement the minimal helper.

Define RetryPolicy with MaxAttempts, BaseDelay, and MaxDelay, plus:

~~~go
var DefaultRetryPolicy = RetryPolicy{
    MaxAttempts: 3,
    BaseDelay: 200 * time.Millisecond,
    MaxDelay: 2 * time.Second,
}

func Retry[T any](
    ctx context.Context,
    policy RetryPolicy,
    op func(context.Context) (T, error),
) (T, error)
~~~

Retry only when IsTransient(err) is true, clamp invalid policy values to defaults, double the delay after each failed attempt, and use a timer interrupted by ctx.Done().

- [ ] Step 4: Run the focused tests and verify they pass.

Run the Step 2 command. Expected: all retry tests pass.

- [ ] Step 5: Commit.

~~~bash
git add server/source/retry.go server/source/retry_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'feat(source): add bounded transient retries'
~~~

## Task 2: Use retries in source HTTP clients

Files:
- Modify server/source/akshare/client.go
- Modify server/source/tencent/client.go
- Modify server/source/tushare/client.go
- Extend the existing source client tests

- [ ] Step 1: Add a failing client-level retry test.

Use the existing fake HTTP-server pattern in source/akshare/akshare_test.go. Return HTTP 503 twice and HTTP 200 once; assert the successful body and three requests.

- [ ] Step 2: Run the focused test and verify it fails.

~~~bash
GOCACHE=/private/tmp/alphahunter-gocache go test ./source/akshare -run 'Test.*Retry' -count=1
~~~

Expected: the client returns on the first 503 and the request count is 1.

- [ ] Step 3: Wrap one complete source request.

Call source.Retry around the existing HTTP attempt operation so each retry receives the caller context and returns the same typed source errors. Do not retry bad parameters or no-data responses.

- [ ] Step 4: Run all source client tests.

~~~bash
GOCACHE=/private/tmp/alphahunter-gocache go test ./source/... -count=1
~~~

Expected: all source tests pass.

- [ ] Step 5: Commit.

~~~bash
git add server/source/akshare/client.go server/source/tencent/client.go server/source/tushare/client.go server/source/*_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'feat(source): retry transient provider responses'
~~~

## Task 3: Fix primary-source health reporting

Files:
- Modify server/source/manager.go
- Modify server/api/v1/scheduler.go
- Test server/source/manager_test.go and server/api/v1/scheduler_test.go

- [ ] Step 1: Write failing health-report tests.

Use a fake source whose HealthCheck returns an error. Assert the report contains the primary name, PrimaryOK=false, and the error string. Add a handler test that reports the primary unhealthy instead of always setting OK=true.

- [ ] Step 2: Run focused tests and verify the old behavior fails.

~~~bash
GOCACHE=/private/tmp/alphahunter-gocache go test ./source ./api/v1 -run 'Test.*Health|Test.*Scheduler' -count=1
~~~

Expected: the primary source is reported healthy even though its health check fails.

- [ ] Step 3: Extend the report compatibly.

Add PrimaryOK bool and PrimaryErr string to source.HealthReport, ping the primary inside HealthReport, and map those fields into the existing API SourceHealth response. Keep source names unchanged.

- [ ] Step 4: Run source and API tests.

~~~bash
GOCACHE=/private/tmp/alphahunter-gocache go test ./source ./api/v1 -count=1
~~~

- [ ] Step 5: Commit.

~~~bash
git add server/source/manager.go server/source/manager_test.go server/api/v1/scheduler.go server/api/v1/scheduler_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'fix(source): report primary health accurately'
~~~

## Task 4: Add quality metrics and validators

Files:
- Create server/core/metrics/quality.go and server/core/metrics/quality_test.go
- Create server/jobs/quality.go and server/jobs/quality_test.go

- [ ] Step 1: Write failing validator tests.

Cover:
- stock list drops malformed codes and duplicate ts_code values;
- index and industry lists reject empty natural keys;
- K-line validation drops high < low, non-positive OHLC, negative volume/amount, wrong code, and out-of-window dates;
- quote validation drops codes outside the request set and duplicate codes;
- financial validation drops wrong code, wrong report date, and future report date while allowing nullable optional fields;
- an empty result returns an error and no accepted rows.

- [ ] Step 2: Run validator tests and verify they fail.

~~~bash
GOCACHE=/private/tmp/alphahunter-gocache go test ./jobs ./core/metrics -run 'Test(Quality|Validate)' -count=1
~~~

Expected: compile failure because the validator and metric symbols do not exist.

- [ ] Step 3: Implement typed validators.

Use typed functions with these signatures:

~~~go
func cleanStocks(rows []model.Stock) (clean []model.Stock, rejected int, err error)
func cleanKlines(rows []model.KlineDaily, code string, start, end time.Time) (clean []model.KlineDaily, rejected int, err error)
func cleanQuotes(rows []model.QuoteRealtime, requested []string) (clean []model.QuoteRealtime, rejected int, err error)
~~~

Implement financial validation separately for the four model types so the natural key remains explicit. Use fixed rejection reasons. Keep the invalid-row threshold at 50% for non-empty responses; an all-invalid response is always rejected.

- [ ] Step 4: Implement bounded Prometheus counters.

Register source_retry_total, source_quality_rows_total, and source_quality_rejected_total. Use only source/operation or domain/reason labels from fixed enums; never use stock code or raw provider text.

- [ ] Step 5: Run validator and metrics tests.

~~~bash
GOCACHE=/private/tmp/alphahunter-gocache go test ./jobs ./core/metrics -run 'Test(Quality|Validate)' -count=1
~~~

Expected: all new tests pass.

- [ ] Step 6: Commit.

~~~bash
git add server/jobs/quality.go server/jobs/quality_test.go server/core/metrics/quality.go server/core/metrics/quality_test.go
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'feat(data): validate ingestion rows and record quality'
~~~

## Task 5: Gate all six sync jobs before persistence

Files:
- Modify server/jobs/stock_list_sync.go
- Modify server/jobs/index_list_sync.go
- Modify server/jobs/industry_sync.go
- Modify server/jobs/kline_sync.go
- Modify server/jobs/quote_sync.go
- Modify server/jobs/financial_upsert.go
- Extend the corresponding existing job tests

- [ ] Step 1: Add failing persistence assertions.

Extend job tests so malformed provider rows produce zero inserts for those rows, duplicate rows produce one insert, accepted/rejected counts are emitted, and an entirely invalid response returns an error without writing rows.

- [ ] Step 2: Run the affected tests and verify failure.

~~~bash
GOCACHE=/private/tmp/alphahunter-gocache go test ./jobs -run 'Test(StockList|IndexList|Industry|Kline|Quote|Financial)' -count=1
~~~

Expected: current jobs persist malformed or duplicate fixtures, so the new assertions fail.

- [ ] Step 3: Insert validation immediately before each existing GORM write.

Keep existing upsert clauses and batching. Replace each raw source slice with its cleaned slice, increment accepted/rejected metrics, and return validator errors when no valid rows remain. For K-line, validate per code so valid codes persist when another code fails.

- [ ] Step 4: Run affected tests and the full backend suite.

~~~bash
GOCACHE=/private/tmp/alphahunter-gocache go test ./jobs -count=1
GOCACHE=/private/tmp/alphahunter-gocache go test ./... -count=1
~~~

Expected: new tests pass; the known pre-existing depth aggregation failure is the only unrelated failure if it remains.

- [ ] Step 5: Commit.

~~~bash
git add server/jobs
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'fix(jobs): reject invalid market and financial rows'
~~~

## Task 6: Add source-quality alert rules

File:
- Modify docker/monitoring/rules/source.yml

- [ ] Step 1: Add alerts.

Add Prometheus rules for a five-minute source error ratio above 20% and a five-minute quality rejection ratio above 10%, grouped by source/operation or domain/reason. Keep existing alert names and severity conventions.

- [ ] Step 2: Validate the monitoring YAML and inspect the diff.

~~~bash
git diff --check
sed -n '1,240p' docker/monitoring/rules/source.yml
~~~

- [ ] Step 3: Commit.

~~~bash
git add docker/monitoring/rules/source.yml
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m 'chore(monitoring): alert on source quality degradation'
~~~

## Task 7: Final verification and handoff

Files:
- No planned changes unless verification finds a regression.

- [ ] Step 1: Run backend verification.

~~~bash
cd server
GOCACHE=/private/tmp/alphahunter-gocache go build ./...
GOCACHE=/private/tmp/alphahunter-gocache go vet ./...
GOCACHE=/private/tmp/alphahunter-gocache go test ./... -count=1
~~~

- [ ] Step 2: Run frontend verification.

~~~bash
cd ../frontend
npm run type-check
npm test -- --run
~~~

- [ ] Step 3: Run a local boot smoke test.

Start the backend with the existing MySQL and Redis containers and verify:

~~~bash
curl http://localhost:8888/health
curl http://localhost:8888/api/v1/system/scheduler
~~~

The scheduler response must report actual primary-source health, and the metrics endpoint must expose the new counters when metrics are enabled.

- [ ] Step 4: Review final diff and status.

~~~bash
git diff origin/main...HEAD --stat
git status --short
~~~

Report commit hashes, verification results, the known pre-existing depth test failure if still present, and any source endpoints that remain operationally unavailable.
