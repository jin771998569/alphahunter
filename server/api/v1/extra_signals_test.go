package v1

import (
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
	"gorm.io/gorm/logger"

	"alphahunter/global"
	"alphahunter/middleware"
	"alphahunter/model"
	"alphahunter/service"
)

// extraSignalsHandlerTestDB is the handler-level test
// helper. Mirrors extraSignalsTestDB in service/ but
// exposes a stable gorm.DB instance the test can seed
// directly.
func extraSignalsHandlerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:extra_signals_handler_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.DepthSnapshot{},
		&model.OrderBookImbalance{},
		&model.SpreadSignal{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func extraSignalsTestRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	db := extraSignalsHandlerTestDB(t)

	oldImb := global.AH_IMBALANCE_SVC
	oldSp := global.AH_SPREAD_SVC
	t.Cleanup(func() {
		global.AH_IMBALANCE_SVC = oldImb
		global.AH_SPREAD_SVC = oldSp
	})
	global.AH_IMBALANCE_SVC = service.NewOrderBookImbalanceService(db, zap.NewNop(), service.PankouSignalConfig{})
	global.AH_SPREAD_SVC = service.NewSpreadSignalService(db, zap.NewNop(), 0, service.PankouSignalConfig{})

	apiV1 := r.Group("/api/v1")
	apiV1.Use(func(c *gin.Context) {
		c.Set(middleware.CtxUserID, int64(1))
		c.Next()
	})
	apiV1.GET("/orderbook-imbalance/:tsCode", GetOrderBookImbalanceByCodeHandler)
	apiV1.GET("/spread-signal/:tsCode", GetSpreadSignalByCodeHandler)
	return r, db
}

// TestGetOrderBookImbalanceByCode_HappyPath: seed 2
// imbalance rows, hit the endpoint, expect 200 + items.
func TestGetOrderBookImbalanceByCode_HappyPath(t *testing.T) {
	r, db := extraSignalsTestRouter(t)
	now := time.Now()
	if err := db.Create(&model.OrderBookImbalance{
		TSCode:       "600519.SH",
		SignalTime:   now,
		BidTotal:     decimal.NewFromInt(1000),
		AskTotal:     decimal.NewFromInt(100),
		ImbalancePct: decimal.NewFromFloat(0.8182),
		SignalType:   model.ImbalanceSignalBuyExtreme,
		LevelsUsed:   5,
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := db.Create(&model.OrderBookImbalance{
		TSCode:       "600519.SH",
		SignalTime:   now.Add(-30 * time.Minute),
		BidTotal:     decimal.NewFromInt(50),
		AskTotal:     decimal.NewFromInt(1000),
		ImbalancePct: decimal.NewFromFloat(0.9048),
		SignalType:   model.ImbalanceSignalSellExtreme,
		LevelsUsed:   5,
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/orderbook-imbalance/600519.SH?minutes=60", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var resp struct {
		TSCode string `json:"ts_code"`
		Count  int    `json:"count"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.TSCode != "600519.SH" || resp.Count != 2 {
		t.Errorf("resp = %+v, want ts_code=600519.SH count=2", resp)
	}
}

// TestGetOrderBookImbalanceByCode_NoData: empty table
// → 404.
func TestGetOrderBookImbalanceByCode_NoData(t *testing.T) {
	r, _ := extraSignalsTestRouter(t)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/orderbook-imbalance/999999.SH", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (no signals)", w.Code)
	}
}

// TestGetOrderBookImbalanceByCode_BadMinutes: 400 on
// unparseable minutes param.
func TestGetOrderBookImbalanceByCode_BadMinutes(t *testing.T) {
	r, _ := extraSignalsTestRouter(t)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/orderbook-imbalance/600519.SH?minutes=abc", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

// TestGetSpreadSignalByCode_HappyPath: seed 1 spread
// row → 200.
func TestGetSpreadSignalByCode_HappyPath(t *testing.T) {
	r, db := extraSignalsTestRouter(t)
	now := time.Now()
	if err := db.Create(&model.SpreadSignal{
		TSCode:            "600519.SH",
		SignalTime:        now,
		Bid1:              decimal.NewFromFloat(100.0),
		Ask1:              decimal.NewFromFloat(102.0),
		CurrSpreadPct:     decimal.NewFromFloat(0.02),
		BaselineSpreadPct: decimal.NewFromFloat(0.001),
		Ratio:             decimal.NewFromFloat(20.0),
		SignalType:        model.SpreadSignalWidening,
		WindowMinutes:     5,
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/spread-signal/600519.SH?minutes=60", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var resp struct {
		TSCode string `json:"ts_code"`
		Count  int    `json:"count"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.TSCode != "600519.SH" || resp.Count != 1 {
		t.Errorf("resp = %+v, want ts_code=600519.SH count=1", resp)
	}
}

// TestGetSpreadSignalByCode_NoData: 404.
func TestGetSpreadSignalByCode_NoData(t *testing.T) {
	r, _ := extraSignalsTestRouter(t)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/spread-signal/999999.SH", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

// TestExtraSignals_NoUserID: 401 when the auth
// middleware shim isn't installed.
func TestExtraSignals_NoUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	db := extraSignalsHandlerTestDB(t)
	oldImb := global.AH_IMBALANCE_SVC
	oldSp := global.AH_SPREAD_SVC
	t.Cleanup(func() {
		global.AH_IMBALANCE_SVC = oldImb
		global.AH_SPREAD_SVC = oldSp
	})
	global.AH_IMBALANCE_SVC = service.NewOrderBookImbalanceService(db, zap.NewNop(), service.PankouSignalConfig{})
	global.AH_SPREAD_SVC = service.NewSpreadSignalService(db, zap.NewNop(), 0, service.PankouSignalConfig{})
	apiV1 := r.Group("/api/v1")
	// NB: no user_id middleware — handler should 401.
	apiV1.GET("/orderbook-imbalance/:tsCode", GetOrderBookImbalanceByCodeHandler)
	apiV1.GET("/spread-signal/:tsCode", GetSpreadSignalByCodeHandler)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/orderbook-imbalance/600519.SH", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}
