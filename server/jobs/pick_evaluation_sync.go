package jobs

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"

	"alphahunter/service"
)

func PickEvaluationSync(svc *service.PickEvaluationService, log *zap.Logger) func() (int, error) {
	if log == nil {
		log = zap.NewNop()
	}
	return func() (int, error) {
		if svc == nil {
			return 0, fmt.Errorf("pick_evaluation_sync: service is nil")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		count, warnings, err := svc.Backfill(ctx, time.Now().UTC())
		if err != nil {
			return count, err
		}
		log.Info("pick_evaluation_sync: complete", zap.Int("created", count), zap.Int("warnings", len(warnings)))
		return count, nil
	}
}
