package jobs

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/model"
)

func qualityDecimal(value string) decimal.NullDecimal {
	d, err := decimal.NewFromString(value)
	if err != nil {
		panic(err)
	}
	return decimal.NewNullDecimal(d)
}

func validQualityKline(code string, date time.Time) model.KlineDaily {
	return model.KlineDaily{
		TSCode: code, TradeDate: date,
		Open: qualityDecimal("10"), High: qualityDecimal("11"),
		Low: qualityDecimal("9"), Close: qualityDecimal("10.5"),
		Vol: qualityDecimal("100"), Amount: qualityDecimal("1000"),
	}
}

func TestCleanStocks_DropsMalformedAndDuplicates(t *testing.T) {
	rows, rejected, err := cleanStocks([]model.Stock{
		{TSCode: "000001.SZ", Symbol: "000001", Name: "PingAn", Market: "SZ"},
		{TSCode: "000001.SZ", Symbol: "000001", Name: "PingAn", Market: "SZ"},
		{TSCode: "bad", Symbol: "bad", Name: "Broken", Market: "SZ"},
		{TSCode: "600000.SH", Symbol: "600000", Name: "Pudong", Market: "SH"},
	})
	if err != nil {
		t.Fatalf("cleanStocks: %v", err)
	}
	if len(rows) != 2 || rejected != 2 {
		t.Fatalf("rows=%d rejected=%d, want 2/2", len(rows), rejected)
	}
}

func TestCleanCatalogs_RequireNaturalKeys(t *testing.T) {
	if _, _, err := cleanIndexes([]model.IndexBasic{{Name: "missing code"}}); err == nil {
		t.Fatal("expected empty index key to reject response")
	}
	if _, _, err := cleanIndustries([]model.Industry{{Name: "missing code"}}); err == nil {
		t.Fatal("expected empty industry key to reject response")
	}
}

func TestCleanKlines_RejectsImpossibleRowsAndWindow(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC)
	badPrice := validQualityKline("000001.SZ", start)
	badPrice.High = qualityDecimal("8")
	wrongCode := validQualityKline("600000.SH", start)
	outside := validQualityKline("000001.SZ", end.AddDate(0, 0, 1))
	rows, rejected, err := cleanKlines([]model.KlineDaily{
		validQualityKline("000001.SZ", start), validQualityKline("000001.SZ", start.AddDate(0, 0, 1)), validQualityKline("000001.SZ", end), badPrice, wrongCode, outside,
	}, "000001.SZ", start, end)
	if err != nil {
		t.Fatalf("cleanKlines: %v", err)
	}
	if len(rows) != 3 || rejected != 3 {
		t.Fatalf("rows=%d rejected=%d, want 3/3", len(rows), rejected)
	}
}

func TestCleanQuotes_RejectsUnexpectedAndDuplicateCodes(t *testing.T) {
	rows, rejected, err := cleanQuotes([]model.QuoteRealtime{
		{TSCode: "000001.SZ", Price: qualityDecimal("10")},
		{TSCode: "000001.SZ", Price: qualityDecimal("10.1")},
		{TSCode: "600000.SH", Price: qualityDecimal("10")},
		{TSCode: "600000.SH", Price: qualityDecimal("10.1")},
	}, []string{"000001.SZ", "600000.SH"})
	if err != nil {
		t.Fatalf("cleanQuotes: %v", err)
	}
	if len(rows) != 2 || rejected != 2 {
		t.Fatalf("rows=%d rejected=%d, want 2/2", len(rows), rejected)
	}
}

func TestCleanFinancial_RejectsMismatchedAndFuturePeriods(t *testing.T) {
	period := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	future := time.Now().UTC().AddDate(0, 0, 1)
	rows, rejected, err := cleanFinancialIndicators([]model.FinancialIndicator{
		{TSCode: "000001.SZ", ReportDate: period},
		{TSCode: "600000.SH", ReportDate: period},
	}, "000001.SZ", period)
	if err != nil {
		t.Fatalf("cleanFinancialIndicators: %v", err)
	}
	if len(rows) != 1 || rejected != 1 {
		t.Fatalf("rows=%d rejected=%d, want 1/1", len(rows), rejected)
	}
	if rows[0].ROE.Valid {
		t.Fatal("nullable financial ratio should remain nullable")
	}
	if _, rejected, err := cleanFinancialIndicators([]model.FinancialIndicator{
		{TSCode: "000001.SZ", ReportDate: period},
		{TSCode: "000001.SZ", ReportDate: future},
	}, "000001.SZ", period); err != nil || rejected != 1 {
		t.Fatalf("future report date: err=%v rejected=%d", err, rejected)
	}
}

func TestCleanQuotes_EmptyResponseIsError(t *testing.T) {
	_, _, err := cleanQuotes(nil, []string{"000001.SZ"})
	if !errors.Is(err, errQualityRejected) {
		t.Fatalf("expected errQualityRejected, got %v", err)
	}
}
