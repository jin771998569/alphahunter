package jobs

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/service"
)

// autoTradeSyncTimeout caps one tick of the auto_trade_sync job.
//
// At ~100ms/Execute (mock LLM + paper-trade pipeline) × 200
// hot codes worst case = 20s; we give it 2 minutes for safety
// margin (real LLM could slow the parent ai_pick_sync that
// ran minutes earlier; local mysql latency spikes; etc.).
const autoTradeSyncTimeout = 2 * time.Minute

// AutoTradeUserID is the hardcoded recipient of paper-trade
// transactions in G20.0. The G7.8 seed creates user id=1
// (admin); running the auto-trade on the dev watchlist user
// keeps the paper portfolio owner the same as the watchlist
// owner so the G20.x win-rate analyst can correlate "this
// LLM signal came from user X's watchlist → user X's paper
// portfolio should be the test bed".
//
// Future: walk the user table to fan out per-user paper
// portfolios. G20.0 keeps it single-user for simplicity
// (the watchlist is a global per-user-1 set, and the
// multi-user path needs an "AI 模拟盘 per user" config knob).
const AutoTradeUserID int64 = 1

// AutoTradeSync is the cron-driven driver for
// service.AutoTradeService (Phase G20.2). Walks every
// ai_pick row generated for today, calls Execute on each,
// and accumulates the per-pick outcome counts.
//
// Pipeline:
//
//	ai_pick (today) → for each pick:
//	  AutoTradeService.Execute(pick, userID=1)
//	    → dedup check, action filter, EnsurePaperPortfolio,
//	      fetch quote, compute shares, TransactionService.Record
//	  → count by Action: buy / sell / hold / skipped / duplicate
//
// Phase G20.2 scope:
//   - sequential; one Execute per pick, no fan-out
//   - per-pick failure is logged + skipped (one bad pick
//     doesn't fail the whole tick); JobLog status remains
//     success-with-N-rows where N = buys + sells (the
//     "actionable" rows)
//   - picks for asOf=today (server's UTC date); re-running
//     the same day is idempotent (the dedup short-circuit
//     in Execute kicks in for already-executed picks)
//   - "hold" picks count as successes (the pipeline ran
//     cleanly) but contribute 0 transactions; "duplicate"
//     picks likewise contribute 0 but don't fail the tick
//
// Scheduling: post-close 18:30 weekdays. Sits AFTER
// ai_pick_sync 17:30 (picks must exist), daily_analysis
// 18:00 (analysis consumes today's news), and news_sync
// 18:00 (news is "context" for the next-day dashboard). 18:30
// gives all upstream jobs ~30min to settle their DB writes
// before this job reads them. dev verify: enable the cron
// manually and watch the position_transaction table for
// rows with source='auto_ai_pick'.
//
// Why hardcode userID=1: see AutoTradeUserID doc above.
// Future: per-user fanout (G20.x follow-up).
func AutoTradeSync(autoSvc *service.AutoTradeService, aiSvc *service.AIPickService, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if autoSvc == nil {
			return 0, errors.New("auto_trade_sync: AutoTradeService not wired")
		}
		if aiSvc == nil {
			return 0, errors.New("auto_trade_sync: AIPickService not wired (llm providers disabled?)")
		}
		ctx, cancel := context.WithTimeout(context.Background(), autoTradeSyncTimeout)
		defer cancel()

		picks, err := aiSvc.GetByDate(ctx, time.Now())
		if err != nil {
			return 0, err
		}
		if len(picks) == 0 {
			log.Debug("auto_trade_sync: no picks for today, skipping tick")
			return 0, nil
		}

		var (
			buys        int
			sells       int
			holds       int
			skipped     int
			duplicates  int
			failures    int
		)
		for _, pick := range picks {
			// Defensive: if the DB read came back with ID=0
			// (e.g. from a row inserted with the test helper
			// that bypassed auto-increment), skip — Execute
			// can't dedup-track it.
			if pick.ID == 0 {
				log.Warn("auto_trade_sync: pick with id=0, skipping",
					zap.String("ts_code", pick.TSCode),
				)
				skipped++
				continue
			}
			res, err := autoSvc.Execute(ctx, pick, AutoTradeUserID)
			if err != nil {
				// Real DB error from inside Record — surface
				// in the job log as a failure (vs. the
				// "skipped" cases which are by design).
				failures++
				log.Warn("auto_trade_sync: execute failed",
					zap.String("ts_code", pick.TSCode),
					zap.Uint64("pick_id", pick.ID),
					zap.Error(err),
				)
				continue
			}
			switch res.Action {
			case "buy":
				buys++
			case "sell":
				sells++
			case "hold":
				holds++
			case "skipped":
				skipped++
			case "duplicate":
				duplicates++
			default:
				log.Warn("auto_trade_sync: unknown action in result",
					zap.String("action", res.Action),
					zap.Uint64("pick_id", pick.ID),
				)
			}
		}
		// records_affected = the number of actionable
		// transactions we wrote (buys + sells). Holds and
		// skipped and duplicate and failure are "didn't
		// change state" so they don't count toward the
		// "did this tick produce trades" metric.
		written := buys + sells
		log.Info("auto_trade_sync: complete",
			zap.Int("picks", len(picks)),
			zap.Int("buys", buys),
			zap.Int("sells", sells),
			zap.Int("holds", holds),
			zap.Int("skipped", skipped),
			zap.Int("duplicates", duplicates),
			zap.Int("failures", failures),
		)
		return written, nil
	}
}
