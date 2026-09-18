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
// Trade_time granularity is source-dependent: G18.1's
// FetchLargeOrder is daily-aggregated (YYYY-MM-DD midnight), so
// "since" in GetByCode is "today midnight" — the G22.1 poller
// can also use FetchPerFill which emits 1-min kline bars
// (YYYY-MM-DD HH:MM), so the per-row trade_time is the bar's
// minute boundary. Both paths upsert via the same composite
// (ts_code, trade_time, tier) key without conflict — daily rows
// have HH:MM=00:00 and per-fill rows have HH:MM=09:30+, 09:31+
// etc, so they coexist in the table by order_type.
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

// SyncPerFill upserts a per-fill (1-min kline) batch. G22.1
// addition that runs the same `clause.OnConflict` upsert path
// as SyncDaily but per-row trade_time is the 1-min bar's
// minute boundary rather than the date midnight. Both methods
// share upsertOne so re-polling the same minute is idempotent
// (corrected amount overwrites in place).
//
// tradeTime param is informational (logged for the hot-tier
// log line); the actual trade_time lives on each row so the
// caller doesn't have to align it manually. Pass time.Now()
// at the call site so the log message has a meaningful
// reference point.
//
// Empty rows is a no-op (returns nil, same as SyncDaily).
func (s *LargeOrderService) SyncPerFill(ctx context.Context, tradeTime time.Time, rows []model.LargeOrder) error {
	if len(rows) == 0 {
		return nil
	}
	for i := range rows {
		if err := s.upsertOne(ctx, &rows[i]); err != nil {
			return Wrap(fmt.Sprintf("LargeOrder.SyncPerFill:upsert %s/%s: %v", rows[i].TSCode, rows[i].Tier, err), ErrInternal)
		}
	}
	s.log.Info("large_order per-fill sync complete",
		zap.Time("ref_time", tradeTime),
		zap.Int("rows", len(rows)),
	)
	return nil
}

// SyncPerTick upserts a per-tick batch. G22.10.b addition
// that runs the same `clause.OnConflict` upsert path as
// SyncDaily and SyncPerFill but per-row trade_time is the
// tick's HH:MM:SS (today's date stamp, per the G22.10.a
// source adapter's parsePerTickRows contract) and
// order_type="per_tick". All three methods share upsertOne
// so re-polling the same tick is idempotent (corrected
// amount overwrites in place).
//
// tradeTime param is informational (logged for the per-tick
// hot-tier log line); the actual trade_time lives on each
// row so the caller doesn't have to align it manually. Pass
// time.Now() at the call site so the log message has a
// meaningful reference point.
//
// Empty rows is a no-op (returns nil, same as SyncDaily /
// SyncPerFill). Rows whose OrderType is not "per_tick" are
// upserted with whatever the writer set — the service layer
// does NOT override order_type; that responsibility stays
// with the source adapter (parsePerTickRows always sets it
// to model.LargeOrderOrderTypePerTick).
func (s *LargeOrderService) SyncPerTick(ctx context.Context, tradeTime time.Time, rows []model.LargeOrder) error {
	if len(rows) == 0 {
		return nil
	}
	for i := range rows {
		if err := s.upsertOne(ctx, &rows[i]); err != nil {
			return Wrap(fmt.Sprintf("LargeOrder.SyncPerTick:upsert %s/%s: %v", rows[i].TSCode, rows[i].Tier, err), ErrInternal)
		}
	}
	s.log.Info("large_order per-tick sync complete",
		zap.Time("ref_time", tradeTime),
		zap.Int("rows", len(rows)),
	)
	return nil
}

// upsertOne inserts the row, or updates the existing one if
// the natural key (ts_code, trade_time, tier) matches. G16.7:
// replaced the exists-check pattern with a single
// `clause.OnConflict` upsert so the write is atomic at the
// DB layer. Multi-replica concurrent writes are now safe —
// the unique index `uk_lo_code_time_tier` serialises them
// and the loser gets updated in place. This keeps a re-poll
// of the same day idempotent at the row level — a new poll
// with a corrected amount will overwrite, not duplicate.
func (s *LargeOrderService) upsertOne(ctx context.Context, row *model.LargeOrder) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "ts_code"},
			{Name: "trade_time"},
			{Name: "tier"},
		},
		DoUpdates: clause.Assignments(map[string]any{
			"side":       row.Side,
			"price":      row.Price,
			"volume":     row.Volume,
			"amount":     row.Amount,
			"order_type": row.OrderType,
			"updated_at": time.Now(),
		}),
	}).Create(row).Error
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
	// MySQL rejects LIMIT inside an IN subquery (ER 1235), so
	// pluck the most recent N distinct trade_times first, then
	// fetch all rows in those times. Same pattern as
	// top_list_service.GetByCode / zt_pool_service.GetByCode.
	var recentTimes []time.Time
	if err := s.db.WithContext(ctx).
		Table("large_order").
		Select("DISTINCT trade_time").
		Where("ts_code = ?", tsCode).
		Order("trade_time desc").
		Limit(days).
		Pluck("trade_time", &recentTimes).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("LargeOrder.GetByCode:times: %v", err), ErrInternal)
	}
	if len(recentTimes) == 0 {
		return []model.LargeOrder{}, nil
	}
	var rows []model.LargeOrder
	err := s.db.WithContext(ctx).
		Table("large_order AS t").
		Select("t.*").
		Where("t.ts_code = ?", tsCode).
		Where("t.trade_time IN ?", recentTimes).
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

// DeleteOlderThan prunes DAILY-aggregated rows with trade_time
// strictly before cutoff. Per-fill rows (order_type = "1min_kline",
// G22.1) and per-tick rows (order_type = "per_tick", G22.10) are
// NOT touched here — they have separate, shorter retention
// windows (default 7d / 1d) enforced by DeletePerFillOlderThan
// and DeletePerTickOlderThan respectively. G18.3 housekeeping
// calls this with cutoff = "30 days ago" for the daily retention
// block.
//
// G22.1.d: before that change, this method pruned ALL rows
// including per-fill. Splitting into two methods was the
// cleanest way to give the two retention windows independent
// control; the alternative (a single method with a "order_type"
// arg) makes the call site noisier for the common case.
// G22.10.b extends the same pattern to the third path — the
// "exclude" list is now [per-fill, per-tick] rather than just
// [per-fill], so daily 30d prune doesn't touch either sub-path.
func (s *LargeOrderService) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, ErrBadRequest
	}
	res := s.db.WithContext(ctx).
		Where("trade_time < ? AND order_type != ? AND order_type != ?",
			cutoff, model.LargeOrderOrderTypePerFill, model.LargeOrderOrderTypePerTick).
		Delete(&model.LargeOrder{})
	if res.Error != nil {
		return 0, Wrap(fmt.Sprintf("LargeOrder.DeleteOlderThan: %v", res.Error), ErrInternal)
	}
	if res.RowsAffected > 0 {
		s.log.Info("large_order daily retention prune",
			zap.Time("cutoff", cutoff),
			zap.Int64("deleted", res.RowsAffected),
		)
	}
	return res.RowsAffected, nil
}

// DeletePerFillOlderThan prunes PER-FILL rows (order_type =
// "1min_kline") with trade_time strictly before cutoff. Default
// retention is 7d (PankouRetention.LargeOrderPerFillRetention);
// the per-fill path is high-frequency (240 1-min bars × ~N codes
// per trading day), so a 7d window keeps the index hot while
// preserving the realtime-detection signal window.
//
// Why a separate method: per-fill uses a different retention
// window than daily (7d vs 30d), and a typo in the operator
// config (e.g. setting the per-fill retention to 90d by
// accident) would balloon the table silently. A method per
// retention path makes the wrong call loud — there's no way
// to "accidentally" use the wrong prune.
func (s *LargeOrderService) DeletePerFillOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, ErrBadRequest
	}
	res := s.db.WithContext(ctx).
		Where("trade_time < ? AND order_type = ?", cutoff, model.LargeOrderOrderTypePerFill).
		Delete(&model.LargeOrder{})
	if res.Error != nil {
		return 0, Wrap(fmt.Sprintf("LargeOrder.DeletePerFillOlderThan: %v", res.Error), ErrInternal)
	}
	if res.RowsAffected > 0 {
		s.log.Info("large_order per-fill retention prune",
			zap.Time("cutoff", cutoff),
			zap.Int64("deleted", res.RowsAffected),
		)
	}
	return res.RowsAffected, nil
}

// DeletePerTickOlderThan prunes PER-TICK rows (order_type =
// "per_tick", G22.10) with trade_time strictly before cutoff.
// Default retention is 1d (PankouRetention.LargeOrderPerTickRetention).
// Per-tick is the highest-frequency path: hundreds of
// ticks/minute for hot codes (3s tick × ~100 cycles dedupe
// window). A 1d window keeps the table under ~100k rows for
// a typical 50-code hot set, which is the "realtime signal"
// sweet spot — longer retention is rarely useful because
// per-tick is detection, not pattern mining.
//
// Same shape as DeletePerFillOlderThan: a dedicated method
// (not a parameter on DeleteOlderThan) so the cron layer
// can't accidentally use the wrong prune. The 1d vs 7d gap
// is the obvious failure mode — a typo of 30d on the
// per-tick path would balloon the table 30x faster than
// even per-fill, and a per-tick rows-with-30d-retention
// table is the kind of operator error that doesn't surface
// until disk fills up.
func (s *LargeOrderService) DeletePerTickOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, ErrBadRequest
	}
	res := s.db.WithContext(ctx).
		Where("trade_time < ? AND order_type = ?", cutoff, model.LargeOrderOrderTypePerTick).
		Delete(&model.LargeOrder{})
	if res.Error != nil {
		return 0, Wrap(fmt.Sprintf("LargeOrder.DeletePerTickOlderThan: %v", res.Error), ErrInternal)
	}
	if res.RowsAffected > 0 {
		s.log.Info("large_order per-tick retention prune",
			zap.Time("cutoff", cutoff),
			zap.Int64("deleted", res.RowsAffected),
		)
	}
	return res.RowsAffected, nil
}
