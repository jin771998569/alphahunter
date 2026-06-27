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

// KlineSync pulls end-of-day bars for every active stock and upserts
// them into kline_daily. Designed for a daily 16:30 Asia/Shanghai
// run — after the close — to capture today's bars.
//
// Upsert strategy: ON CONFLICT (ts_code, trade_date) DO UPDATE.
// The MySQL schema has a UNIQUE constraint on (ts_code, trade_date)
// inherited from the legacy Python migration; SQLite tests create an
// equivalent unique index in setup_test.go so this clause works
// against both.
//
// Flow:
//  1. Read all ts_codes from the `stock` table.
//  2. Batch-fetch 50 codes at a time over the last 30 days.
//  3. Upsert per-batch rows into kline_daily.
//
// On any batch failure we log and continue (so one bad code does not
// poison the whole run); we still return total rows affected so
// job_log sees the real number.
//
// Returns total rows affected for job_log.
func KlineSync(src source.Source, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()

		// 1. Pull the catalog.
		var codes []string
		if err := db.WithContext(ctx).
			Model(&model.Stock{}).
			Where("is_active = ?", 1).
			Order("ts_code asc").
			Pluck("ts_code", &codes).Error; err != nil {
			return 0, fmt.Errorf("kline_sync: list stock ts_codes: %w", err)
		}
		if len(codes) == 0 {
			log.Warn("kline_sync: no active stocks in catalog (run stock_list_sync first?)")
			return 0, nil
		}
		log.Info("kline_sync: starting",
			zap.Int("stocks", len(codes)),
			zap.Int("batch_size", klineBatchSize),
		)

		// 2. Window: last 30 calendar days. End = now (so we capture today's bar
		//    even before midnight).
		end := time.Now()
		start := end.AddDate(0, 0, -klineLookbackDays)

		totalUpserted := 0
		totalBatches := 0
		for i := 0; i < len(codes); i += klineBatchSize {
			endIdx := i + klineBatchSize
			if endIdx > len(codes) {
				endIdx = len(codes)
			}
			batch := codes[i:endIdx]
			totalBatches++

			rows, fetchErr := fetchKlineForBatch(ctx, src, batch, start, end)
			if fetchErr != nil {
				// Best-effort: log and move on. The job's job_log will still
				// reflect partial success.
				log.Warn("kline_sync: batch fetch failed",
					zap.Int("batch_idx", totalBatches),
					zap.Int("batch_size", len(batch)),
					zap.Error(fetchErr),
				)
				continue
			}
			if len(rows) == 0 {
				continue
			}

			res := db.WithContext(ctx).Clauses(clause.OnConflict{
				Columns: []clause.Column{
					{Name: "ts_code"},
					{Name: "trade_date"},
				},
				DoUpdates: clause.AssignmentColumns([]string{
					"open", "high", "low", "close", "pre_close",
					"change_pct", "vol", "amount", "turnover_rate", "adj_factor",
				}),
			}).Create(rows)
			if res.Error != nil {
				log.Warn("kline_sync: batch upsert failed",
					zap.Int("batch_idx", totalBatches),
					zap.Int("batch_size", len(batch)),
					zap.Error(res.Error),
				)
				continue
			}
			totalUpserted += int(res.RowsAffected)
		}

		log.Info("kline_sync: done",
			zap.Int("batches", totalBatches),
			zap.Int("rows_affected", totalUpserted),
		)
		return totalUpserted, nil
	}
}

// fetchKlineForBatch calls src.FetchKlineDaily for each code in the
// batch sequentially. We don't fan out in parallel because the source
// layer (akshare HTTP) is rate-limited; sequential keeps us polite.
//
// On a per-code error we log + skip so the batch as a whole stays
// useful. Returns the flattened row slice.
func fetchKlineForBatch(
	ctx context.Context,
	src source.Source,
	codes []string,
	start, end time.Time,
) ([]model.KlineDaily, error) {
	// If the source supports batch fetch in one call, we'd use that —
	// our interface doesn't, so iterate.
	all := make([]model.KlineDaily, 0, len(codes)*16)
	for _, code := range codes {
		rows, err := src.FetchKlineDaily(ctx, code, start, end)
		if err != nil {
			// Best-effort: skip the failing code.
			continue
		}
		all = append(all, rows...)
	}
	return all, nil
}

// klineBatchSize is the per-call batch size. 50 is a balance between
// request count and source rate limits (~6 requests/sec for akshare).
const klineBatchSize = 50

// klineLookbackDays is how many days back we pull on each run. 30
// covers weekends / holidays and gives the service write-back path
// something to find on DB-miss.
const klineLookbackDays = 30
