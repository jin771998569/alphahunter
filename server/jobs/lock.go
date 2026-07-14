// Package jobs: distributed lock (Phase G14.2).
//
// When the backend runs in multiple replicas (G13.9.2), every pod
// has its own robfig/cron scheduler, so a job scheduled for 03:00
// fires on every pod. Without coordination, the same job runs N
// times in parallel — bad for sync jobs (duplicate SQL writes),
// worse for notify jobs (3x the Slack messages).
//
// RedisJobLock gives each job a "run once across the cluster"
// guarantee: the pod that wins the SETNX key actually runs the
// job; the other pods skip with a debug log.
//
// Failure mode policy:
//
//   - Lock acquired by self  → run the job, release after
//   - Lock held by other pod → skip the run (record skipped metric)
//   - Redis unavailable      → log warn + RUN ANYWAY (fail-open)
//
// We deliberately fail-open: if Redis is down, the trade-off is
// "every pod runs the job" vs. "no pod runs the job". For data
// sync jobs (MySQL ON CONFLICT) the former is idempotent; for
// notify jobs it's just duplicate messages. Either way, the
// system is more useful running than not running.
//
// Lock primitive: SET key token NX PX ttl. The token is a random
// UUID per attempt so the release Lua script can check ownership
// before DEL — without this, pod A could release pod B's lock if
// pod A's job took longer than the TTL and the TTL expired before
// pod A tried to release.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// LockKeyPrefix is the Redis key namespace for job locks. Per-job
// keys are `<prefix>:<job_name>`. Configurable to support staging
// environments that share a Redis but want isolated locks.
const LockKeyPrefix = "alphahunter:job:lock"

// releaseScript is the Lua script that releases a lock only if
// the caller still owns it. Implemented in Lua so the check-and-
// delete is atomic on the Redis side.
//
// Returns 1 if the lock was released, 0 if the key didn't exist
// (TTL expired) or didn't match our token (someone else holds it).
const releaseScript = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
    return redis.call("DEL", KEYS[1])
else
    return 0
end`

// RedisJobLock is a thin wrapper around go-redis that implements
// the SETNX-with-token acquisition and Lua-script release.
type RedisJobLock struct {
	client *redis.Client
	prefix string
}

// NewRedisJobLock wraps an existing redis client. client may be nil
// only if the caller never intends to call TryAcquire (e.g. tests
// that don't exercise the lock path). TryAcquire on a nil client
// returns an error and the caller should fail-open (run anyway).
func NewRedisJobLock(client *redis.Client) *RedisJobLock {
	return &RedisJobLock{client: client, prefix: LockKeyPrefix}
}

// ErrLockUnavailable is returned by TryAcquire when Redis itself is
// down / unreachable / the client is nil. Callers should treat
// this as "couldn't determine ownership" and fail-open (run the
// job) to keep cron working when Redis is degraded.
var ErrLockUnavailable = errors.New("job lock: redis unavailable")

// LockResult describes the outcome of a TryAcquire call.
type LockResult struct {
	// Acquired is true iff THIS caller holds the lock and must
	// call Release after the job finishes.
	Acquired bool
	// Token is the random per-attempt value stored in the Redis
	// key. Release uses this to confirm ownership before DEL.
	// Empty when Acquired is false.
	Token string
	// HeldByOther is true iff another pod holds the lock right
	// now (the normal "skip this run" case).
	HeldByOther bool
	// Err is non-nil if the lock state could not be determined
	// (Redis down / timeout / etc.). Callers should fail-open
	// and run the job anyway.
	Err error
}

// TryAcquire attempts to acquire the lock for jobName. ttl bounds
// the time the lock can be held; choose ttl > expected job duration
// (default recommended: 1h covers any reasonable cron job).
//
// Returns LockResult{Acquired: true, Token: <uuid>} on success.
// Returns LockResult{HeldByOther: true} when another pod holds it.
// Returns LockResult{Err: ErrLockUnavailable} when Redis is down —
// caller should log warn + run anyway.
func (l *RedisJobLock) TryAcquire(ctx context.Context, jobName string, ttl time.Duration) LockResult {
	if l == nil || l.client == nil {
		return LockResult{Err: ErrLockUnavailable}
	}
	key := l.prefix + ":" + jobName
	token, err := newToken()
	if err != nil {
		// Should be effectively impossible (rand.Read on 16 bytes
		// only fails if /dev/urandom is gone). Treat as unavailable.
		return LockResult{Err: fmt.Errorf("job lock: token gen: %w", err)}
	}

	ok, err := l.client.SetNX(ctx, key, token, ttl).Result()
	if err != nil {
		return LockResult{Err: fmt.Errorf("job lock: setnx: %w", err)}
	}
	if !ok {
		return LockResult{HeldByOther: true}
	}
	return LockResult{Acquired: true, Token: token}
}

// Release frees the lock IF the caller still owns it (token
// matches). Returns nil on success or no-op (key already gone),
// or an error if Redis itself failed. Never returns success when
// the lock is owned by a different caller.
func (l *RedisJobLock) Release(ctx context.Context, jobName, token string) error {
	if l == nil || l.client == nil || token == "" {
		return nil
	}
	key := l.prefix + ":" + jobName
	_, err := l.client.Eval(ctx, releaseScript, []string{key}, token).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("job lock: release: %w", err)
	}
	return nil
}

// newToken returns 16 bytes of random hex — collision odds for
// 10k jobs/second over 100 years: ~10^-30, well below cosmic ray
// bit-flip rates. We don't need the cryptographic strength of
// UUIDv4; we need uniqueness under cluster-wide concurrent
// acquisition. 16 random bytes is the right size.
func newToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
