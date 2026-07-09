package jobs

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"

	"alphahunter/service"
)

// ForecastBatch is the cron-driven driver for service.ForecastService.
//
// Pipeline:
//
//	stock catalog (where is_active=1)
//	  → forecast_service.RunOnce (per code: features → engine.Predict → delete-prev + insert)
//	  → JobLog row with status=success / records_affected = stats.Processed
//
// Scope (Phase G13.4):
//   - sequential; no fan-out (kline_sync + quote_sync are also
//     sequential for the same source-side politeness reason)
//   - passes the LIVE Asia/Shanghai date as predict_date so the rank
//     query (predict_date desc, confidence desc) keeps a clean daily
//     snapshot boundary
//   - reports stats.Processed as records_affected; the on-screen
//     job_log reads as "what actually made it into prediction this
//     run" rather than "we touched N attempts"
//
// 30 minutes is enough for a daily universe (~5,500 A-shares at
// ~50ms/call on StaticRuntime, ~150ms on a real ONNX CPU). If you
// raise the universe or move to GPU ONNX, revisit this constant —
// jobs.RunWithLogging already swallows the ctx.Err if we exceed it.
//
// When the forecast service is not wired (config.forecast.enabled=false,
// or runtime=onnx on a default-build binary), this job returns ok=false
// from buildJobFunc and is not registered — see initialize/scheduler.go.
func ForecastBatch(svc *service.ForecastService, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("forecast_batch: ForecastService not wired (forecast disabled or runtime unavailable)")
		}
		ctx, cancel := context.WithTimeout(context.Background(), forecastBatchTimeout)
		defer cancel()

		stats, err := svc.RunOnce(ctx)
		if err != nil {
			return 0, err
		}
		// JobLog records_affected should be the real "wins". The Errors
		// bucket was already logged as warns during the run.
		if stats.Errors > 0 {
			log.Warn("forecast_batch: completed with per-code errors",
				zap.Int("errors", stats.Errors),
				zap.Int("skipped", stats.Skipped),
			)
		}
		return stats.Processed, nil
	}
}

// forecastBatchTimeout caps a single batch run. Picked to fit ~5,500
// active A-shares on the deterministic StaticRuntime; growth past
// this should bump the constant, not the per-call context.
const forecastBatchTimeout = 30 * time.Minute
