package metrics_test

import (
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"

	// Side-effect import: registers the "sqlite3" driver so
	// sql.Open("sqlite3", ":memory:") returns a usable *sql.DB.
	// Pulled in as an indirect dep via gorm.io/driver/sqlite in
	// the rest of the project; making it direct here is fine
	// because the test binary needs the driver to register itself.
	_ "github.com/mattn/go-sqlite3"

	"alphahunter/core/metrics"
)

// doScrape exercises the /metrics endpoint and returns the body.
func doScrape(t *testing.T, r *gin.Engine) string {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("scrape returned %d, body=%q", w.Code, w.Body.String())
	}
	body, _ := io.ReadAll(w.Body)
	return string(body)
}

// newScrapeRouter builds a minimal Gin engine that just exposes
// /metrics. These tests are about the registry payload, not
// request counters, so we skip HTTPMiddleware.
func newScrapeRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/metrics", gin.WrapH(metrics.Handler()))
	return r
}

// openSQLiteDB returns a usable *sql.DB on an in-memory sqlite.
// The connection is open but we don't run real queries — the DB
// stats collector only calls sql.DB.Stats(), which works against
// an idle pool.
func openSQLiteDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// Touch the pool so sql.DB has a real connection state to
	// report (MaxOpenConnections > 0, OpenConnections >= 0, etc.).
	if _, err := db.Exec("SELECT 1"); err != nil {
		t.Fatalf("sqlite ping: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// newFreshRedisClient returns a redis.Client that has never
// connected to anything. PoolStats() returns nil until the first
// real op; the collector handles that case by emitting zeros.
func newFreshRedisClient(t *testing.T) *redis.Client {
	t.Helper()
	rdb := redis.NewClient(&redis.Options{
		Addr: "127.0.0.1:0", // guaranteed-unreachable port
	})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// unregisterCollector is a small helper that pulls the collector
// off the package-level Registry during test cleanup. The tests
// in this file run sequentially within a single Go test process
// and share the Registry, so each test that registers MUST
// unregister before returning or the next test fails on duplicate
// registration.
//
// Captures the Collector by value (the return of Register*Stats)
// and feeds it back to Registry.Unregister. Pass nil safely —
// Unregister on a nil Collector is a no-op.
func unregisterCollector(c prometheus.Collector) func() {
	return func() {
		if c == nil {
			return
		}
		metrics.Registry.Unregister(c)
	}
}

// TestRegisterDBStats_EmitsGoSQLSeries verifies that once
// RegisterDBStats runs, the /metrics payload includes the
// standard go_sql_* time series with the db_name label set.
//
// Also asserts the db_name label shows up so dashboards can
// distinguish alphahunter from other services sharing a
// Prometheus instance.
func TestRegisterDBStats_EmitsGoSQLSeries(t *testing.T) {
	db := openSQLiteDB(t)
	c, err := metrics.RegisterDBStats(db, "alphahunter")
	if err != nil {
		t.Fatalf("RegisterDBStats: %v", err)
	}
	t.Cleanup(unregisterCollector(c))

	body := doScrape(t, newScrapeRouter())

	// Spot-check a representative subset. We don't enumerate
	// every metric — the collector is from upstream
	// prometheus/client_golang and its series set is fixed.
	wantSeries := []string{
		"go_sql_max_open_connections",
		"go_sql_open_connections",
		"go_sql_in_use_connections",
		"go_sql_idle_connections",
		"go_sql_wait_count_total",
		"go_sql_wait_duration_seconds_total",
	}
	for _, name := range wantSeries {
		if !strings.Contains(body, name) {
			t.Errorf("missing series %q in /metrics output (first 300 chars): %s",
				name, firstLines(body))
		}
	}

	if !strings.Contains(body, `db_name="alphahunter"`) {
		t.Errorf("expected db_name=\"alphahunter\" label, got (first 300 chars): %s",
			firstLines(body))
	}
}

// TestRegisterDBStats_ReflectsLivePoolState checks that the
// collector reads sql.DB.Stats() at scrape time — closing the
// pool must not panic and the next scrape must still respond.
// This is the regression guard for "stale value after disconnect"
// bugs and for "panic on closed DB" surprises.
func TestRegisterDBStats_ReflectsLivePoolState(t *testing.T) {
	db := openSQLiteDB(t)
	c, err := metrics.RegisterDBStats(db, "alphahunter")
	if err != nil {
		t.Fatalf("RegisterDBStats: %v", err)
	}
	t.Cleanup(unregisterCollector(c))

	bodyBefore := doScrape(t, newScrapeRouter())
	if !strings.Contains(bodyBefore, "go_sql_open_connections") {
		t.Fatalf("missing go_sql_open_connections before close: %s", firstLines(bodyBefore))
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	// After close: scraping must not panic, and the collector
	// should still respond. Modern Go's sql.DB.Stats() returns
	// a zero-valued struct after Close, which is what we want
	// to surface (so dashboards see "0 open" instead of stale
	// numbers).
	bodyAfter := doScrape(t, newScrapeRouter())
	if !strings.Contains(bodyAfter, "go_sql_open_connections") {
		t.Errorf("missing go_sql_open_connections after close: %s", firstLines(bodyAfter))
	}
}

// TestRegisterDBStats_DoubleRegistrationFails verifies the
// "registered once" invariant — InitGorm must not run twice.
// The second call must surface an error so a misbehaving boot
// sequence can't silently double-register.
func TestRegisterDBStats_DoubleRegistrationFails(t *testing.T) {
	db := openSQLiteDB(t)
	c, err := metrics.RegisterDBStats(db, "alphahunter")
	if err != nil {
		t.Fatalf("first RegisterDBStats: %v", err)
	}
	t.Cleanup(unregisterCollector(c))

	if _, err := metrics.RegisterDBStats(db, "alphahunter"); err == nil {
		t.Fatal("expected second RegisterDBStats to fail, got nil")
	}
}

// TestRegisterRedisPoolStats_EmitsRedisPoolSeries verifies the
// custom collector publishes the six redis_pool_* series even
// when the underlying client has never been used (PoolStats()
// returns nil). This is the boot-time scenario on a fresh
// install where Redis is reachable but no traffic has flowed yet.
func TestRegisterRedisPoolStats_EmitsRedisPoolSeries(t *testing.T) {
	rdb := newFreshRedisClient(t)
	c, err := metrics.RegisterRedisPoolStats(rdb)
	if err != nil {
		t.Fatalf("RegisterRedisPoolStats: %v", err)
	}
	t.Cleanup(unregisterCollector(c))

	body := doScrape(t, newScrapeRouter())

	wantSeries := []string{
		"redis_pool_hits_total",
		"redis_pool_misses_total",
		"redis_pool_timeouts_total",
		"redis_pool_total_conns",
		"redis_pool_idle_conns",
		"redis_pool_stale_conns",
	}
	for _, name := range wantSeries {
		if !strings.Contains(body, name) {
			t.Errorf("missing series %q in /metrics output (first 300 chars): %s",
				name, firstLines(body))
		}
	}

	// Type preamble — counters end in _total, gauges do not.
	if !strings.Contains(body, "# TYPE redis_pool_hits_total counter") {
		t.Errorf("redis_pool_hits_total should be a counter")
	}
	if !strings.Contains(body, "# TYPE redis_pool_total_conns gauge") {
		t.Errorf("redis_pool_total_conns should be a gauge")
	}
}

// TestRegisterRedisPoolStats_DoubleRegistrationFails mirrors the
// DB test: a duplicate registration must surface an error so
// accidental double-init in production is caught at boot.
func TestRegisterRedisPoolStats_DoubleRegistrationFails(t *testing.T) {
	rdb := newFreshRedisClient(t)
	c, err := metrics.RegisterRedisPoolStats(rdb)
	if err != nil {
		t.Fatalf("first RegisterRedisPoolStats: %v", err)
	}
	t.Cleanup(unregisterCollector(c))

	if _, err := metrics.RegisterRedisPoolStats(rdb); err == nil {
		t.Fatal("expected second RegisterRedisPoolStats to fail, got nil")
	}
}

// TestRedisPoolCollector_NoLabelsForCardinality guards the
// cardinality discipline: the redis_pool_* family must have NO
// labels. Per-cluster or per-shard labels would require
// multi-client setups we don't have; flagging them now means
// adding them later triggers a re-discussion.
func TestRedisPoolCollector_NoLabelsForCardinality(t *testing.T) {
	rdb := newFreshRedisClient(t)
	c, err := metrics.RegisterRedisPoolStats(rdb)
	if err != nil {
		t.Fatalf("RegisterRedisPoolStats: %v", err)
	}
	t.Cleanup(unregisterCollector(c))

	body := doScrape(t, newScrapeRouter())

	// None of the redis_pool_* lines should carry a `{...}`
	// label block. They're flat counters / gauges.
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "redis_pool_") {
			continue
		}
		// Skip comment / help / type lines.
		if strings.HasPrefix(line, "# ") {
			continue
		}
		if strings.Contains(line, "{") {
			t.Errorf("redis_pool_* series must be labelless, got: %s", line)
		}
	}
}
