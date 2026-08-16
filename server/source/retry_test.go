package source

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRetryEventuallySucceeds(t *testing.T) {
	attempts := 0
	want := "ok"

	got, err := Retry(context.Background(), RetryPolicy{
		MaxAttempts: 3,
		BaseDelay:   0,
		MaxDelay:    0,
	}, func(context.Context) (string, error) {
		attempts++
		if attempts < 3 {
			return "", Wrap("upstream", ErrSourceUnavailable)
		}
		return want, nil
	})
	if err != nil {
		t.Fatalf("Retry() error = %v", err)
	}
	if got != want {
		t.Fatalf("Retry() = %q, want %q", got, want)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

func TestRetryDoesNotRetryPermanentErrors(t *testing.T) {
	attempts := 0
	wantErr := Wrap("bad-request", ErrBadRequest)

	_, err := Retry(context.Background(), RetryPolicy{
		MaxAttempts: 3,
		BaseDelay:   0,
		MaxDelay:    0,
	}, func(context.Context) (string, error) {
		attempts++
		return "", wantErr
	})
	if !errors.Is(err, ErrBadRequest) {
		t.Fatalf("Retry() error = %v, want ErrBadRequest", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}

func TestRetryStopsAtMaxAttempts(t *testing.T) {
	attempts := 0

	_, err := Retry(context.Background(), RetryPolicy{
		MaxAttempts: 3,
		BaseDelay:   0,
		MaxDelay:    0,
	}, func(context.Context) (string, error) {
		attempts++
		return "", Wrap("rate-limited", ErrRateLimited)
	})
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("Retry() error = %v, want ErrRateLimited", err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

func TestRetryHonorsContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	attempts := 0

	_, err := Retry(ctx, RetryPolicy{
		MaxAttempts: 3,
		BaseDelay:   time.Hour,
		MaxDelay:    time.Hour,
	}, func(context.Context) (string, error) {
		attempts++
		cancel()
		return "", Wrap("upstream", ErrSourceUnavailable)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Retry() error = %v, want context.Canceled", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}
