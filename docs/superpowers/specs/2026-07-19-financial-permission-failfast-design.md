# Financial permission fail-fast design

## Problem

`financial_sync` obtains all four financial datasets through `source.Manager`. Tencent and AkShare currently hand these operations to Tushare, but a Tushare account without the required interface permission returns a business-level error inside an otherwise successful HTTP response. The observed response code is `40203`; Tushare's HTTP API documentation also identifies `2002` as a permission error.

The Tushare client currently classifies every non-zero response code as `ErrInvalidResponse`. Because `ErrInvalidResponse` is transient, the Manager reports that it is trying fallbacks and `financial_sync` treats the result as an ordinary per-dataset failure. It therefore continues through four datasets for every selected stock even though the same account-level permission problem makes every remaining request unable to succeed. A 300-stock run can consequently issue roughly 1,200 known-failing requests and flood the log.

## Decision

Introduce a source-level `ErrPermissionDenied` sentinel and treat it as a permanent error.

The Tushare client will map only explicit permission responses to this sentinel:

- response code `40203`, as observed from the financial interfaces;
- response code `2002`, the generic permission code documented for the HTTP API.

Other non-zero Tushare response codes retain their current `ErrInvalidResponse` classification unless they already have a more specific mapping. The implementation will not infer account permissions from broad message matching.

When `financial_sync` encounters `ErrPermissionDenied`, it stops the current run immediately and returns that error. The scheduler records one failed execution, but the schedule remains enabled. Once permissions or credentials are corrected, an operator can run the job again without recreating or re-enabling it.

Ordinary per-stock and per-dataset failures keep the existing best-effort behavior: successful datasets are persisted, expected `ErrNoData` results are ignored, and other recoverable failures are aggregated while the run continues.

## Error flow

1. The Tushare API returns a non-zero permission response.
2. The Tushare client wraps `ErrPermissionDenied` with the provider code and message.
3. `source.Manager` recognizes the error as permanent and returns it without another fallback or retry.
4. `financial_sync` recognizes the sentinel through the wrapping chain and returns immediately.
5. The scheduler writes one failed job result containing the actionable provider message.

Successful rows committed before the permission error are kept. This change does not add a job-wide transaction or roll back earlier work.

## Implementation boundaries

- Add `ErrPermissionDenied` to the shared source errors and exclude it from `IsTransient`.
- Add a small Tushare response-classification helper so permission mapping is unit-testable and not duplicated.
- Give permission denial precedence in `fetchFinancialWork`: return it immediately instead of appending it to the ordinary failure list.
- Preserve existing source ordering, request pacing, stock selection, dataset persistence, schedule configuration, and auto-enable behavior.
- Do not auto-disable the task, silently skip financial synchronization, or make live Tushare calls in tests.

## Tests

1. Tushare response code `40203` maps to `ErrPermissionDenied` and is not transient.
2. Tushare response code `2002` maps to `ErrPermissionDenied` and is not transient.
3. An unrelated non-zero response code remains `ErrInvalidResponse` and transient.
4. `source.Manager` returns a permission error as permanent without invoking a later provider.
5. `financial_sync` stops after its first permission error: later datasets and later stocks are not requested, the returned error still matches `ErrPermissionDenied`, and no successful row is falsely reported for the failed request.
6. The existing partial-failure test continues proving that ordinary source errors do not stop other datasets and that successful rows remain persisted.

## Acceptance criteria

- A Tushare financial permission denial causes at most one failing provider request in a job run.
- The job ends as failed with the original provider code and message visible to the operator.
- The schedule remains registered and enabled for a later retry.
- Non-permission failures retain the current best-effort synchronization behavior.
- No real Tushare endpoint is called by the automated tests.
- `go test ./...`, `go vet ./...`, and `go build ./...` pass.
