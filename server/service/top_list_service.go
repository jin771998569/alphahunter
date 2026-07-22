package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/source"
)

// TopListService is the persistence layer for the top_list table
// (Phase G17). Mirrors ChipService's design: thin wrapper around
// gorm.DB that exposes the few operations the rest of the app
// needs (sync a daily batch, fetch a day's snapshot, fetch a
// single code's history). Source fetches happen in jobs/, not
// here, so the service has no source.Manager dependency.
//
// Upsert strategy matches ChipService: exists-check on the
// natural key (ts_code + trade_date + net_buy_actor-or-empty
// to handle the NULL-actor case) → Insert or Update. The natural
// key covers one (ts_code, trade_date, actor) triplet, so a
// stock that hits the top list under multiple seats gets one
// row per (ts_code, trade_date, actor) tuple. G16.7 / G17.x can
// upgrade to a unique index + ON CONFLICT later if multi-replica
// write contention becomes a problem in production.
type TopListService struct {
	db  *gorm.DB
	log *zap.Logger
}

// NewTopListService wires the service. log may be nil (noop).
func NewTopListService(db *gorm.DB, log *zap.Logger) *TopListService {
	if log == nil {
		log = zap.NewNop()
	}
	return &TopListService{db: db, log: log}
}

// SyncDaily upserts a daily batch of top_list rows. Used by
// jobs.TopListSync after it pulls from the source; not exported
// to the API layer (the API uses GetByDate / GetByCode).
//
// source.ErrNoData for the date is a normal outcome (holidays,
// pre-publish windows) — we return nil rather than propagating
// the error so the nightly job's job_log row reads as success
// and the next run gets a fresh attempt.
func (s *TopListService) SyncDaily(ctx context.Context, tradeDate time.Time, rows []model.TopList) error {
	if tradeDate.IsZero() {
		return ErrBadRequest
	}
	if len(rows) == 0 {
		// Nothing to write. No error; the caller's job_log
		// records 0 rows for the run.
		return nil
	}
	for i := range rows {
		if err := s.upsertOne(ctx, &rows[i]); err != nil {
			return Wrap(fmt.Sprintf("TopList.SyncDaily:upsert %s: %v", rows[i].TSCode, err), ErrInternal)
		}
	}
	s.log.Info("top_list sync complete",
		zap.Time("trade_date", tradeDate),
		zap.Int("rows", len(rows)),
	)
	return nil
}

// upsertOne inserts the row, or updates the existing one if the
// natural key matches. The natural key uses COALESCE to handle
// the NULL-actor case (G17.1's data path leaves net_buy_actor
// null; G17.x's detail endpoint will start populating it).
func (s *TopListService) upsertOne(ctx context.Context, row *model.TopList) error {
	actor := ""
	if row.NetBuyActor.Valid {
		actor = row.NetBuyActor.String
	}
	var existing model.TopList
	err := s.db.WithContext(ctx).
		Where("ts_code = ? AND trade_date = ? AND COALESCE(net_buy_actor, '') = ?",
			row.TSCode, row.TradeDate, actor).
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

// GetByDate returns every top_list row for tradeDate, ordered by
// ts_code so the UI can render a stable list. Returns an empty
// slice (not an error) when no rows exist for the date — the
// handler maps that to a "no data" state.
func (s *TopListService) GetByDate(ctx context.Context, tradeDate time.Time) ([]model.TopList, error) {
	if tradeDate.IsZero() {
		return nil, ErrBadRequest
	}
	var rows []model.TopList
	if err := s.db.WithContext(ctx).
		Where("trade_date = ?", tradeDate).
		Order("ts_code asc, id asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("TopList.GetByDate: %v", err), ErrInternal)
	}
	return rows, nil
}

// GetByCode returns the most recent `days` daily snapshots for
// tsCode, oldest first. The UI uses this for a per-stock history
// strip ("this stock hit the top list on N of the last 30 days").
func (s *TopListService) GetByCode(ctx context.Context, tsCode string, days int) ([]model.TopList, error) {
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
	// Subquery for the most recent N distinct trade_dates, then
	// fetch all rows (per actor) in those dates ordered by
	// trade_date + actor. Mirrors the pattern in
	// chip_service.fetchKlines.
	var rows []model.TopList
	err := s.db.WithContext(ctx).
		Table("top_list AS t").
		Select("t.*").
		Where("t.ts_code = ?", tsCode).
		Where("t.trade_date IN (?)", s.db.Table("top_list").
			Select("DISTINCT trade_date").
			Where("ts_code = ?", tsCode).
			Order("trade_date desc").
			Limit(days),
		).
		Order("t.trade_date asc, t.net_buy_actor asc, t.id asc").
		Find(&rows).Error
	if err != nil {
		return nil, Wrap(fmt.Sprintf("TopList.GetByCode: %v", err), ErrInternal)
	}
	return rows, nil
}

// IsNotFound is re-exported so the handler can map "no rows" to
// HTTP 404 without importing errors into the call site.
var _ = source.ErrNoData
