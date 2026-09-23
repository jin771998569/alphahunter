package baostock

import (
	"errors"
	"testing"
	"time"

	sdk "github.com/millken/baostock"

	"alphahunter/source"
)

func baoReportDate(value string) time.Time {
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		panic(err)
	}
	return t
}

func TestMapBaoQuarterlyIndicators(t *testing.T) {
	profit := &sdk.QuarterlyDataResponse{
		Fields: []string{"code", "statDate", "roeAvg", "npMargin", "gpMargin"},
		Data:   [][]string{{"sh.600519", "2025-06-30", "18.2", "32.1", "91.4"}},
	}
	balance := &sdk.QuarterlyDataResponse{
		Fields: []string{"code", "statDate", "currentRatio", "liabilityToAsset"},
		Data:   [][]string{{"sh.600519", "2025-06-30", "1.8", "42.0"}},
	}

	got, err := mergeBaoIndicatorRows("600519.SH", baoReportDate("2025-06-30"), profit, balance, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("expected one indicator row, got %d", len(got))
	}
	if got[0].ROE.Decimal.String() != "18.2" || got[0].CurrentRatio.Decimal.String() != "1.8" {
		t.Fatalf("unexpected profitability/solvency values: %#v", got[0])
	}
	if got[0].GrossMargin.Decimal.String() != "91.4" || got[0].NetMargin.Decimal.String() != "32.1" {
		t.Fatalf("unexpected margin values: %#v", got[0])
	}
	if got[0].PeTTM.Valid || got[0].PB.Valid || got[0].PsTTM.Valid || got[0].DividendYield.Valid {
		t.Fatal("unsupported valuation fields must remain NULL")
	}
}

func TestMergeBaoIndicatorsKeepsOtherFieldsWhenOneQueryIsEmpty(t *testing.T) {
	profit := &sdk.QuarterlyDataResponse{
		Fields: []string{"code", "statDate", "roeAvg"},
		Data:   [][]string{{"sh.600519", "2025-06-30", "18.2"}},
	}
	got, err := mergeBaoIndicatorRows("600519.SH", baoReportDate("2025-06-30"), profit, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].ROE.Valid || got[0].CurrentRatio.Valid {
		t.Fatalf("unexpected partial indicator row: %#v", got)
	}
}

func TestMergeBaoIndicatorsRejectsWrongPeriod(t *testing.T) {
	profit := &sdk.QuarterlyDataResponse{
		Fields: []string{"code", "statDate", "roeAvg"},
		Data:   [][]string{{"sh.600519", "2025-03-31", "18.2"}},
	}
	_, err := mergeBaoIndicatorRows("600519.SH", baoReportDate("2025-06-30"), profit, nil, nil)
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("want no data, got %v", err)
	}
}

func TestMergeBaoIndicatorsRejectsAllEmptyResponses(t *testing.T) {
	_, err := mergeBaoIndicatorRows("600519.SH", baoReportDate("2025-06-30"), nil, nil, nil)
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("want no data, got %v", err)
	}
}
