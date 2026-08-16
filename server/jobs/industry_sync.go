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

// IndustrySync refreshes the industry classification tree (`industry`)
// from src. Designed for weekly Monday 01:00 Asia/Shanghai runs — the
// 申万 / 中证 hierarchy is mostly stable, with renames every few
// quarters.
//
// Upsert strategy: ON CONFLICT (code) DO UPDATE. industry.code has
// uniqueIndex in the Go model (mirrors alembic's `unique=True`).
//
// Levels in the tree (1=root, 2=mid, 3=leaf) are preserved across
// refreshes; re-runs update the `name` (and parent_code) without
// losing the `level` designation.
//
// Returns total rows affected for job_log.
func IndustrySync(src source.Source, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		log.Info("industry_sync: fetching from source")
		rows, err := src.FetchIndustryList(ctx)
		if err != nil {
			return 0, fmt.Errorf("industry_sync: fetch: %w", err)
		}
		clean, rejected, qualityErr := cleanIndustries(rows)
		if qualityErr != nil {
			return 0, fmt.Errorf("industry_sync: quality gate: %w", qualityErr)
		}
		log.Info("industry_sync: fetched", zap.Int("count", len(clean)), zap.Int("rejected", rejected))

		res := db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "code"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"name", "level", "parent_code",
			}),
		}).Create(clean)
		if res.Error != nil {
			return 0, fmt.Errorf("industry_sync: upsert: %w", res.Error)
		}

		log.Info("industry_sync: done",
			zap.Int64("rows_affected", res.RowsAffected),
		)
		return int(res.RowsAffected), nil
	}
}
