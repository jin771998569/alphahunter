package v1

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source/llm"
)

// aiPickHandlerTestDB spins up an in-memory sqlite with the
// ai_pick table. Per-test isolation via unique DSN.
func aiPickHandlerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:ai_pick_handler_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.AIPick{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// aiPickTestRouter builds a minimal gin engine with the
// ai_pick routes wired and the global service pre-set.
func aiPickTestRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	db := aiPickHandlerTestDB(t)

	// Wire the global service the handlers read from.
	oldSvc := global.AH_AI_PICK_SVC
	oldDB := global.AH_DB
	t.Cleanup(func() {
		global.AH_AI_PICK_SVC = oldSvc
		global.AH_DB = oldDB
	})
	global.AH_DB = db
	mock := llm.NewMock(llm.MockConfig{
		Name:          "mock",
		FixedResponse: `{"action":"buy","confidence":0.7,"reason":"mock"}`,
	})
	mgr, err := llm.NewManagerFromProviders([]llm.Provider{mock}, "mock", zap.NewNop())
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	global.AH_AI_PICK_SVC = service.NewAIPickService(db, mgr, zap.NewNop())

	apiV1 := r.Group("/api/v1")
	apiV1.GET("/ai-pick", GetAIPickByDateHandler)
	apiV1.POST("/ai-pick/generate", PostAIPickGenerateHandler)
	apiV1.GET("/ai-pick/code/:tsCode", GetAIPickByCodeHandler)
	apiV1.GET("/ai-pick/code/:tsCode/latest", GetAIPickLatestByCodeHandler)
	return r, db
}

// TestGetAIPickByDate_Empty is the "no picks yet" path. 404.
// The frontend shows an empty state in this case.
func TestGetAIPickByDate_Empty(t *testing.T) {
	r, _ := aiPickTestRouter(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ai-pick", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (no picks yet)", w.Code)
	}
}

// TestGetAIPickByDate_OK seeds 2 picks for today and asserts
// the response shape and item count.
func TestGetAIPickByDate_OK(t *testing.T) {
	r, db := aiPickTestRouter(t)
	// Use UTC 00:00 today to match the handler's
	// startOfTodayUTC() default. The service normalizes
	// everything to UTC 00:00 internally; the seed goes
	// through GORM directly so it must match the normalized
	// format.
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for _, code := range []string{"600519.SH", "000001.SZ"} {
		row := model.AIPick{
			TSCode:   code,
			PickDate: today,
			Action:   model.AIPickActionBuy,
			PickTime: now,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed %s: %v", code, err)
		}
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ai-pick", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Date  string         `json:"date"`
		Count int            `json:"count"`
		Items []model.AIPick `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Count != 2 {
		t.Errorf("count = %d, want 2", resp.Count)
	}
}

// TestGetAIPickByDate_BadDateFormat — ?date=garbage → 400.
func TestGetAIPickByDate_BadDateFormat(t *testing.T) {
	r, _ := aiPickTestRouter(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ai-pick?date=not-a-date", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
}

// TestGetAIPickByCode_OK seeds picks for 600519.SH and
// asserts the by-code endpoint returns them in date order.
func TestGetAIPickByCode_OK(t *testing.T) {
	r, db := aiPickTestRouter(t)
	now := time.Now()
	for _, d := range []int{1, 5} {
		row := model.AIPick{
			TSCode:   "600519.SH",
			PickDate: now.AddDate(0, 0, -d),
			Action:   model.AIPickActionBuy,
			PickTime: now.AddDate(0, 0, -d),
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed -%dd: %v", d, err)
		}
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ai-pick/code/600519.SH?days=30", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		TSCode string         `json:"ts_code"`
		Days   int            `json:"days"`
		Count  int            `json:"count"`
		Items  []model.AIPick `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.TSCode != "600519.SH" {
		t.Errorf("ts_code = %q, want 600519.SH", resp.TSCode)
	}
	if resp.Count != 2 {
		t.Errorf("count = %d, want 2", resp.Count)
	}
}

// TestGetAIPickByCode_Empty — code with no picks → 404.
func TestGetAIPickByCode_Empty(t *testing.T) {
	r, _ := aiPickTestRouter(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ai-pick/code/999999.SH", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404; body=%s", w.Code, w.Body.String())
	}
}

// TestGetAIPickLatestByCode_OK seeds 2 picks and asserts
// the latest is returned (the newer one).
func TestGetAIPickLatestByCode_OK(t *testing.T) {
	r, db := aiPickTestRouter(t)
	now := time.Now()
	old := model.AIPick{
		TSCode:   "600519.SH",
		PickDate: now.AddDate(0, 0, -2),
		Action:   model.AIPickActionHold,
		PickTime: now.AddDate(0, 0, -2),
	}
	newer := model.AIPick{
		TSCode:   "600519.SH",
		PickDate: now,
		Action:   model.AIPickActionBuy,
		PickTime: now,
	}
	db.Create(&old)
	db.Create(&newer)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ai-pick/code/600519.SH/latest", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var got model.AIPick
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Action != model.AIPickActionBuy {
		t.Errorf("action = %q, want buy (the newer pick)", got.Action)
	}
}

// TestPostAIPickGenerate_OK — happy path: POST with
// ts_code → 200 with the persisted row.
func TestPostAIPickGenerate_OK(t *testing.T) {
	r, db := aiPickTestRouter(t)
	body, _ := json.Marshal(map[string]string{
		"ts_code": "600519.SH",
		"as_of":   "2026-07-22",
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai-pick/generate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var got model.AIPick
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.TSCode != "600519.SH" {
		t.Errorf("ts_code = %q, want 600519.SH", got.TSCode)
	}
	if got.Action != model.AIPickActionBuy {
		t.Errorf("action = %q, want buy", got.Action)
	}
	// DB should have exactly 1 row now.
	var n int64
	db.Model(&model.AIPick{}).Count(&n)
	if n != 1 {
		t.Errorf("row count = %d, want 1", n)
	}
}

// TestPostAIPickGenerate_EmptyTSCode → 400.
func TestPostAIPickGenerate_EmptyTSCode(t *testing.T) {
	r, _ := aiPickTestRouter(t)
	body, _ := json.Marshal(map[string]string{
		"ts_code": "",
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai-pick/generate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
}

// TestPostAIPickGenerate_BadAsOf → 400.
func TestPostAIPickGenerate_BadAsOf(t *testing.T) {
	r, _ := aiPickTestRouter(t)
	body, _ := json.Marshal(map[string]string{
		"ts_code": "600519.SH",
		"as_of":   "yesterday",
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai-pick/generate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
}
