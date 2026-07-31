package jobs_test

import (
	"context"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/jobs"
	"alphahunter/model"
	"alphahunter/source"
)

// quoteMockSource implements source.Source with only FetchQuoteRealtime
// meaningful.
type quoteMockSource struct {
	fetchQuote func(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error)
}

func (m *quoteMockSource) Name() string                        { return "quote-mock" }
func (m *quoteMockSource) HealthCheck(_ context.Context) error { return nil }
func (m *quoteMockSource) FetchStockList(_ context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchIndexList(_ context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchIndustryList(_ context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchKlineDaily(_ context.Context, _ string, _, _ time.Time) ([]model.KlineDaily, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchKline30M(_ context.Context, _ string, _ time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchQuoteRealtime(
	ctx context.Context, tsCodes []string,
) ([]model.QuoteRealtime, error) {
	if m.fetchQuote == nil {
		return nil, source.ErrNoData
	}
	return m.fetchQuote(ctx, tsCodes)
}
func (m *quoteMockSource) FetchFinancialBalance(_ context.Context, _ string, _ time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchFinancialCashflow(_ context.Context, _ string, _ time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchFinancialIncome(_ context.Context, _ string, _ time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchFinancialIndicator(_ context.Context, _ string, _ time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchTopList(_ context.Context, _ time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchZtPool(_ context.Context, _ time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchDepth(_ context.Context, _ string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchLargeOrder(_ context.Context, _ string, _ time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (m *quoteMockSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

func (m quoteMockSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

// ---- quote_sync tests ----

func TestQuoteSync_InsertsSnapshots(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	codes := []string{"000001.SZ", "600000.SH", "600519.SH"}
	seedStockCatalog(t, db, codes)

	mock := &quoteMockSource{
		fetchQuote: func(_ context.Context, in []string) ([]model.QuoteRealtime, error) {
			out := make([]model.QuoteRealtime, 0, len(in))
			for _, c := range in {
				out = append(out, model.QuoteRealtime{
					TSCode: c,
					Price:  dec("10.5000"),
					Open:   dec("10.0000"),
					High:   dec("11.0000"),
					Low:    dec("9.5000"),
				})
			}
			return out, nil
		},
	}

	records, err := jobs.QuoteSync(mock, db, log)()
	if err != nil {
		t.Fatalf("quote_sync: %v", err)
	}
	if records != 3 {
		t.Errorf("expected 3 records, got %d", records)
	}

	var rows []model.QuoteRealtime
	if err := db.Order("ts_code asc").Find(&rows).Error; err != nil {
		t.Fatalf("find quote_realtime: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	// All snapshots share a single snapshot_time (this run's wall clock).
	first := rows[0].SnapshotTime
	for i, r := range rows {
		if !r.SnapshotTime.Equal(first) {
			t.Errorf("row[%d] snapshot_time %v != first %v", i, r.SnapshotTime, first)
		}
	}
}

func TestQuoteSync_SecondRunAppendsRows(t *testing.T) {
	// Quotes are append-only per run — two runs produce 2× rows.
	db := newTestDB(t)
	log := zap.NewNop()

	codes := []string{"000001.SZ"}
	seedStockCatalog(t, db, codes)
	mock := &quoteMockSource{
		fetchQuote: func(_ context.Context, in []string) ([]model.QuoteRealtime, error) {
			return []model.QuoteRealtime{{TSCode: in[0], Price: dec("10.0000")}}, nil
		},
	}

	if _, err := jobs.QuoteSync(mock, db, log)(); err != nil {
		t.Fatalf("first: %v", err)
	}
	// Sleep so snapshot_time differs by > 1s (SQLite datetime has 1s precision).
	time.Sleep(1100 * time.Millisecond)
	if _, err := jobs.QuoteSync(mock, db, log)(); err != nil {
		t.Fatalf("second: %v", err)
	}

	var rowCount int64
	if err := db.Model(&model.QuoteRealtime{}).Count(&rowCount).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if rowCount != 2 {
		t.Errorf("expected 2 rows (two snapshots), got %d", rowCount)
	}
}

func TestQuoteSync_SourceErrorFails(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	codes := []string{"000001.SZ"}
	seedStockCatalog(t, db, codes)
	mock := &quoteMockSource{
		fetchQuote: func(_ context.Context, _ []string) ([]model.QuoteRealtime, error) {
			return nil, source.ErrSourceUnavailable
		},
	}

	records, err := jobs.QuoteSync(mock, db, log)()
	if err == nil {
		t.Fatal("expected error when source fails")
	}
	if records != 0 {
		t.Errorf("expected 0 records on error, got %d", records)
	}
}

func TestQuoteSync_NoActiveStocks(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &quoteMockSource{
		fetchQuote: func(_ context.Context, _ []string) ([]model.QuoteRealtime, error) {
			t.Fatal("FetchQuoteRealtime should not be called when stock table is empty")
			return nil, nil
		},
	}

	records, err := jobs.QuoteSync(mock, db, log)()
	if err != nil {
		t.Fatalf("expected no error on empty catalog, got %v", err)
	}
	if records != 0 {
		t.Errorf("expected 0 records, got %d", records)
	}
}

func TestQuoteSync_JobLogWritten(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	codes := []string{"000001.SZ"}
	seedStockCatalog(t, db, codes)
	mock := &quoteMockSource{
		fetchQuote: func(_ context.Context, in []string) ([]model.QuoteRealtime, error) {
			return []model.QuoteRealtime{{TSCode: in[0], Price: dec("10.0000")}}, nil
		},
	}

	jobName := "test_quote_sync_log"
	jobs.RunWithLogging(db, jobName, jobs.QuoteSync(mock, db, log), nil, 0)()

	var logRow model.JobLog
	if err := db.Where("job_name = ?", jobName).
		Order("started_at DESC").First(&logRow).Error; err != nil {
		t.Fatalf("query job_log: %v", err)
	}
	if logRow.Status != "success" {
		t.Errorf("expected status=success, got %q (err=%v)", logRow.Status, logRow.ErrorMessage.String)
	}
	if logRow.RecordsAffected != 1 {
		t.Errorf("expected records=1, got %d", logRow.RecordsAffected)
	}
}
