// Package metrics wires the Prometheus collectors and the /metrics
// scrape endpoint.
//
// Architecture:
//
//   - Registry is a package-level *prometheus.Registry (NOT the
//     default global one). All collectors live here so the scrape
//     payload is bounded to alphahunter's own metrics plus the
//     standard Go runtime / process collectors.
//   - HTTPRequestsTotal and HTTPRequestDurationSeconds are the
//     counters / histograms populated by the HTTPMiddleware in
//     middleware.go. Other subsystems (jobs, ws hub, llm manager,
//     forecast service) can register their own collectors against
//     Registry in later phases.
//   - Handler() returns the http.Handler that serves /metrics in
//     Prometheus text format.
//
// Exposed metric names follow the de-facto Prometheus naming
// conventions (snake_case, base unit suffix):
//
//   - http_requests_total              counter
//   - http_request_duration_seconds    histogram
//   - go_* / process_*                 standard collectors
//
// Cardinality discipline:
//
//   - "route" label uses Gin's FullPath() (e.g. /api/v1/stocks/:code),
//     NOT the actual URL — a single code rotation would otherwise
//     explode the time series count.
//   - "status" label is a stringified int (200 / 404 / 500 / ...).
//   - "method" label is the HTTP verb in upper case.
package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry is the package-level Prometheus registry. Every collector
// that should appear under /metrics MUST register itself here.
var Registry = prometheus.NewRegistry()

// HTTPRequestsTotal counts every HTTP request that passes through
// HTTPMiddleware, partitioned by method, route, and status.
//
// Use this for SLO dashboards (success ratio, request volume by
// route) and alert rules (e.g. error rate > 1%).
var HTTPRequestsTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Total HTTP requests handled, partitioned by method, route, and status.",
	},
	[]string{"method", "route", "status"},
)

// HTTPRequestDurationSeconds observes request latency. The default
// Prometheus histogram buckets (.005, .01, .025, .05, .1, .25, .5, 1,
// 2.5, 5, 10) cover a 5ms–10s range suitable for an internal API.
var HTTPRequestDurationSeconds = prometheus.NewHistogramVec(
	prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP request latency in seconds, partitioned by method and route.",
		Buckets: prometheus.DefBuckets,
	},
	[]string{"method", "route"},
)

func init() {
	// Standard Go runtime + process collectors. These are useful for
	// every Go service and cost nothing to keep on by default.
	Registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		HTTPRequestsTotal,
		HTTPRequestDurationSeconds,
	)
}

// Handler returns the http.Handler that serves /metrics in
// Prometheus text format. Mount it directly on the Gin engine, e.g.:
//
//	r.GET("/metrics", gin.WrapH(metrics.Handler()))
//
// promhttp.HandlerFor is used (not promhttp.Handler()) so we scrape
// our own Registry — not the global default one. The HandlerOpts
// defaults are fine; EnableOpenMetrics could be added later if
// Prometheus v2 wants that flavor.
func Handler() http.Handler {
	return promhttp.HandlerFor(Registry, promhttp.HandlerOpts{})
}
