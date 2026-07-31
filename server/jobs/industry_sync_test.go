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

// industryMockSource implements source.Source with only FetchIndustryList
// meaningful.
type industryMockSource struct {
	fetchIndustry func(ctx context.Context) ([]model.Industry, error)
}

func (m *industryMockSource) Name() string                        { return "industry-mock" }
func (m *industryMockSource) HealthCheck(_ context.Context) error { return nil }
func (m *industryMockSource) FetchStockList(_ context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchIndexList(_ context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchIndustryList(ctx context.Context) ([]model.Industry, error) {
	if m.fetchIndustry == nil {
		return nil, source.ErrNoData
	}
	return m.fetchIndustry(ctx)
}
func (m *industryMockSource) FetchKlineDaily(_ context.Context, _ string, _, _ time.Time) ([]model.KlineDaily, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchKline30M(_ context.Context, _ string, _ time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchQuoteRealtime(_ context.Context, _ []string) ([]model.QuoteRealtime, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchFinancialBalance(_ context.Context, _ string, _ time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchFinancialCashflow(_ context.Context, _ string, _ time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchFinancialIncome(_ context.Context, _ string, _ time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchFinancialIndicator(_ context.Context, _ string, _ time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchTopList(_ context.Context, _ time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchZtPool(_ context.Context, _ time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchDepth(_ context.Context, _ string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchLargeOrder(_ context.Context, _ string, _ time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (m *industryMockSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

func (m industryMockSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

// ---- industry_sync tests ----

func TestIndustrySync_UpsertsTree(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &industryMockSource{
		fetchIndustry: func(_ context.Context) ([]model.Industry, error) {
			return []model.Industry{
				{Code: "SW1", Name: "申万一级·农林牧渔", Level: 1},
				{Code: "SW2", Name: "申万一级·基础化工", Level: 1},
				{Code: "SW1.01", Name: "申万二级·种植业", Level: 2, ParentCode: sqlNullStr("SW1")},
			}, nil
		},
	}

	records, err := jobs.IndustrySync(mock, db, log)()
	if err != nil {
		t.Fatalf("industry_sync: %v", err)
	}
	if records != 3 {
		t.Errorf("expected 3 records, got %d", records)
	}

	var rows []model.Industry
	if err := db.Order("code asc").Find(&rows).Error; err != nil {
		t.Fatalf("find industry: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	// rows ordered by code ASC: SW1, SW1.01, SW2.
	// rows[0] = SW1   (level 1, no parent)
	// rows[1] = SW1.01 (level 2, parent=SW1)
	// rows[2] = SW2   (level 1, no parent)
	if rows[0].Level != 1 || rows[1].Level != 2 || rows[2].Level != 1 {
		t.Errorf("level not preserved: rows[0]=%d rows[1]=%d rows[2]=%d",
			rows[0].Level, rows[1].Level, rows[2].Level)
	}
	if !rows[1].ParentCode.Valid || rows[1].ParentCode.String != "SW1" {
		t.Errorf("parent_code not preserved on SW1.01: %+v", rows[1].ParentCode)
	}
}

func TestIndustrySync_UpdatesName(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	// Seed an old name first
	if err := db.Create(&model.Industry{
		Code: "SW1", Name: "old-name", Level: 1,
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	mock := &industryMockSource{
		fetchIndustry: func(_ context.Context) ([]model.Industry, error) {
			return []model.Industry{{Code: "SW1", Name: "new-name", Level: 1}}, nil
		},
	}
	if _, err := jobs.IndustrySync(mock, db, log)(); err != nil {
		t.Fatalf("industry_sync: %v", err)
	}

	var row model.Industry
	if err := db.Where("code = ?", "SW1").First(&row).Error; err != nil {
		t.Fatalf("find: %v", err)
	}
	if row.Name != "new-name" {
		t.Errorf("name not updated: got %q want new-name", row.Name)
	}
}

func TestIndustrySync_SourceErrorFails(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &industryMockSource{
		fetchIndustry: func(_ context.Context) ([]model.Industry, error) {
			return nil, source.ErrSourceUnavailable
		},
	}
	if _, err := jobs.IndustrySync(mock, db, log)(); err == nil {
		t.Fatal("expected error when source fails")
	}
}

func TestIndustrySync_EmptyIsNoOp(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &industryMockSource{
		fetchIndustry: func(_ context.Context) ([]model.Industry, error) {
			return nil, nil
		},
	}
	records, err := jobs.IndustrySync(mock, db, log)()
	if err != nil {
		t.Fatalf("empty should not be an error, got %v", err)
	}
	if records != 0 {
		t.Errorf("expected 0 records, got %d", records)
	}
}

func TestIndustrySync_JobLogWritten(t *testing.T) {
	db := newTestDB(t)
	log := zap.NewNop()

	mock := &industryMockSource{
		fetchIndustry: func(_ context.Context) ([]model.Industry, error) {
			return []model.Industry{{Code: "SW1", Name: "申万一级", Level: 1}}, nil
		},
	}
	jobName := "test_industry_sync_log"
	jobs.RunWithLogging(db, jobName, jobs.IndustrySync(mock, db, log), nil, 0)()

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

// sqlNullStr is a tiny helper for sql.NullString{String: x, Valid: true}.
func sqlNullStr(s string) sql.NullString {
	return sql.NullString{String: s, Valid: true}
}
