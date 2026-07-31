package jobs_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/jobs"
	"alphahunter/model"
	"alphahunter/source"
)

// indexMockSource implements source.Source with only FetchIndexList
// meaningful.
type indexMockSource struct {
	fetchIndex func(ctx context.Context) ([]model.IndexBasic, error)
}

func (m *indexMockSource) Name() string                        { return "index-mock" }
func (m *indexMockSource) HealthCheck(_ context.Context) error { return nil }
func (m *indexMockSource) FetchStockList(_ context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchIndexList(ctx context.Context) ([]model.IndexBasic, error) {
	if m.fetchIndex == nil {
		return nil, source.ErrNoData
	}
	return m.fetchIndex(ctx)
}
func (m *indexMockSource) FetchIndustryList(_ context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchKlineDaily(_ context.Context, _ string, _, _ time.Time) ([]model.KlineDaily, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchKline30M(_ context.Context, _ string, _ time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchQuoteRealtime(_ context.Context, _ []string) ([]model.QuoteRealtime, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchFinancialBalance(_ context.Context, _ string, _ time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchFinancialCashflow(_ context.Context, _ string, _ time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchFinancialIncome(_ context.Context, _ string, _ time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchFinancialIndicator(_ context.Context, _ string, _ time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchTopList(_ context.Context, _ time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchZtPool(_ context.Context, _ time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchDepth(_ context.Context, _ string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchLargeOrder(_ context.Context, _ string, _ time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (m *indexMockSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

func (m indexMockSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

// ---- index_list_sync tests ----

func TestIndexListSync_Upserts(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &indexMockSource{
		fetchIndex: func(_ context.Context) ([]model.IndexBasic, error) {
			return []model.IndexBasic{
				{TSCode: "000300.SH", Name: "沪深300", Market: sql.NullString{String: "SH", Valid: true}},
				{TSCode: "000905.SH", Name: "中证500", Market: sql.NullString{String: "SH", Valid: true}},
				{TSCode: "399006.SZ", Name: "创业板指", Market: sql.NullString{String: "SZ", Valid: true}},
			}, nil
		},
	}

	records, err := jobs.IndexListSync(mock, db, log)()
	if err != nil {
		t.Fatalf("index_list_sync: %v", err)
	}
	if records != 3 {
		t.Errorf("expected 3 records, got %d", records)
	}

	var rows []model.IndexBasic
	if err := db.Order("ts_code asc").Find(&rows).Error; err != nil {
		t.Fatalf("find index_basic: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if rows[0].Name != "沪深300" {
		t.Errorf("first row name = %q, want 沪深300", rows[0].Name)
	}
}

func TestIndexListSync_IdempotentUpsert(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &indexMockSource{
		fetchIndex: func(_ context.Context) ([]model.IndexBasic, error) {
			return []model.IndexBasic{
				{TSCode: "000300.SH", Name: "沪深300"},
			}, nil
		},
	}
	for i := 0; i < 3; i++ {
		if _, err := jobs.IndexListSync(mock, db, log)(); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
	var rowCount int64
	if err := db.Model(&model.IndexBasic{}).Count(&rowCount).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if rowCount != 1 {
		t.Errorf("upsert should leave exactly 1 row, got %d", rowCount)
	}
}

func TestIndexListSync_SourceErrorFails(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &indexMockSource{
		fetchIndex: func(_ context.Context) ([]model.IndexBasic, error) {
			return nil, source.ErrSourceUnavailable
		},
	}
	if _, err := jobs.IndexListSync(mock, db, log)(); err == nil {
		t.Fatal("expected error when source fails")
	}
}

func TestIndexListSync_EmptyIsNoOp(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &indexMockSource{
		fetchIndex: func(_ context.Context) ([]model.IndexBasic, error) {
			return nil, nil // empty
		},
	}
	records, err := jobs.IndexListSync(mock, db, log)()
	if err != nil {
		t.Fatalf("empty should not be an error, got %v", err)
	}
	if records != 0 {
		t.Errorf("expected 0 records, got %d", records)
	}
}

func TestIndexListSync_JobLogWritten(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &indexMockSource{
		fetchIndex: func(_ context.Context) ([]model.IndexBasic, error) {
			return []model.IndexBasic{{TSCode: "000300.SH", Name: "沪深300"}}, nil
		},
	}
	jobName := "test_index_list_sync_log"
	jobs.RunWithLogging(db, jobName, jobs.IndexListSync(mock, db, log), nil, 0)()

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
