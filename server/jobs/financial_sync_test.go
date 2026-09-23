package jobs_test

import (
	"context"
	"errors"
	"reflect"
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

func TestFinancialTargetPeriods(t *testing.T) {
	cases := []struct {
		name string
		now  time.Time
		want []string
	}{
		{
			name: "annual disclosure window",
			now:  time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
			want: []string{"2025-12-31"},
		},
		{
			name: "april annual and first quarter",
			now:  time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC),
			want: []string{"2025-12-31", "2026-03-31"},
		},
		{
			name: "half year",
			now:  time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC),
			want: []string{"2026-06-30"},
		},
		{
			name: "third quarter",
			now:  time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
			want: []string{"2026-09-30"},
		},
		{
			name: "outside disclosure window",
			now:  time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := periodStrings(jobs.FinancialTargetPeriodsForTest(tc.now))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func periodStrings(periods []time.Time) []string {
	if periods == nil {
		return nil
	}
	out := make([]string, len(periods))
	for i, period := range periods {
		out[i] = period.Format("2006-01-02")
	}
	return out
}

type financialMockSource struct {
	calls     []string
	balance   func(context.Context, string, time.Time) ([]model.FinancialBalance, error)
	cashflow  func(context.Context, string, time.Time) ([]model.FinancialCashflow, error)
	income    func(context.Context, string, time.Time) ([]model.FinancialIncome, error)
	indicator func(context.Context, string, time.Time) ([]model.FinancialIndicator, error)
}

func (m *financialMockSource) Name() string                      { return "financial-mock" }
func (m *financialMockSource) HealthCheck(context.Context) error { return nil }
func (m *financialMockSource) FetchStockList(context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (m *financialMockSource) FetchIndexList(context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (m *financialMockSource) FetchIndustryList(context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (m *financialMockSource) FetchKlineDaily(context.Context, string, time.Time, time.Time) ([]model.KlineDaily, error) {
	return nil, source.ErrNotImplemented
}
func (m *financialMockSource) FetchKline30M(context.Context, string, time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (m *financialMockSource) FetchQuoteRealtime(context.Context, []string) ([]model.QuoteRealtime, error) {
	return nil, source.ErrNotImplemented
}

func (m *financialMockSource) record(kind, code string, period time.Time) {
	m.calls = append(m.calls, code+"/"+period.Format("2006-01-02")+"/"+kind)
}

func (m *financialMockSource) FetchFinancialBalance(ctx context.Context, code string, period time.Time) ([]model.FinancialBalance, error) {
	m.record("balance", code, period)
	if m.balance == nil {
		return nil, source.ErrNoData
	}
	return m.balance(ctx, code, period)
}

func (m *financialMockSource) FetchFinancialCashflow(ctx context.Context, code string, period time.Time) ([]model.FinancialCashflow, error) {
	m.record("cashflow", code, period)
	if m.cashflow == nil {
		return nil, source.ErrNoData
	}
	return m.cashflow(ctx, code, period)
}

func (m *financialMockSource) FetchFinancialIncome(ctx context.Context, code string, period time.Time) ([]model.FinancialIncome, error) {
	m.record("income", code, period)
	if m.income == nil {
		return nil, source.ErrNoData
	}
	return m.income(ctx, code, period)
}

func (m *financialMockSource) FetchFinancialIndicator(ctx context.Context, code string, period time.Time) ([]model.FinancialIndicator, error) {
	m.record("indicator", code, period)
	if m.indicator == nil {
		return nil, source.ErrNoData
	}
	return m.indicator(ctx, code, period)
}
func (m *financialMockSource) FetchTopList(context.Context, time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (m *financialMockSource) FetchZtPool(context.Context, time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (m *financialMockSource) FetchDepth(context.Context, string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}
func (m *financialMockSource) FetchLargeOrder(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (m *financialMockSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

func (m financialMockSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

func (m *financialMockSource) wasCalled(code, period, kind string) bool {
	want := code + "/" + period + "/" + kind
	for _, call := range m.calls {
		if call == want {
			return true
		}
	}
	return false
}

func (m *financialMockSource) distinctStocksCalled() int {
	seen := make(map[string]struct{})
	for _, call := range m.calls {
		code, _, _ := strings.Cut(call, "/")
		seen[code] = struct{}{}
	}
	return len(seen)
}

func seedFinancialStocks(t *testing.T, db *gorm.DB, codes ...string) {
	t.Helper()
	for _, code := range codes {
		if err := db.Create(&model.Stock{
			TSCode:   code,
			Symbol:   code,
			Name:     code,
			Market:   "SZ",
			IsActive: 1,
		}).Error; err != nil {
			t.Fatalf("seed stock %s: %v", code, err)
		}
	}
}

func successfulFinancialSource() *financialMockSource {
	return &financialMockSource{
		balance: func(_ context.Context, code string, period time.Time) ([]model.FinancialBalance, error) {
			return []model.FinancialBalance{{TSCode: code, ReportDate: period}}, nil
		},
		cashflow: func(_ context.Context, code string, period time.Time) ([]model.FinancialCashflow, error) {
			return []model.FinancialCashflow{{TSCode: code, ReportDate: period}}, nil
		},
		income: func(_ context.Context, code string, period time.Time) ([]model.FinancialIncome, error) {
			return []model.FinancialIncome{{TSCode: code, ReportDate: period}}, nil
		},
		indicator: func(_ context.Context, code string, period time.Time) ([]model.FinancialIndicator, error) {
			return []model.FinancialIndicator{{TSCode: code, ReportDate: period}}, nil
		},
	}
}

func runFinancialJob(t *testing.T, src source.Source, db *gorm.DB) (int, error) {
	t.Helper()
	return jobs.FinancialSync(src, db, zap.NewNop(), jobs.FinancialSyncOptions{
		MaxStocksPerRun: 300,
		RequestInterval: 0,
		Now: func() time.Time {
			return time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC)
		},
	})()
}

func assertTableCounts(t *testing.T, db *gorm.DB, want map[string]int64) {
	t.Helper()
	for table, expected := range want {
		var got int64
		if err := db.Table(table).Count(&got).Error; err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if got != expected {
			t.Fatalf("%s count = %d, want %d", table, got, expected)
		}
	}
}

func TestFinancialSync_SkipsCompleteDatasetsAndBoundsStocks(t *testing.T) {
	db := newTestDB(t)
	seedFinancialStocks(t, db, "000001.SZ", "000002.SZ", "000003.SZ")
	period := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	if err := db.Create(&model.FinancialBalance{
		TSCode: "000001.SZ", ReportDate: period,
	}).Error; err != nil {
		t.Fatalf("seed complete balance: %v", err)
	}

	mock := successfulFinancialSource()
	records, err := jobs.FinancialSync(mock, db, zap.NewNop(), jobs.FinancialSyncOptions{
		MaxStocksPerRun: 2,
		RequestInterval: 0,
		Now: func() time.Time {
			return time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC)
		},
	})()
	if err != nil {
		t.Fatalf("FinancialSync: %v", err)
	}
	if mock.distinctStocksCalled() != 2 {
		t.Fatalf("called %d stocks, want 2", mock.distinctStocksCalled())
	}
	if mock.wasCalled("000001.SZ", "2026-06-30", "balance") {
		t.Fatal("complete balance dataset must be skipped")
	}
	if mock.wasCalled("000003.SZ", "2026-06-30", "income") {
		t.Fatal("third stock exceeds max_stocks_per_run")
	}
	if records != 7 {
		t.Fatalf("records = %d, want 7 missing datasets", records)
	}
}

func TestFinancialSync_UpsertIsIdempotent(t *testing.T) {
	db := newTestDB(t)
	seedFinancialStocks(t, db, "000001.SZ")
	mock := successfulFinancialSource()

	if _, err := runFinancialJob(t, mock, db); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if _, err := runFinancialJob(t, mock, db); err != nil {
		t.Fatalf("second run: %v", err)
	}

	assertTableCounts(t, db, map[string]int64{
		"financial_balance":   1,
		"financial_cashflow":  1,
		"financial_income":    1,
		"financial_indicator": 1,
	})
}

func TestFinancialSync_PersistsFreeFinancialValuesAndNulls(t *testing.T) {
	db := newTestDB(t)
	seedFinancialStocks(t, db, "600519.SH")
	period := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	mock := &financialMockSource{
		balance: func(_ context.Context, code string, period time.Time) ([]model.FinancialBalance, error) {
			return []model.FinancialBalance{{
				TSCode: code, ReportDate: period,
				TotalAssets: decimal.NewNullDecimal(decimal.NewFromInt(2345)),
				TotalLiab:   decimal.NewNullDecimal(decimal.NewFromInt(900)),
			}}, nil
		},
		cashflow: func(_ context.Context, code string, period time.Time) ([]model.FinancialCashflow, error) {
			return []model.FinancialCashflow{{
				TSCode: code, ReportDate: period,
				CFO: decimal.NewNullDecimal(decimal.NewFromInt(-100)),
			}}, nil
		},
		income: func(_ context.Context, code string, period time.Time) ([]model.FinancialIncome, error) {
			return []model.FinancialIncome{{
				TSCode: code, ReportDate: period,
				Revenue: decimal.NewNullDecimal(decimal.NewFromInt(1000)),
				EPS:     decimal.NewNullDecimal(decimal.NewFromFloat(0.5)),
			}}, nil
		},
		indicator: func(_ context.Context, code string, period time.Time) ([]model.FinancialIndicator, error) {
			return []model.FinancialIndicator{{
				TSCode: code, ReportDate: period,
				ROE:         decimal.NewNullDecimal(decimal.NewFromFloat(18.2)),
				GrossMargin: decimal.NewNullDecimal(decimal.NewFromFloat(91.4)),
			}}, nil
		},
	}

	if _, err := runFinancialJob(t, mock, db); err != nil {
		t.Fatalf("first run: %v", err)
	}
	var balance model.FinancialBalance
	if err := db.Where("ts_code = ? AND report_date = ?", "600519.SH", period).First(&balance).Error; err != nil {
		t.Fatalf("load balance: %v", err)
	}
	if balance.TotalAssets.Decimal.String() != "2345" || balance.TotalLiab.Decimal.String() != "900" {
		t.Fatalf("unexpected balance values: %#v", balance)
	}
	var indicator model.FinancialIndicator
	if err := db.Where("ts_code = ? AND report_date = ?", "600519.SH", period).First(&indicator).Error; err != nil {
		t.Fatalf("load indicator: %v", err)
	}
	if !indicator.ROE.Valid || indicator.ROE.Decimal.String() != "18.2" || indicator.PeTTM.Valid {
		t.Fatalf("unexpected indicator values: %#v", indicator)
	}

	if _, err := runFinancialJob(t, mock, db); err != nil {
		t.Fatalf("second run: %v", err)
	}
	assertTableCounts(t, db, map[string]int64{
		"financial_balance":   1,
		"financial_cashflow":  1,
		"financial_income":    1,
		"financial_indicator": 1,
	})
}

func TestFinancialSync_PartialFailurePersistsSuccesses(t *testing.T) {
	db := newTestDB(t)
	seedFinancialStocks(t, db, "000001.SZ")
	mock := successfulFinancialSource()
	mock.balance = func(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
		return nil, source.ErrSourceUnavailable
	}

	records, err := runFinancialJob(t, mock, db)
	if err == nil || !errors.Is(err, source.ErrSourceUnavailable) {
		t.Fatalf("expected aggregate source error, got %v", err)
	}
	if records != 3 {
		t.Fatalf("records = %d, want 3", records)
	}
	assertTableCounts(t, db, map[string]int64{
		"financial_balance":   0,
		"financial_cashflow":  1,
		"financial_income":    1,
		"financial_indicator": 1,
	})
}

func TestFinancialSync_PermissionDeniedStopsImmediately(t *testing.T) {
	db := newTestDB(t)
	seedFinancialStocks(t, db, "000001.SZ", "000002.SZ")
	mock := successfulFinancialSource()
	mock.balance = func(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
		return nil, source.Wrap("tushare[40203]: no permission", source.ErrPermissionDenied)
	}

	records, err := runFinancialJob(t, mock, db)
	if !errors.Is(err, source.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied, got %v", err)
	}
	if records != 0 {
		t.Fatalf("records = %d, want 0", records)
	}
	if len(mock.calls) != 1 {
		t.Fatalf("calls = %v, want only the first balance request", mock.calls)
	}
	if want := "000001.SZ/2026-06-30/balance"; mock.calls[0] != want {
		t.Fatalf("first call = %q, want %q", mock.calls[0], want)
	}
	assertTableCounts(t, db, map[string]int64{
		"financial_balance":   0,
		"financial_cashflow":  0,
		"financial_income":    0,
		"financial_indicator": 0,
	})
}

func TestFinancialSync_PartialFailureWritesFailedJobLog(t *testing.T) {
	db := newTestDB(t)
	seedFinancialStocks(t, db, "000001.SZ")
	mock := successfulFinancialSource()
	mock.balance = func(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
		return nil, source.ErrSourceUnavailable
	}

	jobs.RunWithLogging(db, "financial_sync", jobs.FinancialSync(
		mock,
		db,
		zap.NewNop(),
		jobs.FinancialSyncOptions{
			MaxStocksPerRun: 1,
			Now: func() time.Time {
				return time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC)
			},
		},
	), nil, 0)()

	var row model.JobLog
	if err := db.Where("job_name = ?", "financial_sync").First(&row).Error; err != nil {
		t.Fatalf("query job log: %v", err)
	}
	if row.Status != "failed" {
		t.Fatalf("status = %q, want failed", row.Status)
	}
	if row.RecordsAffected != 3 {
		t.Fatalf("records_affected = %d, want 3", row.RecordsAffected)
	}
	if !row.ErrorMessage.Valid || row.ErrorMessage.String == "" {
		t.Fatal("expected an aggregate error message")
	}
}

func TestFinancialSync_WithoutPaidCredentialsUsesSource(t *testing.T) {
	db := newTestDB(t)
	seedFinancialStocks(t, db, "000001.SZ")
	mock := successfulFinancialSource()

	records, err := jobs.FinancialSync(mock, db, zap.NewNop(), jobs.FinancialSyncOptions{
		MaxStocksPerRun: 1,
		Now: func() time.Time {
			return time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC)
		},
	})()
	if err != nil {
		t.Fatalf("financial sync should not require paid-source credentials: %v", err)
	}
	if records != 4 || len(mock.calls) != 4 {
		t.Fatalf("records=%d calls=%v, want four free-source writes", records, mock.calls)
	}
}

func TestFinancialSync_NoDataRemainsPendingWithoutFailure(t *testing.T) {
	db := newTestDB(t)
	seedFinancialStocks(t, db, "000001.SZ")
	mock := &financialMockSource{}

	records, err := runFinancialJob(t, mock, db)
	if err != nil {
		t.Fatalf("ErrNoData should remain pending, got %v", err)
	}
	if records != 0 {
		t.Fatalf("records = %d, want 0", records)
	}
}
