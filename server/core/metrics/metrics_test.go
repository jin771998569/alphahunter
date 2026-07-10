package metrics_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"alphahunter/core/metrics"
)

// newTestRouter wires a tiny Gin engine with the metrics middleware
// and two test routes — one parameterized (so the route pattern
// shows up in the metric labels) and one static. /metrics is
// mounted on top so we can scrape after exercising the routes.
func newTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(metrics.HTTPMiddleware())
	r.GET("/api/v1/stocks/:code", func(c *gin.Context) {
		code := c.Param("code")
		if code == "999999.SH" {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ts_code": code})
	})
	r.GET("/api/v1/stocks", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"items": []any{}, "total": 0})
	})
	r.GET("/metrics", gin.WrapH(metrics.Handler()))
	return r
}

func do(t *testing.T, r *gin.Engine, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestHandler_ServesPrometheusFormat(t *testing.T) {
	r := newTestRouter()
	w := do(t, r, http.MethodGet, "/metrics")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%q)", w.Code, w.Body.String())
	}
	body, _ := io.ReadAll(w.Body)
	bs := string(body)
	// go_* collector from collectors.NewGoCollector()
	if !strings.Contains(bs, "go_goroutines") {
		t.Errorf("expected go_goroutines in /metrics output, body starts: %s", firstLines(bs))
	}
	// process_* collector from collectors.NewProcessCollector()
	if !strings.Contains(bs, "process_cpu_seconds_total") {
		t.Errorf("expected process_cpu_seconds_total in /metrics output, body starts: %s", firstLines(bs))
	}
	// HELP / TYPE preamble (Prometheus text format)
	if !strings.Contains(bs, "# HELP") || !strings.Contains(bs, "# TYPE") {
		t.Errorf("expected # HELP / # TYPE preamble in /metrics output")
	}
}

func TestHTTPMiddleware_RecordsRequestCount(t *testing.T) {
	metrics.HTTPRequestsTotal.Reset()

	r := newTestRouter()
	for i := 0; i < 3; i++ {
		w := do(t, r, http.MethodGet, "/api/v1/stocks/600000.SH")
		if w.Code != http.StatusOK {
			t.Fatalf("call %d: expected 200, got %d", i, w.Code)
		}
	}

	got := testutil.ToFloat64(
		metrics.HTTPRequestsTotal.WithLabelValues("GET", "/api/v1/stocks/:code", "200"),
	)
	if got != 3 {
		t.Errorf("expected 3 requests for {GET /api/v1/stocks/:code 200}, got %v", got)
	}
}

func TestHTTPMiddleware_Records404(t *testing.T) {
	metrics.HTTPRequestsTotal.Reset()

	r := newTestRouter()
	w := do(t, r, http.MethodGet, "/api/v1/stocks/999999.SH")
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}

	got := testutil.ToFloat64(
		metrics.HTTPRequestsTotal.WithLabelValues("GET", "/api/v1/stocks/:code", "404"),
	)
	if got != 1 {
		t.Errorf("expected 1 request for {GET /api/v1/stocks/:code 404}, got %v", got)
	}
}

func TestHTTPMiddleware_UsesRoutePattern_NotActualURL(t *testing.T) {
	// Cardinality discipline: the "route" label must be the Gin route
	// pattern (/api/v1/stocks/:code), NOT the concrete URL. If we
	// used the actual URL, every distinct stock code would create a
	// new time series.
	metrics.HTTPRequestsTotal.Reset()

	r := newTestRouter()
	do(t, r, http.MethodGet, "/api/v1/stocks/600000.SH")
	do(t, r, http.MethodGet, "/api/v1/stocks/000001.SZ")
	do(t, r, http.MethodGet, "/api/v1/stocks/300750.SZ")

	// Both stock codes roll up to the same pattern.
	totalForPattern := testutil.ToFloat64(
		metrics.HTTPRequestsTotal.WithLabelValues("GET", "/api/v1/stocks/:code", "200"),
	)
	if totalForPattern != 3 {
		t.Errorf("expected 3 for pattern /api/v1/stocks/:code, got %v", totalForPattern)
	}

	// And we did NOT create a series for the concrete URL.
	concreteURLSeries := testutil.ToFloat64(
		metrics.HTTPRequestsTotal.WithLabelValues("GET", "/api/v1/stocks/600000.SH", "200"),
	)
	if concreteURLSeries != 0 {
		t.Errorf("concrete URL should not appear as a label value, got %v", concreteURLSeries)
	}
}

func TestHTTPMiddleware_RecordsStaticRoute(t *testing.T) {
	metrics.HTTPRequestsTotal.Reset()

	r := newTestRouter()
	do(t, r, http.MethodGet, "/api/v1/stocks")

	got := testutil.ToFloat64(
		metrics.HTTPRequestsTotal.WithLabelValues("GET", "/api/v1/stocks", "200"),
	)
	if got != 1 {
		t.Errorf("expected 1 for static route, got %v", got)
	}
}

func TestHTTPMiddleware_RecordsHistogramObservation(t *testing.T) {
	// Histograms can't be read back as a single number, but we can
	// at least confirm CollectAndCount picks up the metric and that
	// the counter increments for the same labels.
	metrics.HTTPRequestsTotal.Reset()

	r := newTestRouter()
	do(t, r, http.MethodGet, "/api/v1/stocks/600000.SH")

	// CollectAndCount counts the number of metrics in the histogram
	// vec (one per observed label set, even with zero observations).
	// We just want to confirm the histogram series exists.
	count := testutil.CollectAndCount(metrics.HTTPRequestDurationSeconds)
	if count < 1 {
		t.Errorf("expected at least 1 histogram series, got %d", count)
	}
}

func TestHTTPMiddleware_SkipsUnknownRoute(t *testing.T) {
	metrics.HTTPRequestsTotal.Reset()

	r := newTestRouter()
	do(t, r, http.MethodGet, "/no-such-route")

	// 404 from Gin's default NotFound handler has no matched route,
	// so the middleware should NOT record it.
	got := testutil.ToFloat64(
		metrics.HTTPRequestsTotal.WithLabelValues("GET", "", "404"),
	)
	if got != 0 {
		t.Errorf("unknown route should not be recorded, got %v", got)
	}
}

// firstLines returns the first 200 chars of s for diagnostic dumps.
func firstLines(s string) string {
	if len(s) <= 200 {
		return s
	}
	return s[:200] + "..."
}
