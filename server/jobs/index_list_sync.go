package jobs

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/source"
)

// IndexListSync refreshes the index catalog (`index_basic`) from src.
// Designed for weekly Monday 00:30 Asia/Shanghai runs — the index
// list rarely changes (a few new ones per quarter) so a weekly cadence
// is plenty.
//
// Upsert strategy: ON CONFLICT (ts_code) DO UPDATE. index_basic.ts_code
// has uniqueIndex in the Go model (mirrors alembic's `unique=True`),
// so this works on both MySQL and SQLite.
//
// New indices get inserted; existing rows update their name / market /
// publisher / category / list_date / is_active / extra.
//
// Returns total rows affected for job_log.
func IndexListSync(src source.Source, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		log.Info("index_list_sync: fetching from source")
		rows, err := src.FetchIndexList(ctx)
		if err != nil {
			return 0, fmt.Errorf("index_list_sync: fetch: %w", err)
		}
		clean, rejected, qualityErr := cleanIndexes(rows)
		if qualityErr != nil {
			return 0, fmt.Errorf("index_list_sync: quality gate: %w", qualityErr)
		}
		log.Info("index_list_sync: fetched", zap.Int("count", len(clean)), zap.Int("rejected", rejected))

		res := db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "ts_code"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"name", "market", "publisher", "category",
				"list_date", "is_active",
			}),
		}).Create(clean)
		if res.Error != nil {
			return 0, fmt.Errorf("index_list_sync: upsert: %w", res.Error)
		}

		log.Info("index_list_sync: done",
			zap.Int64("rows_affected", res.RowsAffected),
		)
		return int(res.RowsAffected), nil
	}
}
