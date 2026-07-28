package service

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
)

// BookLockSignalService is the persistence + compute layer
// for the book_lock_signal table (Phase G18.10 cleanup).
//
// Companion to SpreadSignalService (G18.10a) and
// OrderBookImbalanceService (G18.10a). All three operate
// on depth_snapshot rows; the difference is what anomaly
// they fire on:
//
//   - imbalance: |bid-ask|/(bid+ask) >= 0.7 → tilted book
//   - spread_widening: curr_spread / 5m_baseline >= 1.5x
//   - book_lock: bid >= ask → un-tradeable L1 state
//
// G18.10a's spread.Compute would silently return
// below_threshold when bid >= ask, with a note "crossed/
// locked book" — but the operator had no historical view.
// This service makes book_lock events first-class so the
// StockDetail dashboard can show "this code was crossed
// 3 times in the last hour" (a strong liquidity signal).
//
// Detection happens inline in spread.Compute (which
// already fetches the L1 bid/ask) — this service is the
// persistence layer + the public DetectAndWrite entry
// point that spread.Compute calls.
type BookLockSignalService struct {
	db  *gorm.DB
	log *zap.Logger
	// dedupSeconds is the lookback window for the
	// "skip if a recent row exists" check. G22.8: was
	// the ImbalanceDedupSeconds const shared with
	// OrderBookImbalanceService; now a per-service
	// field sourced from pankou_config.dedup_seconds.
	// Imbalance + book_lock share the same config
	// value (same per-tick dedup semantics).
	dedupSeconds int
}

func NewBookLockSignalService(db *gorm.DB, log *zap.Logger, cfg PankouSignalConfig) *BookLockSignalService {
	if log == nil {
		log = zap.NewNop()
	}
	dedup := cfg.DedupSeconds
	if dedup <= 0 {
		dedup = ImbalanceDedupSeconds
	}
	return &BookLockSignalService{db: db, log: log, dedupSeconds: dedup}
}

// Lock detection result returned to the caller (spread.Compute).
//   - Action "inserted": a new book_lock row was written
//   - Action "deduped": a recent row exists within the
//     dedup window, skipped to avoid spam
//   - Action "below_threshold": no book lock detected
//     (bid < ask), no row written
//   - Action "no_data": bid/ask unavailable for this code
type BookLockResult struct {
	Action   string
	SignalID uint64
	Note     string
}

// DetectAndWrite checks the latest L1 state against the
// dedup window and writes a book_lock_signal row if bid >=
// ask (i.e. crossed or locked book). Used inline by
// spread.Compute which already fetched the L1 bid/ask —
// the caller passes the values rather than re-querying.
//
// G22.8: dedupSeconds was a caller-supplied parameter,
// now sourced from the per-service field (s.dedupSeconds,
// built from pankou_config.dedup_seconds). Matches
// OrderBookImbalanceService.Compute which uses the same
// field for the same per-tick dedup semantic. The
// 30s default (G18.10a ImbalanceDedupSeconds const) is
// still used when config is zero.
//
// Returns the LockType that was written (crossed / locked
// / unknown) in LockResult.LockType, or empty string if
// no row was written.
func (s *BookLockSignalService) DetectAndWrite(
	ctx context.Context,
	tsCode string,
	bid, ask decimal.Decimal,
	signalTime time.Time,
) (BookLockResult, error) {
	if tsCode == "" {
		return BookLockResult{}, ErrBadRequest
	}
	if !bid.IsPositive() || !ask.IsPositive() {
		// bid=0 or ask=0 is a data-feed glitch, not a
		// tradeable L1 state. Skip with no row (matches
		// the G18.10a "skip invalid data" pattern).
		return BookLockResult{
			Action: "below_threshold",
			Note:   "non-positive bid/ask; likely feed glitch",
		}, nil
	}

	// No lock if ask > bid (the normal tradeable state).
	if ask.GreaterThan(bid) {
		return BookLockResult{Action: "below_threshold"}, nil
	}

	// Classify: locked (bid == ask) vs crossed (bid > ask).
	lockType := model.BookLockTypeLocked
	if bid.GreaterThan(ask) {
		lockType = model.BookLockTypeCrossed
	}

	// Dedup: skip if a recent row exists. Uses
	// s.dedupSeconds (G22.8: was ImbalanceDedupSeconds
	// const + caller-supplied parameter; now the
	// per-service field). Looking back 30s by default
	// means we write at most 1 row per 30s for the same
	// (ts_code, lock_type) state — matches the
	// 10s hot-tier tick cadence (~3 ticks before re-fire).
	if s.dedupSeconds > 0 {
		var count int64
		err := s.db.WithContext(ctx).Model(&model.BookLockSignal{}).
			Where("ts_code = ? AND signal_time >= ?", tsCode, signalTime.Add(-time.Duration(s.dedupSeconds)*time.Second)).
			Count(&count).Error
		if err != nil {
			return BookLockResult{}, Wrap(fmt.Sprintf("book_lock.dedup: %v", err), ErrInternal)
		}
		if count > 0 {
			return BookLockResult{
				Action: "deduped",
				Note:   fmt.Sprintf("%s within last %ds", lockType, s.dedupSeconds),
			}, nil
		}
	}

	row := &model.BookLockSignal{
		TSCode:     tsCode,
		SignalTime: signalTime,
		Bid1:       bid,
		Ask1:       ask,
		LockType:   lockType,
	}
	if err := s.db.WithContext(ctx).Create(row).Error; err != nil {
		return BookLockResult{}, Wrap(fmt.Sprintf("book_lock.insert: %v", err), ErrInternal)
	}
	s.log.Debug("book_lock signal",
		zap.String("ts_code", tsCode),
		zap.String("lock_type", lockType),
		zap.String("bid", bid.String()),
		zap.String("ask", ask.String()),
	)
	return BookLockResult{
		Action:   "inserted",
		SignalID: row.ID,
	}, nil
}

// GetByCode returns book_lock_signal rows for tsCode with
// signal_time >= since, oldest first. Mirrors
// OrderBookImbalanceService.GetByCode and
// SpreadSignalService.GetByCode (same shape). since must
// be non-zero (no "all time" query — would scan the whole
// table).
func (s *BookLockSignalService) GetByCode(ctx context.Context, tsCode string, since time.Time) ([]model.BookLockSignal, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if since.IsZero() {
		return nil, ErrBadRequest
	}
	var rows []model.BookLockSignal
	if err := s.db.WithContext(ctx).
		Where("ts_code = ? AND signal_time >= ?", tsCode, since).
		Order("signal_time asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("book_lock.GetByCode: %v", err), ErrInternal)
	}
	return rows, nil
}
