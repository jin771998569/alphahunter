package v1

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
	"gorm.io/gorm/logger"

	"alphahunter/global"
	"alphahunter/middleware"
	"alphahunter/model"
	"alphahunter/service"
)

// paperTradeHandlerTestDB mirrors paperTradeTestDB in
// service/ but auto-migrates the full set the handler
// touches (portfolio / position / transaction / quote /
// kline / ai_pick / user).
func paperTradeHandlerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:paper_trade_handler_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{}, &model.Portfolio{}, &model.Position{},
		&model.PositionTransaction{}, &model.QuoteRealtime{},
		&model.KlineDaily{}, &model.AIPick{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// paperTradeTestRouter builds a minimal gin engine with
// the /paper-trade/* routes wired and the global service
// pre-set. Returns (router, db) so tests can seed data.
func paperTradeTestRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	db := paperTradeHandlerTestDB(t)

	oldSvc := global.AH_PAPER_TRADE_SVC
	t.Cleanup(func() {
		global.AH_PAPER_TRADE_SVC = oldSvc
	})
	portSvc := service.NewPortfolioService(db)
	svc := service.NewPaperTradeService(db, portSvc, zap.NewNop())
	global.AH_PAPER_TRADE_SVC = svc
	h := NewPaperTradeHandler(svc)

	apiV1 := r.Group("/api/v1")
	// Inject user_id (the auth middleware would do this; in
	// tests we set it directly so the handler sees uid=1).
	apiV1.Use(func(c *gin.Context) {
		c.Set(middleware.CtxUserID, int64(1))
		c.Next()
	})
	apiV1.GET("/paper-trade/summary", h.GetPaperTradeSummary)
	apiV1.GET("/paper-trade/win-rate", h.GetPaperTradeWinRate)
	apiV1.GET("/paper-trade/equity-curve", h.GetPaperTradeEquityCurve)
	return r, db
}

// TestGetPaperTradeSummary_HappyPath: auto-seed a paper
// portfolio, hit the endpoint, expect 200 + initial cash.
func TestGetPaperTradeSummary_HappyPath(t *testing.T) {
	r, db := paperTradeTestRouter(t)
	if err := db.Create(&model.User{
		Username: "u", PasswordHash: "x", IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/paper-trade/summary", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var resp struct {
		InitialCash string `json:"initial_cash"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.InitialCash != "1000000" {
		t.Errorf("initial_cash = %q, want 1000000", resp.InitialCash)
	}
}

// TestGetPaperTradeWinRate_NoData: empty history → 404.
func TestGetPaperTradeWinRate_NoData(t *testing.T) {
	r, db := paperTradeTestRouter(t)
	if err := db.Create(&model.User{
		Username: "u", PasswordHash: "x", IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/paper-trade/win-rate?days=5", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (no auto-trades)", w.Code)
	}
}

// TestGetPaperTradeWinRate_OneBuyOneWin: 1 buy @ 50, +1d close 60 → 100% win.
func TestGetPaperTradeWinRate_OneBuyOneWin(t *testing.T) {
	r, db := paperTradeTestRouter(t)
	if err := db.Create(&model.User{
		Username: "u", PasswordHash: "x", IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	port, _ := service.NewPortfolioService(db).EnsurePaperPortfolio(context.Background(), 1)
	transDate := time.Now().Add(-24 * time.Hour)
	pickID := int64(1)
	if err := db.Create(&model.PositionTransaction{
		PortfolioID:  port.ID,
		TSCode:       "600519.SH",
		Action:       "buy",
		Shares:       100,
		Price:        decimal.NewFromInt(50),
		TransDate:    transDate,
		Source:       "auto_ai_pick",
		SourcePickID: &pickID,
	}).Error; err != nil {
		t.Fatalf("seed tx: %v", err)
	}
	if err := db.Create(&model.KlineDaily{
		TSCode:    "600519.SH",
		TradeDate: transDate.Add(24 * time.Hour),
		Close:     decimal.NewNullDecimal(decimal.NewFromInt(60)),
	}).Error; err != nil {
		t.Fatalf("seed kline: %v", err)
	}

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/paper-trade/win-rate?days=1", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var resp struct {
		TotalSignals int             `json:"total_signals"`
		Wins         int             `json:"wins"`
		WinRate      string          `json:"win_rate"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.TotalSignals != 1 || resp.Wins != 1 {
		t.Errorf("total=%d wins=%d, want 1/1", resp.TotalSignals, resp.Wins)
	}
	if resp.WinRate != "1" {
		t.Errorf("win_rate = %q, want 1", resp.WinRate)
	}
}

// TestGetPaperTradeWinRate_BadDays: 400 on unparseable days.
func TestGetPaperTradeWinRate_BadDays(t *testing.T) {
	r, db := paperTradeTestRouter(t)
	if err := db.Create(&model.User{
		Username: "u", PasswordHash: "x", IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/paper-trade/win-rate?days=abc", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (bad days)", w.Code)
	}
}

// TestGetPaperTradeEquityCurve_Empty: 200 + at least 1 point.
func TestGetPaperTradeEquityCurve_Empty(t *testing.T) {
	r, db := paperTradeTestRouter(t)
	if err := db.Create(&model.User{
		Username: "u", PasswordHash: "x", IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/paper-trade/equity-curve?days=10", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var resp struct {
		Days  int `json:"days"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Days != 10 {
		t.Errorf("days = %d, want 10", resp.Days)
	}
	if resp.Count == 0 {
		t.Error("count = 0, want at least 1")
	}
}

// TestGetPaperTradeSummary_NoUserID: middleware not
// injecting user_id → 401. (Tests the early-return path
// in the handler before the service is touched.)
func TestGetPaperTradeSummary_NoUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	db := paperTradeHandlerTestDB(t)
	portSvc := service.NewPortfolioService(db)
	svc := service.NewPaperTradeService(db, portSvc, zap.NewNop())
	global.AH_PAPER_TRADE_SVC = svc
	t.Cleanup(func() {
		global.AH_PAPER_TRADE_SVC = nil
	})
	h := NewPaperTradeHandler(svc)
	apiV1 := r.Group("/api/v1")
	// NB: NO user_id middleware — handler should 401.
	apiV1.GET("/paper-trade/summary", h.GetPaperTradeSummary)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/paper-trade/summary", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}
