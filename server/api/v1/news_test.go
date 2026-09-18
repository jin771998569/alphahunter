package v1

import (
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
)

// newsHandlerTestDB spins up an in-memory sqlite with the
// news table migrated. Per-test isolation via unique DSN.
func newsHandlerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:news_handler_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.News{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// newsHandlerTestRouter builds a minimal gin engine with
// the news routes wired and the global service pre-set.
func newsHandlerTestRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	db := newsHandlerTestDB(t)

	// Wire the global service the handlers read from.
	oldSvc := global.AH_NEWS_SVC
	oldDB := global.AH_DB
	t.Cleanup(func() {
		global.AH_NEWS_SVC = oldSvc
		global.AH_DB = oldDB
	})
	global.AH_DB = db
	global.AH_NEWS_SVC = service.NewNewsService(db, zap.NewNop())

	apiV1 := r.Group("/api/v1")
	apiV1.GET("/news", GetNewsByDateHandler)
	apiV1.GET("/news/code/:tsCode", GetNewsByCodeHandler)
	apiV1.GET("/news/code/:tsCode/latest", GetNewsLatestByCodeHandler)
	return r, db
}

func TestGetNewsByDate_Empty(t *testing.T) {
	r, _ := newsHandlerTestRouter(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/news", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (no news yet)", w.Code)
	}
}

func TestGetNewsByDate_OK(t *testing.T) {
	r, db := newsHandlerTestRouter(t)
	// G24.4: handler 默认查 UTC 当天；此处原本用本地时区的 Y/M/D 拼一个
	// "UTC 零点"，在 +08 时区 0 点到 8 点之间运行会拼出 UTC 的"明天"，
	// 种进去的行全部落在查询窗口外 → 稳定 404。改为直接取 UTC 当天。
	now := time.Now().UTC()
	asOf := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for i, code := range []string{"600519.SH", "000001.SZ", "601318.SH"} {
		db.Create(&model.News{
			TSCode: code, Title: "t" + code, Source: "eastmoney",
			Sentiment: "positive",
			PubTime:   asOf.Add(time.Duration(i+1) * time.Hour),
		})
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/news", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Date  string       `json:"date"`
		Count int          `json:"count"`
		Items []model.News `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Count != 3 {
		t.Errorf("count = %d, want 3", resp.Count)
	}
}

func TestGetNewsByDate_BadDate(t *testing.T) {
	r, _ := newsHandlerTestRouter(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/news?date=garbage", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
}

func TestGetNewsByCode_OK(t *testing.T) {
	r, db := newsHandlerTestRouter(t)
	now := time.Now()
	for i, d := range []int{1, 5} {
		_ = i
		db.Create(&model.News{
			TSCode: "600519.SH", Title: "t" + string(rune('A'+i)),
			Source: "eastmoney", Sentiment: "neutral",
			PubTime: now.AddDate(0, 0, -d),
		})
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/news/code/600519.SH?days=30", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		TSCode string       `json:"ts_code"`
		Days   int          `json:"days"`
		Count  int          `json:"count"`
		Items  []model.News `json:"items"`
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

func TestGetNewsByCode_Empty(t *testing.T) {
	r, _ := newsHandlerTestRouter(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/news/code/999999.SH", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404; body=%s", w.Code, w.Body.String())
	}
}

func TestGetNewsLatestByCode_OK(t *testing.T) {
	r, db := newsHandlerTestRouter(t)
	now := time.Now()
	for i := 0; i < 3; i++ {
		db.Create(&model.News{
			TSCode: "600519.SH", Title: "t" + string(rune('A'+i)),
			Source: "eastmoney", Sentiment: "positive",
			PubTime: now.Add(-time.Duration(i) * time.Hour),
		})
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/news/code/600519.SH/latest?limit=2", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Limit int          `json:"limit"`
		Count int          `json:"count"`
		Items []model.News `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Count != 2 {
		t.Errorf("count = %d, want 2 (limit=2)", resp.Count)
	}
}

func TestGetNewsLatestByCode_DefaultLimit(t *testing.T) {
	r, db := newsHandlerTestRouter(t)
	now := time.Now()
	for i := 0; i < 5; i++ {
		db.Create(&model.News{
			TSCode: "600519.SH", Title: "t" + string(rune('A'+i)),
			Source: "eastmoney", Sentiment: "positive",
			PubTime: now.Add(-time.Duration(i) * time.Hour),
		})
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/news/code/600519.SH/latest", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Limit int `json:"limit"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Limit != 10 {
		t.Errorf("default limit = %d, want 10", resp.Limit)
	}
	if resp.Count != 5 {
		t.Errorf("count = %d, want 5", resp.Count)
	}
}
