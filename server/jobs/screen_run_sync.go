package jobs

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"

	"alphahunter/service"
)

// ScreenRunSync runs the default swing profile after industry snapshots are
// available. ScreenService owns the date/profile idempotency key.
func ScreenRunSync(svc *service.ScreenService, log *zap.Logger) func() (int, error) {
	if log == nil {
		log = zap.NewNop()
	}
	return func() (int, error) {
		if svc == nil {
			return 0, fmt.Errorf("screen_run_sync: screen service is nil")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		run, err := svc.Run(ctx, time.Now().UTC(), "swing")
		if err != nil {
			return 0, err
		}
		log.Info("screen_run_sync: complete", zap.Uint64("run_id", run.ID), zap.Int("candidates", run.FilterPassedCount))
		return run.FilterPassedCount, nil
	}
}
