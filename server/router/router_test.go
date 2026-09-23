package router_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/router"
	"alphahunter/service"
)

func TestSchedulerJobsRouteAlwaysMounted(t *testing.T) {
	oldConfig := global.AH_CONFIG
	oldLog := global.AH_LOG
	oldSvc := global.AH_SCHED_CFG_SVC
	t.Cleanup(func() {
		global.AH_CONFIG = oldConfig
		global.AH_LOG = oldLog
		global.AH_SCHED_CFG_SVC = oldSvc
	})

	global.AH_CONFIG = config.Config{Server: config.Server{Mode: gin.TestMode}}
	global.AH_LOG = zap.NewNop()
	global.AH_SCHED_CFG_SVC = nil

	r := router.InitRouter()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/scheduler/jobs", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want %d", w.Code, http.StatusServiceUnavailable)
	}
}

// setupAuthedRouterEnv swaps in a minimal sqlite-backed AuthService so
// InitRouter will mount the authed group, restoring the previous globals
// on cleanup. Returns the db for tests that need to build more services;
// set any extra globals BEFORE calling router.InitRouter() yourself —
// routes are mounted at InitRouter time.
func setupAuthedRouterEnv(t *testing.T) *gorm.DB {
	t.Helper()
	oldConfig := global.AH_CONFIG
	oldLog := global.AH_LOG
	oldAuth := global.AH_AUTH_SVC
	t.Cleanup(func() {
		global.AH_CONFIG = oldConfig
		global.AH_LOG = oldLog
		global.AH_AUTH_SVC = oldAuth
	})

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	global.AH_CONFIG = config.Config{Server: config.Server{Mode: gin.TestMode}}
	global.AH_LOG = zap.NewNop()
	global.AH_AUTH_SVC = service.NewAuthService(db, config.JWT{SigningKey: "x", ExpiresTime: 86400, Issuer: "test"})

	return db
}

// assertBehindAuth requests path without a token and with a garbage
// token, asserting the Auth middleware answers both (401 with the
// middleware's own messages) rather than the handler. A handler that
// reads CtxUserID but is mounted outside the authed group instead
// 401s from the handler with its "<scope>:no-user" marker — the
// G24.2 (paper-trade) and G24.3 (extra signals) bug class.
func assertBehindAuth(t *testing.T, r *gin.Engine, path, handlerMarker string) {
	t.Helper()

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("%s: no-token status=%d, want %d", path, w.Code, http.StatusUnauthorized)
	}
	if handlerMarker != "" && strings.Contains(w.Body.String(), handlerMarker) {
		t.Fatalf("%s: handler ran without Auth middleware: body=%s", path, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "missing or invalid Authorization header") {
		t.Fatalf("%s: Auth middleware did not answer: body=%s", path, w.Body.String())
	}

	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer not-a-jwt")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "invalid or expired token") {
		t.Fatalf("%s: garbage-token status=%d body=%s", path, w.Code, w.Body.String())
	}
}

// G24.2 regression: the paper-trade handlers read middleware.CtxUserID,
// so the routes must be mounted inside the authed group. While they sat
// on apiV1, middleware.Auth never ran and every request 401'd from the
// handler itself ("paper-trade:no-user"), valid Bearer token included.
func TestPaperTradeRoutesBehindAuth(t *testing.T) {
	oldPaper := global.AH_PAPER_TRADE_SVC
	t.Cleanup(func() {
		global.AH_PAPER_TRADE_SVC = oldPaper
	})
	db := setupAuthedRouterEnv(t)
	global.AH_PAPER_TRADE_SVC = service.NewPaperTradeService(db, nil, nil)
	r := router.InitRouter()

	assertBehindAuth(t, r, "/api/v1/paper-trade/summary", "paper-trade:no-user")
}

// G24.3 regression: same bug class as G24.2 — the G18.10 extra-signal
// handlers read middleware.CtxUserID but their routes sat on apiV1, so
// the 个股页面 401'd on every load ("book-lock:no-user" et al), valid
// Bearer token included. These routes carry no service nil-guard, so
// no backing services are needed here.
func TestExtraSignalRoutesBehindAuth(t *testing.T) {
	setupAuthedRouterEnv(t)
	r := router.InitRouter()

	for _, tc := range []struct{ path, marker string }{
		{"/api/v1/orderbook-imbalance/000001.SZ", "imbalance:no-user"},
		{"/api/v1/spread-signal/000001.SZ", "spread:no-user"},
		{"/api/v1/book-lock/000001.SZ", "book-lock:no-user"},
	} {
		assertBehindAuth(t, r, tc.path, tc.marker)
	}
}

func TestScreenerRoutesBehindAuth(t *testing.T) {
	oldScreen := global.AH_SCREEN_SVC
	t.Cleanup(func() {
		global.AH_SCREEN_SVC = oldScreen
	})
	db := setupAuthedRouterEnv(t)
	global.AH_SCREEN_SVC = service.NewScreenService(db, service.DefaultSelectionFilterConfig(), service.DefaultStockFactorWeights(), 50, 10, zap.NewNop())
	r := router.InitRouter()

	for _, path := range []string{
		"/api/v1/screen/runs?date=2026-09-22",
		"/api/v1/screen/runs/1",
		"/api/v1/screen/industries?date=2026-09-22",
		"/api/v1/screen/results?run_id=1",
	} {
		assertBehindAuth(t, r, path, "screen service not initialized")
	}
}
