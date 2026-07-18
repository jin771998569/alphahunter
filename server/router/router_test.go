package router_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/config"
	"alphahunter/global"
	"alphahunter/router"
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
