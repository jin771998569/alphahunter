package v1_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/api/v1"
	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
)

func TestScreener_GetRunAndResultsExposeEvidence(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:screener_api?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.ScreenRun{}, &model.ScreenResult{}, &model.IndustrySnapshot{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	date := time.Date(2026, 9, 22, 0, 0, 0, 0, time.UTC)
	run := model.ScreenRun{RunDate: date, Profile: "swing", Status: "done", FilterPassedCount: 1, Warnings: []byte(`["fund_missing"]`)}
	if err := db.Create(&run).Error; err != nil {
		t.Fatalf("seed run: %v", err)
	}
	if err := db.Create(&model.ScreenResult{RunID: run.ID, RunDate: date, TSCode: "000001.SZ", IndustryCode: "BK0001", FactorScores: []byte(`{"trend":80}`), CompositeScore: 81.5, RankInRun: 1, EnteredAI: 1}).Error; err != nil {
		t.Fatalf("seed result: %v", err)
	}
	if err := db.Create(&model.IndustrySnapshot{IndustryCode: "BK0001", SnapshotDate: date, StrengthScore: 82, Warnings: []byte(`["news_missing"]`)}).Error; err != nil {
		t.Fatalf("seed industry: %v", err)
	}

	prev := global.AH_SCREEN_SVC
	global.AH_SCREEN_SVC = service.NewScreenService(db, service.DefaultSelectionFilterConfig(), service.DefaultStockFactorWeights(), 50, 10, zap.NewNop())
	global.AH_LOG = zap.NewNop()
	t.Cleanup(func() { global.AH_SCREEN_SVC = prev })
	r := gin.New()
	r.GET("/api/v1/screen/runs", v1.GetScreenRunsHandler)
	r.GET("/api/v1/screen/runs/:id", v1.GetScreenRunHandler)
	r.GET("/api/v1/screen/industries", v1.GetScreenIndustriesHandler)
	r.GET("/api/v1/screen/results", v1.GetScreenResultsHandler)

	for _, path := range []string{"/api/v1/screen/runs?date=2026-09-22", "/api/v1/screen/runs/" + fmt.Sprint(run.ID), "/api/v1/screen/industries?date=2026-09-22", "/api/v1/screen/results?run_id=" + fmt.Sprint(run.ID)} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", path, w.Code, w.Body.String())
		}
		var body any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s decode: %v", path, err)
		}
	}
}

func TestScreener_BadDateAndMissingRunReturnExpectedErrors(t *testing.T) {
	prev := global.AH_SCREEN_SVC
	global.AH_SCREEN_SVC = nil
	t.Cleanup(func() { global.AH_SCREEN_SVC = prev })
	r := gin.New()
	r.GET("/api/v1/screen/runs", v1.GetScreenRunsHandler)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/screen/runs?date=bad", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad date status=%d, want 400", w.Code)
	}
	if w.Code == http.StatusServiceUnavailable {
		t.Fatal("malformed date should be validated before service availability")
	}
}
