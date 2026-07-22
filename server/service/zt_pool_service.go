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

// ZtPoolService is the persistence layer for the zt_pool table
// (Phase G17). Same shape as TopListService: daily upsert +
// per-date / per-code reads. No source.Manager dependency —
// the jobs/ layer pulls from the source.
//
// Unlike top_list, a zt_pool row's natural key is just
// (ts_code, trade_date) because the limit-up pool is one
// row per (code, date) — there is no actor dimension. A
// daily re-run replaces the existing row in place.
type ZtPoolService struct {
	db  *gorm.DB
	log *zap.Logger
}

// NewZtPoolService wires the service. log may be nil (noop).
func NewZtPoolService(db *gorm.DB, log *zap.Logger) *ZtPoolService {
	if log == nil {
		log = zap.NewNop()
	}
	return &ZtPoolService{db: db, log: log}
}

// SyncDaily upserts a daily batch of zt_pool rows. Same
// semantics as TopListService.SyncDaily: ErrNoData from
// upstream is a successful no-op.
func (s *ZtPoolService) SyncDaily(ctx context.Context, tradeDate time.Time, rows []model.ZtPool) error {
	if tradeDate.IsZero() {
		return ErrBadRequest
	}
	if len(rows) == 0 {
		return nil
	}
	for i := range rows {
		if err := s.upsertOne(ctx, &rows[i]); err != nil {
			return Wrap(fmt.Sprintf("ZtPool.SyncDaily:upsert %s: %v", rows[i].TSCode, err), ErrInternal)
		}
	}
	s.log.Info("zt_pool sync complete",
		zap.Time("trade_date", tradeDate),
		zap.Int("rows", len(rows)),
	)
	return nil
}

// upsertOne inserts the row, or updates the existing one on
// the (ts_code, trade_date) key. Zt_pool doesn't have the
// actor dimension that top_list does, so the natural key is
// simpler here.
func (s *ZtPoolService) upsertOne(ctx context.Context, row *model.ZtPool) error {
	var existing model.ZtPool
	err := s.db.WithContext(ctx).
		Where("ts_code = ? AND trade_date = ?", row.TSCode, row.TradeDate).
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

// GetByDate returns every zt_pool row for tradeDate, ordered
// by ts_code. Empty slice + nil error when no rows.
func (s *ZtPoolService) GetByDate(ctx context.Context, tradeDate time.Time) ([]model.ZtPool, error) {
	if tradeDate.IsZero() {
		return nil, ErrBadRequest
	}
	var rows []model.ZtPool
	if err := s.db.WithContext(ctx).
		Where("trade_date = ?", tradeDate).
		Order("ts_code asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("ZtPool.GetByDate: %v", err), ErrInternal)
	}
	return rows, nil
}

// GetByCode returns the most recent `days` daily snapshots for
// tsCode, oldest first. Used by the per-stock "hit the limit
// on N of the last 30 days" strip.
func (s *ZtPoolService) GetByCode(ctx context.Context, tsCode string, days int) ([]model.ZtPool, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if days <= 0 {
		days = 30
	}
	if days > 365 {
		days = 365
	}
	var rows []model.ZtPool
	err := s.db.WithContext(ctx).
		Table("zt_pool AS z").
		Select("z.*").
		Where("z.ts_code = ?", tsCode).
		Where("z.trade_date IN (?)", s.db.Table("zt_pool").
			Select("DISTINCT trade_date").
			Where("ts_code = ?", tsCode).
			Order("trade_date desc").
			Limit(days),
		).
		Order("z.trade_date asc").
		Find(&rows).Error
	if err != nil {
		return nil, Wrap(fmt.Sprintf("ZtPool.GetByCode: %v", err), ErrInternal)
	}
	return rows, nil
}
