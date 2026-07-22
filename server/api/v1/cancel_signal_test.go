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

func newCancelSignalRouter(t *testing.T, db *gorm.DB) (*gin.Engine, func()) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	svc := service.NewCancelSignalService(db, zap.NewNop())
	prev := global.AH_CANCEL_SIGNAL_SVC
	global.AH_CANCEL_SIGNAL_SVC = svc
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/cancel-signal/:tsCode", v1.GetCancelSignalByCodeHandler)
	return r, func() { global.AH_CANCEL_SIGNAL_SVC = prev }
}

func newCancelSignalTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := db.AutoMigrate(&model.CancelSignal{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func cancelRowTest(tsCode string, signalTime time.Time, side string, level int, signalType string) model.CancelSignal {
	return model.CancelSignal{
		TSCode: tsCode, SignalTime: signalTime, Side: side, Level: level,
		Price: decimal.NewFromInt(1700), VolumeBefore: decimal.NewFromInt(100),
		VolumeAfter: decimal.NewFromInt(50), VolumeDrop: decimal.NewFromInt(50),
		SignalType: signalType,
	}
}

func TestCancelSignal_ByCode_ReturnsInWindow(t *testing.T) {
	db := newCancelSignalTestDB(t)
	r, teardown := newCancelSignalRouter(t, db)
	defer teardown()

	svc := service.NewCancelSignalService(db, zap.NewNop())
	now := time.Now()
	_ = svc.InsertBatch(context.Background(), []model.CancelSignal{
		cancelRowTest("X.SH", now.Add(-30*time.Minute), "buy", 1, "rapid_drop"),
		cancelRowTest("X.SH", now.Add(-5*time.Minute), "buy", 1, "rapid_drop"),
		cancelRowTest("X.SH", now, "buy", 1, "sudden_clear"),
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/cancel-signal/X.SH?minutes=10", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	// 10min window → 2 rows (-5min and now)
	if int(body["count"].(float64)) != 2 {
		t.Errorf("count = %v, want 2 (10min window)", body["count"])
	}
	if int(body["minutes"].(float64)) != 10 {
		t.Errorf("minutes = %v, want 10", body["minutes"])
	}
}

func TestCancelSignal_ByCode_DefaultMinutesIs60(t *testing.T) {
	db := newCancelSignalTestDB(t)
	r, teardown := newCancelSignalRouter(t, db)
	defer teardown()

	svc := service.NewCancelSignalService(db, zap.NewNop())
	now := time.Now()
	_ = svc.InsertBatch(context.Background(), []model.CancelSignal{
		cancelRowTest("X.SH", now, "buy", 1, "rapid_drop"),
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/cancel-signal/X.SH", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if int(body["minutes"].(float64)) != 60 {
		t.Errorf("minutes = %v, want 60 (default)", body["minutes"])
	}
}

func TestCancelSignal_ByCode_ServiceNotInitializedReturns503(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prev := global.AH_CANCEL_SIGNAL_SVC
	global.AH_CANCEL_SIGNAL_SVC = nil
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	defer func() { global.AH_CANCEL_SIGNAL_SVC = prev }()

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/cancel-signal/:tsCode", v1.GetCancelSignalByCodeHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/cancel-signal/X.SH", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 when svc nil", w.Code)
	}
}

func TestCancelSignal_ByCode_BadMinutesParamReturns400(t *testing.T) {
	db := newCancelSignalTestDB(t)
	r, teardown := newCancelSignalRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/cancel-signal/X.SH?minutes=abc", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}
