package jobs

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/model"
)

func upsertFinancialBalance(ctx context.Context, db *gorm.DB, rows []model.FinancialBalance) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	res := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "ts_code"}, {Name: "report_date"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"total_assets", "total_liab", "total_equity", "equity_parent", "debt_ratio",
		}),
	}).Create(&rows)
	return int(res.RowsAffected), res.Error
}

func upsertFinancialCashflow(ctx context.Context, db *gorm.DB, rows []model.FinancialCashflow) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	res := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "ts_code"}, {Name: "report_date"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"cfo", "cfi", "cff",
		}),
	}).Create(&rows)
	return int(res.RowsAffected), res.Error
}

func upsertFinancialIncome(ctx context.Context, db *gorm.DB, rows []model.FinancialIncome) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	res := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "ts_code"}, {Name: "report_date"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"announce_date", "total_revenue", "revenue", "op_cost", "op_profit",
			"total_profit", "net_profit", "np_parent", "np_parent_yoy", "eps",
		}),
	}).Create(&rows)
	return int(res.RowsAffected), res.Error
}

func upsertFinancialIndicator(ctx context.Context, db *gorm.DB, rows []model.FinancialIndicator) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	res := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "ts_code"}, {Name: "report_date"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"roe", "roa", "gross_margin", "net_margin", "debt_ratio",
			"current_ratio", "pe_ttm", "pb", "ps_ttm", "dividend_yield",
		}),
	}).Create(&rows)
	return int(res.RowsAffected), res.Error
}
