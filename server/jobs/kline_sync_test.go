package jobs_test

import (
	"context"
	"strings"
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
func (m *klineMockSource) FetchTopList(_ context.Context, _ time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchZtPool(_ context.Context, _ time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchDepth(_ context.Context, _ string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchLargeOrder(_ context.Context, _ string, _ time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (m *klineMockSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

func (m klineMockSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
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
				Open: dec("10"), High: dec("11"), Low: dec("9"),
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
			return []model.KlineDaily{{TSCode: tsCode, TradeDate: d,
				Open: dec("10"), High: dec("11"), Low: dec("9"), Close: dec("10.5")}}, nil
		},
	}

	records, err := jobs.KlineSync(mock, db, log)()
	if err == nil || !strings.Contains(err.Error(), "1/3 symbols failed") {
		t.Fatalf("expected partial failure, got records=%d err=%v", records, err)
	}
	if records != 2 {
		t.Errorf("expected 2 records, got %d", records)
	}
}

func TestKlineSync_AllFailed(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	codes := []string{"000001.SZ", "600000.SH"}
	seedStockCatalog(t, db, codes)
	mock := &klineMockSource{
		fetchKline: func(_ context.Context, _ string, _, _ time.Time) ([]model.KlineDaily, error) {
			return nil, source.ErrNoData
		},
	}

	records, err := jobs.KlineSync(mock, db, log)()
	if err == nil || !strings.Contains(err.Error(), "2/2 symbols failed") {
		t.Fatalf("expected all-failed error, got records=%d err=%v", records, err)
	}
	if records != 0 {
		t.Fatalf("records=%d, want 0", records)
	}
}

func TestKlineSync_Lookback(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()
	seedStockCatalog(t, db, []string{"000001.SZ"})

	var gotStart, gotEnd time.Time
	mock := &klineMockSource{
		fetchKline: func(_ context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
			gotStart, gotEnd = start, end
			return []model.KlineDaily{{TSCode: tsCode, TradeDate: end,
				Open: dec("10"), High: dec("11"), Low: dec("9"), Close: dec("10.5")}}, nil
		},
	}

	if _, err := jobs.KlineSync(mock, db, log)(); err != nil {
		t.Fatalf("kline_sync: %v", err)
	}
	if gotStart.IsZero() || gotEnd.IsZero() {
		t.Fatal("FetchKlineDaily did not receive a date window")
	}
	if gotStart.AddDate(0, 0, 180).After(gotEnd) {
		t.Fatalf("lookback=%v, want at least 180 calendar days", gotEnd.Sub(gotStart))
	}
}

func TestKlineSync_PacesUpstreamCalls(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()
	seedStockCatalog(t, db, []string{"000001.SZ", "600000.SH"})

	var calls []time.Time
	mock := &klineMockSource{
		fetchKline: func(_ context.Context, tsCode string, _, end time.Time) ([]model.KlineDaily, error) {
			calls = append(calls, time.Now())
			return []model.KlineDaily{{TSCode: tsCode, TradeDate: end,
				Open: dec("10"), High: dec("11"), Low: dec("9"), Close: dec("10.5")}}, nil
		},
	}

	if _, err := jobs.KlineSync(mock, db, log)(); err != nil {
		t.Fatalf("kline_sync: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("calls=%d, want 2", len(calls))
	}
	if gap := calls[1].Sub(calls[0]); gap < 140*time.Millisecond {
		t.Fatalf("upstream call gap=%v, want at least 140ms", gap)
	}
}

func TestKlineSync_AllowsPacedFullCatalog(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()
	seedStockCatalog(t, db, []string{"000001.SZ"})

	var remaining time.Duration
	mock := &klineMockSource{
		fetchKline: func(ctx context.Context, tsCode string, _, end time.Time) ([]model.KlineDaily, error) {
			deadline, ok := ctx.Deadline()
			if !ok {
				t.Fatal("FetchKlineDaily context has no deadline")
			}
			remaining = time.Until(deadline)
			return []model.KlineDaily{{TSCode: tsCode, TradeDate: end,
				Open: dec("10"), High: dec("11"), Low: dec("9"), Close: dec("10.5")}}, nil
		},
	}

	if _, err := jobs.KlineSync(mock, db, log)(); err != nil {
		t.Fatalf("kline_sync: %v", err)
	}
	if remaining < 25*time.Minute {
		t.Fatalf("context remaining=%v, want at least 25m", remaining)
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
				Open: dec("10"), High: dec("11"), Low: dec("9"), Close: dec("10.5"),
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

func TestKlineSync_PartialFailureJobLogRecordsRows(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()
	seedStockCatalog(t, db, []string{"000001.SZ", "600000.SH"})

	mock := &klineMockSource{
		fetchKline: func(_ context.Context, tsCode string, _, _ time.Time) ([]model.KlineDaily, error) {
			if tsCode == "600000.SH" {
				return nil, source.ErrNoData
			}
			return []model.KlineDaily{{
				TSCode: tsCode, TradeDate: time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC),
				Open: dec("10"), High: dec("11"), Low: dec("9"), Close: dec("10.5"),
			}}, nil
		},
	}

	jobName := "test_kline_sync_partial_log"
	jobs.RunWithLogging(db, jobName, jobs.KlineSync(mock, db, log), nil, 0)()

	var logRow model.JobLog
	if err := db.Where("job_name = ?", jobName).First(&logRow).Error; err != nil {
		t.Fatalf("query job_log: %v", err)
	}
	if logRow.Status != "failed" {
		t.Fatalf("status=%q, want failed", logRow.Status)
	}
	if logRow.RecordsAffected != 1 {
		t.Fatalf("records=%d, want 1", logRow.RecordsAffected)
	}
	if !logRow.ErrorMessage.Valid || !strings.Contains(logRow.ErrorMessage.String, "1/2 symbols failed") {
		t.Fatalf("error_message=%q, want partial failure summary", logRow.ErrorMessage.String)
	}
}
