package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
)

// LargeOrderService is the persistence layer for the large_order
// table (Phase G18.2). Mirrors TopListService's natural-key
// upsert pattern.
//
// Schema note: one row per (ts_code, trade_time, tier) — when
// the upstream emits a per-day aggregate for the 4 tiers
// (主力/大单/中单/小单), the G18.3 poller persists one row per
// tier per day. We upsert on the natural key so a re-poll the
// same day doesn't duplicate rows.
//
// Trade_time in the G18.1 source path is a YYYY-MM-DD
// date (the fund-flow endpoint is daily-aggregated), so the
// "since" param in GetByCode is usually "today midnight" — the
// G18.3 poller will switch to per-fill granularity once a
// per-fill source lands (G18.x follow-up).
type LargeOrderService struct {
	db  *gorm.DB
	log *zap.Logger
}

// NewLargeOrderService wires the service. log may be nil.
func NewLargeOrderService(db *gorm.DB, log *zap.Logger) *LargeOrderService {
	if log == nil {
		log = zap.NewNop()
	}
	return &LargeOrderService{db: db, log: log}
}

// SyncDaily upserts a daily batch of large_order rows. Used
// by jobs.LargeOrderSync. As with TopListService.SyncDaily,
// source.ErrNoData (empty rows) is a normal outcome.
func (s *LargeOrderService) SyncDaily(ctx context.Context, tradeDate time.Time, rows []model.LargeOrder) error {
	if tradeDate.IsZero() {
		return ErrBadRequest
	}
	if len(rows) == 0 {
		return nil
	}
	for i := range rows {
		if err := s.upsertOne(ctx, &rows[i]); err != nil {
			return Wrap(fmt.Sprintf("LargeOrder.SyncDaily:upsert %s/%s: %v", rows[i].TSCode, rows[i].Tier, err), ErrInternal)
		}
	}
	s.log.Info("large_order sync complete",
		zap.Time("trade_date", tradeDate),
		zap.Int("rows", len(rows)),
	)
	return nil
}

// upsertOne inserts the row, or updates the existing one if
// the natural key (ts_code, trade_time, tier) matches. This
// keeps a re-poll of the same day idempotent at the row level
// — a new poll with a corrected amount will overwrite, not
// duplicate.
func (s *LargeOrderService) upsertOne(ctx context.Context, row *model.LargeOrder) error {
	var existing model.LargeOrder
	err := s.db.WithContext(ctx).
		Where("ts_code = ? AND trade_time = ? AND tier = ?",
			row.TSCode, row.TradeTime, row.Tier).
		First(&existing).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return s.db.WithContext(ctx).Create(row).Error
	case err != nil:
		return err
	}
	row.ID = existing.ID
	row.CreatedAt = existing.CreatedAt
	return s.db.WithContext(ctx).Save(row).Error
}

// GetByCode returns the most recent `days` daily snapshots for
// tsCode, oldest first. days defaults to 1 (today only) and
// is clamped to [1, 365] — the table is daily-aggregated so
// anything beyond 365 days is unlikely to be useful and risks
// a large result set.
func (s *LargeOrderService) GetByCode(ctx context.Context, tsCode string, days int) ([]model.LargeOrder, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if days <= 0 {
		days = 1
	}
	if days > 365 {
		days = 365
	}
	// Subquery for the most recent N distinct trade_times, then
	// fetch all rows in those times. Same pattern as
	// top_list_service.GetByCode.
	var rows []model.LargeOrder
	err := s.db.WithContext(ctx).
		Table("large_order AS t").
		Select("t.*").
		Where("t.ts_code = ?", tsCode).
		Where("t.trade_time IN (?)", s.db.Table("large_order").
			Select("DISTINCT trade_time").
			Where("ts_code = ?", tsCode).
			Order("trade_time desc").
			Limit(days),
		).
		Order("t.trade_time asc, t.tier asc").
		Find(&rows).Error
	if err != nil {
		return nil, Wrap(fmt.Sprintf("LargeOrder.GetByCode: %v", err), ErrInternal)
	}
	return rows, nil
}

// GetByCodeSince returns rows for tsCode with trade_time >=
// since. Used by the G18.4 handler for "last N minutes"
// queries if / when the source path switches to per-fill
// granularity.
func (s *LargeOrderService) GetByCodeSince(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if since.IsZero() {
		return nil, ErrBadRequest
	}
	var rows []model.LargeOrder
	if err := s.db.WithContext(ctx).
		Where("ts_code = ? AND trade_time >= ?", tsCode, since).
		Order("trade_time asc, tier asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("LargeOrder.GetByCodeSince: %v", err), ErrInternal)
	}
	return rows, nil
}

// DeleteOlderThan prunes rows with trade_time strictly before
// cutoff. G18.3 housekeeping calls this daily with cutoff =
// "30 days ago" (the documented retention).
func (s *LargeOrderService) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, ErrBadRequest
	}
	res := s.db.WithContext(ctx).
		Where("trade_time < ?", cutoff).
		Delete(&model.LargeOrder{})
	if res.Error != nil {
		return 0, Wrap(fmt.Sprintf("LargeOrder.DeleteOlderThan: %v", res.Error), ErrInternal)
	}
	if res.RowsAffected > 0 {
		s.log.Info("large_order retention prune",
			zap.Time("cutoff", cutoff),
			zap.Int64("deleted", res.RowsAffected),
		)
	}
	return res.RowsAffected, nil
}
