package service_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source"
)

// mockSource is a deterministic in-memory implementation of source.Source.
//
// Only the methods exercised by service tests are wired; the rest return
// ErrNotImplemented so the service-layer tests stay focused.
type mockSource struct {
	name string

	// counters — atomic for concurrent-safe assertions
	klineDailyCalls atomic.Int64
	kline30MCalls   atomic.Int64
	quoteCalls      atomic.Int64

	// stubs (set in tests; nil = returns ErrNoData)
	klineDailyFn func(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error)
	kline30MFn   func(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error)
	quoteFn      func(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error)
}

func newMockSource(name string) *mockSource { return &mockSource{name: name} }

func (m *mockSource) Name() string { return m.name }

func (m *mockSource) HealthCheck(ctx context.Context) error { return nil }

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
	m.klineDailyCalls.Add(1)
	if m.klineDailyFn != nil {
		return m.klineDailyFn(ctx, tsCode, start, end)
	}
	return nil, source.Wrap("mock:no-fn", source.ErrNoData)
}

func (m *mockSource) FetchKline30M(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error) {
	m.kline30MCalls.Add(1)
	if m.kline30MFn != nil {
		return m.kline30MFn(ctx, tsCode, tradeDate)
	}
	return nil, source.Wrap("mock:no-fn", source.ErrNoData)
}

func (m *mockSource) FetchQuoteRealtime(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
	m.quoteCalls.Add(1)
	if m.quoteFn != nil {
		return m.quoteFn(ctx, tsCodes)
	}
	return nil, source.Wrap("mock:no-fn", source.ErrNoData)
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

// ---- DB fixture ----

// newTestDB opens an in-memory SQLite, migrates the catalog tables, and
// optionally seeds them. Each test gets a fresh DB (cleanest isolation).
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// AutoMigrate every model the service reads from DB.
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

// seedStocks inserts a fixed catalog for filter tests.
func seedStocks(t *testing.T, db *gorm.DB, rows ...model.Stock) {
	t.Helper()
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatalf("seed stock %s: %v", rows[i].TSCode, err)
		}
	}
}

func mustNullDecimal(s string) decimal.NullDecimal {
	d, err := decimal.NewFromString(s)
	if err != nil {
		panic(fmt.Sprintf("bad decimal %q: %v", s, err))
	}
	return decimal.NewNullDecimal(d)
}

func mustNullTime(s string) sql.NullTime {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(fmt.Sprintf("bad time %q: %v", s, err))
	}
	return sql.NullTime{Time: t, Valid: true}
}

// ---- fixtures ----

func newSvc(t *testing.T, db *gorm.DB, mgr *source.Manager) *service.MarketService {
	t.Helper()
	svc, err := safeNewMarketService(db, mgr)
	if err != nil {
		t.Fatalf("new svc: %v", err)
	}
	return svc
}

// safeNewMarketService wraps the panic-throwing constructor so tests
// can use t.Fatal instead of recover.
func safeNewMarketService(db *gorm.DB, mgr *source.Manager) (svc *service.MarketService, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in NewMarketService: %v", r)
		}
	}()
	return service.NewMarketService(db, mgr, nil), nil
}

// ---- ListStocks ----

func TestListStocks_EmptyDB(t *testing.T) {
	db := newTestDB(t)
	mock := newMockSource("mock")
	mgr := source.NewManager(mock, nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.ListStocks(context.Background(), service.ListStocksFilter{})
	if err != nil {
		t.Fatalf("ListStocks: %v", err)
	}
	if got.Total != 0 || len(got.Items) != 0 {
		t.Errorf("expected empty, got total=%d items=%d", got.Total, len(got.Items))
	}
}

func TestListStocks_FilterMarket(t *testing.T) {
	db := newTestDB(t)
	seedStocks(t, db,
		model.Stock{TSCode: "600000.SH", Symbol: "600000", Name: "浦发银行", Market: "SH", IsActive: 1},
		model.Stock{TSCode: "000001.SZ", Symbol: "000001", Name: "平安银行", Market: "SZ", IsActive: 1},
		model.Stock{TSCode: "830799.BJ", Symbol: "830799", Name: "某北交所", Market: "BJ", IsActive: 1},
		model.Stock{TSCode: "000002.SZ", Symbol: "000002", Name: "万科A", Market: "SZ", IsActive: 0},
	)
	mock := newMockSource("mock")
	mgr := source.NewManager(mock, nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.ListStocks(context.Background(), service.ListStocksFilter{Market: "SZ"})
	if err != nil {
		t.Fatalf("ListStocks(SZ): %v", err)
	}
	if got.Total != 2 || len(got.Items) != 2 {
		t.Errorf("expected total=2 items=2, got total=%d items=%d", got.Total, len(got.Items))
	}
	for _, it := range got.Items {
		if it.Market != "SZ" {
			t.Errorf("non-SZ row leaked: %+v", it)
		}
	}

	got, err = svc.ListStocks(context.Background(), service.ListStocksFilter{Market: "SH"})
	if err != nil {
		t.Fatalf("ListStocks(SH): %v", err)
	}
	if got.Total != 1 || got.Items[0].TSCode != "600000.SH" {
		t.Errorf("expected 1 SH row, got total=%d first=%v", got.Total, got.Items[0].TSCode)
	}
}

func TestListStocks_FilterIsActive(t *testing.T) {
	db := newTestDB(t)
	seedStocks(t, db, model.Stock{TSCode: "600000.SH", Symbol: "600000", Name: "浦发银行", Market: "SH", IsActive: 1})
	// GORM treats zero-value int as "use DB default", so we can't pass
	// IsActive: 0 via Create + Save. Use UpdateColumn to force 0.
	if err := db.Create(&model.Stock{
		TSCode: "000002.SZ", Symbol: "000002", Name: "万科A", Market: "SZ",
	}).Error; err != nil {
		t.Fatalf("seed 000002.SZ: %v", err)
	}
	if err := db.Model(&model.Stock{}).
		Where("ts_code = ?", "000002.SZ").
		Update("is_active", 0).Error; err != nil {
		t.Fatalf("force is_active=0: %v", err)
	}

	active := 1
	mock := newMockSource("mock")
	mgr := source.NewManager(mock, nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.ListStocks(context.Background(), service.ListStocksFilter{IsActive: &active})
	if err != nil {
		t.Fatalf("ListStocks(is_active=1): %v", err)
	}
	if got.Total != 1 || got.Items[0].TSCode != "600000.SH" {
		t.Errorf("expected 1 active row, got total=%d first=%v", got.Total, got.Items[0].TSCode)
	}

	// And the inactive filter returns the one we explicitly deactivated.
	inactive := 0
	got, err = svc.ListStocks(context.Background(), service.ListStocksFilter{IsActive: &inactive})
	if err != nil {
		t.Fatalf("ListStocks(is_active=0): %v", err)
	}
	if got.Total != 1 || got.Items[0].TSCode != "000002.SZ" {
		t.Errorf("expected 1 inactive row 000002.SZ, got total=%d first=%v", got.Total, got.Items[0].TSCode)
	}
}

func TestListStocks_KeywordSearch(t *testing.T) {
	db := newTestDB(t)
	seedStocks(t, db,
		model.Stock{TSCode: "600000.SH", Symbol: "600000", Name: "浦发银行", Market: "SH", IsActive: 1},
		model.Stock{TSCode: "000001.SZ", Symbol: "000001", Name: "平安银行", Market: "SZ", IsActive: 1},
		model.Stock{TSCode: "300750.SZ", Symbol: "300750", Name: "宁德时代", Market: "SZ", IsActive: 1},
	)
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	cases := []struct {
		name  string
		kw    string
		want  string
		wantN int
	}{
		{"by ts_code prefix", "600000", "600000.SH", 1},
		{"by symbol suffix", "300750", "300750.SZ", 1},
		{"by chinese name", "平安", "000001.SZ", 1},
		{"by market suffix", ".SZ", "", 2},
		{"no hit", "999999", "", 0},
	}
	for _, tc := range cases {
		got, err := svc.ListStocks(context.Background(), service.ListStocksFilter{Keyword: tc.kw})
		if err != nil {
			t.Fatalf("ListStocks(keyword=%s): %v", tc.kw, err)
		}
		if got.Total != tc.wantN {
			t.Errorf("%s: expected total=%d, got %d", tc.name, tc.wantN, got.Total)
		}
		if tc.want != "" && got.Items[0].TSCode != tc.want {
			t.Errorf("%s: expected first=%s, got %s", tc.name, tc.want, got.Items[0].TSCode)
		}
	}

	// blank keyword behaves as no filter
	got, err := svc.ListStocks(context.Background(), service.ListStocksFilter{Keyword: "  "})
	if err != nil {
		t.Fatalf("ListStocks(blank keyword): %v", err)
	}
	if got.Total != 3 {
		t.Errorf("blank keyword: expected total=3, got %d", got.Total)
	}
}

func TestListStocks_BadMarket(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	_, err := svc.ListStocks(context.Background(), service.ListStocksFilter{Market: "HK"})
	if !errors.Is(err, service.ErrBadRequest) {
		t.Errorf("expected ErrBadRequest for HK, got %v", err)
	}
}

func TestListStocks_Pagination(t *testing.T) {
	db := newTestDB(t)
	for i := 0; i < 10; i++ {
		seedStocks(t, db, model.Stock{
			TSCode:   fmt.Sprintf("600%03d.SH", i),
			Symbol:   fmt.Sprintf("600%03d", i),
			Name:     fmt.Sprintf("stock-%d", i),
			Market:   "SH",
			IsActive: 1,
		})
	}
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.ListStocks(context.Background(), service.ListStocksFilter{Limit: 3, Offset: 0})
	if err != nil {
		t.Fatalf("ListStocks p0: %v", err)
	}
	if got.Total != 10 || len(got.Items) != 3 {
		t.Errorf("p0: expected total=10 items=3, got total=%d items=%d", got.Total, len(got.Items))
	}
	if got.Items[0].TSCode != "600000.SH" {
		t.Errorf("p0: expected first=600000.SH, got %s", got.Items[0].TSCode)
	}

	got, err = svc.ListStocks(context.Background(), service.ListStocksFilter{Limit: 3, Offset: 9})
	if err != nil {
		t.Fatalf("ListStocks p9: %v", err)
	}
	if len(got.Items) != 1 {
		t.Errorf("p9: expected 1 item, got %d", len(got.Items))
	}
}

// ---- GetStock ----

func TestGetStock_OK(t *testing.T) {
	db := newTestDB(t)
	seedStocks(t, db, model.Stock{
		TSCode: "600000.SH", Symbol: "600000", Name: "浦发银行",
		Industry:     sql.NullString{String: "银行", Valid: true},
		IndustryCode: sql.NullString{String: "BK0438", Valid: true},
		Market:       "SH", ListDate: mustNullTime("1999-11-10"), IsActive: 1,
	})
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.GetStock(context.Background(), "600000.SH")
	if err != nil {
		t.Fatalf("GetStock: %v", err)
	}
	if got.Name != "浦发银行" {
		t.Errorf("expected name=浦发银行, got %q", got.Name)
	}
	if got.IndustryCode == nil || *got.IndustryCode != "BK0438" {
		t.Errorf("expected industry_code=BK0438, got %v", got.IndustryCode)
	}
	if got.ListDate == nil || !got.ListDate.Equal(mustNullTime("1999-11-10").Time) {
		t.Errorf("expected list_date=1999-11-10, got %v", got.ListDate)
	}
}

func TestGetStock_NotFound(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	_, err := svc.GetStock(context.Background(), "999999.SH")
	if !errors.Is(err, service.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestGetStock_BadTsCode(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	for _, bad := range []string{"", "600000", "600000.HK", "abc.SH", ".SH"} {
		_, err := svc.GetStock(context.Background(), bad)
		if !errors.Is(err, service.ErrBadRequest) {
			t.Errorf("expected ErrBadRequest for %q, got %v", bad, err)
		}
	}
}

// ---- GetKline ----

func TestGetKline_Daily_DBMiss_FallsThroughSourceAndWritesBack(t *testing.T) {
	db := newTestDB(t)
	mock := newMockSource("mock")
	wantRows := []model.KlineDaily{
		{TSCode: "600000.SH", TradeDate: mustNullTime("2024-01-02").Time, Close: mustNullDecimal("10.00")},
		{TSCode: "600000.SH", TradeDate: mustNullTime("2024-01-03").Time, Close: mustNullDecimal("10.50")},
	}
	mock.klineDailyFn = func(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
		return wantRows, nil
	}
	mgr := source.NewManager(mock, nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.GetKline(context.Background(), "600000.SH", "daily", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("GetKline: %v", err)
	}
	if len(got) != 2 || got[0].TSCode != "600000.SH" || !got[0].Close.Valid {
		t.Errorf("unexpected bars: %+v", got)
	}
	if mock.klineDailyCalls.Load() != 1 {
		t.Errorf("expected 1 upstream call, got %d", mock.klineDailyCalls.Load())
	}

	// Verify write-back: subsequent DB read should hit DB (no upstream).
	mock.klineDailyFn = func(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
		t.Fatalf("upstream should NOT be called on second request (DB should serve)")
		return nil, nil
	}
	got2, err := svc.GetKline(context.Background(), "600000.SH", "daily", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("GetKline (second): %v", err)
	}
	if len(got2) != 2 {
		t.Errorf("expected 2 bars from DB, got %d", len(got2))
	}
}

func TestGetKline_Daily_DBHit_NoUpstream(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&model.KlineDaily{
		TSCode: "600000.SH", TradeDate: mustNullTime("2024-01-02").Time, Close: mustNullDecimal("10.00"),
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	mock := newMockSource("mock")
	mgr := source.NewManager(mock, nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.GetKline(context.Background(), "600000.SH", "daily", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("GetKline: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("expected 1 bar, got %d", len(got))
	}
	if mock.klineDailyCalls.Load() != 0 {
		t.Errorf("upstream should NOT be called when DB has rows, got %d", mock.klineDailyCalls.Load())
	}
}

func TestGetKline_Daily_DBMiss_SourceNoData_Returns404(t *testing.T) {
	db := newTestDB(t)
	mock := newMockSource("mock")
	mock.klineDailyFn = func(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
		return nil, source.ErrNoData
	}
	mgr := source.NewManager(mock, nil, nil)
	svc := newSvc(t, db, mgr)

	_, err := svc.GetKline(context.Background(), "600000.SH", "daily", time.Time{}, time.Time{})
	if !errors.Is(err, service.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestGetKline_30M_AlwaysSource(t *testing.T) {
	db := newTestDB(t)
	mock := newMockSource("mock")
	mock.kline30MFn = func(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error) {
		return []model.Kline30M{
			{TSCode: "600000.SH", TradeTime: time.Date(2024, 1, 2, 9, 30, 0, 0, time.UTC), Close: mustNullDecimal("10.00")},
			{TSCode: "600000.SH", TradeTime: time.Date(2024, 1, 2, 10, 0, 0, 0, time.UTC), Close: mustNullDecimal("10.20")},
		}, nil
	}
	mgr := source.NewManager(mock, nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.GetKline(context.Background(), "600000.SH", "30m", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("GetKline 30m: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("expected 2 bars, got %d", len(got))
	}
	if mock.kline30MCalls.Load() != 1 {
		t.Errorf("expected 1 upstream call, got %d", mock.kline30MCalls.Load())
	}
}

func TestGetKline_BadPeriod(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	_, err := svc.GetKline(context.Background(), "600000.SH", "1m", time.Time{}, time.Time{})
	if !errors.Is(err, service.ErrBadRequest) {
		t.Errorf("expected ErrBadRequest for period=1m, got %v", err)
	}
}

// ---- GetQuote ----

func TestGetQuote_OK(t *testing.T) {
	db := newTestDB(t)
	mock := newMockSource("mock")
	mock.quoteFn = func(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
		return []model.QuoteRealtime{
			{TSCode: "600000.SH", Price: mustNullDecimal("10.50")},
		}, nil
	}
	mgr := source.NewManager(mock, nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.GetQuote(context.Background(), "600000.SH")
	if err != nil {
		t.Fatalf("GetQuote: %v", err)
	}
	if got.TSCode != "600000.SH" || !got.Price.Valid {
		t.Errorf("unexpected quote: %+v", got)
	}
}

func TestGetQuote_NoData_NotFound(t *testing.T) {
	db := newTestDB(t)
	mock := newMockSource("mock")
	mock.quoteFn = func(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
		return nil, source.ErrNoData
	}
	mgr := source.NewManager(mock, nil, nil)
	svc := newSvc(t, db, mgr)

	_, err := svc.GetQuote(context.Background(), "600000.SH")
	if !errors.Is(err, service.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestGetQuotesBatch_OK(t *testing.T) {
	db := newTestDB(t)
	mock := newMockSource("mock")
	mock.quoteFn = func(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
		out := make([]model.QuoteRealtime, 0, len(tsCodes))
		for _, c := range tsCodes {
			out = append(out, model.QuoteRealtime{TSCode: c, Price: mustNullDecimal("10.00")})
		}
		return out, nil
	}
	mgr := source.NewManager(mock, nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.GetQuotesBatch(context.Background(), []string{"600000.SH", "000001.SZ"})
	if err != nil {
		t.Fatalf("GetQuotesBatch: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("expected 2 quotes, got %d", len(got))
	}
}

func TestGetQuotesBatch_Empty(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	_, err := svc.GetQuotesBatch(context.Background(), nil)
	if !errors.Is(err, service.ErrBadRequest) {
		t.Errorf("expected ErrBadRequest for empty batch, got %v", err)
	}
}

func TestGetQuotesBatch_BadCode(t *testing.T) {
	db := newTestDB(t)
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	_, err := svc.GetQuotesBatch(context.Background(), []string{"600000.SH", "bad"})
	if !errors.Is(err, service.ErrBadRequest) {
		t.Errorf("expected ErrBadRequest for bad code, got %v", err)
	}
}

// ---- ListIndexes ----

func TestListIndexes_OK(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&model.IndexBasic{TSCode: "000300.SH", Name: "沪深300", IsActive: 1}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := db.Create(&model.IndexBasic{TSCode: "399006.SZ", Name: "创业板指", IsActive: 1}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.ListIndexes(context.Background())
	if err != nil {
		t.Fatalf("ListIndexes: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("expected 2 indices, got %d", len(got))
	}
}

// ---- ListIndustries ----

func TestListIndustries_OK(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&model.Industry{Code: "BK0438", Name: "银行", Level: 1}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := db.Create(&model.Industry{Code: "BK0475", Name: "证券", Level: 1}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	mgr := source.NewManager(newMockSource("mock"), nil, nil)
	svc := newSvc(t, db, mgr)

	got, err := svc.ListIndustries(context.Background())
	if err != nil {
		t.Fatalf("ListIndustries: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("expected 2 industries, got %d", len(got))
	}
}

// ---- NewMarketService nil-panic safety ----

func TestNewMarketService_PanicsOnNilDeps(t *testing.T) {
	cases := []struct {
		name string
		db   *gorm.DB
		mgr  *source.Manager
	}{
		{"nil db", nil, source.NewManager(newMockSource("m"), nil, nil)},
		{"nil mgr", newTestDBHelper(), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("expected panic for %s", tc.name)
				}
			}()
			_ = service.NewMarketService(tc.db, tc.mgr, nil)
		})
	}
}

// newTestDBHelper returns a fresh sqlite (used only to pass a non-nil
// value into the panic test).
func newTestDBHelper() *gorm.DB {
	db, _ := gorm.Open(sqlite.Open("file:helper?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	_ = db.AutoMigrate(&model.Stock{})
	return db
}

// G25.3: 预测框裸 6 位代码归一化。
func TestNormalizeTsCodeInput(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"688432", "688432.SH"},      // 科创板
		{"000001", "000001.SZ"},      // 深主板
		{"300750", "300750.SZ"},      // 创业板
		{"430047", "430047.BJ"},      // 北交所
		{"920071", "920071.BJ"},      // 北交所新号段（先于 9→SH）
		{"600519.SH", "600519.SH"},   // 已带后缀 → 原样
		{" 600519.sh ", "600519.SH"}, // trim + 大写
		{"abc", "ABC"},               // 无法识别 → 原样（validate 兜底拒绝）
		{"", ""},
	}
	for _, c := range cases {
		if got := service.NormalizeTsCodeInput(c.in); got != c.want {
			t.Errorf("NormalizeTsCodeInput(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
