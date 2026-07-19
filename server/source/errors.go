package source

import (
	"context"
	"errors"
	"fmt"
)

// Typed errors returned by Source implementations. Callers should use
// errors.Is to detect specific failure modes for retry / fallback
// decisions (e.g. only retry on ErrRateLimited).
//
// Permanent vs transient:
//
//	TRANSIENT (IsTransient=true, fallback is worth trying):
//	  ErrSourceUnavailable — network failure or 5xx
//	  ErrRateLimited       — HTTP 429
//	  ErrInvalidResponse   — 200 OK but body couldn't be parsed (might be
//	                         a transient upstream hiccup or schema change;
//	                         fallback source might parse fine)
//	PERMANENT (IsTransient=false, fallback won't help):
//	  ErrBadRequest        — HTTP 4xx (other than 429); wrong URL / bad params
//	  ErrNoData            — request succeeded but no rows; retrying yields the same
//	  ErrPermissionDenied  — account cannot access the requested interface
//
//	CAPABILITY ROUTING (IsTransient=true, IsRetryable=false):
//	  ErrNotImplemented    — method not supported by this source; Manager should
//	                         try the next provider without retrying this one
var (
	// ErrSourceUnavailable — upstream is down or network failed.
	// Retry with backoff is reasonable.
	ErrSourceUnavailable = errors.New("source unavailable")

	// ErrRateLimited — upstream returned 429 / explicit rate-limit signal.
	// Caller should back off and retry later; do not hammer.
	ErrRateLimited = errors.New("rate limited")

	// ErrNoData — upstream returned successfully but no rows match the query.
	// Distinct from "fetch failed"; retrying yields the same result.
	ErrNoData = errors.New("no data")

	// ErrInvalidResponse — upstream returned bytes but they failed to parse
	// (e.g. JSON decode error). Could be a schema change or a transient
	// hiccup; another source may parse fine, so transient.
	ErrInvalidResponse = errors.New("invalid response")

	// ErrBadRequest — HTTP 4xx (excluding 429). Means the request itself
	// is wrong (URL, params); another source won't fix that, so permanent.
	ErrBadRequest = errors.New("bad request")

	// ErrPermissionDenied — credentials are valid enough to reach the provider,
	// but the account cannot access the requested interface. Retrying or trying
	// another request through the same account will not fix the configuration.
	ErrPermissionDenied = errors.New("permission denied")

	// ErrNotImplemented — method not supported by this source. Manager should
	// fall back, but retrying the same provider is not useful.
	ErrNotImplemented = errors.New("not implemented")
)

// Wrap returns fmt.Errorf("source X: %w", err) so errors.Is works up the chain.
func Wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("source %s: %w", op, err)
}

// IsRetryable returns true if err is one of the recoverable kinds
// (unavailable / rate-limited). Used by retry middleware and the
// fallback logic in Manager.
func IsRetryable(err error) bool {
	return errors.Is(err, ErrSourceUnavailable) || errors.Is(err, ErrRateLimited)
}

// IsTransient returns true if err is recoverable (try fallback source).
//
// Equal to IsRetryable today; kept as a separate name because callers
// often want to ask "should I try the fallback?" rather than "should I
// retry the same source?". Semantics can diverge later.
//
// ErrNotImplemented is included: another source might implement the
// method even if this one doesn't. Permanent per-call errors that are
// NOT transient: ErrBadRequest (wrong URL/params), ErrNoData (request
// succeeded but no rows), and ErrPermissionDenied (account configuration).
func IsTransient(err error) bool {
	return errors.Is(err, ErrSourceUnavailable) ||
		errors.Is(err, ErrRateLimited) ||
		errors.Is(err, ErrInvalidResponse) ||
		errors.Is(err, ErrNotImplemented)
}

// _ keeps context imported even if no source uses it directly yet
// (manager / mock will). Without this, goimports would drop it.
var _ = context.Background
