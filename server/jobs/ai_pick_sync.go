package jobs

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/service"
)

// aiPickSyncTimeout caps one tick of the ai_pick_sync job.
// At ~5s/call (real LLM with JSONMode) and a watchlist of
// 50 codes, ~250s worst case; we give it 10 minutes for
// safety margin. Mock LLM is < 100ms/call so the mock
// dev path is well under this limit.
const aiPickSyncTimeout = 10 * time.Minute

// AIPickSync is the cron-driven driver for service.AIPickService.
//
// Pipeline:
//
//	watchlist codes ∪ config.depth.hot_codes
//	  → AIPickService.GeneratePick (per code: LLM call → parse → insert)
//	  → JobLog row with status=success / records_affected = N
//
// Phase G19.3 scope:
//   - sequential; one LLM call per code, no fan-out
//   - per-code failure is logged + skipped (one bad code
//     doesn't fail the whole tick); the JobLog status is
//     still success-with-N-rows
//   - picks for asOf=today's local date (the same date the
//     dashboard defaults to)
//   - when the LLM service is not wired (all providers
//     disabled in config.yaml) the job is a no-op and the
//     scheduler skips it via the buildJobFunc ok=false path
//
// Scheduling: post-close 17:30 weekdays (after the G17.3
// top_list_sync at 16:45, G17.3 zt_pool_sync at 17:00, G18
// 盘口 polls, and the G16.3 chip_distribution_sync at 16:45).
// This puts the AI pick right before the G10.3 daily_analysis
// at 18:00 so the daily dashboard has a fresh pick to render.
//
// 30 minutes is enough for ~50-200 hot codes at ~5s/real-LLM
// call; the dev mock is essentially instant.
func AIPickSync(svc *service.AIPickService, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("ai_pick_sync: AIPickService not wired (llm providers disabled?)")
		}
		ctx, cancel := context.WithTimeout(context.Background(), aiPickSyncTimeout)
		defer cancel()

		codes, err := aiPickSyncCodes(db)
		if err != nil {
			return 0, err
		}
		if len(codes) == 0 {
			log.Debug("ai_pick_sync: no codes to pick, skipping tick")
			return 0, nil
		}

		asOf := time.Now()
		successes := 0
		failures := 0
		for _, code := range codes {
			_, err := svc.GeneratePick(ctx, service.PickInput{
				TSCode: code,
				AsOf:   asOf,
			})
			if err != nil {
				// Single-code failure is non-fatal — log
				// and continue. The mock LLM, real LLM
				// transient errors, even LLM rate limits
				// all surface here.
				failures++
				log.Warn("ai_pick_sync: generate failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			successes++
		}
		log.Info("ai_pick_sync: complete",
			zap.Int("codes", len(codes)),
			zap.Int("successes", successes),
			zap.Int("failures", failures),
		)
		return successes, nil
	}
}

// aiPickSyncCodes returns the watchlist ∪ config hot_codes
// set, deduplicated. Mirrors the G18.3 hotCodes function but
// is named differently to keep the ai-pick job's semantics
// independent (one is "polling targets", the other is "AI
// pick targets"; they happen to share the same set today but
// may diverge in a future phase).
func aiPickSyncCodes(db *gorm.DB) ([]string, error) {
	return hotCodes(db)
}
