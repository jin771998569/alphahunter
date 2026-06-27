package tushare

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/model"
	"alphahunter/source"
)

// All four FetchFinancial* methods follow the same shape:
//   1. Build params (ts_code + period formatted as YYYYMMDD).
//   2. Call tushare with the right api_name + field list.
//   3. Parse the columnar response into model rows via fieldIndex.
//
// The tushare field list is selected to match our model columns
// 1:1 (verified against the Phase 1 alembic schema).

// FetchFinancialBalance -> tushare balancesheet.
func (s *Source) FetchFinancialBalance(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialBalance, error) {
	const fields = "ts_code,end_date,total_assets,total_liab,total_hldr_eqy_exc_min_int,total_hldr_eqy_inc_min_int,debt_to_assets"
	required := []string{"ts_code", "end_date", "total_assets", "total_liab",
		"total_hldr_eqy_exc_min_int", "total_hldr_eqy_inc_min_int", "debt_to_assets"}

	resp, err := s.client.Call(ctx, "balancesheet", financialParams(tsCode, period), fields)
	if err != nil {
		return nil, err
	}
	if resp.Data == nil || len(resp.Data.Items) == 0 {
		return nil, source.Wrap("empty", source.ErrNoData)
	}
	idx, err := fieldIndex(resp.Data.Fields, required)
	if err != nil {
		return nil, err
	}

	out := make([]model.FinancialBalance, 0, len(resp.Data.Items))
	for _, item := range resp.Data.Items {
		out = append(out, model.FinancialBalance{
			TSCode:       stringAt(item, idx, "ts_code"),
			ReportDate:   dateAt(item, idx, "end_date"),
			TotalAssets:  decimalAt(item, idx, "total_assets"),
			TotalLiab:    decimalAt(item, idx, "total_liab"),
			TotalEquity:  decimalAt(item, idx, "total_hldr_eqy_exc_min_int"),
			EquityParent: decimalAt(item, idx, "total_hldr_eqy_inc_min_int"),
			DebtRatio:    decimalAt(item, idx, "debt_to_assets"),
		})
	}
	return out, nil
}

// FetchFinancialCashflow -> tushare cashflow.
func (s *Source) FetchFinancialCashflow(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialCashflow, error) {
	const fields = "ts_code,end_date,net_cash_oper_act,net_cash_inv_act,net_cash_fin_act"
	required := []string{"ts_code", "end_date", "net_cash_oper_act", "net_cash_inv_act", "net_cash_fin_act"}

	resp, err := s.client.Call(ctx, "cashflow", financialParams(tsCode, period), fields)
	if err != nil {
		return nil, err
	}
	if resp.Data == nil || len(resp.Data.Items) == 0 {
		return nil, source.Wrap("empty", source.ErrNoData)
	}
	idx, err := fieldIndex(resp.Data.Fields, required)
	if err != nil {
		return nil, err
	}

	out := make([]model.FinancialCashflow, 0, len(resp.Data.Items))
	for _, item := range resp.Data.Items {
		out = append(out, model.FinancialCashflow{
			TSCode:     stringAt(item, idx, "ts_code"),
			ReportDate: dateAt(item, idx, "end_date"),
			CFO:        decimalAt(item, idx, "net_cash_oper_act"),
			CFI:        decimalAt(item, idx, "net_cash_inv_act"),
			CFF:        decimalAt(item, idx, "net_cash_fin_act"),
		})
	}
	return out, nil
}

// FetchFinancialIncome -> tushare income.
func (s *Source) FetchFinancialIncome(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIncome, error) {
	const fields = "ts_code,end_date,ann_date,total_revenue,revenue,oper_cost,oper_profit,total_profit,n_income,n_income_attr_p,yoy_net_profit,basic_eps"
	required := []string{"ts_code", "end_date", "total_revenue", "revenue", "oper_cost",
		"oper_profit", "total_profit", "n_income", "n_income_attr_p", "yoy_net_profit", "basic_eps"}

	resp, err := s.client.Call(ctx, "income", financialParams(tsCode, period), fields)
	if err != nil {
		return nil, err
	}
	if resp.Data == nil || len(resp.Data.Items) == 0 {
		return nil, source.Wrap("empty", source.ErrNoData)
	}
	idx, err := fieldIndex(resp.Data.Fields, required)
	if err != nil {
		return nil, err
	}

	out := make([]model.FinancialIncome, 0, len(resp.Data.Items))
	for _, item := range resp.Data.Items {
		row := model.FinancialIncome{
			TSCode:       stringAt(item, idx, "ts_code"),
			ReportDate:   dateAt(item, idx, "end_date"),
			AnnounceDate: optionalDateAt(item, idx, "ann_date"),
			TotalRevenue: decimalAt(item, idx, "total_revenue"),
			Revenue:      decimalAt(item, idx, "revenue"),
			OpCost:       decimalAt(item, idx, "oper_cost"),
			OpProfit:     decimalAt(item, idx, "oper_profit"),
			TotalProfit:  decimalAt(item, idx, "total_profit"),
			NetProfit:    decimalAt(item, idx, "n_income"),
			NPParent:     decimalAt(item, idx, "n_income_attr_p"),
			NPParentYoY:  decimalAt(item, idx, "yoy_net_profit"),
			EPS:          decimalAt(item, idx, "basic_eps"),
		}
		out = append(out, row)
	}
	return out, nil
}

// FetchFinancialIndicator -> tushare fina_indicator.
//
// Note: fina_indicator has many fields; we pick the standard set that
// matches our model + the columns most-used in quant screens.
func (s *Source) FetchFinancialIndicator(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIndicator, error) {
	const fields = "ts_code,end_date,roe,roa,grossprofit_margin,netprofit_margin,debt_to_assets,current_ratio,pe_ttm,pb,ps_ttm,dv_yield"
	required := []string{"ts_code", "end_date", "roe", "roa", "grossprofit_margin",
		"netprofit_margin", "debt_to_assets", "current_ratio", "pe_ttm", "pb", "ps_ttm", "dv_yield"}

	resp, err := s.client.Call(ctx, "fina_indicator", financialParams(tsCode, period), fields)
	if err != nil {
		return nil, err
	}
	if resp.Data == nil || len(resp.Data.Items) == 0 {
		return nil, source.Wrap("empty", source.ErrNoData)
	}
	idx, err := fieldIndex(resp.Data.Fields, required)
	if err != nil {
		return nil, err
	}

	out := make([]model.FinancialIndicator, 0, len(resp.Data.Items))
	for _, item := range resp.Data.Items {
		out = append(out, model.FinancialIndicator{
			TSCode:        stringAt(item, idx, "ts_code"),
			ReportDate:    dateAt(item, idx, "end_date"),
			ROE:           decimalAt(item, idx, "roe"),
			ROA:           decimalAt(item, idx, "roa"),
			GrossMargin:   decimalAt(item, idx, "grossprofit_margin"),
			NetMargin:     decimalAt(item, idx, "netprofit_margin"),
			DebtRatio:     decimalAt(item, idx, "debt_to_assets"),
			CurrentRatio:  decimalAt(item, idx, "current_ratio"),
			PeTTM:         decimalAt(item, idx, "pe_ttm"),
			PB:            decimalAt(item, idx, "pb"),
			PsTTM:         decimalAt(item, idx, "ps_ttm"),
			DividendYield: decimalAt(item, idx, "dv_yield"),
		})
	}
	return out, nil
}

// financialParams builds the standard {ts_code, period} param map.
// period is sent as YYYYMMDD (no dashes), matching tushare's convention.
func financialParams(tsCode string, period time.Time) map[string]any {
	return map[string]any{
		"ts_code": tsCode,
		"period":  period.Format("20060102"),
	}
}

// ---- typed extractors ----

// stringAt pulls a string column from a row at the named field.
func stringAt(item []any, idx map[string]int, name string) string {
	i, ok := idx[name]
	if !ok || i >= len(item) {
		return ""
	}
	s, _ := item[i].(string)
	return s
}

// dateAt parses a YYYYMMDD string into time.Time. Returns zero time
// on missing / unparseable.
func dateAt(item []any, idx map[string]int, name string) time.Time {
	s := stringAt(item, idx, name)
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse("20060102", s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// optionalDateAt is like dateAt but returns *time.Time (nil if missing).
func optionalDateAt(item []any, idx map[string]int, name string) *time.Time {
	s := stringAt(item, idx, name)
	if s == "" {
		return nil
	}
	t, err := time.Parse("20060102", s)
	if err != nil {
		return nil
	}
	return &t
}

// decimalAt parses any numeric / string cell into a NullDecimal.
// Returns invalid (not null) when the value is zero — callers usually
// want to distinguish "explicit zero" from "missing", so we treat
// missing as invalid.
func decimalAt(item []any, idx map[string]int, name string) decimal.NullDecimal {
	i, ok := idx[name]
	if !ok || i >= len(item) {
		return decimal.NullDecimal{}
	}
	v := item[i]
	if v == nil {
		return decimal.NullDecimal{}
	}
	switch x := v.(type) {
	case float64:
		return decimal.NullDecimal{Valid: true, Decimal: decimal.NewFromFloat(x)}
	case string:
		if x == "" {
			return decimal.NullDecimal{}
		}
		d, err := decimal.NewFromString(x)
		if err != nil {
			return decimal.NullDecimal{}
		}
		return decimal.NullDecimal{Valid: true, Decimal: d}
	default:
		return decimal.NullDecimal{}
	}
}