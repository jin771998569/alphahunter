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

func newDepthRouter(t *testing.T, db *gorm.DB) (*gin.Engine, func()) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	svc := service.NewDepthService(db, zap.NewNop())
	prev := global.AH_DEPTH_SVC
	global.AH_DEPTH_SVC = svc
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/depth/:tsCode", v1.GetDepthByCodeHandler)
	apiV1.GET("/depth/:tsCode/history", v1.GetDepthHistoryHandler)
	return r, func() { global.AH_DEPTH_SVC = prev }
}

func newDepthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := db.AutoMigrate(&model.DepthSnapshot{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func depthRowTest(tsCode string, snapshotTime time.Time, side string, level int, price, vol string) model.DepthSnapshot {
	p, _ := decimal.NewFromString(price)
	v, _ := decimal.NewFromString(vol)
	return model.DepthSnapshot{
		TSCode: tsCode, SnapshotTime: snapshotTime,
		Side: side, Level: level, Price: p, Volume: v,
	}
}

func TestDepth_ByCode_ReturnsLatestSnapshot(t *testing.T) {
	db := newDepthTestDB(t)
	r, teardown := newDepthRouter(t, db)
	defer teardown()

	svc := service.NewDepthService(db, zap.NewNop())
	now := time.Now()
	_ = svc.InsertBatch(context.Background(), []model.DepthSnapshot{
		depthRowTest("600519.SH", now.Add(-1*time.Minute), "buy", 1, "1700.00", "100"),
		depthRowTest("600519.SH", now.Add(-1*time.Minute), "sell", 1, "1701.00", "150"),
		depthRowTest("600519.SH", now, "buy", 1, "1700.50", "200"),
		depthRowTest("600519.SH", now, "sell", 1, "1701.50", "250"),
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/depth/600519.SH", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if int(body["count"].(float64)) != 2 {
		t.Errorf("count = %v, want 2 (only the latest snapshot)", body["count"])
	}
}

func TestDepth_ByCode_NotFoundReturns404(t *testing.T) {
	db := newDepthTestDB(t)
	r, teardown := newDepthRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/depth/999999.SH", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestDepth_ServiceNotInitializedReturns503(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prev := global.AH_DEPTH_SVC
	global.AH_DEPTH_SVC = nil
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	defer func() { global.AH_DEPTH_SVC = prev }()

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/depth/:tsCode", v1.GetDepthByCodeHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/depth/600519.SH", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 when svc nil", w.Code)
	}
}

func TestDepth_History_ReturnsRowsInWindow(t *testing.T) {
	db := newDepthTestDB(t)
	r, teardown := newDepthRouter(t, db)
	defer teardown()

	svc := service.NewDepthService(db, zap.NewNop())
	now := time.Now()
	_ = svc.InsertBatch(context.Background(), []model.DepthSnapshot{
		depthRowTest("X.SH", now.Add(-30*time.Minute), "buy", 1, "1.00", "100"),
	})
	_ = svc.InsertBatch(context.Background(), []model.DepthSnapshot{
		depthRowTest("X.SH", now.Add(-5*time.Minute), "buy", 1, "1.00", "200"),
	})
	_ = svc.InsertBatch(context.Background(), []model.DepthSnapshot{
		depthRowTest("X.SH", now, "buy", 1, "1.00", "300"),
	})

	w := httptest.NewRecorder()
	// minutes=10 → expect 2 snapshots (the -5min and now ones)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/depth/X.SH/history?minutes=10", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if int(body["count"].(float64)) != 2 {
		t.Errorf("count = %v, want 2 (last 10min)", body["count"])
	}
}

func TestDepth_History_DefaultMinutesIs30(t *testing.T) {
	db := newDepthTestDB(t)
	r, teardown := newDepthRouter(t, db)
	defer teardown()

	svc := service.NewDepthService(db, zap.NewNop())
	now := time.Now()
	// Insert an old snapshot outside the default 30min window.
	_ = svc.InsertBatch(context.Background(), []model.DepthSnapshot{
		depthRowTest("X.SH", now.Add(-1*time.Hour), "buy", 1, "1.00", "100"),
	})
	_ = svc.InsertBatch(context.Background(), []model.DepthSnapshot{
		depthRowTest("X.SH", now, "buy", 1, "1.00", "200"),
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/depth/X.SH/history", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if int(body["minutes"].(float64)) != 30 {
		t.Errorf("minutes = %v, want 30 (default)", body["minutes"])
	}
	if int(body["count"].(float64)) != 1 {
		t.Errorf("count = %v, want 1 (the recent row only)", body["count"])
	}
}

func TestDepth_History_ClampsMinutesTo1440(t *testing.T) {
	db := newDepthTestDB(t)
	r, teardown := newDepthRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/depth/X.SH/history?minutes=99999", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if int(body["minutes"].(float64)) != 1440 {
		t.Errorf("minutes = %v, want 1440 (clamped)", body["minutes"])
	}
}
