package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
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

		asOf := time.Now()
		screenResults, err := aiPickScreenResults(db, asOf)
		if err != nil {
			return 0, err
		}
		codes := make([]string, 0, len(screenResults))
		contexts := make(map[string]*service.PickContext, len(screenResults))
		for _, result := range screenResults {
			codes = append(codes, result.TSCode)
			contexts[result.TSCode] = pickContextFromScreenResult(result)
		}
		if len(codes) == 0 {
			codes, err = aiPickSyncCodes(db)
			if err != nil {
				return 0, err
			}
		}
		if len(codes) == 0 {
			log.Debug("ai_pick_sync: no codes to pick, skipping tick")
			return 0, nil
		}

		successes := 0
		failures := 0
		for _, code := range codes {
			row, err := svc.GeneratePick(ctx, service.PickInput{
				TSCode:  code,
				AsOf:    asOf,
				Context: contexts[code],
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
			for _, result := range screenResults {
				if result.TSCode == code {
					_ = db.WithContext(ctx).Model(&model.ScreenResult{}).Where("id = ?", result.ID).Update("ai_pick_id", row.ID).Error
					break
				}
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

func aiPickScreenResults(db *gorm.DB, asOf time.Time) ([]model.ScreenResult, error) {
	if db == nil {
		return nil, errors.New("ai_pick_sync: database is nil")
	}
	start := asOf.Format("2006-01-02")
	end := asOf.AddDate(0, 0, 1).Format("2006-01-02")
	var run model.ScreenRun
	query := db.Where("run_date >= ? AND run_date < ? AND profile = ? AND status = ?", start, end, "swing", "done").Order("id desc").First(&run)
	if query.Error == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if query.Error != nil {
		return nil, fmt.Errorf("ai_pick_sync: load screen run: %w", query.Error)
	}
	var rows []model.ScreenResult
	if err := db.Where("run_id = ? AND entered_ai = ?", run.ID, 1).Order("rank_in_run asc, ts_code asc").Limit(50).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("ai_pick_sync: load screen results: %w", err)
	}
	return rows, nil
}

func pickContextFromScreenResult(result model.ScreenResult) *service.PickContext {
	context := &service.PickContext{FactorScores: map[string]float64{}}
	var factors map[string]float64
	if err := json.Unmarshal(result.FactorScores, &factors); err == nil {
		context.FactorScores = factors
	}
	for key, value := range context.FactorScores {
		context.Evidence = append(context.Evidence, service.PickEvidence{
			Kind: "screen_factor",
			Text: fmt.Sprintf("%s=%.2f", key, value),
			AsOf: result.RunDate.Format("2006-01-02"),
		})
	}
	if len(context.FactorScores) == 0 {
		context.Evidence = append(context.Evidence, service.PickEvidence{Kind: "screen", Text: "筛选因子未提供", AsOf: result.RunDate.Format("2006-01-02")})
	}
	return context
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
