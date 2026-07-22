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

// DepthService is the persistence layer for the depth_snapshot
// table (Phase G18.2). Mirrors ChipService / TopListService
// shape: thin wrapper around gorm.DB with the few operations
// the poller + handler need (bulk insert, fetch latest
// snapshot, fetch history window).
//
// Schema note: depth_snapshot is HIGH-WRITE (5400 codes ×
// 2 side × 10 level × 12/min hot = 1.3M rows/min full market
// at the G18.3 poller's hot tier). No UNIQUE index yet; the
// G18.3 poller is expected to call InsertBatch per snapshot
// and the natural key (ts_code, snapshot_time, side, level)
// is what a G18.x follow-up would attach a unique index to
// (see model/depth_snapshot.go for the open design question).
//
// Upsert strategy: G18.2 ships plain INSERT (no existence
// check). G18.3 poller design depends on whether a 5s tick
// produces a brand-new snapshot_time each call (and we want
// to keep history) or whether it's expected to be idempotent
// (in which case ON CONFLICT DO NOTHING would dedupe). For
// now, plain INSERT — caller is responsible for not double-
// inserting the same (ts_code, snapshot_time) tuple.
type DepthService struct {
	db  *gorm.DB
	log *zap.Logger
}

// NewDepthService wires the service. log may be nil (noop).
func NewDepthService(db *gorm.DB, log *zap.Logger) *DepthService {
	if log == nil {
		log = zap.NewNop()
	}
	return &DepthService{db: db, log: log}
}

// InsertBatch bulk-inserts a snapshot (typically 20 rows:
// 2 side × 10 level). Empty input is a no-op (caller's
// job_log records 0 rows for the run).
//
// G16.7 schema change: added the unique index
// `uk_ds_code_time_side_level` on (ts_code, snapshot_time,
// side, level). InsertBatch now uses `clause.OnConflict{
// DoNothing: true }` so a duplicate-snapshot poll (e.g. a
// manual re-run of the poller that re-fetches the same
// snapshot_time tuple) is a no-op rather than an error. The
// "no overwrite" semantic matters for depth: a later
// snapshot in the same second should never overwrite an
// earlier one (the later poll would have a new snapshot_time
// anyway, so the upsert pattern doesn't apply).
func (s *DepthService) InsertBatch(ctx context.Context, rows []model.DepthSnapshot) error {
	if len(rows) == 0 {
		return nil
	}
	// CreateInBatches with chunk size 200 keeps SQLite happy
	// (parameter limit) and MySQL transaction size manageable.
	// 200 × 20 columns is well under any practical limit. The
	// DoNothing clause turns unique-index conflicts into silent
	// skips — a re-poll that re-fetches an existing
	// (ts_code, snapshot_time, side, level) tuple is a no-op
	// rather than a write error.
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		DoNothing: true,
	}).CreateInBatches(rows, 200).Error; err != nil {
		return Wrap(fmt.Sprintf("Depth.InsertBatch: %d rows: %v", len(rows), err), ErrInternal)
	}
	s.log.Debug("depth snapshot inserted",
		zap.String("ts_code", rows[0].TSCode),
		zap.Time("snapshot_time", rows[0].SnapshotTime),
		zap.Int("rows", len(rows)),
	)
	return nil
}

// GetLatest returns the most recent snapshot for tsCode — the
// 20 rows (2 side × 10 level) tagged with the highest
// snapshot_time. Used by the G18.4 handler to serve the
// StockDetail panel and by the G18.5 frontend.
//
// Returns ErrNotFound when no snapshot exists for the code
// (e.g. a brand-new code that hasn't been polled yet). Caller
// maps that to HTTP 404.
func (s *DepthService) GetLatest(ctx context.Context, tsCode string) ([]model.DepthSnapshot, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	// Single query with a subquery: find the latest snapshot_time
	// in the WHERE clause so we never round-trip the time
	// through a string scan + parse. The previous two-step
	// pattern (count + MAX + Find with parsed time) hit a
	// SQLite edge case where the parsed time's format didn't
	// match the stored time exactly, returning 0 rows.
	// The subquery form is portable across MySQL and SQLite.
	var rows []model.DepthSnapshot
	err := s.db.WithContext(ctx).
		Table("depth_snapshot AS d").
		Select("d.*").
		Where("d.ts_code = ?", tsCode).
		Where("d.snapshot_time = (?)", s.db.Table("depth_snapshot").
			Select("MAX(snapshot_time)").
			Where("ts_code = ?", tsCode),
		).
		Order("d.side asc, d.level asc").
		Find(&rows).Error
	if err != nil {
		return nil, Wrap(fmt.Sprintf("Depth.GetLatest: %v", err), ErrInternal)
	}
	if len(rows) == 0 {
		return nil, Wrap(fmt.Sprintf("depth %s: no snapshot", tsCode), ErrNotFound)
	}
	return rows, nil
}

// GetHistory returns all snapshots for tsCode since the cutoff
// (inclusive), oldest first. Used by the G18.5 history chart
// and the G18.3 cancel_signal poller (to compute diffs).
//
// `since` is the lower bound on snapshot_time. If zero, no
// lower bound (returns everything — fine for the in-house
// depth table which has a 1h TTL in the G18.3 housekeeping).
func (s *DepthService) GetHistory(ctx context.Context, tsCode string, since time.Time) ([]model.DepthSnapshot, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	var rows []model.DepthSnapshot
	q := s.db.WithContext(ctx).Where("ts_code = ?", tsCode)
	if !since.IsZero() {
		q = q.Where("snapshot_time >= ?", since)
	}
	if err := q.Order("snapshot_time asc, side asc, level asc").Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("Depth.GetHistory: %v", err), ErrInternal)
	}
	return rows, nil
}

// GetLatestBefore returns the most recent snapshot for tsCode
// with snapshot_time strictly before `before`. Used by the
// G18.3 hot poller to compute cancel signals: after inserting
// the new snapshot, the poller queries the previous snapshot
// to feed ComputeSignals. Returns ErrNotFound when no prior
// snapshot exists (e.g. the first poll for a code).
//
// The "before" is treated as exclusive — the snapshot with
// snapshot_time == before is NOT returned. This matches the
// common usage where `before = newSnapshot.SnapshotTime`.
//
// Subquery form (vs the two-step count+MAX+Find pattern) avoids
// the SQLite timezone round-trip issue where the parsed time's
// string format didn't match the stored one exactly, causing
// the Find to return 0 rows even when MAX was successful.
func (s *DepthService) GetLatestBefore(ctx context.Context, tsCode string, before time.Time) ([]model.DepthSnapshot, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if before.IsZero() {
		return nil, ErrBadRequest
	}
	var rows []model.DepthSnapshot
	err := s.db.WithContext(ctx).
		Table("depth_snapshot AS d").
		Select("d.*").
		Where("d.ts_code = ?", tsCode).
		Where("d.snapshot_time < ?", before).
		Where("d.snapshot_time = (?)", s.db.Table("depth_snapshot").
			Select("MAX(snapshot_time)").
			Where("ts_code = ? AND snapshot_time < ?", tsCode, before),
		).
		Order("d.side asc, d.level asc").
		Find(&rows).Error
	if err != nil {
		return nil, Wrap(fmt.Sprintf("Depth.GetLatestBefore: %v", err), ErrInternal)
	}
	if len(rows) == 0 {
		return nil, Wrap(fmt.Sprintf("depth %s: no snapshot before %s", tsCode, before.Format("2006-01-02 15:04:05")), ErrNotFound)
	}
	return rows, nil
}

// DeleteOlderThan removes snapshots with snapshot_time strictly
// before the cutoff. The G18.3 housekeeping job calls this
// periodically (e.g. hourly) to enforce the 1h hot-window
// retention. Not exposed via the API.
func (s *DepthService) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, ErrBadRequest
	}
	res := s.db.WithContext(ctx).
		Where("snapshot_time < ?", cutoff).
		Delete(&model.DepthSnapshot{})
	if res.Error != nil {
		return 0, Wrap(fmt.Sprintf("Depth.DeleteOlderThan: %v", res.Error), ErrInternal)
	}
	if res.RowsAffected > 0 {
		s.log.Info("depth retention prune",
			zap.Time("cutoff", cutoff),
			zap.Int64("deleted", res.RowsAffected),
		)
	}
	return res.RowsAffected, nil
}

// parseSQLiteTime parses a datetime string that may or may
// not carry a timezone suffix. Used by GetLatest because the
// gorm SQLite driver returns MAX() values as TEXT and the
// format can drift (some builds return bare "YYYY-MM-DD
// HH:MM:SS", others add "+00:00"). We treat both as UTC
// because the model convention is to persist in UTC.
func parseSQLiteTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	layouts := []string{
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999+00:00",
		"2006-01-02 15:04:05.999999-07:00",
		"2006-01-02 15:04:05.999999+00:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05+00:00",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognised sqlite time format: %q", s)
}
