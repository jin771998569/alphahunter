package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/jobs"
	"alphahunter/model"
	"alphahunter/source"
)

// ---- shared mock + helpers ----

// klineMockSource implements source.Source with only FetchKlineDaily
// meaningful. All other methods return source.ErrNotImplemented so
// they fail loudly if a job accidentally calls them.
type klineMockSource struct {
	fetchKline func(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error)
}

func (m *klineMockSource) Name() string { return "kline-mock" }
func (m *klineMockSource) HealthCheck(_ context.Context) error {
	return nil
}
func (m *klineMockSource) FetchStockList(_ context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchIndexList(_ context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchIndustryList(_ context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchKlineDaily(
	ctx context.Context, tsCode string, start, end time.Time,
) ([]model.KlineDaily, error) {
	if m.fetchKline == nil {
		return nil, source.ErrNoData
	}
	return m.fetchKline(ctx, tsCode, start, end)
}
func (m *klineMockSource) FetchKline30M(_ context.Context, _ string, _ time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchQuoteRealtime(_ context.Context, _ []string) ([]model.QuoteRealtime, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchFinancialBalance(_ context.Context, _ string, _ time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchFinancialCashflow(_ context.Context, _ string, _ time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchFinancialIncome(_ context.Context, _ string, _ time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchFinancialIndicator(_ context.Context, _ string, _ time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}

// dec is a tiny shorthand for decimal.RequireFromString in tests.
func dec(s string) decimal.NullDecimal {
	d, err := decimal.NewFromString(s)
	if err != nil {
		panic("bad decimal literal in test: " + s)
	}
	return decimal.NullDecimal{Decimal: d, Valid: true}
}

// codeOnly returns the symbol portion of a ts_code ("000001.SZ" → "000001").
func codeOnly(tsCode string) string {
	for i := 0; i < len(tsCode); i++ {
		if tsCode[i] == '.' {
			return tsCode[:i]
		}
	}
	return tsCode
}

// codeMarket returns the market suffix ("000001.SZ" → "SZ").
func codeMarket(tsCode string) string {
	for i := 0; i < len(tsCode); i++ {
		if tsCode[i] == '.' {
			return tsCode[i+1:]
		}
	}
	return ""
}

// seedStockCatalog inserts stocks with is_active=1 (using default +
// zero-value safe path per docs/GOTCHAS.md).
func seedStockCatalog(t *testing.T, db *gorm.DB, codes []string) {
	t.Helper()
	for _, c := range codes {
		if err := db.Create(&model.Stock{
			TSCode: c, Symbol: codeOnly(c), Name: codeOnly(c), Market: codeMarket(c),
		}).Error; err != nil {
			t.Fatalf("seed stock %s: %v", c, err)
		}
	}
}

// ---- kline_sync tests ----

func TestKlineSync_UpsertsAndCounts(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	codes := []string{"000001.SZ", "600000.SH", "600519.SH"}
	seedStockCatalog(t, db, codes)

	mock := &klineMockSource{
		fetchKline: func(_ context.Context, tsCode string, _, _ time.Time) ([]model.KlineDaily, error) {
			base := time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC)
			out := make([]model.KlineDaily, 0, 3)
			for i := 0; i < 3; i++ {
				d := base.AddDate(0, 0, i)
				out = append(out, model.KlineDaily{
					TSCode:    tsCode,
					TradeDate: d,
					Open:      dec("10.0000"),
					High:      dec("11.0000"),
					Low:       dec("9.5000"),
					Close:     dec("10.5000"),
					Vol:       dec("1000.0000"),
					Amount:    dec("10000000.0000"),
				})
			}
			return out, nil
		},
	}

	records, err := jobs.KlineSync(mock, db, log)()
	if err != nil {
		t.Fatalf("kline_sync: %v", err)
	}
	if records != 9 {
		t.Errorf("expected 9 records affected, got %d", records)
	}

	var rowCount int64
	if err := db.Model(&model.KlineDaily{}).Count(&rowCount).Error; err != nil {
		t.Fatalf("count kline_daily: %v", err)
	}
	if rowCount != 9 {
		t.Errorf("expected 9 rows in kline_daily, got %d", rowCount)
	}
}

func TestKlineSync_UpsertIdempotent(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	codes := []string{"000001.SZ"}
	seedStockCatalog(t, db, codes)

	mock := &klineMockSource{
		fetchKline: func(_ context.Context, tsCode string, _, _ time.Time) ([]model.KlineDaily, error) {
			d := time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC)
			return []model.KlineDaily{{
				TSCode: tsCode, TradeDate: d,
				Close: dec("10.5000"),
			}}, nil
		},
	}

	if _, err := jobs.KlineSync(mock, db, log)(); err != nil {
		t.Fatalf("first kline_sync: %v", err)
	}
	if _, err := jobs.KlineSync(mock, db, log)(); err != nil {
		t.Fatalf("second kline_sync: %v", err)
	}
	// Upsert must leave exactly one row.
	var rowCount int64
	if err := db.Model(&model.KlineDaily{}).Count(&rowCount).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if rowCount != 1 {
		t.Errorf("upsert should leave exactly 1 row, got %d", rowCount)
	}
}

func TestKlineSync_PartialFailureContinues(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	codes := []string{"000001.SZ", "600000.SH", "600519.SH"}
	seedStockCatalog(t, db, codes)

	mock := &klineMockSource{
		fetchKline: func(_ context.Context, tsCode string, _, _ time.Time) ([]model.KlineDaily, error) {
			if tsCode == "600000.SH" {
				return nil, source.ErrNoData
			}
			d := time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC)
			return []model.KlineDaily{{TSCode: tsCode, TradeDate: d}}, nil
		},
	}

	records, err := jobs.KlineSync(mock, db, log)()
	if err != nil {
		t.Fatalf("kline_sync should not error on partial fail: %v", err)
	}
	if records != 2 {
		t.Errorf("expected 2 records, got %d", records)
	}
}

func TestKlineSync_NoActiveStocks(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &klineMockSource{
		fetchKline: func(_ context.Context, _ string, _, _ time.Time) ([]model.KlineDaily, error) {
			t.Fatal("FetchKlineDaily should not be called when stock table is empty")
			return nil, nil
		},
	}

	records, err := jobs.KlineSync(mock, db, log)()
	if err != nil {
		t.Fatalf("expected no error on empty catalog, got %v", err)
	}
	if records != 0 {
		t.Errorf("expected 0 records, got %d", records)
	}
}

func TestKlineSync_JobLogWritten(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	codes := []string{"000001.SZ"}
	seedStockCatalog(t, db, codes)
	mock := &klineMockSource{
		fetchKline: func(_ context.Context, tsCode string, _, _ time.Time) ([]model.KlineDaily, error) {
			return []model.KlineDaily{{
				TSCode: tsCode, TradeDate: time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC),
			}}, nil
		},
	}

	jobName := "test_kline_sync_log"
	jobs.RunWithLogging(db, jobName, jobs.KlineSync(mock, db, log), nil, 0)()

	var logRow model.JobLog
	if err := db.Where("job_name = ?", jobName).
		Order("started_at DESC").First(&logRow).Error; err != nil {
		t.Fatalf("query job_log: %v", err)
	}
	if logRow.Status != "success" {
		t.Errorf("expected status=success, got %q", logRow.Status)
	}
	if logRow.RecordsAffected != 1 {
		t.Errorf("expected records=1, got %d", logRow.RecordsAffected)
	}
}
