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

func newZtPoolRouter(t *testing.T, db *gorm.DB) (*gin.Engine, func()) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	svc := service.NewZtPoolService(db, zap.NewNop())
	prev := global.AH_ZT_POOL_SVC
	global.AH_ZT_POOL_SVC = svc
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/zt-pool", v1.GetZtPoolByDateHandler)
	apiV1.GET("/zt-pool/code/:tsCode", v1.GetZtPoolByCodeHandler)
	return r, func() { global.AH_ZT_POOL_SVC = prev }
}

func newZtPoolTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.ZtPool{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func seedZtPool(t *testing.T, svc *service.ZtPoolService, date time.Time, codes ...string) {
	t.Helper()
	rows := make([]model.ZtPool, len(codes))
	for i, c := range codes {
		rows[i] = model.ZtPool{
			TSCode:    c,
			TradeDate: date,
			Price:     decimal.NullDecimal{Decimal: decimal.NewFromFloat(100), Valid: true},
			PctChange: decimal.NullDecimal{Decimal: decimal.NewFromFloat(10), Valid: true},
			ZtDays:    1,
		}
	}
	if err := svc.SyncDaily(context.Background(), date, rows); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

func TestZtPool_ByDate_ReturnsItems(t *testing.T) {
	db := newZtPoolTestDB(t)
	svc := service.NewZtPoolService(db, zap.NewNop())
	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	seedZtPool(t, svc, date, "000001.SZ", "600519.SH", "300750.SZ")

	r, teardown := newZtPoolRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/zt-pool?date=2026-07-22", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if int(body["count"].(float64)) != 3 {
		t.Errorf("count = %v, want 3", body["count"])
	}
}

func TestZtPool_ByDate_MissingDateReturns400(t *testing.T) {
	db := newZtPoolTestDB(t)
	r, teardown := newZtPoolRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/zt-pool", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestZtPool_ByDate_BadDateFormatReturns400(t *testing.T) {
	db := newZtPoolTestDB(t)
	r, teardown := newZtPoolRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/zt-pool?date=oops", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestZtPool_ByCode_ReturnsHistory(t *testing.T) {
	db := newZtPoolTestDB(t)
	svc := service.NewZtPoolService(db, zap.NewNop())
	d1 := time.Date(2026, 7, 21, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	seedZtPool(t, svc, d1, "600519.SH")
	seedZtPool(t, svc, d2, "600519.SH")

	r, teardown := newZtPoolRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/zt-pool/code/600519.SH?days=10", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if int(body["count"].(float64)) != 2 {
		t.Errorf("count = %v, want 2", body["count"])
	}
}

func TestZtPool_ByCode_NormalizesLowercase(t *testing.T) {
	db := newZtPoolTestDB(t)
	svc := service.NewZtPoolService(db, zap.NewNop())
	date := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	seedZtPool(t, svc, date, "ABCDEF.SH")

	r, teardown := newZtPoolRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/zt-pool/code/abcdef.sh", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if int(body["count"].(float64)) != 1 {
		t.Errorf("count = %v, want 1", body["count"])
	}
}

func TestZtPool_ByCode_BadDaysParamReturns400(t *testing.T) {
	db := newZtPoolTestDB(t)
	r, teardown := newZtPoolRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/zt-pool/code/600519.SH?days=xx", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestZtPool_ServiceNotInitializedReturns503(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prev := global.AH_ZT_POOL_SVC
	global.AH_ZT_POOL_SVC = nil
	defer func() { global.AH_ZT_POOL_SVC = prev }()
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/zt-pool", v1.GetZtPoolByDateHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/zt-pool?date=2026-07-22", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 when svc nil", w.Code)
	}
}
