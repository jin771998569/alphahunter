package metrics

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// HTTPMiddleware returns a Gin middleware that records per-request
// counters + latency histograms on the package-level metrics.
//
// Mounting order: register this AFTER gin.Recovery() (so a panic in
// the middleware is itself recovered) and AFTER middleware.Cors()
// (CORS preflight is short-circuited before reaching handlers and
// should not be counted as a real request). The actual order in
// router.InitRouter is:
//
//	r.Use(ZapLogger(), gin.Recovery(), Cors(), metrics.HTTPMiddleware())
//
// Excluded routes:
//
//   - /ws/* — gorilla/websocket hijacks the connection. The HTTP
//     "latency" stops being meaningful once the upgrade completes,
//     and the connection lifetime belongs to a separate WS metric
//     (planned in a later commit).
//   - unknown routes (c.FullPath() == "") — Gin returns 404 before
//     any handler runs; recording them would skew the per-route
//     dashboards.
func HTTPMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		route := c.FullPath()
		if route == "" || strings.HasPrefix(route, "/ws/") {
			return
		}
		method := c.Request.Method
		status := strconv.Itoa(c.Writer.Status())
		HTTPRequestsTotal.WithLabelValues(method, route, status).Inc()
		HTTPRequestDurationSeconds.WithLabelValues(method, route).Observe(time.Since(start).Seconds())
	}
}
