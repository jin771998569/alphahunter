package service

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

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
// the (ts_code, trade_date) key. G16.7: replaced the
// exists-check pattern with a single `clause.OnConflict`
// upsert so the write is atomic at the DB layer. Multi-replica
// concurrent inserts of the same (ts_code, trade_date) are
// now safe — the unique index `uk_zp_code_date` serialises
// them and the loser gets updated in place.
func (s *ZtPoolService) upsertOne(ctx context.Context, row *model.ZtPool) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "ts_code"},
			{Name: "trade_date"},
		},
		DoUpdates: clause.Assignments(map[string]any{
			"name":          row.Name,
			"price":         row.Price,
			"pct_change":    row.PctChange,
			"turnover_rate": row.TurnoverRate,
			"amount":        row.Amount,
			"first_zt_time": row.FirstZtTime,
			"last_zt_time":  row.LastZtTime,
			"zt_days":       row.ZtDays,
			"zt_reason":     row.ZtReason,
			"limit_amount":  row.LimitAmount,
			"limit_count":   row.LimitCount,
			"updated_at":    time.Now(),
		}),
	}).Create(row).Error
}

// GetByDate returns every zt_pool row for tradeDate, ordered
// by ts_code. Empty slice + nil error when no rows.
//
// G24.6: range query 同 TopListService.GetByDate——DATE 列等值比较
// 会因写入侧（上海 00:00）与读取侧（UTC 00:00 → loc=Local 变 08:00）
// 的时区错位而永不命中。
func (s *ZtPoolService) GetByDate(ctx context.Context, tradeDate time.Time) ([]model.ZtPool, error) {
	if tradeDate.IsZero() {
		return nil, ErrBadRequest
	}
	startOfDay := tradeDate.Format("2006-01-02")
	endOfDay := tradeDate.AddDate(0, 0, 1).Format("2006-01-02")
	var rows []model.ZtPool
	if err := s.db.WithContext(ctx).
		Where("trade_date >= ? AND trade_date < ?", startOfDay, endOfDay).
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
	var recentDates []time.Time
	if err := s.db.WithContext(ctx).
		Table("zt_pool").
		Select("DISTINCT trade_date").
		Where("ts_code = ?", tsCode).
		Order("trade_date desc").
		Limit(days).
		Pluck("trade_date", &recentDates).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("ZtPool.GetByCode:dates: %v", err), ErrInternal)
	}
	if len(recentDates) == 0 {
		return []model.ZtPool{}, nil
	}
	var rows []model.ZtPool
	err := s.db.WithContext(ctx).
		Table("zt_pool AS z").
		Select("z.*").
		Where("z.ts_code = ?", tsCode).
		Where("z.trade_date IN ?", recentDates).
		Order("z.trade_date asc").
		Find(&rows).Error
	if err != nil {
		return nil, Wrap(fmt.Sprintf("ZtPool.GetByCode: %v", err), ErrInternal)
	}
	return rows, nil
}
