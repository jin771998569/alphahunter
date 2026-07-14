package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// newTestLock spins up a miniredis (in-process Redis) and returns
// (lock, mr, rawClient). The rawClient is exposed for tests that
// need to issue Redis commands directly (e.g. overwrite a key
// to simulate TTL expiry).
//
// miniredis implements the wire protocol faithfully for SETNX,
// GET, EVAL — the same pattern used in core/wshub/bus_test.go.
func newTestLock(t *testing.T) (*RedisJobLock, *miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return NewRedisJobLock(client), mr, client
}

// TestTryAcquire_HappyPath: first acquire returns Acquired=true
// with a non-empty token. Second acquire (same job, fresh
// instance) returns HeldByOther=true because the key is still
// there.
func TestTryAcquire_HappyPath(t *testing.T) {
	lock, _, _ := newTestLock(t)
	ctx := context.Background()

	first := lock.TryAcquire(ctx, "happy_job", 1*time.Hour)
	if !first.Acquired {
		t.Fatalf("first TryAcquire: Acquired=false, want true (err=%v)", first.Err)
	}
	if first.Token == "" {
		t.Error("first.Token = \"\", want non-empty")
	}
	if first.HeldByOther {
		t.Error("first.HeldByOther = true, want false")
	}

	second := lock.TryAcquire(ctx, "happy_job", 1*time.Hour)
	if second.Acquired {
		t.Error("second TryAcquire: Acquired=true, want false (key still held)")
	}
	if !second.HeldByOther {
		t.Errorf("second.HeldByOther = false, want true (got %+v)", second)
	}
	if second.Err != nil {
		t.Errorf("second.Err = %v, want nil", second.Err)
	}
}

// TestRelease_LetsNextPodAcquire: after Release, the key is gone
// and a subsequent TryAcquire succeeds. This is the "fast job
// finished, free the lock" path that avoids other pods waiting
// for the TTL.
func TestRelease_LetsNextPodAcquire(t *testing.T) {
	lock, _, _ := newTestLock(t)
	ctx := context.Background()

	first := lock.TryAcquire(ctx, "release_test", 1*time.Hour)
	if !first.Acquired {
		t.Fatalf("first TryAcquire: not acquired (err=%v)", first.Err)
	}
	if err := lock.Release(ctx, "release_test", first.Token); err != nil {
		t.Fatalf("Release: %v", err)
	}

	second := lock.TryAcquire(ctx, "release_test", 1*time.Hour)
	if !second.Acquired {
		t.Errorf("after Release, second TryAcquire: not acquired (got %+v)", second)
	}
}

// TestRelease_WrongTokenDoesNotDelete verifies the ownership
// check in the release script. If pod A's job overruns the TTL
// and pod B grabs the lock, pod A's deferred Release must NOT
// delete pod B's lock — otherwise the next attempt is unprotected.
func TestRelease_WrongTokenDoesNotDelete(t *testing.T) {
	lock, _, client := newTestLock(t)
	ctx := context.Background()

	// Pod A acquires.
	podA := lock.TryAcquire(ctx, "ownership_test", 1*time.Hour)
	if !podA.Acquired {
		t.Fatalf("pod A failed to acquire: %+v", podA)
	}

	// Simulate TTL expiry + pod B grabbing the lock:
	// overwrite the key with a different token.
	if err := client.Set(ctx, LockKeyPrefix+":ownership_test", "pod-B-token", time.Hour).Err(); err != nil {
		t.Fatalf("simulate TTL expiry: %v", err)
	}

	// Pod A's deferred Release must NOT delete pod B's lock.
	if err := lock.Release(ctx, "ownership_test", podA.Token); err != nil {
		t.Logf("Release error (acceptable if miniredis returns err): %v", err)
	}

	// Verify pod B's value is still there.
	got, err := client.Get(ctx, LockKeyPrefix+":ownership_test").Result()
	if err != nil {
		t.Fatalf("post-release Get: %v", err)
	}
	if got != "pod-B-token" {
		t.Errorf("post-release key value = %q, want pod-B-token (Release must NOT delete someone else's lock)", got)
	}

	// And pod B's lock still blocks pod C.
	podC := lock.TryAcquire(ctx, "ownership_test", 1*time.Hour)
	if podC.Acquired {
		t.Error("pod C unexpectedly acquired; pod B's lock should still be active")
	}
}

// TestTryAcquire_RedisDown_FailsOpen verifies the fail-open path:
// if Redis is unreachable, TryAcquire returns an error and the
// caller (RunWithLogging) should run the job anyway. This is
// the contract that keeps cron working when Redis flakes.
func TestTryAcquire_RedisDown_FailsOpen(t *testing.T) {
	// Spin up miniredis, then Close it before TryAcquire to
	// simulate Redis going down between boot and first cron tick.
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	mr.Close()
	defer client.Close()

	lock := NewRedisJobLock(client)
	res := lock.TryAcquire(context.Background(), "redis_down", 1*time.Hour)
	if res.Err == nil {
		t.Error("Redis down: res.Err = nil, want some error (fail-open contract says caller should warn+run)")
	}
	if res.Acquired {
		t.Error("Redis down: res.Acquired = true, want false")
	}
	if res.HeldByOther {
		t.Error("Redis down: res.HeldByOther = true, want false (we couldn't even check)")
	}
}

// TestTryAcquire_NilLock_FailsOpen documents the explicit
// nil-receiver case (used by RunWithLogging when lock_enabled
// is false OR Redis is nil at boot). TryAcquire on a nil lock
// must return ErrLockUnavailable so the caller knows it should
// fail-open.
func TestTryAcquire_NilLock_FailsOpen(t *testing.T) {
	var lock *RedisJobLock // nil
	res := lock.TryAcquire(context.Background(), "nil_lock", 1*time.Hour)
	if !errors.Is(res.Err, ErrLockUnavailable) {
		t.Errorf("nil lock: res.Err = %v, want ErrLockUnavailable", res.Err)
	}
	if res.Acquired {
		t.Error("nil lock: res.Acquired = true, want false")
	}
}

// TestTryAcquire_DifferentJobsDontInterfere verifies the key
// namespace is per-job. Acquiring "job_a" must not block
// acquiring "job_b" — they're separate locks.
func TestTryAcquire_DifferentJobsDontInterfere(t *testing.T) {
	lock, _, _ := newTestLock(t)
	ctx := context.Background()

	a := lock.TryAcquire(ctx, "job_a", 1*time.Hour)
	if !a.Acquired {
		t.Fatalf("job_a acquire: %+v", a)
	}
	b := lock.TryAcquire(ctx, "job_b", 1*time.Hour)
	if !b.Acquired {
		t.Errorf("job_b acquire blocked by job_a: %+v", b)
	}
	if b.Token == a.Token {
		t.Error("job_b token equals job_a token; expected unique tokens")
	}
}
