package jobs

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/core/metrics"
	"alphahunter/model"
)

var errQualityRejected = errors.New("data quality: response rejected")

var tsCodePattern = regexp.MustCompile(`^[0-9]{6}\.(SH|SZ|BJ)$`)

func cleanStocks(rows []model.Stock) ([]model.Stock, int, error) {
	clean := make([]model.Stock, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	rejected := 0
	for _, row := range rows {
		row.TSCode = normalizeTSCode(row.TSCode)
		if !validTSCode(row.TSCode) || strings.TrimSpace(row.Symbol) == "" || strings.TrimSpace(row.Name) == "" || strings.TrimSpace(row.Market) == "" {
			rejected++
			continue
		}
		if _, ok := seen[row.TSCode]; ok {
			rejected++
			continue
		}
		seen[row.TSCode] = struct{}{}
		clean = append(clean, row)
	}
	return finishQualityRows("stock", len(rows), clean, rejected)
}

func cleanIndexes(rows []model.IndexBasic) ([]model.IndexBasic, int, error) {
	clean := make([]model.IndexBasic, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	rejected := 0
	for _, row := range rows {
		row.TSCode = normalizeTSCode(row.TSCode)
		if strings.TrimSpace(row.TSCode) == "" || strings.TrimSpace(row.Name) == "" {
			rejected++
			continue
		}
		if _, ok := seen[row.TSCode]; ok {
			rejected++
			continue
		}
		seen[row.TSCode] = struct{}{}
		clean = append(clean, row)
	}
	return finishQualityRows("index", len(rows), clean, rejected)
}

func cleanIndustries(rows []model.Industry) ([]model.Industry, int, error) {
	clean := make([]model.Industry, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	rejected := 0
	for _, row := range rows {
		row.Code = strings.TrimSpace(row.Code)
		if row.Code == "" || strings.TrimSpace(row.Name) == "" || row.Level <= 0 {
			rejected++
			continue
		}
		if _, ok := seen[row.Code]; ok {
			rejected++
			continue
		}
		seen[row.Code] = struct{}{}
		clean = append(clean, row)
	}
	return finishQualityRows("industry", len(rows), clean, rejected)
}

func cleanKlines(rows []model.KlineDaily, code string, start, end time.Time) ([]model.KlineDaily, int, error) {
	code = normalizeTSCode(code)
	clean := make([]model.KlineDaily, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	rejected := 0
	for _, row := range rows {
		row.TSCode = normalizeTSCode(row.TSCode)
		date := dateOnly(row.TradeDate)
		key := row.TSCode + "|" + date.Format("2006-01-02")
		if row.TSCode != code || row.TradeDate.IsZero() || !withinDate(date, start, end) ||
			!positive(row.Open) || !positive(row.High) || !positive(row.Low) || !positive(row.Close) ||
			row.High.Decimal.LessThan(row.Open.Decimal) || row.High.Decimal.LessThan(row.Close.Decimal) ||
			row.Open.Decimal.LessThan(row.Low.Decimal) || row.Close.Decimal.LessThan(row.Low.Decimal) ||
			negative(row.Vol) || negative(row.Amount) {
			rejected++
			continue
		}
		if _, ok := seen[key]; ok {
			rejected++
			continue
		}
		seen[key] = struct{}{}
		row.TradeDate = date
		clean = append(clean, row)
	}
	return finishQualityRows("kline", len(rows), clean, rejected)
}

func cleanQuotes(rows []model.QuoteRealtime, requested []string) ([]model.QuoteRealtime, int, error) {
	wanted := make(map[string]struct{}, len(requested))
	for _, code := range requested {
		wanted[normalizeTSCode(code)] = struct{}{}
	}
	clean := make([]model.QuoteRealtime, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	rejected := 0
	for _, row := range rows {
		row.TSCode = normalizeTSCode(row.TSCode)
		if _, ok := wanted[row.TSCode]; !ok || !validTSCode(row.TSCode) || !positive(row.Price) {
			rejected++
			continue
		}
		if _, ok := seen[row.TSCode]; ok {
			rejected++
			continue
		}
		seen[row.TSCode] = struct{}{}
		clean = append(clean, row)
	}
	return finishQualityRows("quote", len(rows), clean, rejected)
}

func cleanFinancialBalance(rows []model.FinancialBalance, code string, period time.Time) ([]model.FinancialBalance, int, error) {
	clean := make([]model.FinancialBalance, 0, len(rows))
	rejected := 0
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if !validFinancialKey(row.TSCode, row.ReportDate, period, code) || !addUniqueFinancial(seen, row.TSCode, row.ReportDate) {
			rejected++
			continue
		}
		clean = append(clean, row)
	}
	return finishQualityRows("financial_balance", len(rows), clean, rejected)
}

func cleanFinancialCashflow(rows []model.FinancialCashflow, code string, period time.Time) ([]model.FinancialCashflow, int, error) {
	clean := make([]model.FinancialCashflow, 0, len(rows))
	rejected := 0
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if !validFinancialKey(row.TSCode, row.ReportDate, period, code) || !addUniqueFinancial(seen, row.TSCode, row.ReportDate) {
			rejected++
			continue
		}
		clean = append(clean, row)
	}
	return finishQualityRows("financial_cashflow", len(rows), clean, rejected)
}

func cleanFinancialIncome(rows []model.FinancialIncome, code string, period time.Time) ([]model.FinancialIncome, int, error) {
	clean := make([]model.FinancialIncome, 0, len(rows))
	rejected := 0
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if !validFinancialKey(row.TSCode, row.ReportDate, period, code) || !addUniqueFinancial(seen, row.TSCode, row.ReportDate) {
			rejected++
			continue
		}
		clean = append(clean, row)
	}
	return finishQualityRows("financial_income", len(rows), clean, rejected)
}

func cleanFinancialIndicators(rows []model.FinancialIndicator, code string, period time.Time) ([]model.FinancialIndicator, int, error) {
	clean := make([]model.FinancialIndicator, 0, len(rows))
	rejected := 0
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if !validFinancialKey(row.TSCode, row.ReportDate, period, code) || !addUniqueFinancial(seen, row.TSCode, row.ReportDate) {
			rejected++
			continue
		}
		clean = append(clean, row)
	}
	return finishQualityRows("financial_indicator", len(rows), clean, rejected)
}

func validFinancialKey(code string, reportDate, wantedDate time.Time, wantedCode string) bool {
	today := dateOnly(time.Now().UTC())
	return normalizeTSCode(code) == normalizeTSCode(wantedCode) &&
		dateOnly(reportDate).Equal(dateOnly(wantedDate)) &&
		!reportDate.IsZero() && !dateOnly(reportDate).After(today)
}

func addUniqueFinancial(seen map[string]struct{}, code string, date time.Time) bool {
	key := normalizeTSCode(code) + "|" + dateOnly(date).Format("2006-01-02")
	if _, ok := seen[key]; ok {
		return false
	}
	seen[key] = struct{}{}
	return true
}

func finishQualityRows[T any](domain string, input int, clean []T, rejected int) ([]T, int, error) {
	metrics.RecordQualityAccepted(domain, len(clean))
	metrics.RecordQualityRejected(domain, "invalid_row", rejected)
	if input == 0 || len(clean) == 0 || rejected*2 > input {
		return clean, rejected, fmt.Errorf("%w: domain=%s input=%d accepted=%d rejected=%d", errQualityRejected, domain, input, len(clean), rejected)
	}
	return clean, rejected, nil
}

func normalizeTSCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }
func validTSCode(code string) bool       { return tsCodePattern.MatchString(code) }
func dateOnly(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}
func withinDate(value, start, end time.Time) bool {
	if !start.IsZero() && value.Before(dateOnly(start)) {
		return false
	}
	return end.IsZero() || !value.After(dateOnly(end))
}
func positive(value decimal.NullDecimal) bool {
	return value.Valid && value.Decimal.GreaterThan(decimal.Zero)
}
func negative(value decimal.NullDecimal) bool { return value.Valid && value.Decimal.IsNegative() }
