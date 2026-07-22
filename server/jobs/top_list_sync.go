package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/service"
	"alphahunter/source"
)

// TopListSync is the cron-driven daily pull for the top_list
// table (Phase G17.3). Mirrors ChipDistributionSync's design:
// pull from source.FetchTopList for tradeDate, then write
// through service.TopListService.SyncDaily.
//
// Trade date is the previous trading day (yesterday). The
// eastmoney datacenter publishes the day's top list after the
// close, so a 16:30 cron has the data ready. Picking yesterday
// explicitly (rather than "today") means the row timestamp
// matches the actual trading day, and a holiday Friday still
// gets the Thursday data populated on Saturday morning.
//
// The job is sequential, not concurrent — same DB-side
// politeness rationale as ChipDistributionSync / kline_sync.
// One pass for ~200-500 top-list rows is well under the 5
// minute timeout.
func TopListSync(svc *service.TopListService, src source.Source, db *gorm.DB, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if svc == nil {
			return 0, errors.New("top_list_sync: TopListService not wired")
		}
		if src == nil {
			return 0, errors.New("top_list_sync: source nil")
		}
		// tradeDate is the previous calendar day in Asia/Shanghai.
		// Holidays land on the most recent trading day by virtue of
		// the eastmoney source returning its last known value.
		tradeDate := yesterdayShanghai()

		ctx, cancel := context.WithTimeout(context.Background(), topListSyncTimeout)
		defer cancel()

		rows, err := src.FetchTopList(ctx, tradeDate)
		if err != nil {
			// source.ErrNoData is a normal outcome (no top-list
			// activity that day) — return success-with-0-rows so
			// job_log doesn't show a noisy failed run.
			if errors.Is(err, source.ErrNoData) {
				log.Info("top_list_sync: no data for the date, treating as zero rows",
					zap.Time("trade_date", tradeDate),
				)
				return 0, nil
			}
			return 0, fmt.Errorf("top_list_sync: fetch: %w", err)
		}

		if err := svc.SyncDaily(ctx, tradeDate, rows); err != nil {
			return 0, fmt.Errorf("top_list_sync: sync: %w", err)
		}

		log.Info("top_list_sync: complete",
			zap.Time("trade_date", tradeDate),
			zap.Int("rows", len(rows)),
		)
		return len(rows), nil
	}
}

// topListSyncTimeout caps a single run. 5 minutes is generous
// for ~500 rows; bump the constant (not the cron spec) if you
// ever blow past it.
const topListSyncTimeout = 5 * time.Minute

// yesterdayShanghai returns today's date - 1 day in Asia/Shanghai
// time. Centralised so the cron and the unit test agree on the
// semantics; tests can override the helper if they need a
// specific date.
func yesterdayShanghai() time.Time {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil || shanghai == nil {
		// Minimal containers without tzdata fall back to UTC. The
		// date is still correct (just shifted by 8 hours), and
		// eastmoney's date filter is the same day in either tz.
		shanghai = time.UTC
	}
	now := time.Now().In(shanghai)
	return time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, shanghai)
}
