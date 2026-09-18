package v1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/facts"
	"alphahunter/model"
	"alphahunter/service"
)

func newMarketFactsHandler(t *testing.T) *MarketFactsHandler {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:market_facts_api_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.MarketFact{}, &model.MarketFactSource{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	svc := service.NewMarketFactsService(db, config.Facts{Enabled: true, MaxQueryResults: 100}, zap.NewNop())
	if _, err := svc.Upsert(context.Background(), facts.Fact{
		Domain: facts.DomainMarket, SubjectType: facts.SubjectStock, SubjectID: "600519.SH", Metric: "close",
		Value: "123.45", ObservedAt: time.Date(2026, 9, 18, 9, 30, 0, 0, time.UTC),
		Source: facts.SourceQuote, SourceRecordID: "quote-1", Freshness: facts.FreshnessRealtime,
	}); err != nil {
		t.Fatalf("seed fact: %v", err)
	}
	return NewMarketFactsHandler(svc)
}

func TestMarketFactsHandler_LatestReturnsFact(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := newMarketFactsHandler(t)
	r.GET("/facts/latest", h.GetLatest)
	req := httptest.NewRequest(http.MethodGet, "/facts/latest?subject_type=stock&subject_id=600519.SH&metric=close", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); !containsAll(got, `"subject_id":"600519.SH"`, `"metric":"close"`, `"source":"quote"`) {
		t.Fatalf("response missing fact fields: %s", got)
	}
}

func TestMarketFactsHandler_RejectsMalformedAsOfAndMissingSubject(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := newMarketFactsHandler(t)
	for _, path := range []string{
		"/facts/latest?subject_id=600519.SH&metric=close&as_of=not-a-time",
		"/facts/latest?metric=close",
	} {
		r := gin.New()
		r.GET("/facts/latest", h.GetLatest)
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("path %s status = %d, body = %s", path, rec.Code, rec.Body.String())
		}
	}
}

func containsAll(value string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(value, part) {
			return false
		}
	}
	return true
}
