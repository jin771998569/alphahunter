package metrics

import (
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
)

// redisPoolCollector scrapes go-redis v9's PoolStats() at every
// Prometheus scrape interval and publishes the result as
// redis_pool_* metrics.
//
// go-redis v9 does not ship a built-in Prometheus collector, so
// we roll a thin one here rather than pull in the upstream
// redis_exporter (which would also import process-wide scrape
// side effects we don't want).
//
// Emitted series:
//
//	redis_pool_hits_total       counter — successful pool borrows
//	redis_pool_misses_total     counter — pool had no idle conn,
//	                                   a new one was dialed
//	redis_pool_timeouts_total   counter — pool borrow timed out
//	redis_pool_total_conns      gauge   — conns currently held by
//	                                   the pool (in use + idle)
//	redis_pool_idle_conns       gauge   — conns sitting idle, ready
//	                                   to be handed out
//	redis_pool_stale_conns      gauge   — conns closed because they
//	                                   sat idle too long
//
// Cardinality: zero labels. PoolStats is process-wide state, no
// way to slice it by database / cluster node from the v9 client API.
//
// Thread-safety: redis.Client.PoolStats() takes the pool's mutex
// internally; the collector may be invoked concurrently from
// multiple /metrics scrapes (Prometheus is single-scrape per
// process in practice, but client_golang supports concurrent
// Collect calls).
type redisPoolCollector struct {
	client *redis.Client

	hits       *prometheus.Desc
	misses     *prometheus.Desc
	timeouts   *prometheus.Desc
	totalConns *prometheus.Desc
	idleConns  *prometheus.Desc
	staleConns *prometheus.Desc

	// closed flips to true on Unregister; further Collect calls
	// become no-ops so a scrape that races the shutdown doesn't
	// dereference a torn-down client.
	closedMu sync.RWMutex
	closed   bool
}

// newRedisPoolCollector builds the collector. It does NOT register
// itself — the caller (RegisterRedisPoolStats) owns the Registry
// call so error paths are uniform with RegisterDBStats.
func newRedisPoolCollector(client *redis.Client) *redisPoolCollector {
	return &redisPoolCollector{
		client: client,
		hits: prometheus.NewDesc(
			"redis_pool_hits_total",
			"Number of times a free connection was found in the pool.",
			nil, nil,
		),
		misses: prometheus.NewDesc(
			"redis_pool_misses_total",
			"Number of times a free connection was NOT found in the pool, requiring a new dial.",
			nil, nil,
		),
		timeouts: prometheus.NewDesc(
			"redis_pool_timeouts_total",
			"Number of times a wait timeout occurred while waiting for a free connection.",
			nil, nil,
		),
		totalConns: prometheus.NewDesc(
			"redis_pool_total_conns",
			"Current number of connections in the pool (in use + idle).",
			nil, nil,
		),
		idleConns: prometheus.NewDesc(
			"redis_pool_idle_conns",
			"Current number of idle connections in the pool.",
			nil, nil,
		),
		staleConns: prometheus.NewDesc(
			"redis_pool_stale_conns",
			"Current number of stale connections removed from the pool.",
			nil, nil,
		),
	}
}

// Describe implements prometheus.Collector.
func (c *redisPoolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.hits
	ch <- c.misses
	ch <- c.timeouts
	ch <- c.totalConns
	ch <- c.idleConns
	ch <- c.staleConns
}

// Collect implements prometheus.Collector.
func (c *redisPoolCollector) Collect(ch chan<- prometheus.Metric) {
	c.closedMu.RLock()
	defer c.closedMu.RUnlock()
	if c.closed {
		return
	}
	s := c.client.PoolStats()
	if s == nil {
		// go-redis returns a zero-valued struct on a freshly
		// constructed client that has never seen a connection.
		// Emit zeros so dashboards see the series from scrape #1
		// instead of waiting for the first real op.
		ch <- prometheus.MustNewConstMetric(c.hits, prometheus.CounterValue, 0)
		ch <- prometheus.MustNewConstMetric(c.misses, prometheus.CounterValue, 0)
		ch <- prometheus.MustNewConstMetric(c.timeouts, prometheus.CounterValue, 0)
		ch <- prometheus.MustNewConstMetric(c.totalConns, prometheus.GaugeValue, 0)
		ch <- prometheus.MustNewConstMetric(c.idleConns, prometheus.GaugeValue, 0)
		ch <- prometheus.MustNewConstMetric(c.staleConns, prometheus.GaugeValue, 0)
		return
	}
	ch <- prometheus.MustNewConstMetric(c.hits, prometheus.CounterValue, float64(s.Hits))
	ch <- prometheus.MustNewConstMetric(c.misses, prometheus.CounterValue, float64(s.Misses))
	ch <- prometheus.MustNewConstMetric(c.timeouts, prometheus.CounterValue, float64(s.Timeouts))
	ch <- prometheus.MustNewConstMetric(c.totalConns, prometheus.GaugeValue, float64(s.TotalConns))
	ch <- prometheus.MustNewConstMetric(c.idleConns, prometheus.GaugeValue, float64(s.IdleConns))
	ch <- prometheus.MustNewConstMetric(c.staleConns, prometheus.GaugeValue, float64(s.StaleConns))
}

// RegisterRedisPoolStats wires the custom go-redis pool collector
// against the package-level Registry.
//
// Idempotency / gating: same contract as RegisterDBStats — the
// caller decides whether to invoke it at all based on
// config.metrics.enabled. Returns the collector so the caller
// can Unregister it on shutdown if desired; in practice we leave
// it registered for the lifetime of the process since the redis
// client outlives any single request scope.
//
// Returns an error only if the collector is already registered
// (i.e. InitRedis was called twice — programming error).
func RegisterRedisPoolStats(client *redis.Client) (*redisPoolCollector, error) {
	c := newRedisPoolCollector(client)
	if err := Registry.Register(c); err != nil {
		return nil, err
	}
	return c, nil
}
