package akshare

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"alphahunter/source"
)

func reportDate(value string) time.Time {
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		panic(err)
	}
	return t
}

func TestParseBalanceReportSelectsRequestedPeriod(t *testing.T) {
	rows := []map[string]any{
		{
			"SECUCODE":            "600519.SH",
			"REPORT_DATE":         "2025-06-30",
			"TOTAL_ASSETS":        "2,345.60",
			"TOTAL_LIABILITIES":   "900.10",
			"TOTAL_EQUITY":        "1,445.50",
			"TOTAL_PARENT_EQUITY": "1,440.00",
		},
		{"SECUCODE": "600519.SH", "REPORT_DATE": "2025-03-31", "TOTAL_ASSETS": "2,100.00"},
	}

	got, err := parseAkBalanceRows("600519.SH", reportDate("2025-06-30"), rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ReportDate.Format("2006-01-02") != "2025-06-30" {
		t.Fatalf("unexpected rows: %#v", got)
	}
	if got[0].TotalAssets.Decimal.String() != "2345.6" {
		t.Fatalf("unexpected assets: %s", got[0].TotalAssets.Decimal)
	}
	if got[0].TotalLiab.Decimal.String() != "900.1" {
		t.Fatalf("unexpected liabilities: %s", got[0].TotalLiab.Decimal)
	}
}

func TestParseAkIncomeAndCashflowPreserveNulls(t *testing.T) {
	income, err := parseAkIncomeRows("600519.SH", reportDate("2025-06-30"), []map[string]any{
		{
			"SECUCODE":                 "600519.SH",
			"REPORT_DATE":              "2025-06-30",
			"TOTAL_OPERATE_INCOME":     "100.00",
			"OPERATE_INCOME":           "99.00",
			"OPERATE_COST":             "-",
			"OPERATE_PROFIT":           "-12.5",
			"TOTAL_PROFIT":             "-12.5",
			"NETPROFIT":                nil,
			"NETPROFIT_PARENT_COMPANY": "-10.5",
			"BASIC_EPS":                "-0.03",
			"NETPROFIT_YOY":            "N/A",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(income) != 1 {
		t.Fatalf("expected one income row, got %d", len(income))
	}
	if income[0].OpCost.Valid || income[0].NetProfit.Valid || income[0].NPParentYoY.Valid {
		t.Fatal("placeholder values must remain NULL")
	}
	if !income[0].OpProfit.Valid || income[0].OpProfit.Decimal.String() != "-12.5" {
		t.Fatalf("negative operating profit was not preserved: %#v", income[0].OpProfit)
	}
	if !income[0].EPS.Valid || income[0].EPS.Decimal.String() != "-0.03" {
		t.Fatalf("negative EPS was not preserved: %#v", income[0].EPS)
	}

	cashflow, err := parseAkCashflowRows("600519.SH", reportDate("2025-06-30"), []map[string]any{
		{
			"SECUCODE":        "600519.SH",
			"REPORT_DATE":     "2025-06-30",
			"NETCASH_OPERATE": "1,000",
			"NETCASH_INVEST":  "-200",
			"NETCASH_FINANCE": nil,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !cashflow[0].CFO.Valid || cashflow[0].CFO.Decimal.String() != "1000" {
		t.Fatalf("unexpected CFO: %#v", cashflow[0].CFO)
	}
	if !cashflow[0].CFI.Valid || cashflow[0].CFI.Decimal.String() != "-200" {
		t.Fatalf("unexpected CFI: %#v", cashflow[0].CFI)
	}
	if cashflow[0].CFF.Valid {
		t.Fatal("nil cashflow must remain NULL")
	}
}

func TestParseAkReportRejectsMissingKey(t *testing.T) {
	_, err := parseAkIncomeRows("600519.SH", reportDate("2025-06-30"), []map[string]any{{"NETPROFIT": "1"}})
	if !errors.Is(err, source.ErrInvalidResponse) {
		t.Fatalf("want invalid response, got %v", err)
	}
}

func TestParseAkReportReturnsNoDataForMissingPeriod(t *testing.T) {
	_, err := parseAkBalanceRows("600519.SH", reportDate("2025-06-30"), []map[string]any{
		{"SECUCODE": "600519.SH", "REPORT_DATE": "2025-03-31"},
	})
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("want no data, got %v", err)
	}
}

func TestFetchFinancialBalanceUsesReportDateAndDetailEndpoints(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/Index":
			_, _ = w.Write([]byte(`<input id="hidctype" value="4">`))
		case "/zcfzbDateAjaxNew":
			_, _ = w.Write([]byte(`{"data":[{"REPORT_DATE":"2025-06-30 00:00:00"}]}`))
		case "/zcfzbAjaxNew":
			_, _ = w.Write([]byte(`{"data":[{"SECUCODE":"600519.SH","REPORT_DATE":"2025-06-30 00:00:00","TOTAL_ASSETS":"2345.6"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	previous := financialEndpointBase
	financialEndpointBase = server.URL
	t.Cleanup(func() { financialEndpointBase = previous })

	s := &Source{client: NewClient(ClientConfig{}, nil)}
	rows, err := s.FetchFinancialBalance(t.Context(), "600519.SH", reportDate("2025-06-30"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].TotalAssets.Valid || rows[0].TotalAssets.Decimal.String() != "2345.6" {
		t.Fatalf("unexpected rows: %#v", rows)
	}
}
