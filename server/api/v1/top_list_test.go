package v1_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/api/v1"
	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
)

// newTopListRouter wires the two top_list handlers onto a fresh
// gin engine with the test service injected into
// global.AH_TOP_LIST_SVC. Returns a teardown closure that
// restores the previous global value.
func newTopListRouter(t *testing.T, db *gorm.DB) (*gin.Engine, func()) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	svc := service.NewTopListService(db, zap.NewNop())
	prev := global.AH_TOP_LIST_SVC
	global.AH_TOP_LIST_SVC = svc
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/top-list", v1.GetTopListByDateHandler)
	apiV1.GET("/top-list/code/:tsCode", v1.GetTopListByCodeHandler)
	return r, func() { global.AH_TOP_LIST_SVC = prev }
}

func newTopListTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.TopList{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// seedTopList inserts a small batch of rows via the service so
// the test exercises the same persistence path the cron job
// uses.
func seedTopList(t *testing.T, svc *service.TopListService, date time.Time, codes ...string) {
	t.Helper()
	rows := make([]model.TopList, len(codes))
	for i, c := range codes {
		rows[i] = model.TopList{
			TSCode:    c,
			TradeDate: date,
			NetAmount: decimal.NullDecimal{Decimal: decimal.NewFromFloat(1000), Valid: true},
		}
	}
	if err := svc.SyncDaily(context.Background(), date, rows); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

func TestTopList_ByDate_ReturnsItems(t *testing.T) {
	db := newTopListTestDB(t)
	svc := service.NewTopListService(db, zap.NewNop())
	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	seedTopList(t, svc, date, "000001.SZ", "600519.SH")

	r, teardown := newTopListRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/top-list?date=2026-07-22", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["trade_date"] != "2026-07-22" {
		t.Errorf("trade_date = %v, want 2026-07-22", body["trade_date"])
	}
	if int(body["count"].(float64)) != 2 {
		t.Errorf("count = %v, want 2", body["count"])
	}
	items, _ := body["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items len = %d, want 2", len(items))
	}
}

func TestTopList_ByDate_MissingDateReturns400(t *testing.T) {
	db := newTopListTestDB(t)
	r, teardown := newTopListRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/top-list", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestTopList_ByDate_BadDateFormatReturns400(t *testing.T) {
	db := newTopListTestDB(t)
	r, teardown := newTopListRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/top-list?date=not-a-date", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestTopList_ByCode_ReturnsHistory(t *testing.T) {
	db := newTopListTestDB(t)
	svc := service.NewTopListService(db, zap.NewNop())
	d1 := time.Date(2026, 7, 21, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	seedTopList(t, svc, d1, "600519.SH")
	seedTopList(t, svc, d2, "600519.SH")

	r, teardown := newTopListRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/top-list/code/600519.SH?days=10", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if int(body["count"].(float64)) != 2 {
		t.Errorf("count = %v, want 2 (2 dates for 600519.SH)", body["count"])
	}
}

func TestTopList_ByCode_NormalizesLowercase(t *testing.T) {
	db := newTopListTestDB(t)
	svc := service.NewTopListService(db, zap.NewNop())
	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	seedTopList(t, svc, date, "ABCDEF.SH")

	r, teardown := newTopListRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/top-list/code/abcdef.sh", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if int(body["count"].(float64)) != 1 {
		t.Errorf("count = %v, want 1 (lowercase URL resolved)", body["count"])
	}
}

func TestTopList_ByCode_BadDaysParamReturns400(t *testing.T) {
	db := newTopListTestDB(t)
	r, teardown := newTopListRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/top-list/code/600519.SH?days=abc", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestTopList_ServiceNotInitializedReturns503(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prev := global.AH_TOP_LIST_SVC
	global.AH_TOP_LIST_SVC = nil
	defer func() { global.AH_TOP_LIST_SVC = prev }()
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/top-list", v1.GetTopListByDateHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/top-list?date=2026-07-22", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 when svc nil", w.Code)
	}
}
