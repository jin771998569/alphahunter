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

func newLargeOrderRouter(t *testing.T, db *gorm.DB) (*gin.Engine, func()) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	svc := service.NewLargeOrderService(db, zap.NewNop())
	prev := global.AH_LARGE_ORDER_SVC
	global.AH_LARGE_ORDER_SVC = svc
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/large-order/:tsCode", v1.GetLargeOrderByCodeHandler)
	return r, func() { global.AH_LARGE_ORDER_SVC = prev }
}

func newLargeOrderTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := db.AutoMigrate(&model.LargeOrder{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func largeOrderRowTest(tsCode string, tradeTime time.Time, tier, side, amount string) model.LargeOrder {
	a, _ := decimal.NewFromString(amount)
	return model.LargeOrder{
		TSCode: tsCode, TradeTime: tradeTime, Tier: tier,
		Side: side, Amount: a, OrderType: "主力",
	}
}

func TestLargeOrder_ByCode_ReturnsRowsForDays(t *testing.T) {
	db := newLargeOrderTestDB(t)
	r, teardown := newLargeOrderRouter(t, db)
	defer teardown()

	svc := service.NewLargeOrderService(db, zap.NewNop())
	d1 := time.Date(2026, 7, 21, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	_ = svc.SyncDaily(context.Background(), d1, []model.LargeOrder{
		largeOrderRowTest("X.SH", d1, "5m", "buy", "1000"),
	})
	_ = svc.SyncDaily(context.Background(), d2, []model.LargeOrder{
		largeOrderRowTest("X.SH", d2, "5m", "buy", "2000"),
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/large-order/X.SH?minutes=4320", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	// minutes=4320 = 3 days; both dates should be returned
	if int(body["count"].(float64)) != 2 {
		t.Errorf("count = %v, want 2", body["count"])
	}
}

func TestLargeOrder_ByCode_DefaultMinutesIsOneDay(t *testing.T) {
	db := newLargeOrderTestDB(t)
	r, teardown := newLargeOrderRouter(t, db)
	defer teardown()

	svc := service.NewLargeOrderService(db, zap.NewNop())
	d1 := time.Date(2026, 7, 21, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	_ = svc.SyncDaily(context.Background(), d1, []model.LargeOrder{
		largeOrderRowTest("X.SH", d1, "5m", "buy", "1000"),
	})
	_ = svc.SyncDaily(context.Background(), d2, []model.LargeOrder{
		largeOrderRowTest("X.SH", d2, "5m", "buy", "2000"),
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/large-order/X.SH", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	// Default 1440 minutes = 1 day. Only the most recent date
	// should be returned.
	if int(body["count"].(float64)) != 1 {
		t.Errorf("count = %v, want 1 (default 1 day)", body["count"])
	}
}

func TestLargeOrder_ByCode_ServiceNotInitializedReturns503(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prev := global.AH_LARGE_ORDER_SVC
	global.AH_LARGE_ORDER_SVC = nil
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	defer func() { global.AH_LARGE_ORDER_SVC = prev }()

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/large-order/:tsCode", v1.GetLargeOrderByCodeHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/large-order/X.SH", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 when svc nil", w.Code)
	}
}

func TestLargeOrder_ByCode_BadMinutesParamReturns400(t *testing.T) {
	db := newLargeOrderTestDB(t)
	r, teardown := newLargeOrderRouter(t, db)
	defer teardown()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/large-order/X.SH?minutes=abc", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}
