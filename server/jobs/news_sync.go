package jobs

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/service"
)

// newsSyncTimeout caps one tick of the news_sync job.
// At ~2s/call (eastmoney search-API is fast for public
// searches) × 50-200 hot codes × 1 provider (eastmoney
// only for now; future sina / weibo × N), 100s worst
// case. We give it 5 minutes for safety margin on the
// first tick after a fresh deploy (cold cache + warmup).
const newsSyncTimeout = 5 * time.Minute

// newsSyncFetchLimit caps how many articles we ask each
// provider to return per code. 30 is a generous window
// for a single stock's news in a day; the unique index
// dedups the rest, so going higher just wastes bandwidth
// for marginal coverage.
const newsSyncFetchLimit = 30

// NewsSync is the cron-driven driver for the news / 公告流
// persistence layer (Phase G21.2). Walks the watchlist
// ∪ config.Depth.HotCodes (same set the G18.3 hot tier
// + G19.3 ai_pick_sync use), fetches news from each
// registered provider, scores sentiment via the G10.6
// word-list scorer, and persists via NewsService.UpsertBatch.
//
// Pipeline:
//
//	aiPickSyncCodes(db) → for each code:
//	  for each news.Provider in agg.Providers():
//	    items, _ := p.Fetch(ctx, code, since, newsSyncFetchLimit)
//	    for each item:
//	      sentiment := service.ScoreSentiment(item.Title + item.Summary)
//	      row := service.FromProviderItem(code, item, sentiment, "")
//	      rows = append(rows, row)
//	  NewsService.UpsertBatch(ctx, rows)
//
// Phase G21.2 scope:
//   - sequential; one Fetch per (code, provider) per tick
//   - per-(code, provider) failure is logged + skipped
//     (one bad upstream doesn't fail the whole tick);
//     the JobLog status is still success-with-N-rows
//   - since = now - 7d. The fetch is a sliding window;
//     re-fetches of the same article are deduped at
//     the unique index (G21.0 design)
//   - the cron runs once per weekday post-close
//     (see config.yaml). Weekend / holiday runs are
//     no-ops at the source level (eastmoney returns
//     empty on non-trading days for some codes)
//
// Scheduling: post-close 18:00 weekdays. Sits AFTER
// daily_analysis (G10.3) at 18:00 — news is the
// "freshest context" for the analysis prompt, so we
// fetch first, then run daily_analysis which will
// include today's news in the LLM context. (Future:
// invert the order if the news fetch starts taking
// >2 min.)
func NewsSync(svc *service.NewsService, agg *service.NewsAggregator, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("news_sync: NewsService not wired")
		}
		if agg == nil {
			return 0, errors.New("news_sync: NewsAggregator not wired (config.news.enabled=false?)")
		}
		ctx, cancel := context.WithTimeout(context.Background(), newsSyncTimeout)
		defer cancel()

		codes, err := aiPickSyncCodes(db)
		if err != nil {
			return 0, err
		}
		if len(codes) == 0 {
			log.Debug("news_sync: no codes to fetch, skipping tick")
			return 0, nil
		}

		providers := agg.Providers()
		if len(providers) == 0 {
			return 0, errors.New("news_sync: aggregator has 0 providers")
		}

		since := time.Now().AddDate(0, 0, -7)
		totalRows := 0
		successes := 0
		failures := 0
		for _, code := range codes {
			for _, p := range providers {
				items, err := p.Fetch(ctx, code, since, newsSyncFetchLimit)
				if err != nil {
					failures++
					log.Warn("news_sync: provider fetch failed",
						zap.String("ts_code", code),
						zap.String("provider", p.Name()),
						zap.Error(err),
					)
					continue
				}
				if len(items) == 0 {
					continue
				}
				rows := make([]model.News, 0, len(items))
				for _, item := range items {
					sentiment := service.ScoreSentiment(item.Title + " " + item.Summary)
					rows = append(rows, service.FromProviderItem(code, item, sentiment, ""))
				}
				if err := svc.UpsertBatch(ctx, rows); err != nil {
					failures++
					log.Warn("news_sync: upsert failed",
						zap.String("ts_code", code),
						zap.String("provider", p.Name()),
						zap.Error(err),
					)
					continue
				}
				successes++
				totalRows += len(rows)
			}
		}
		log.Info("news_sync: complete",
			zap.Int("codes", len(codes)),
			zap.Int("providers", len(providers)),
			zap.Int("successes", successes),
			zap.Int("failures", failures),
			zap.Int("rows", totalRows),
		)
		return totalRows, nil
	}
}
