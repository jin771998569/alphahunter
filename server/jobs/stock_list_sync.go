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
		log.Info("stock_list_sync: fetched", zap.Int("count", len(clean)), zap.Int("rejected", rejected))

		// Upsert in batches of 200 (avoid huge SQL with 12k rows).
		result := db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "ts_code"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"symbol", "name", "market", "is_active", "extra", "updated_at",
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
	result := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "ts_code"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"symbol", "name", "market", "is_active", "extra", "updated_at",
		}),
	}).CreateInBatches(clean, 200)
	return int(result.RowsAffected), result.Error
}

// _ keeps the model import alive for any future job that references
// model types directly (compile-time anchor).
var _ = model.JobLog{}
