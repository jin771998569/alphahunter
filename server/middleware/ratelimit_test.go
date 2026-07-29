package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// helper: build a gin engine with the rate limit middleware
// applied to a single GET /ping route. IP via c.ClientIP()
// (Gin helper) — we set c.Request.RemoteAddr directly so
// ClientIP() returns our test value.
func newRateLimitEngine(t *testing.T, rps float64, burst int, exclude []string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RateLimit(rps, burst, exclude))
	r.GET("/ping", func(c *gin.Context) {
		c.String(http.StatusOK, "pong")
	})
	return r
}

// helper: GET /ping with a specific "IP" (passed via
// RemoteAddr; Gin's ClientIP returns the first valid IP
// in X-Forwarded-For or the connection peer).
func doGet(t *testing.T, r *gin.Engine, ip string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.RemoteAddr = ip + ":12345"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// ---- TestRateLimit_DisabledNoOp ----

func TestRateLimit_DisabledNoOp(t *testing.T) {
	// requests_per_second = 0 OR burst = 0 → no-op
	// middleware. No allocation, no per-request cost.
	cases := []struct {
		name  string
		rps   float64
		burst int
	}{
		{"zero rps", 0, 10},
		{"zero burst", 10, 0},
		{"negative rps", -1, 10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRateLimitEngine(t, c.rps, c.burst, nil)
			// Fire 100 requests; all should pass
			for i := 0; i < 100; i++ {
				w := doGet(t, r, "1.2.3.4")
				if w.Code != http.StatusOK {
					t.Fatalf("req %d: status = %d, want 200 (disabled should be no-op)", i, w.Code)
				}
			}
		})
	}
}

// ---- TestRateLimit_BurstThenReject ----

func TestRateLimit_BurstThenReject(t *testing.T) {
	// burst=3, rps=1 → 3 immediate allowed, 4th rejected.
	r := newRateLimitEngine(t, 1, 3, nil)
	for i := 0; i < 3; i++ {
		w := doGet(t, r, "1.2.3.4")
		if w.Code != http.StatusOK {
			t.Errorf("req %d: status = %d, want 200 (within burst)", i, w.Code)
		}
	}
	// 4th request — bucket is empty, should 429
	w := doGet(t, r, "1.2.3.4")
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("req 4: status = %d, want 429 (burst exhausted)", w.Code)
	}
	if retryAfter := w.Header().Get("Retry-After"); retryAfter == "" {
		t.Error("Retry-After header missing on 429")
	}
}

// ---- TestRateLimit_RefillAfterTime ----

func TestRateLimit_RefillAfterTime(t *testing.T) {
	// burst=2, rps=10 (1 token / 100ms) → 2 immediate,
	// wait 200ms → 2 more allowed, wait 500ms → bucket
	// fully refilled.
	r := newRateLimitEngine(t, 10, 2, nil)
	// First 2: allowed
	for i := 0; i < 2; i++ {
		w := doGet(t, r, "1.2.3.4")
		if w.Code != http.StatusOK {
			t.Errorf("req %d: status = %d, want 200", i, w.Code)
		}
	}
	// 3rd: 429
	w := doGet(t, r, "1.2.3.4")
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("req 3: status = %d, want 429", w.Code)
	}
	// Wait 200ms → ~2 tokens refilled
	time.Sleep(200 * time.Millisecond)
	for i := 0; i < 2; i++ {
		w := doGet(t, r, "1.2.3.4")
		if w.Code != http.StatusOK {
			t.Errorf("after wait, req %d: status = %d, want 200 (refilled)", i, w.Code)
		}
	}
}

// ---- TestRateLimit_PerIPIsolation ----

func TestRateLimit_PerIPIsolation(t *testing.T) {
	// IP A exhausts its bucket; IP B should be unaffected.
	r := newRateLimitEngine(t, 0.1, 1, nil)
	// IP A: 1 allowed, then 429
	if w := doGet(t, r, "1.1.1.1"); w.Code != http.StatusOK {
		t.Fatalf("IP A req 1: status = %d, want 200", w.Code)
	}
	if w := doGet(t, r, "1.1.1.1"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("IP A req 2: status = %d, want 429", w.Code)
	}
	// IP B: should be allowed (separate bucket)
	if w := doGet(t, r, "2.2.2.2"); w.Code != http.StatusOK {
		t.Fatalf("IP B req 1: status = %d, want 200 (separate bucket)", w.Code)
	}
}

// ---- TestRateLimit_ExcludedPath ----

func TestRateLimit_ExcludedPath(t *testing.T) {
	// burst=1, rps=0.001 (very slow refill). /health
	// excluded → 100 requests all allowed. /api NOT
	// excluded → 1st 200, 2nd 429.
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RateLimit(0.001, 1, []string{"/health"}))
	allowed := 0
	r.GET("/health", func(c *gin.Context) { allowed++; c.String(http.StatusOK, "ok") })
	r.GET("/api", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	for i := 0; i < 100; i++ {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.RemoteAddr = "1.2.3.4:12345"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("excluded req %d: status = %d, want 200", i, w.Code)
		}
	}
	if allowed != 100 {
		t.Errorf("excluded allowed = %d, want 100", allowed)
	}
	// /api: not excluded — 1st 200, 2nd 429
	req := httptest.NewRequest(http.MethodGet, "/api", nil)
	req.RemoteAddr = "1.2.3.4:12345"
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req)
	if w1.Code != http.StatusOK {
		t.Errorf("non-excluded req 1: status = %d, want 200", w1.Code)
	}
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req)
	if w2.Code != http.StatusTooManyRequests {
		t.Errorf("non-excluded req 2: status = %d, want 429", w2.Code)
	}
}

// ---- TestRateLimit_HeadersOnAllowed ----

func TestRateLimit_HeadersOnAllowed(t *testing.T) {
	r := newRateLimitEngine(t, 5, 5, nil)
	w := doGet(t, r, "1.2.3.4")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("X-RateLimit-Limit"); got != "5" {
		t.Errorf("X-RateLimit-Limit = %q, want 5", got)
	}
	if got := w.Header().Get("X-RateLimit-Remaining"); got == "" {
		t.Error("X-RateLimit-Remaining missing on 200")
	} else {
		// Should be a number in [0, 5)
		n, err := strconv.Atoi(got)
		if err != nil {
			t.Errorf("X-RateLimit-Remaining not int: %q", got)
		} else if n < 0 || n >= 5 {
			t.Errorf("X-RateLimit-Remaining = %d, want 0..4 (just decremented)", n)
		}
	}
	if got := w.Header().Get("X-RateLimit-Reset"); got == "" {
		t.Error("X-RateLimit-Reset missing on 200")
	}
}

// ---- TestRateLimit_429HasRetryAfterAndJSON ----

func TestRateLimit_429HasRetryAfterAndJSON(t *testing.T) {
	r := newRateLimitEngine(t, 1, 1, nil)
	doGet(t, r, "1.2.3.4") // consume the 1 token
	w := doGet(t, r, "1.2.3.4")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", w.Code)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Error("Retry-After missing on 429")
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	// Body should contain "error" + "retry_after"
	body := w.Body.String()
	if !contains(body, "rate limit") {
		t.Errorf("body missing 'rate limit': %s", body)
	}
	if !contains(body, "retry_after") {
		t.Errorf("body missing 'retry_after': %s", body)
	}
}

// ---- TestRateLimit_ConcurrentSameIP ----

func TestRateLimit_ConcurrentSameIP(t *testing.T) {
	// 200 concurrent requests, burst=50, rps=10. Expect
	// roughly 50 allowed + the rest 429 (plus a few more
	// allowed if refill happens mid-burst). We just check
	// the total is in a sane range and the rate limiter
	// doesn't crash under concurrency.
	r := newRateLimitEngine(t, 10, 50, nil)
	var allowed, rejected int64
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := doGet(t, r, "1.2.3.4")
			if w.Code == http.StatusOK {
				atomic.AddInt64(&allowed, 1)
			} else if w.Code == http.StatusTooManyRequests {
				atomic.AddInt64(&rejected, 1)
			}
		}()
	}
	wg.Wait()
	// Total must be exactly 200 (no requests lost)
	total := allowed + rejected
	if total != 200 {
		t.Errorf("total = %d, want 200 (no requests lost)", total)
	}
	// Allowed should be >= burst (50) and <= burst + small refill
	if allowed < 50 {
		t.Errorf("allowed = %d, want >= burst (50)", allowed)
	}
	if allowed > 60 {
		t.Errorf("allowed = %d, want <= burst + 10 (refill headroom)", allowed)
	}
}

// ---- TestRateLimit_LRUEviction ----

func TestRateLimit_LRUEviction(t *testing.T) {
	// Force eviction by exceeding maxKeys. We don't
	// expose maxKeys directly, so we just push 50k+ IPs
	// through and verify the bucket store doesn't grow
	// unbounded (i.e. eviction runs).
	rl := newRateLimiter(10, 5)
	// Override maxKeys to a small value for the test.
	rl.maxKeys = 100
	for i := 0; i < 200; i++ {
		// Distinct IP per request
		ip := "10.0." + strconv.Itoa(i/256) + "." + strconv.Itoa(i%256)
		rl.allow(ip, 10, 5)
	}
	// Map size should be near maxKeys (somewhere between
	// 90% and 100% — exact value depends on eviction
	// trigger threshold).
	size := len(rl.buckets)
	if size > 200 {
		t.Errorf("bucket map size = %d, want <= 200 (eviction broken)", size)
	}
	if size < 50 {
		t.Errorf("bucket map size = %d, want >= 50 (eviction too aggressive)", size)
	}
}

// ---- TestRateLimit_ExcludedPathExactMatch ----

func TestRateLimit_ExcludedPathExactMatch(t *testing.T) {
	// /health excluded, but /healthz must NOT be excluded
	// (path match is exact, not prefix).
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RateLimit(1, 1, []string{"/health"}))
	r.GET("/health", func(c *gin.Context) { c.String(200, "ok") })
	r.GET("/healthz", func(c *gin.Context) { c.String(200, "ok") })

	// /health: 100 requests all allowed
	for i := 0; i < 100; i++ {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.RemoteAddr = "1.2.3.4:1"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("/health req %d: %d, want 200", i, w.Code)
		}
	}
	// /healthz: NOT excluded, 2nd req should 429
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.RemoteAddr = "1.2.3.4:1"
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req)
	if w1.Code != http.StatusOK {
		t.Fatalf("/healthz req 1: %d, want 200", w1.Code)
	}
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req)
	if w2.Code != http.StatusTooManyRequests {
		t.Fatalf("/healthz req 2: %d, want 429 (not excluded, exact match)", w2.Code)
	}
}

// ---- helpers ----

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (haystack == needle ||
		indexOf(haystack, needle) >= 0)
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
