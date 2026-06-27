package v1_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/api/v1"
	"alphahunter/config"
	"alphahunter/core"
	"alphahunter/global"
	"alphahunter/initialize"
)

func TestMain(m *testing.M) {
	// Test runs from server/api/v1/. chdir up two levels so Viper
	// finds config.yaml in server/.
	if err := os.Chdir("../.."); err != nil {
		panic(err)
	}
	initialize.InitConfig()
	initialize.InitLogger()
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

func TestSchedulerHandler_NoSchedNoMgr(t *testing.T) {
	// Force a clean slate.
	global.AH_SCHED = nil
	global.AH_SOURCE_MGR = nil

	global.AH_CONFIG.Scheduler.Enabled = true
	global.AH_CONFIG.Scheduler.Jobs = []config.SchedulerJob{
		{Name: "stock_list_sync", Spec: "0 0 * * 0", Enabled: true},
	}

	r := gin.New()
	r.GET("/api/v1/system/scheduler", v1.SchedulerHandler)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/scheduler", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp v1.SchedulerResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !resp.Enabled {
		t.Error("enabled should be true")
	}
	if len(resp.Jobs) != 1 {
		t.Fatalf("expected 1 job, got %d", len(resp.Jobs))
	}
	if resp.Jobs[0].Name != "stock_list_sync" {
		t.Errorf("wrong job name: %q", resp.Jobs[0].Name)
	}
	if resp.Jobs[0].Spec != "0 0 * * 0" {
		t.Errorf("wrong spec: %q", resp.Jobs[0].Spec)
	}
	// Without a live scheduler, NextRun is zero (config-only view).
	if !resp.Jobs[0].NextRun.IsZero() {
		t.Errorf("expected zero NextRun in config-only view, got %v", resp.Jobs[0].NextRun)
	}
	// Sources is empty when no manager wired.
	if len(resp.Sources) != 0 {
		t.Errorf("expected empty sources map, got %d", len(resp.Sources))
	}
}

func TestSchedulerHandler_LiveSched(t *testing.T) {
	// Wire a real scheduler so NextRun gets populated.
	global.AH_CONFIG.Scheduler.Enabled = true
	global.AH_CONFIG.Scheduler.Jobs = []config.SchedulerJob{}

	sched := core.NewScheduler(time.UTC, zap.NewNop())
	if err := sched.Register("demo", "*/5 * * * * *", func() {}); err != nil {
		t.Fatalf("register failed: %v", err)
	}
	sched.Start()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = sched.Stop(ctx)
	})

	global.AH_SCHED = sched

	r := gin.New()
	r.GET("/api/v1/system/scheduler", v1.SchedulerHandler)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/scheduler", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp v1.SchedulerResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Jobs) != 1 {
		t.Fatalf("expected 1 job, got %d", len(resp.Jobs))
	}
	if resp.Jobs[0].NextRun.IsZero() {
		t.Error("live scheduler should populate NextRun")
	}
}

func TestSchedulerHandler_DisabledJobsExcluded(t *testing.T) {
	global.AH_SCHED = nil
	global.AH_SOURCE_MGR = nil

	global.AH_CONFIG.Scheduler.Enabled = true
	global.AH_CONFIG.Scheduler.Jobs = []config.SchedulerJob{
		{Name: "enabled-one", Spec: "0 0 * * *", Enabled: true},
		{Name: "disabled-one", Spec: "0 0 * * *", Enabled: false},
	}

	r := gin.New()
	r.GET("/api/v1/system/scheduler", v1.SchedulerHandler)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/scheduler", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	var resp v1.SchedulerResponse
	_ = json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Jobs) != 1 {
		t.Fatalf("expected 1 enabled job, got %d", len(resp.Jobs))
	}
	if resp.Jobs[0].Name != "enabled-one" {
		t.Errorf("wrong job: %q", resp.Jobs[0].Name)
	}
}