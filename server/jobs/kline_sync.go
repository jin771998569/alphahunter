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
//  2. Batch-fetch 50 codes at a time over the last 180 days.
//  3. Upsert per-batch rows into kline_daily.
//
// Per-symbol failures do not prevent successful rows from being
// persisted, but the final error remains non-nil so job_log records a
// truthful failed status alongside the partial row count.
//
// Returns total rows affected for job_log.
func KlineSync(src source.Source, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		ctx, cancel := context.WithTimeout(context.Background(), klineSyncTimeout)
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

		// 2. Window: last 180 calendar days. End = now (so we capture today's bar
		//    even before midnight).
		end := time.Now()
		start := end.AddDate(0, 0, -klineLookbackDays)

		totalUpserted := 0
		totalBatches := 0
		totalFailed := 0
		var firstErr error
		pacer := &klineRequestPacer{}
		for i := 0; i < len(codes); i += klineBatchSize {
			endIdx := i + klineBatchSize
			if endIdx > len(codes) {
				endIdx = len(codes)
			}
			batch := codes[i:endIdx]
			totalBatches++

			fetchResult := fetchKlineForBatch(ctx, src, batch, start, end, pacer)
			totalFailed += fetchResult.failed
			if firstErr == nil && fetchResult.firstErr != nil {
				firstErr = fetchResult.firstErr
			}
			if len(fetchResult.rows) == 0 {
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
			}).Create(fetchResult.rows)
			if res.Error != nil {
				log.Warn("kline_sync: batch upsert failed",
					zap.Int("batch_idx", totalBatches),
					zap.Int("batch_size", len(batch)),
					zap.Error(res.Error),
				)
				totalFailed += fetchResult.succeeded
				if firstErr == nil {
					firstErr = fmt.Errorf("persist batch %d: %w", totalBatches, res.Error)
				}
				continue
			}
			totalUpserted += int(res.RowsAffected)
		}

		log.Info("kline_sync: done",
			zap.Int("batches", totalBatches),
			zap.Int("rows_affected", totalUpserted),
			zap.Int("symbols_failed", totalFailed),
		)
		if totalFailed > 0 {
			return totalUpserted, fmt.Errorf(
				"kline_sync: %d/%d symbols failed: %w",
				totalFailed, len(codes), firstErr,
			)
		}
		return totalUpserted, nil
	}
}

type klineFetchResult struct {
	rows      []model.KlineDaily
	succeeded int
	failed    int
	firstErr  error
}

type klineRequestPacer struct {
	lastCall time.Time
}

func (p *klineRequestPacer) wait(ctx context.Context) error {
	if !p.lastCall.IsZero() {
		remaining := klineRequestInterval - time.Since(p.lastCall)
		if remaining > 0 {
			timer := time.NewTimer(remaining)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	p.lastCall = time.Now()
	return nil
}

// fetchKlineForBatch calls src.FetchKlineDaily for each code in the
// batch sequentially. We don't fan out in parallel because the source
// layer (akshare HTTP) is rate-limited; sequential keeps us polite.
//
// On a per-code error we count + skip so the batch as a whole stays
// useful. The caller persists successful rows and reports aggregate
// failures after all batches have been attempted.
func fetchKlineForBatch(
	ctx context.Context,
	src source.Source,
	codes []string,
	start, end time.Time,
	pacer *klineRequestPacer,
) klineFetchResult {
	// If the source supports batch fetch in one call, we'd use that —
	// our interface doesn't, so iterate.
	result := klineFetchResult{
		rows: make([]model.KlineDaily, 0, len(codes)*16),
	}
	for idx, code := range codes {
		if err := pacer.wait(ctx); err != nil {
			result.failed += len(codes) - idx
			if result.firstErr == nil {
				result.firstErr = err
			}
			break
		}
		rows, err := src.FetchKlineDaily(ctx, code, start, end)
		if err != nil {
			result.failed++
			if result.firstErr == nil {
				result.firstErr = err
			}
			continue
		}
		clean, _, qualityErr := cleanKlines(rows, code, start, end)
		if qualityErr != nil {
			result.failed++
			if result.firstErr == nil {
				result.firstErr = qualityErr
			}
			continue
		}
		result.succeeded++
		result.rows = append(result.rows, clean...)
	}
	return result
}

// klineBatchSize is the per-call batch size. 50 is a balance between
// write size and source rate limits (~6 requests/sec for akshare).
const klineBatchSize = 50

// klineLookbackDays is how many calendar days back we pull on each run.
const klineLookbackDays = 180

// klineRequestInterval caps upstream calls at roughly 6.7 requests/sec.
const klineRequestInterval = 150 * time.Millisecond

// klineSyncTimeout leaves enough room to pace a full A-share catalog.
const klineSyncTimeout = 30 * time.Minute
