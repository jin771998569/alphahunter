package llm

import (
	"errors"
	"fmt"
)

// Typed errors returned by Provider implementations. Callers should
// use errors.Is to detect specific failure modes for retry / fallback
// decisions.
//
// Mirrors source/errors.go semantics:
//
//	TRANSIENT (IsTransient=true, fallback is worth trying):
//	  ErrProviderUnavailable — network failure or 5xx
//	  ErrRateLimited         — HTTP 429
//	  ErrInvalidResponse     — 200 OK but body couldn't be parsed
//	PERMANENT (IsTransient=false, fallback won't help):
//	  ErrBadRequest          — HTTP 4xx (other than 429)
//	  ErrAuthFailed          — HTTP 401 / 403, bad API key
//	  ErrNoData              — empty assistant content (model returned nothing)
var (
	// ErrProviderUnavailable — upstream is down or network failed.
	// Retry with backoff is reasonable.
	ErrProviderUnavailable = errors.New("llm provider unavailable")

	// ErrRateLimited — upstream returned 429 / explicit rate-limit signal.
	// Caller should back off and retry later; do not hammer.
	ErrRateLimited = errors.New("llm rate limited")

	// ErrInvalidResponse — upstream returned bytes but they failed to
	// parse (JSON decode error or unexpected schema). Transient
	// because another provider might parse the same call fine.
	ErrInvalidResponse = errors.New("llm invalid response")

	// ErrBadRequest — HTTP 4xx other than 429 / 401 / 403. Means the
	// request itself is wrong (bad model name, oversize context);
	// another provider won't fix it.
	ErrBadRequest = errors.New("llm bad request")

	// ErrAuthFailed — HTTP 401 / 403, API key invalid / missing.
	// Permanent: fallback won't fix a bad credential.
	ErrAuthFailed = errors.New("llm auth failed")

	// ErrNoData — provider returned successfully but the assistant
	// message is empty. Distinct from "fetch failed"; retrying usually
	// yields the same.
	ErrNoData = errors.New("llm no data")

	// ErrUnknownProvider — Manager was asked to use a name that
	// wasn't registered. Permanent; config bug, not a transient.
	ErrUnknownProvider = errors.New("llm unknown provider")
)

// Wrap returns fmt.Errorf("llm X: %w", err) so errors.Is works up the chain.
func Wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("llm %s: %w", op, err)
}

// IsRetryable returns true if err is one of the recoverable kinds
// (unavailable / rate-limited). Used by retry middleware.
func IsRetryable(err error) bool {
	return errors.Is(err, ErrProviderUnavailable) || errors.Is(err, ErrRateLimited)
}

// IsTransient returns true if err is recoverable (try fallback provider).
//
// ErrAuthFailed / ErrBadRequest / ErrNoData / ErrUnknownProvider are
// NOT transient: another provider with a different config won't help
// when the API key is wrong or the model name is bogus.
func IsTransient(err error) bool {
	return errors.Is(err, ErrProviderUnavailable) ||
		errors.Is(err, ErrRateLimited) ||
		errors.Is(err, ErrInvalidResponse)
}