package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"alphahunter/model"
)

// FinancialService serves the G5 fundamental-data API. Read-only,
// all queries scoped by ts_code + report_date.
//
// Tables involved:
//   financial_balance   — total_assets / total_liab / total_equity / debt_ratio
//   financial_cashflow  — cfo / cfi / cff
//   financial_income    — total_revenue / revenue / op_profit / net_profit /
//                         np_parent / np_parent_yoy / eps / announce_date
//   financial_indicator  — roe / roa / gross_margin / net_margin / debt_ratio /
//                         current_ratio / pe_ttm / pb / ps_ttm / dividend_yield
//
// All four tables share composite unique key (ts_code, report_date)
// so each Snapshot() does 4 indexed point reads.
type FinancialService struct {
	db  *gorm.DB
	log interface{ Info(string, ...interface{}) } // zap shim — log is optional
}

// NewFinancialService wires the service.
func NewFinancialService(db *gorm.DB) *FinancialService {
	if db == nil {
		panic("service.FinancialService: db is required")
	}
	return &FinancialService{db: db}
}

// Snapshot returns the latest financial report bundle for tsCode
// across all 4 tables (one row per table, all on the same
// report_date). Returns ErrNotFound if no data is available —
// typically because the G5 financial sync job hasn't run yet.
func (s *FinancialService) Snapshot(ctx context.Context, tsCode string) (*FinancialSnapshot, error) {
	if err := ValidateTsCode(tsCode); err != nil {
		return nil, err
	}
	out := &FinancialSnapshot{TSCode: tsCode}

	var bal model.FinancialBalance
	if err := s.db.WithContext(ctx).Where("ts_code = ?", tsCode).
		Order("report_date desc").First(&bal).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Wrap("FinancialService:Snapshot:balance", err)
		}
	} else {
		out.ReportDate = bal.ReportDate.Format("2006-01-02")
		out.Balance = balanceToMap(bal)
	}

	var cf model.FinancialCashflow
	if err := s.db.WithContext(ctx).Where("ts_code = ?", tsCode).
		Order("report_date desc").First(&cf).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Wrap("FinancialService:Snapshot:cashflow", err)
		}
	} else {
		out.Cashflow = cashflowToMap(cf)
		if out.ReportDate == "" {
			out.ReportDate = cf.ReportDate.Format("2006-01-02")
		}
	}

	var inc model.FinancialIncome
	if err := s.db.WithContext(ctx).Where("ts_code = ?", tsCode).
		Order("report_date desc").First(&inc).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Wrap("FinancialService:Snapshot:income", err)
		}
	} else {
		out.Income = incomeToMap(inc)
		if out.ReportDate == "" {
			out.ReportDate = inc.ReportDate.Format("2006-01-02")
		}
		if inc.AnnounceDate != nil {
			t := inc.AnnounceDate.Format("2006-01-02")
			out.AnnounceDate = &t
		}
	}

	var ind model.FinancialIndicator
	if err := s.db.WithContext(ctx).Where("ts_code = ?", tsCode).
		Order("report_date desc").First(&ind).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Wrap("FinancialService:Snapshot:indicator", err)
		}
	} else {
		out.Indicator = indicatorToMap(ind)
		if out.ReportDate == "" {
			out.ReportDate = ind.ReportDate.Format("2006-01-02")
		}
	}

	if out.ReportDate == "" {
		return nil, Wrap("FinancialService:Snapshot:"+tsCode, ErrNotFound)
	}
	return out, nil
}

// History returns the last `limit` income-statement reports for
// tsCode, newest first. Limit defaults to 20, capped at 100.
func (s *FinancialService) History(ctx context.Context, tsCode string, limit int) ([]FinancialHistoryItem, error) {
	if err := ValidateTsCode(tsCode); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	var rows []model.FinancialIncome
	if err := s.db.WithContext(ctx).Where("ts_code = ?", tsCode).
		Order("report_date desc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, Wrap("FinancialService:History", err)
	}
	out := make([]FinancialHistoryItem, 0, len(rows))
	for _, r := range rows {
		item := FinancialHistoryItem{
			ReportDate:  r.ReportDate.Format("2006-01-02"),
			TotalRevenue: nullDecimalToFloat(r.TotalRevenue),
			Revenue:      nullDecimalToFloat(r.Revenue),
			OpProfit:     nullDecimalToFloat(r.OpProfit),
			NetProfit:    nullDecimalToFloat(r.NetProfit),
			NPParent:     nullDecimalToFloat(r.NPParent),
			NPParentYoY:  nullDecimalToFloat(r.NPParentYoY),
			EPS:          nullDecimalToFloat(r.EPS),
		}
		if r.AnnounceDate != nil {
			t := r.AnnounceDate.Format("2006-01-02")
			item.AnnounceDate = &t
		}
		out = append(out, item)
	}
	return out, nil
}

// -----------------------------------------------------------------------------
// DTOs
// -----------------------------------------------------------------------------

// FinancialSnapshot bundles one period's data across the 4 tables.
// Maps use snake_case keys to match what the frontend's
// `FinancialSnapshot` interface expects.
type FinancialSnapshot struct {
	TSCode      string                 `json:"ts_code"`
	ReportDate  string                 `json:"report_date"`
	AnnounceDate *string               `json:"announce_date,omitempty"`
	Balance     map[string]float64     `json:"balance"`
	Income      map[string]float64     `json:"income"`
	Cashflow    map[string]float64     `json:"cashflow"`
	Indicator   map[string]float64     `json:"indicator"`
}

// FinancialHistoryItem is one row of the income-history view.
type FinancialHistoryItem struct {
	ReportDate  string   `json:"report_date"`
	AnnounceDate *string `json:"announce_date,omitempty"`
	TotalRevenue float64  `json:"total_revenue"`
	Revenue     float64  `json:"revenue"`
	OpProfit    float64  `json:"op_profit"`
	NetProfit   float64  `json:"net_profit"`
	NPParent    float64  `json:"np_parent"`
	NPParentYoY float64  `json:"np_parent_yoy"`
	EPS         float64  `json:"eps"`
}

// -----------------------------------------------------------------------------
// Map converters (each table → snake_case key → float64)
// -----------------------------------------------------------------------------

func balanceToMap(b model.FinancialBalance) map[string]float64 {
	return map[string]float64{
		"total_assets":  nullDecimalToFloat(b.TotalAssets),
		"total_liab":    nullDecimalToFloat(b.TotalLiab),
		"total_equity":  nullDecimalToFloat(b.TotalEquity),
		"equity_parent": nullDecimalToFloat(b.EquityParent),
		"debt_ratio":    nullDecimalToFloat(b.DebtRatio),
	}
}

func cashflowToMap(c model.FinancialCashflow) map[string]float64 {
	return map[string]float64{
		"cfo": nullDecimalToFloat(c.CFO),
		"cfi": nullDecimalToFloat(c.CFI),
		"cff": nullDecimalToFloat(c.CFF),
	}
}

func incomeToMap(i model.FinancialIncome) map[string]float64 {
	return map[string]float64{
		"total_revenue":  nullDecimalToFloat(i.TotalRevenue),
		"revenue":        nullDecimalToFloat(i.Revenue),
		"op_cost":        nullDecimalToFloat(i.OpCost),
		"op_profit":      nullDecimalToFloat(i.OpProfit),
		"total_profit":   nullDecimalToFloat(i.TotalProfit),
		"net_profit":     nullDecimalToFloat(i.NetProfit),
		"np_parent":      nullDecimalToFloat(i.NPParent),
		"np_parent_yoy":  nullDecimalToFloat(i.NPParentYoY),
		"eps":            nullDecimalToFloat(i.EPS),
	}
}

func indicatorToMap(i model.FinancialIndicator) map[string]float64 {
	return map[string]float64{
		"roe":            nullDecimalToFloat(i.ROE),
		"roa":            nullDecimalToFloat(i.ROA),
		"gross_margin":   nullDecimalToFloat(i.GrossMargin),
		"net_margin":     nullDecimalToFloat(i.NetMargin),
		"debt_ratio":     nullDecimalToFloat(i.DebtRatio),
		"current_ratio":  nullDecimalToFloat(i.CurrentRatio),
		"pe_ttm":         nullDecimalToFloat(i.PeTTM),
		"pb":             nullDecimalToFloat(i.PB),
		"ps_ttm":         nullDecimalToFloat(i.PsTTM),
		"dividend_yield": nullDecimalToFloat(i.DividendYield),
	}
}

// Ensure time package is imported (used by ReportDate.Format etc. above).
var _ = time.Time{}

// Stubs so an unused import doesn't bite later if a helper is
// refactored away.
var _ = strings.TrimSpace