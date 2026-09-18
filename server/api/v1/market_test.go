package v1_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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
	"alphahunter/source"
)

// ---- mock Source ----

// mockSource is a deterministic stub that satisfies source.Source. Only
// the methods exercised by these handler tests are wired; the rest
// return ErrNotImplemented so the manager-level trySources returns the
// primary's error directly.
type mockSource struct {
	name string

	klineDailyFn func(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error)
	kline30MFn   func(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error)
	quoteFn      func(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error)
}

func (m *mockSource) Name() string { return m.name }
func (m *mockSource) HealthCheck(ctx context.Context) error {
	return nil
}
func (m *mockSource) FetchStockList(ctx context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchIndexList(ctx context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchIndustryList(ctx context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
	if m.klineDailyFn != nil {
		return m.klineDailyFn(ctx, tsCode, start, end)
	}
	return nil, source.ErrNoData
}
func (m *mockSource) FetchKline30M(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error) {
	if m.kline30MFn != nil {
		return m.kline30MFn(ctx, tsCode, tradeDate)
	}
	return nil, source.ErrNoData
}
func (m *mockSource) FetchQuoteRealtime(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
	if m.quoteFn != nil {
		return m.quoteFn(ctx, tsCodes)
	}
	return nil, source.ErrNoData
}
func (m *mockSource) FetchFinancialBalance(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchFinancialCashflow(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchFinancialIncome(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchFinancialIndicator(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchTopList(ctx context.Context, tradeDate time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchZtPool(ctx context.Context, tradeDate time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchDepth(ctx context.Context, tsCode string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchLargeOrder(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (m *mockSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

// ---- fixtures ----

// newTestDB opens an in-memory sqlite + migrates all 4 catalog tables.
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Stock{},
		&model.KlineDaily{},
		&model.IndexBasic{},
		&model.Industry{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// newRouter wires the 7 market endpoints onto a fresh gin engine with
// the test service injected into global.AH_MARKET_SVC. Returns a
// teardown closure that restores the previous global value (so tests
// don't leak state into one another).
func newRouter(t *testing.T, db *gorm.DB, mgr *source.Manager) (*gin.Engine, func()) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	svc := service.NewMarketService(db, mgr, zap.NewNop())
	prev := global.AH_MARKET_SVC
	global.AH_MARKET_SVC = svc

	// init logger so handler doesn't nil-deref on warn/error path
	if global.AH_LOG == nil {
		global.AH_LOG = zap.NewNop()
	}

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	apiV1.GET("/stocks", v1.ListStocksHandler)
	apiV1.GET("/stocks/quote", v1.GetQuotesBatchHandler)
	apiV1.GET("/stocks/:code", v1.GetStockHandler)
	apiV1.GET("/stocks/:code/kline", v1.GetKlineHandler)
	apiV1.GET("/stocks/:code/quote", v1.GetQuoteHandler)
	apiV1.GET("/indices", v1.ListIndicesHandler)
	apiV1.GET("/industries", v1.ListIndustriesHandler)

	return r, func() { global.AH_MARKET_SVC = prev }
}

// do is a tiny GET helper that returns status + decoded body.
func do(t *testing.T, r *gin.Engine, path string) (int, map[string]any) {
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

// nullDecimal / nullTime helpers (local copies — keep the api test
// independent of the service test file).
func nullDecimal(t *testing.T, s string) decimal.NullDecimal {
	t.Helper()
	d, err := decimal.NewFromString(s)
	if err != nil {
		t.Fatalf("bad decimal %q: %v", s, err)
	}
	return decimal.NewNullDecimal(d)
}

func nullTime(t *testing.T, s string) sql.NullTime {
	t.Helper()
	tt, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("bad time %q: %v", s, err)
	}
	return sql.NullTime{Time: tt, Valid: true}
}

// ---- /api/v1/stocks ----

func TestListStocks_Empty(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/stocks")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%v)", code, body)
	}
	items, ok := body["items"].([]any)
	if !ok {
		t.Fatalf("items not an array: %v", body["items"])
	}
	if len(items) != 0 {
		t.Errorf("expected empty items, got %d", len(items))
	}
	if total, _ := body["total"].(float64); int(total) != 0 {
		t.Errorf("expected total=0, got %v", body["total"])
	}
}

func TestListStocks_HappyWithFilter(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&model.Stock{
		TSCode: "600000.SH", Symbol: "600000", Name: "浦发银行",
		Market: "SH", IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := db.Create(&model.Stock{
		TSCode: "000001.SZ", Symbol: "000001", Name: "平安银行",
		Market: "SZ", IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/stocks?market=SH&limit=10")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%v)", code, body)
	}
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 SH stock, got %d", len(items))
	}
	first := items[0].(map[string]any)
	if first["ts_code"] != "600000.SH" {
		t.Errorf("expected 600000.SH, got %v", first["ts_code"])
	}
}

func TestListStocks_Keyword(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&model.Stock{
		TSCode: "600000.SH", Symbol: "600000", Name: "浦发银行",
		Market: "SH", IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := db.Create(&model.Stock{
		TSCode: "000001.SZ", Symbol: "000001", Name: "平安银行",
		Market: "SZ", IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/stocks?keyword=%E5%B9%B3%E5%AE%89")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%v)", code, body)
	}
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 keyword hit, got %d", len(items))
	}
	first := items[0].(map[string]any)
	if first["ts_code"] != "000001.SZ" {
		t.Errorf("expected 000001.SZ, got %v", first["ts_code"])
	}
}

func TestListStocks_BadMarket(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/stocks?market=HK")
	if code != http.StatusBadRequest {
		t.Errorf("expected 400 for bad market, got %d (body=%v)", code, body)
	}
	if _, ok := body["error"]; !ok {
		t.Errorf("expected error field, got %v", body)
	}
}

func TestListStocks_BadLimit(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, _ := do(t, r, "/api/v1/stocks?limit=abc")
	if code != http.StatusBadRequest {
		t.Errorf("expected 400 for non-int limit, got %d", code)
	}
}

// ---- /api/v1/stocks/:code ----

func TestGetStock_Happy(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&model.Stock{
		TSCode: "600000.SH", Symbol: "600000", Name: "浦发银行",
		Industry:     sql.NullString{String: "银行", Valid: true},
		IndustryCode: sql.NullString{String: "BK0438", Valid: true},
		Market:       "SH",
		ListDate:     nullTime(t, "1999-11-10"),
		IsActive:     1,
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/stocks/600000.SH")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%v)", code, body)
	}
	if body["ts_code"] != "600000.SH" {
		t.Errorf("expected ts_code=600000.SH, got %v", body["ts_code"])
	}
	if body["name"] != "浦发银行" {
		t.Errorf("expected name=浦发银行, got %v", body["name"])
	}
}

func TestGetStock_NotFound(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, _ := do(t, r, "/api/v1/stocks/999999.SH")
	if code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", code)
	}
}

func TestGetStock_BadTsCode(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	for _, code := range []string{"abc.SH", "600000", "600000.HK"} {
		path := "/api/v1/stocks/" + code
		got, _ := do(t, r, path)
		if got != http.StatusBadRequest {
			t.Errorf("expected 400 for %s, got %d", path, got)
		}
	}
}

// ---- /api/v1/stocks/:code/kline ----

func TestGetKline_Daily_HappyFromDB(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&model.KlineDaily{
		TSCode: "600000.SH", TradeDate: nullTime(t, "2024-01-02").Time,
		Close: nullDecimal(t, "10.00"),
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := db.Create(&model.KlineDaily{
		TSCode: "600000.SH", TradeDate: nullTime(t, "2024-01-03").Time,
		Close: nullDecimal(t, "10.50"),
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/stocks/600000.SH/kline?period=daily&start=2024-01-01&end=2024-12-31")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%v)", code, body)
	}
	if body["period"] != "daily" {
		t.Errorf("expected period=daily, got %v", body["period"])
	}
	if int(body["count"].(float64)) != 2 {
		t.Errorf("expected count=2, got %v", body["count"])
	}
	items, _ := body["items"].([]any)
	if len(items) != 2 {
		t.Errorf("expected 2 items, got %d", len(items))
	}
}

func TestGetKline_Daily_DBMissFallsThroughSource(t *testing.T) {
	db := newTestDB(t)
	mock := &mockSource{name: "m"}
	mock.klineDailyFn = func(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
		return []model.KlineDaily{
			{TSCode: "600000.SH", TradeDate: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), Close: nullDecimal(t, "10.00")},
		}, nil
	}
	mgr := source.NewManager(mock, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/stocks/600000.SH/kline")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%v)", code, body)
	}
	if int(body["count"].(float64)) != 1 {
		t.Errorf("expected count=1 (from upstream), got %v", body["count"])
	}

	// Verify write-back: subsequent request should NOT call upstream.
	upstreamCalls := 0
	mock.klineDailyFn = func(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
		upstreamCalls++
		return nil, nil
	}
	code, _ = do(t, r, "/api/v1/stocks/600000.SH/kline")
	if code != http.StatusOK {
		t.Errorf("expected 200 on second call, got %d", code)
	}
	if upstreamCalls != 0 {
		t.Errorf("upstream should not be called on second request (DB write-back), got %d calls", upstreamCalls)
	}
}

func TestGetKline_BadPeriod(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, _ := do(t, r, "/api/v1/stocks/600000.SH/kline?period=1m")
	if code != http.StatusBadRequest {
		t.Errorf("expected 400 for period=1m, got %d", code)
	}
}

func TestGetKline_BadDate(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, _ := do(t, r, "/api/v1/stocks/600000.SH/kline?start=not-a-date")
	if code != http.StatusBadRequest {
		t.Errorf("expected 400 for bad start date, got %d", code)
	}
}

func TestGetKline_SourceUnavailable502(t *testing.T) {
	db := newTestDB(t)
	mock := &mockSource{name: "m"}
	mock.klineDailyFn = func(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
		return nil, source.ErrSourceUnavailable
	}
	mgr := source.NewManager(mock, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, _ := do(t, r, "/api/v1/stocks/600000.SH/kline")
	if code != http.StatusBadGateway {
		t.Errorf("expected 502 on source unavailable, got %d", code)
	}
}

// ---- /api/v1/stocks/:code/quote ----

func TestGetQuote_Happy(t *testing.T) {
	db := newTestDB(t)
	mock := &mockSource{name: "m"}
	mock.quoteFn = func(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
		return []model.QuoteRealtime{{TSCode: "600000.SH", Price: nullDecimal(t, "10.50")}}, nil
	}
	mgr := source.NewManager(mock, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/stocks/600000.SH/quote")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%v)", code, body)
	}
	if body["ts_code"] != "600000.SH" {
		t.Errorf("expected ts_code=600000.SH, got %v", body["ts_code"])
	}
}

func TestGetQuote_NotFound(t *testing.T) {
	db := newTestDB(t)
	mock := &mockSource{name: "m"}
	mock.quoteFn = func(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
		return nil, source.ErrNoData
	}
	mgr := source.NewManager(mock, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, _ := do(t, r, "/api/v1/stocks/999999.SH/quote")
	if code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", code)
	}
}

func TestGetQuote_BadTsCode(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, _ := do(t, r, "/api/v1/stocks/bad/quote")
	if code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", code)
	}
}

// ---- /api/v1/stocks/quote (batch) ----

func TestGetQuotesBatch_Happy(t *testing.T) {
	db := newTestDB(t)
	mock := &mockSource{name: "m"}
	mock.quoteFn = func(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
		out := make([]model.QuoteRealtime, 0, len(tsCodes))
		for _, c := range tsCodes {
			out = append(out, model.QuoteRealtime{TSCode: c, Price: nullDecimal(t, "10.00")})
		}
		return out, nil
	}
	mgr := source.NewManager(mock, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/stocks/quote?codes=600000.SH,000001.SZ")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%v)", code, body)
	}
	if int(body["total"].(float64)) != 2 {
		t.Errorf("expected total=2, got %v", body["total"])
	}
}

func TestGetQuotesBatch_EmptyCodes(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, _ := do(t, r, "/api/v1/stocks/quote")
	if code != http.StatusBadRequest {
		t.Errorf("expected 400 for missing codes, got %d", code)
	}
}

func TestGetQuotesBatch_BadCode(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, _ := do(t, r, "/api/v1/stocks/quote?codes=bad")
	if code != http.StatusBadRequest {
		t.Errorf("expected 400 for bad code, got %d", code)
	}
}

func TestGetQuotesBatch_TooLong(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	// 2001-char codes param
	long := strings.Repeat("a", 2001)
	code, _ := do(t, r, "/api/v1/stocks/quote?codes="+long)
	if code != http.StatusBadRequest {
		t.Errorf("expected 400 for >2000 chars, got %d", code)
	}
}

// ---- /api/v1/indices ----

func TestListIndices_Happy(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&model.IndexBasic{TSCode: "000300.SH", Name: "沪深300", IsActive: 1}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/indices")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%v)", code, body)
	}
	if int(body["total"].(float64)) != 1 {
		t.Errorf("expected total=1, got %v", body["total"])
	}
}

func TestListIndices_Empty(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/indices")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d", code)
	}
	items, _ := body["items"].([]any)
	if len(items) != 0 {
		t.Errorf("expected empty items, got %d", len(items))
	}
}

// ---- /api/v1/industries ----

func TestListIndustries_Happy(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&model.Industry{Code: "BK0438", Name: "银行", Level: 1}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/industries")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body=%v)", code, body)
	}
	if int(body["total"].(float64)) != 1 {
		t.Errorf("expected total=1, got %v", body["total"])
	}
}

func TestListIndustries_Empty(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	code, body := do(t, r, "/api/v1/industries")
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d", code)
	}
	items, _ := body["items"].([]any)
	if len(items) != 0 {
		t.Errorf("expected empty items, got %d", len(items))
	}
}

// ---- 404 (unknown route) ----

func TestUnknownRoute_404(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(&mockSource{name: "m"}, nil, nil)
	r, teardown := newRouter(t, db, mgr)
	defer teardown()

	// gin returns plain text "404 page not found" for unmatched routes;
	// we only care about the status code.
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/no-such-endpoint", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 for unknown route, got %d", w.Code)
	}
}
