package service

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
)

// CancelSignalService is the persistence layer for the
// cancel_signal table (Phase G18.2). The "cancel" rows are
// not real exchange 撤单 data — public 公开源 doesn't expose
// those (only broker-internal Level-2 does) — they're
// derived from consecutive depth_snapshot diffs. See
// ComputeSignals below for the algorithm.
//
// Service shape mirrors the other G18.x services: thin
// wrapper over gorm.DB, plus the pure ComputeSignals
// function the G18.3 poller calls between two consecutive
// depth snapshots.
type CancelSignalService struct {
	db  *gorm.DB
	log *zap.Logger
}

// Signal-type constants for the cancel_signal.signal_type
// column. Keep in sync with the model doc in
// model/cancel_signal.go.
const (
	SignalTypeRapidDrop   = "rapid_drop"   // volume dropped ≥ 30% in ≤ 5s
	SignalTypeSuddenClear = "sudden_clear" // volume went to 0
)

// NewCancelSignalService wires the service. log may be nil.
func NewCancelSignalService(db *gorm.DB, log *zap.Logger) *CancelSignalService {
	if log == nil {
		log = zap.NewNop()
	}
	return &CancelSignalService{db: db, log: log}
}

// InsertBatch writes the computed signal rows. Empty input
// is a no-op (no error, no log spam).
func (s *CancelSignalService) InsertBatch(ctx context.Context, rows []model.CancelSignal) error {
	if len(rows) == 0 {
		return nil
	}
	if err := s.db.WithContext(ctx).CreateInBatches(rows, 200).Error; err != nil {
		return Wrap(fmt.Sprintf("CancelSignal.InsertBatch: %d rows: %v", len(rows), err), ErrInternal)
	}
	s.log.Debug("cancel signals inserted",
		zap.String("ts_code", rows[0].TSCode),
		zap.Int("rows", len(rows)),
	)
	return nil
}

// GetByCode returns signals for tsCode with signal_time >=
// since, oldest first. Used by the G18.4 handler. since must
// be non-zero (no "all time" query — would scan the whole
// table).
func (s *CancelSignalService) GetByCode(ctx context.Context, tsCode string, since time.Time) ([]model.CancelSignal, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if since.IsZero() {
		return nil, ErrBadRequest
	}
	var rows []model.CancelSignal
	if err := s.db.WithContext(ctx).
		Where("ts_code = ? AND signal_time >= ?", tsCode, since).
		Order("signal_time asc, side asc, level asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("CancelSignal.GetByCode: %v", err), ErrInternal)
	}
	return rows, nil
}

// DeleteOlderThan prunes rows with signal_time < cutoff. The
// G18.3 housekeeping calls this hourly with cutoff = "24h ago".
func (s *CancelSignalService) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, ErrBadRequest
	}
	res := s.db.WithContext(ctx).
		Where("signal_time < ?", cutoff).
		Delete(&model.CancelSignal{})
	if res.Error != nil {
		return 0, Wrap(fmt.Sprintf("CancelSignal.DeleteOlderThan: %v", res.Error), ErrInternal)
	}
	if res.RowsAffected > 0 {
		s.log.Info("cancel_signal retention prune",
			zap.Time("cutoff", cutoff),
			zap.Int64("deleted", res.RowsAffected),
		)
	}
	return res.RowsAffected, nil
}

// ComputeSignals is the pure function that diffs two
// consecutive depth snapshots and emits one CancelSignal
// row per detected event.
//
// Algorithm (per (side, level, price) tuple):
//   - prev.volume == 0 and curr.volume > 0 → no signal (queue
//     refilled, not a cancel)
//   - curr.volume == 0 and prev.volume > 0 → sudden_clear
//     (the level fully emptied)
//   - drop_ratio = (prev.volume - curr.volume) / prev.volume
//   - if drop_ratio >= 0.30 → rapid_drop
//   - else → no signal (control / steady)
//
// Drop ratio is computed against prev volume; a zero prev
// volume is treated as "no prior data" and skipped (not
// a cancel event — would be a new level appearing).
//
// Both snapshots must contain the same code; we group by
// (side, level, price) so a 20-row snapshot (10 bid + 10
// ask, with up to 10 levels per side) produces up to 20
// signal candidates. In practice, the candidate set is
// much smaller (most levels don't change much between 5s
// ticks).
//
// `signalTime` is the curr snapshot's timestamp; signal
// rows are written with this so the GetByCode query can
// range-scan by time.
//
// This function is pure (no I/O) so it's easy to unit test
// in isolation — the G18.3 poller calls it between two
// snapshot fetches.
func ComputeSignals(tsCode string, prev, curr []model.DepthSnapshot, signalTime time.Time) []model.CancelSignal {
	if len(prev) == 0 || len(curr) == 0 {
		return nil
	}
	// Index prev by (side, level, price) for O(1) lookup.
	type key struct {
		side  string
		level int
		price string
	}
	prevByKey := make(map[key]decimal.Decimal, len(prev))
	for _, p := range prev {
		k := key{p.Side, p.Level, p.Price.String()}
		prevByKey[k] = p.Volume
	}
	out := make([]model.CancelSignal, 0)
	for _, c := range curr {
		k := key{c.Side, c.Level, c.Price.String()}
		prevVol, ok := prevByKey[k]
		if !ok || prevVol.IsZero() {
			// No prior data for this level — not a cancel
			// event (could be a new level appearing).
			continue
		}
		currVol := c.Volume
		var signalType string
		if currVol.IsZero() {
			signalType = SignalTypeSuddenClear
		} else {
			drop := prevVol.Sub(currVol)
			if drop.IsNegative() {
				// Volume grew (queue refilled); not a
				// cancel event.
				continue
			}
			ratio := drop.Div(prevVol)
			if !ratio.GreaterThanOrEqual(decimal.RequireFromString("0.30")) {
				continue
			}
			signalType = SignalTypeRapidDrop
		}
		drop := prevVol.Sub(currVol)
		out = append(out, model.CancelSignal{
			TSCode:       tsCode,
			SignalTime:   signalTime,
			Side:         c.Side,
			Level:        c.Level,
			Price:        c.Price,
			VolumeBefore: prevVol,
			VolumeAfter:  currVol,
			VolumeDrop:   drop,
			SignalType:   signalType,
		})
	}
	// Stable ordering by (side, level) for deterministic test
	// output. The DB indexes on (ts_code, signal_time) so the
	// query plan ignores the row order at write time, but
	// ordering at compute time makes logs / debugging nicer.
	sort.Slice(out, func(i, j int) bool {
		if out[i].Side != out[j].Side {
			return out[i].Side < out[j].Side
		}
		return out[i].Level < out[j].Level
	})
	return out
}
