package jobs

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/source"
)

// QuoteSync pulls live snapshots for all active stocks and inserts
// them as fresh rows in quote_realtime. Designed for per-minute runs
// during trading hours (09:30-11:30 + 13:00-15:00 Asia/Shanghai).
//
// Snapshot semantics: each run produces a new row per (ts_code,
// snapshot_time). The table is intentionally append-only — the
// composite index (ts_code, snapshot_time) lets readers pull "the
// most recent N snapshots for code X". A retention job is out of
// scope for G4.x.
//
// We do NOT use ON CONFLICT here: quote_realtime has no unique
// constraint on (ts_code, snapshot_time) and a snapshot at a given
// time should always be a new row.
//
// Flow:
//  1. Read all active ts_codes from stock.
//  2. Single batched source.FetchQuoteRealtime call (the source
//     chunks internally per its own limits).
//  3. Stamp snapshot_time = now, bulk insert.
//
// On source error we return the error so job_log marks failed — quotes
// are time-critical and a missed minute is operationally meaningful.
func QuoteSync(src source.Source, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		var codes []string
		if err := db.WithContext(ctx).
			Model(&model.Stock{}).
			Where("is_active = ?", 1).
			Pluck("ts_code", &codes).Error; err != nil {
			return 0, fmt.Errorf("quote_sync: list codes: %w", err)
		}
		if len(codes) == 0 {
			log.Warn("quote_sync: no active stocks in catalog")
			return 0, nil
		}

		log.Info("quote_sync: fetching", zap.Int("codes", len(codes)))
		snapshots, err := src.FetchQuoteRealtime(ctx, codes)
		if err != nil {
			return 0, fmt.Errorf("quote_sync: fetch: %w", err)
		}
		clean, rejected, qualityErr := cleanQuotes(snapshots, codes)
		if qualityErr != nil {
			return 0, fmt.Errorf("quote_sync: quality gate: %w", qualityErr)
		}
		log.Info("quote_sync: quality accepted", zap.Int("count", len(clean)), zap.Int("rejected", rejected))

		// Stamp snapshot_time = now so every row in this run shares the
		// same wall-clock time. Using UTC keeps cross-region comparisons
		// sane; callers filter by Asia/Shanghai at read time.
		now := time.Now().UTC()
		for i := range clean {
			clean[i].SnapshotTime = now
		}

		res := db.WithContext(ctx).CreateInBatches(clean, quoteBatchSize)
		if res.Error != nil {
			return 0, fmt.Errorf("quote_sync: insert: %w", res.Error)
		}

		log.Info("quote_sync: done",
			zap.Int("rows_affected", int(res.RowsAffected)),
			zap.Time("snapshot_time", now),
		)
		return int(res.RowsAffected), nil
	}
}

// quoteBatchSize caps per-INSERT batch size for quote snapshots.
// 200 is the typical sweet spot for SQLite/MySQL — large enough to
// keep request counts low, small enough to keep memory bounded.
const quoteBatchSize = 200
