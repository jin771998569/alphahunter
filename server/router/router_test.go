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

// G24.2 regression: the paper-trade handlers read middleware.CtxUserID,
// so the routes must be mounted inside the authed group. While they sat
// on apiV1, middleware.Auth never ran and every request 401'd from the
// handler itself ("paper-trade:no-user"), valid Bearer token included.
// Assert the Auth middleware is the one answering.
func TestPaperTradeRoutesBehindAuth(t *testing.T) {
	oldConfig := global.AH_CONFIG
	oldLog := global.AH_LOG
	oldAuth := global.AH_AUTH_SVC
	oldPaper := global.AH_PAPER_TRADE_SVC
	t.Cleanup(func() {
		global.AH_CONFIG = oldConfig
		global.AH_LOG = oldLog
		global.AH_AUTH_SVC = oldAuth
		global.AH_PAPER_TRADE_SVC = oldPaper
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
	global.AH_PAPER_TRADE_SVC = service.NewPaperTradeService(db, nil, nil)

	r := router.InitRouter()

	// Missing token: the middleware must answer, not the handler.
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/paper-trade/summary", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("no-token status=%d, want %d", w.Code, http.StatusUnauthorized)
	}
	if strings.Contains(w.Body.String(), "paper-trade:no-user") {
		t.Fatalf("handler ran without Auth middleware: body=%s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "missing or invalid Authorization header") {
		t.Fatalf("Auth middleware did not answer: body=%s", w.Body.String())
	}

	// Garbage token: rejected by the middleware on the same route.
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/paper-trade/summary", nil)
	req.Header.Set("Authorization", "Bearer not-a-jwt")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "invalid or expired token") {
		t.Fatalf("garbage-token status=%d body=%s", w.Code, w.Body.String())
	}
}
