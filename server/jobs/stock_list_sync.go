package jobs

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/model"
	"alphahunter/source"
)

// StockListSync fetches the full A-share stock catalog from src and
// upserts it into the stock table.
//
// Upsert strategy: ON CONFLICT (ts_code) DO UPDATE for non-key columns
// — symbol / name / market / is_active / extra / updated_at. This
// means re-running the job refreshes prices (via Extra) and corrects
// name changes, without duplicating rows.
//
// Returns records-affected count for job_log.
//
// Scheduled weekly Sunday 00:00 (Asia/Shanghai) in default config.
func StockListSync(src source.Source, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()

		log.Info("stock_list_sync: fetching from source")
		stocks, err := src.FetchStockList(ctx)
		if err != nil {
			return 0, fmt.Errorf("fetch stock list: %w", err)
		}
		clean, rejected, qualityErr := cleanStocks(stocks)
		if qualityErr != nil {
			return 0, fmt.Errorf("stock_list_sync: quality gate: %w", qualityErr)
		}
		clean, err = preserveExistingIndustry(ctx, db, clean)
		if err != nil {
			return 0, fmt.Errorf("stock_list_sync: preserve industry: %w", err)
		}
		log.Info("stock_list_sync: fetched", zap.Int("count", len(clean)), zap.Int("rejected", rejected))

		// Upsert in batches of 200 (avoid huge SQL with 12k rows).
		result := db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "ts_code"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"symbol", "name", "industry", "industry_code", "market", "is_active", "extra", "updated_at",
			}),
		}).CreateInBatches(clean, 200)

		if result.Error != nil {
			return 0, fmt.Errorf("upsert stock list: %w", result.Error)
		}
		log.Info("stock_list_sync: upserted",
			zap.Int64("rows_affected", result.RowsAffected),
		)
		return int(result.RowsAffected), nil
	}
}

// StockListSyncOnce is a one-shot helper used by tests and the optional
// warmup_on_start flag. Same logic as StockListSync but invoked
// directly rather than wrapped in RunWithLogging.
func StockListSyncOnce(ctx context.Context, src source.Source, db *gorm.DB, log *zap.Logger) (int, error) {
	stocks, err := src.FetchStockList(ctx)
	if err != nil {
		return 0, err
	}
	clean, _, qualityErr := cleanStocks(stocks)
	if qualityErr != nil {
		return 0, qualityErr
	}
	clean, err = preserveExistingIndustry(ctx, db, clean)
	if err != nil {
		return 0, err
	}
	result := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "ts_code"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"symbol", "name", "industry", "industry_code", "market", "is_active", "extra", "updated_at",
		}),
	}).CreateInBatches(clean, 200)
	return int(result.RowsAffected), result.Error
}

// BackfillStockIndustry updates only rows with a valid source classification.
// Missing classifications are counted as warnings and never clear an existing
// value, which makes a partial upstream response safe to re-run.
func BackfillStockIndustry(ctx context.Context, db *gorm.DB, rows []model.Stock) (updated, warnings int, err error) {
	for _, row := range rows {
		if !row.IndustryCode.Valid || row.IndustryCode.String == "" || !row.Industry.Valid || row.Industry.String == "" {
			warnings++
			continue
		}
		result := db.WithContext(ctx).Model(&model.Stock{}).
			Where("ts_code = ?", row.TSCode).
			Updates(map[string]any{
				"industry":      row.Industry,
				"industry_code": row.IndustryCode,
				"updated_at":    time.Now(),
			})
		if result.Error != nil {
			return updated, warnings, result.Error
		}
		if result.RowsAffected == 0 {
			warnings++
			continue
		}
		updated += int(result.RowsAffected)
	}
	return updated, warnings, nil
}

func preserveExistingIndustry(ctx context.Context, db *gorm.DB, stocks []model.Stock) ([]model.Stock, error) {
	if len(stocks) == 0 {
		return stocks, nil
	}
	var existing []model.Stock
	if err := db.WithContext(ctx).Select("ts_code", "industry", "industry_code").Find(&existing).Error; err != nil {
		return nil, err
	}
	byCode := make(map[string]model.Stock, len(existing))
	for _, row := range existing {
		byCode[row.TSCode] = row
	}
	for i := range stocks {
		old, ok := byCode[stocks[i].TSCode]
		if !ok {
			continue
		}
		if !stocks[i].Industry.Valid && old.Industry.Valid {
			stocks[i].Industry = old.Industry
		}
		if !stocks[i].IndustryCode.Valid && old.IndustryCode.Valid {
			stocks[i].IndustryCode = old.IndustryCode
		}
	}
	return stocks, nil
}

// _ keeps the model import alive for any future job that references
// model types directly (compile-time anchor).
var _ = model.JobLog{}
