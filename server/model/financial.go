package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// All financial tables share:
//   - Composite unique key (ts_code, report_date) — prevents duplicate
//     reports for the same period.
//   - decimal(20,4) for monetary amounts, decimal(8,4) for ratios.
//   - report_date is the period-end date (quarterly / annual),
//     announce_date (where present) is when the company filed.

// FinancialBalance mirrors `financial_balance` (8 columns).
//
// Tushare field mapping (tushare pro / balance sheet):
//   total_assets -> total_assets
//   total_liab   -> total_liab
//   total_equity -> total_hldr_eqy_exc_min_int
//   equity_parent -> total_hldr_eqy_inc_min_int
//   debt_ratio   -> debt_to_assets
type FinancialBalance struct {
	ID          int                 `gorm:"column:id;primaryKey;autoIncrement"                                                            json:"id"`
	TSCode      string              `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_fb_code_report,priority:1"                  json:"ts_code"`
	ReportDate  time.Time           `gorm:"column:report_date;type:date;not null;uniqueIndex:uk_fb_code_report,priority:2"             json:"report_date"`
	TotalAssets decimal.NullDecimal `gorm:"column:total_assets;type:decimal(20,4)"                                                       json:"total_assets,omitempty"`
	TotalLiab   decimal.NullDecimal `gorm:"column:total_liab;type:decimal(20,4)"                                                         json:"total_liab,omitempty"`
	TotalEquity decimal.NullDecimal `gorm:"column:total_equity;type:decimal(20,4)"                                                       json:"total_equity,omitempty"`
	EquityParent decimal.NullDecimal `gorm:"column:equity_parent;type:decimal(20,4)"                                                     json:"equity_parent,omitempty"`
	DebtRatio   decimal.NullDecimal `gorm:"column:debt_ratio;type:decimal(8,4)"                                                          json:"debt_ratio,omitempty"`
}

func (FinancialBalance) TableName() string { return "financial_balance" }

// FinancialCashflow mirrors `financial_cashflow` (6 columns).
//
//   cfo -> net_cash_oper_act    (经营活动现金流净额)
//   cfi -> net_cash_inv_act     (投资活动现金流净额)
//   cff -> net_cash_fin_act     (筹资活动现金流净额)
type FinancialCashflow struct {
	ID         int                 `gorm:"column:id;primaryKey;autoIncrement"                                                       json:"id"`
	TSCode     string              `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_fcf_code_report,priority:1"              json:"ts_code"`
	ReportDate time.Time           `gorm:"column:report_date;type:date;not null;uniqueIndex:uk_fcf_code_report,priority:2"        json:"report_date"`
	CFO        decimal.NullDecimal `gorm:"column:cfo;type:decimal(20,4)"                                                            json:"cfo,omitempty"`
	CFI        decimal.NullDecimal `gorm:"column:cfi;type:decimal(20,4)"                                                            json:"cfi,omitempty"`
	CFF        decimal.NullDecimal `gorm:"column:cff;type:decimal(20,4)"                                                            json:"cff,omitempty"`
}

func (FinancialCashflow) TableName() string { return "financial_cashflow" }

// FinancialIncome mirrors `financial_income` (13 columns).
//
// Includes both 营收 (revenue / total_revenue), 营业利润 (op_profit),
// 净利润 (net_profit), and YoY growth metric (np_parent_yoy) plus
// per-share earnings (eps). announce_date is when the company
// published the report (separate from report_date, the period-end).
type FinancialIncome struct {
	ID            int                 `gorm:"column:id;primaryKey;autoIncrement"                                                       json:"id"`
	TSCode        string              `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_fi_code_report,priority:1"             json:"ts_code"`
	ReportDate    time.Time           `gorm:"column:report_date;type:date;not null;uniqueIndex:uk_fi_code_report,priority:2"       json:"report_date"`
	AnnounceDate  *time.Time          `gorm:"column:announce_date;type:date"                                                          json:"announce_date,omitempty"`
	TotalRevenue  decimal.NullDecimal `gorm:"column:total_revenue;type:decimal(20,4)"                                                  json:"total_revenue,omitempty"`
	Revenue       decimal.NullDecimal `gorm:"column:revenue;type:decimal(20,4)"                                                       json:"revenue,omitempty"`
	OpCost        decimal.NullDecimal `gorm:"column:op_cost;type:decimal(20,4)"                                                      json:"op_cost,omitempty"`
	OpProfit      decimal.NullDecimal `gorm:"column:op_profit;type:decimal(20,4)"                                                     json:"op_profit,omitempty"`
	TotalProfit   decimal.NullDecimal `gorm:"column:total_profit;type:decimal(20,4)"                                                  json:"total_profit,omitempty"`
	NetProfit     decimal.NullDecimal `gorm:"column:net_profit;type:decimal(20,4)"                                                    json:"net_profit,omitempty"`
	NPParent      decimal.NullDecimal `gorm:"column:np_parent;type:decimal(20,4)"                                                     json:"np_parent,omitempty"`
	NPParentYoY   decimal.NullDecimal `gorm:"column:np_parent_yoy;type:decimal(8,4)"                                                  json:"np_parent_yoy,omitempty"`
	EPS           decimal.NullDecimal `gorm:"column:eps;type:decimal(10,4)"                                                           json:"eps,omitempty"`
}

func (FinancialIncome) TableName() string { return "financial_income" }

// FinancialIndicator mirrors `financial_indicator` (12 columns).
//
// Pre-computed ratios: profitability (roe / roa / gross_margin /
// net_margin), leverage (debt_ratio / current_ratio), valuation
// (pe_ttm / pb / ps_ttm) and dividend_yield.
type FinancialIndicator struct {
	ID            int                 `gorm:"column:id;primaryKey;autoIncrement"                                                  json:"id"`
	TSCode        string              `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_find_code_report,priority:1"        json:"ts_code"`
	ReportDate    time.Time           `gorm:"column:report_date;type:date;not null;uniqueIndex:uk_find_code_report,priority:2"  json:"report_date"`
	ROE           decimal.NullDecimal `gorm:"column:roe;type:decimal(8,4)"                                                        json:"roe,omitempty"`
	ROA           decimal.NullDecimal `gorm:"column:roa;type:decimal(8,4)"                                                        json:"roa,omitempty"`
	GrossMargin   decimal.NullDecimal `gorm:"column:gross_margin;type:decimal(8,4)"                                               json:"gross_margin,omitempty"`
	NetMargin     decimal.NullDecimal `gorm:"column:net_margin;type:decimal(8,4)"                                                 json:"net_margin,omitempty"`
	DebtRatio     decimal.NullDecimal `gorm:"column:debt_ratio;type:decimal(8,4)"                                                 json:"debt_ratio,omitempty"`
	CurrentRatio  decimal.NullDecimal `gorm:"column:current_ratio;type:decimal(8,4)"                                              json:"current_ratio,omitempty"`
	PeTTM         decimal.NullDecimal `gorm:"column:pe_ttm;type:decimal(10,4)"                                                     json:"pe_ttm,omitempty"`
	PB            decimal.NullDecimal `gorm:"column:pb;type:decimal(8,4)"                                                         json:"pb,omitempty"`
	PsTTM         decimal.NullDecimal `gorm:"column:ps_ttm;type:decimal(10,4)"                                                    json:"ps_ttm,omitempty"`
	DividendYield decimal.NullDecimal `gorm:"column:dividend_yield;type:decimal(8,4)"                                              json:"dividend_yield,omitempty"`
}

func (FinancialIndicator) TableName() string { return "financial_indicator" }