package source

import (
	"context"
	"errors"
	"time"

	"alphahunter/core/metrics"
)

// RetryPolicy bounds attempts made against one provider before Manager gets
// a chance to try the next provider.
type RetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
}

var DefaultRetryPolicy = RetryPolicy{
	MaxAttempts: 3,
	BaseDelay:   200 * time.Millisecond,
	MaxDelay:    2 * time.Second,
}

// Retry runs op once and retries only transient provider failures that are
// meaningful to retry against the same endpoint. ErrNotImplemented remains a
// fallback-routing signal, not a retry signal.
func Retry[T any](ctx context.Context, policy RetryPolicy, op func(context.Context) (T, error)) (T, error) {
	return RetryNamed(ctx, policy, "unknown", "unknown", op)
}

// RetryNamed is Retry with bounded labels for operational metrics.
func RetryNamed[T any](ctx context.Context, policy RetryPolicy, sourceName, operation string, op func(context.Context) (T, error)) (T, error) {
	policy = normalizeRetryPolicy(policy)
	var zero T
	var lastErr error
	delay := policy.BaseDelay

	for attempt := 1; attempt <= policy.MaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return zero, err
		}

		value, err := op(ctx)
		if err == nil {
			return value, nil
		}
		lastErr = err
		if !isRetryableSameSource(err) || attempt == policy.MaxAttempts {
			return zero, err
		}
		metrics.RecordSourceRetry(sourceName, operation)

		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				return zero, ctx.Err()
			case <-timer.C:
			}
		}
		if delay > 0 && delay < policy.MaxDelay {
			delay *= 2
			if delay > policy.MaxDelay {
				delay = policy.MaxDelay
			}
		}
	}

	return zero, lastErr
}

func normalizeRetryPolicy(policy RetryPolicy) RetryPolicy {
	if policy.MaxAttempts <= 0 {
		policy.MaxAttempts = DefaultRetryPolicy.MaxAttempts
	}
	if policy.BaseDelay < 0 {
		policy.BaseDelay = DefaultRetryPolicy.BaseDelay
	}
	if policy.MaxDelay < 0 {
		policy.MaxDelay = DefaultRetryPolicy.MaxDelay
	}
	if policy.MaxDelay > 0 && policy.BaseDelay > policy.MaxDelay {
		policy.BaseDelay = policy.MaxDelay
	}
	return policy
}

func isRetryableSameSource(err error) bool {
	return errors.Is(err, ErrSourceUnavailable) ||
		errors.Is(err, ErrRateLimited) ||
		errors.Is(err, ErrInvalidResponse)
}
