# Source fallback log-level design

## Problem

`source.Manager` treats `ErrNotImplemented` as a fallback signal so a provider that does not support an operation can hand it to the next provider. After Tencent became the primary market source, financial operations follow the intended chain `tencent -> akshare -> tushare`. The first two providers therefore return `ErrNotImplemented`, but `trySources` currently logs every transient fallback as `WARN`.

The warnings are operationally misleading: they describe expected capability routing, not an upstream incident. They also obscure a later, real Tushare failure if the final provider cannot serve the request.

## Decision

Keep the existing ordered fallback architecture and error semantics. Change only the log level selected for a source failure:

- `ErrNotImplemented`: log at `DEBUG` because the Manager is intentionally routing to the next capable provider.
- Other transient errors (`ErrSourceUnavailable`, `ErrRateLimited`, `ErrInvalidResponse`): continue logging at `WARN`.
- Permanent errors: continue logging at `WARN` and return immediately.
- Successful fallback: continue logging at `INFO`.
- Exhausted fallbacks: continue returning the last attempted provider's wrapped error.

This rule applies consistently to the primary and every fallback provider. No provider-specific names or operation-specific branches are introduced.

## Implementation

Add one private Manager logging helper that receives the operation, source name, optional fallback index, and error. It chooses `DEBUG` only when `errors.Is(err, ErrNotImplemented)`; otherwise it emits the existing warning. `trySources` will call the helper for both the primary and fallback transient paths.

The Source interface, `IsTransient`, fallback order, retry policy, scheduler behavior, and API responses remain unchanged.

## Tests

Use a Zap observer logger with real `source.Manager` calls:

1. A primary `ErrNotImplemented` followed by fallback success emits no WARN and does emit a DEBUG routing record.
2. A primary `ErrSourceUnavailable` followed by fallback success still emits WARN.
3. A fallback `ErrNotImplemented` before a later successful provider also emits no WARN.
4. Existing final-fallback error tests continue proving that the last provider's real error is returned.

## Acceptance criteria

- Financial synchronization no longer prints WARN for expected Tencent/AkShare `not implemented` hand-offs.
- Real provider outages and malformed responses remain visible at WARN.
- Tushare remains the financial provider and its final errors remain observable by callers.
- `go test ./...`, `go vet ./...`, and `go build ./...` pass.
