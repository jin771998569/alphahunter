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
	"gorm.io/gorm/logger"

	"alphahunter/api/v1"
	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
)

// ---- chip test fixtures ----

// newChipTestDB opens an in-memory sqlite + migrates the two tables
// ChipService reads from and writes to (kline_daily, chip_distribution_results).
// Each test gets a fresh DSN so the suites are independent.
func newChipTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:chip_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.KlineDaily{},
		&model.ChipDistributionResult{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// seedChipKlines inserts `n` synthetic daily klines for tsCode. Same
// shape as the service-layer test helper but kept here so the api
// test file is self-contained — touching service internals would
// couple the two test files unnecessarily.
func seedChipKlines(t *testing.T, db *gorm.DB, tsCode string, start time.Time, n int, basePrice, step, turnoverPct float64) {
	t.Helper()
	for i := 0; i < n; i++ {
		p := basePrice + step*float64(i)
		bar := model.KlineDaily{
			TSCode:    tsCode,
			TradeDate: start.AddDate(0, 0, i),
			Open:      decimal.NullDecimal{Decimal: decimal.NewFromFloat(p - 0.1), Valid: true},
			High:      decimal.NullDecimal{Decimal: decimal.NewFromFloat(p + 0.2), Valid: true},
			Low:       decimal.NullDecimal{Decimal: decimal.NewFromFloat(p - 0.2), Valid: true},
			Close:     decimal.NullDecimal{Decimal: decimal.NewFromFloat(p), Valid: true},
			Vol:       decimal.NullDecimal{Decimal: decimal.NewFromFloat(1e5), Valid: true},
			Amount:    decimal.NullDecimal{Decimal: decimal.NewFromFloat(p * 1e5), Valid: true},
			TurnoverRate: decimal.NullDecimal{
				Decimal: decimal.NewFromFloat(turnoverPct),
				Valid:   true,
			},
		}
		if err := db.Create(&bar).Error; err != nil {
			t.Fatalf("seed kline %d: %v", i, err)
		}
	}
}

// newChipRouter wires the chip handler onto a fresh gin engine with
// the test service injected into global.AH_CHIP_SVC. Returns a
// teardown closure that restores the previous global value, so
// tests don't leak state into one another.
func newChipRouter(t *testing.T, db *gorm.DB) (*gin.Engine, func()) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	svc := service.NewChipService(db, zap.NewNop())
	prev := global.AH_CHIP_SVC
	global.AH_CHIP_SVC = svc
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/chip/:ts_code", v1.GetChipDistributionHandler)
	return r, func() { global.AH_CHIP_SVC = prev }
}

// doJSON issues a GET and decodes the body into a map. Returns
// status + body. Empty body maps to nil.
func doJSON(t *testing.T, r *gin.Engine, path string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	r.ServeHTTP(w, req)
	var body map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode body for %s: %v (raw=%q)", path, err, w.Body.String())
		}
	}
	return w.Code, body
}

// -----------------------------------------------------------------------------
// Cache miss / hit
// -----------------------------------------------------------------------------

func TestGetChip_CacheMiss_ComputesAndPersists(t *testing.T) {
	db := newChipTestDB(t)
	seedChipKlines(t, db, "600519.SH", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 60, 100, 0.5, 3.0)
	r, teardown := newChipRouter(t, db)
	defer teardown()

	code, body := doJSON(t, r, "/api/v1/chip/600519.SH")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%v", code, body)
	}
	if body["ts_code"] != "600519.SH" {
		t.Errorf("ts_code = %v, want 600519.SH", body["ts_code"])
	}
	if body["cached"] != false {
		t.Errorf("cached = %v, want false (cache miss)", body["cached"])
	}
	if body["as_of"] != "2026-03-01" {
		t.Errorf("as_of = %v, want 2026-03-01 (60 bars from 2026-01-01)", body["as_of"])
	}
	if int(body["days"].(float64)) != 120 {
		t.Errorf("days = %v, want 120 (default)", body["days"])
	}
	if int(body["bins_count"].(float64)) != 80 {
		t.Errorf("bins_count = %v, want 80 (default)", body["bins_count"])
	}
	// Bins should be present and match bins_count.
	bins, _ := body["bins"].([]any)
	if len(bins) != 80 {
		t.Errorf("len(bins) = %d, want 80", len(bins))
	}
	// And the headline metric (current_price) should be populated.
	if _, ok := body["current_price"]; !ok {
		t.Error("current_price missing from response")
	}

	// Side-effect: row should be persisted.
	var count int64
	if err := db.Model(&model.ChipDistributionResult{}).Count(&count).Error; err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if count != 1 {
		t.Errorf("rows in chip_distribution_results = %d, want 1 (computed on miss should persist)", count)
	}
}

func TestGetChip_CacheHit_SkipsRecompute(t *testing.T) {
	db := newChipTestDB(t)
	seedChipKlines(t, db, "000001.SZ", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 30, 10, 0.1, 2.0)
	r, teardown := newChipRouter(t, db)
	defer teardown()

	// First call → miss → computes + persists.
	if code, _ := doJSON(t, r, "/api/v1/chip/000001.SZ"); code != http.StatusOK {
		t.Fatalf("first call status = %d, want 200", code)
	}
	// Second call → hit.
	code, body := doJSON(t, r, "/api/v1/chip/000001.SZ")
	if code != http.StatusOK {
		t.Fatalf("second call status = %d, want 200", code)
	}
	if body["cached"] != true {
		t.Errorf("cached = %v, want true (cache hit)", body["cached"])
	}
	// Still exactly one row — the second call did not write a duplicate.
	var count int64
	db.Model(&model.ChipDistributionResult{}).Count(&count)
	if count != 1 {
		t.Errorf("rows = %d, want 1 (no duplicate on cache hit)", count)
	}
}

// -----------------------------------------------------------------------------
// Error mapping
// -----------------------------------------------------------------------------

func TestGetChip_NoKlineDataReturns404(t *testing.T) {
	db := newChipTestDB(t) // empty kline_daily
	r, teardown := newChipRouter(t, db)
	defer teardown()

	code, body := doJSON(t, r, "/api/v1/chip/999999.SH")
	if code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%v", code, body)
	}
}

func TestGetChip_BadDaysParamReturns400(t *testing.T) {
	db := newChipTestDB(t)
	seedChipKlines(t, db, "300750.SZ", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 30, 50, 0.5, 2.0)
	r, teardown := newChipRouter(t, db)
	defer teardown()

	code, _ := doJSON(t, r, "/api/v1/chip/300750.SZ?days=abc")
	if code != http.StatusBadRequest {
		t.Errorf("days=abc status = %d, want 400", code)
	}
}

func TestGetChip_BadBinsParamReturns400(t *testing.T) {
	db := newChipTestDB(t)
	seedChipKlines(t, db, "300750.SZ", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 30, 50, 0.5, 2.0)
	r, teardown := newChipRouter(t, db)
	defer teardown()

	code, _ := doJSON(t, r, "/api/v1/chip/300750.SZ?bins=xx")
	if code != http.StatusBadRequest {
		t.Errorf("bins=xx status = %d, want 400", code)
	}
}

func TestGetChip_ClampExcessiveDays(t *testing.T) {
	db := newChipTestDB(t)
	seedChipKlines(t, db, "688981.SH", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 200, 1, 0.01, 1.0)
	r, teardown := newChipRouter(t, db)
	defer teardown()

	// days=9999 should clamp to 500.
	code, body := doJSON(t, r, "/api/v1/chip/688981.SH?days=9999")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (clamp shouldn't fail); body=%v", code, body)
	}
	if int(body["days"].(float64)) != 500 {
		t.Errorf("days = %v, want 500 (clamped)", body["days"])
	}
}

func TestGetChip_ClampExcessiveBins(t *testing.T) {
	db := newChipTestDB(t)
	seedChipKlines(t, db, "688981.SH", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 200, 1, 0.01, 1.0)
	r, teardown := newChipRouter(t, db)
	defer teardown()

	// bins=9999 should clamp to 300.
	code, body := doJSON(t, r, "/api/v1/chip/688981.SH?bins=9999")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (clamp shouldn't fail); body=%v", code, body)
	}
	if int(body["bins_count"].(float64)) != 300 {
		t.Errorf("bins_count = %v, want 300 (clamped)", body["bins_count"])
	}
}

func TestGetChip_ServiceNotInitializedReturns503(t *testing.T) {
	db := newChipTestDB(t)
	seedChipKlines(t, db, "300750.SZ", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 30, 50, 0.5, 2.0)

	// Wire up a router with a nil chip svc.
	gin.SetMode(gin.TestMode)
	prev := global.AH_CHIP_SVC
	global.AH_CHIP_SVC = nil
	defer func() { global.AH_CHIP_SVC = prev }()
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}
	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/chip/:ts_code", v1.GetChipDistributionHandler)

	code, _ := doJSON(t, r, "/api/v1/chip/300750.SZ")
	if code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 when svc nil", code)
	}
}

// -----------------------------------------------------------------------------
// Response shape
// -----------------------------------------------------------------------------

func TestGetChip_BinsArrayMatchesBinsCount(t *testing.T) {
	db := newChipTestDB(t)
	seedChipKlines(t, db, "300750.SZ", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 60, 50, 0.5, 2.0)
	r, teardown := newChipRouter(t, db)
	defer teardown()

	_, body := doJSON(t, r, "/api/v1/chip/300750.SZ?bins=40")
	bins, _ := body["bins"].([]any)
	count, _ := body["bins_count"].(float64)
	if len(bins) != int(count) {
		t.Errorf("len(bins) = %d, bins_count = %v (should match)", len(bins), count)
	}
	// Each bin should have price + ratio.
	if len(bins) > 0 {
		first, _ := bins[0].(map[string]any)
		if _, ok := first["price"]; !ok {
			t.Error("first bin missing 'price'")
		}
		if _, ok := first["ratio"]; !ok {
			t.Error("first bin missing 'ratio'")
		}
	}
}

func TestGetChip_NormalizesLowercaseCode(t *testing.T) {
	db := newChipTestDB(t)
	seedChipKlines(t, db, "ABCDEF.SH", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 30, 10, 0.1, 5.0)
	r, teardown := newChipRouter(t, db)
	defer teardown()

	// Lower-case URL path should still resolve to the same row.
	_, body := doJSON(t, r, "/api/v1/chip/abcdef.sh")
	if body["ts_code"] != "ABCDEF.SH" {
		t.Errorf("ts_code = %v, want ABCDEF.SH (uppercased)", body["ts_code"])
	}
}

// Keep a reference to context to avoid "imported and not used" noise
// if a future test pulls ctx in but doesn't end up needing it.
var _ = context.Background
