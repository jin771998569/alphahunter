// Package service — extra order-book signals (G18.10).
//
// Two new signals computed from existing depth_snapshot
// rows (G18.0 schema, populated by G18.3 hot-tier cron at
// 10s tick):
//
//   - OrderBookImbalanceService — bid vs ask volume
//     asymmetry at one snapshot. Fires "imbalance_buy_extreme"
//     when |imbalance| >= 0.7 with the buy side heavier;
//     "imbalance_sell_extreme" when the sell side is
//     heavier.
//
//   - SpreadSignalService — bid1/ask1 spread widening vs
//     a 5-minute rolling mean. Fires "spread_widening"
//     when current spread_pct is >= 1.5x the baseline.
//
// Both services are pure reads on depth_snapshot. The
// G18.10 sync job (single cron, 10s tick, hot-tier codes
// only) calls Compute once per (ts_code, signal_time)
// per signal type. A failure on one signal type doesn't
// fail the other (G18.3 cron-isolation pattern).
//
// The signals are derived events, not raw order-book
// features — same caveat as the G18.0 cancel_signal:
// 公开源 doesn't expose real L2 data, so this is a
// proxy heuristic. Use the signals as "structural tilt"
// or "liquidity tightening" hints, not as authoritative
// market microstructure.
package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
)

// ImbalanceThreshold is the |imbalance| magnitude that
// triggers an imbalance_buy_extreme / imbalance_sell_extreme
// event. 0.7 means a book that's ≥70% one-sided. Below
// 0.7 the book is "tilted but not extreme" — common for
// most active stocks and not worth a signal row.
//
// G22.8: was a package const, now a per-service field
// sourced from `pankou_config.imbalance_threshold` in
// config.yaml. The const is kept as the default value
// used by NewOrderBookImbalanceService (so tests that
// don't set config get the old behavior).
const ImbalanceThreshold = "0.7"

// SpreadWideningRatio is the curr/baseline spread ratio
// that fires a spread_widening event. 1.5x means current
// spread is 50% wider than the recent 5min mean. 1.2x is
// too noisy (every thin-stock tick fires); 2.0x misses
// the gradual "liquidity is drying up" pattern.
//
// G22.8: was a package const, now a per-service field
// sourced from `pankou_config.spread_widening_ratio`.
// The const is kept as the default value used by
// NewSpreadSignalService.
const SpreadWideningRatio = "1.5"

// SpreadWindowMinutes is the rolling window the spread
// baseline is computed over. 5 minutes is enough to
// smooth out single-tick noise without lagging real
// liquidity changes.
//
// G20.3 cleanup: was a package const, now a per-service
// field. Operator can tune via `pankou_config.spread_window`
// in config.yaml (yaml: `5m`, parsed as time.Duration)
// without code changes. Default 5m preserves G18.10a
// behavior. The const is kept as the default value used
// by NewSpreadSignalService (so tests that don't set
// config get the old behavior).
const defaultSpreadWindow = 5 * time.Minute

// ImbalanceDedupSeconds is the lookback window for the
// "is this signal already in the table" dedup check.
// Two snapshots 10s apart both firing "imbalance_buy_extreme"
// for the same ts_code is a duplication of effort; we
// only insert the first one and skip the rest within
// this window. Same pattern as G18.4 cancel_signal
// (which has a similar dedup via the (ts_code,
// signal_time) unique key on a different table).
//
// G22.8: was a package const, now a per-service field
// sourced from `pankou_config.dedup_seconds` in config.yaml.
// The const is kept as the default value used by
// NewOrderBookImbalanceService + NewBookLockSignalService
// (both share the same per-tick dedup window).
const ImbalanceDedupSeconds = 30

// OrderBookImbalanceService computes imbalance signals
// from depth_snapshot rows.
type OrderBookImbalanceService struct {
	db  *gorm.DB
	log *zap.Logger
	// imbalanceThreshold is the |imbalance| magnitude that
	// triggers an imbalance_buy_extreme / imbalance_sell_extreme
	// row. Parsed from pankou_config.imbalance_threshold in
	// config.yaml; falls back to decimal.RequireFromString
	// (ImbalanceThreshold const) when zero/empty.
	//
	// G22.8: was a package const read directly. Now a
	// per-service field so operator can tune without
	// re-compile (zero-or-explicit rule).
	imbalanceThreshold decimal.Decimal
	// dedupSeconds is the lookback window for the
	// "skip if a recent row exists" check. Used by
	// imbalance + book_lock (both share the same
	// per-tick dedup). Sourced from pankou_config.dedup_seconds.
	dedupSeconds int
}

// NewOrderBookImbalanceService wires the service with the
// PankouConfig-derived threshold + dedup values. Pass 0
// (or the zero-value decimal) to fall back to the
// G18.10a defaults (0.7 / 30s).
func NewOrderBookImbalanceService(db *gorm.DB, log *zap.Logger, cfg PankouSignalConfig) *OrderBookImbalanceService {
	if log == nil {
		log = zap.NewNop()
	}
	threshold := cfg.ImbalanceThreshold
	if threshold.IsZero() {
		threshold, _ = decimal.NewFromString(ImbalanceThreshold)
	}
	dedup := cfg.DedupSeconds
	if dedup <= 0 {
		dedup = ImbalanceDedupSeconds
	}
	return &OrderBookImbalanceService{
		db:                 db,
		log:                log,
		imbalanceThreshold: threshold,
		dedupSeconds:       dedup,
	}
}

// ComputeResult is the outcome of one Compute call. The
// service is read-then-write; a write failure bubbles up
// to the cron (rare on a 5s cron, but possible if the DB
// has a connection hiccup). The "no signal" return is
// the common case (most snapshots don't cross the
// threshold) and is not an error.
type ComputeResult struct {
	Action   string // "inserted" / "below_threshold" / "deduped" / "no_data"
	SignalID uint64 // 0 unless Action="inserted"
	Note     string
}

// Compute reads the latest depth_snapshot for tsCode and,
// if imbalance is extreme, writes a row. "Latest" = most
// recent snapshot_time across all (side, level) rows.
// signalTime is the wall clock at compute time (used as
// signal_time column and as the dedup key).
func (s *OrderBookImbalanceService) Compute(ctx context.Context, tsCode string, signalTime time.Time) (ComputeResult, error) {
	if tsCode == "" {
		return ComputeResult{}, Wrap("imbalance.Compute:empty-tsCode", ErrBadRequest)
	}
	// Dedup: did we already insert an imbalance signal
	// for this ts_code within the last s.dedupSeconds?
	// G22.8: was the ImbalanceDedupSeconds const; now the
	// per-service field sourced from pankou_config.dedup_seconds.
	dedupFrom := signalTime.Add(-time.Duration(s.dedupSeconds) * time.Second)
	var existing int64
	if err := s.db.WithContext(ctx).Model(&model.OrderBookImbalance{}).
		Where("ts_code = ? AND signal_time >= ?", tsCode, dedupFrom).
		Count(&existing).Error; err != nil {
		return ComputeResult{}, Wrap(fmt.Sprintf("imbalance.Compute:dedup:%v", err), ErrInternal)
	}
	if existing > 0 {
		return ComputeResult{Action: "deduped", Note: "signal already exists in dedup window"}, nil
	}

	// Find the most recent snapshot_time for this code.
	// We sum Volume across all (side, level) rows at
	// that snapshot_time. G18.0 schema has a 4-column
	// unique index (ts_code, snapshot_time, side,
	// level) so the group-by-snapshot is fast.
	type sumRow struct {
		SnapshotTime time.Time
		Side         string
		Total        decimal.Decimal
	}
	var rows []sumRow
	err := s.db.WithContext(ctx).Raw(`
		SELECT snapshot_time, side, SUM(volume) AS total
		FROM depth_snapshot
		WHERE ts_code = ?
		  AND snapshot_time = (
		    SELECT MAX(snapshot_time) FROM depth_snapshot WHERE ts_code = ?
		  )
		GROUP BY snapshot_time, side
	`, tsCode, tsCode).Scan(&rows).Error
	if err != nil {
		return ComputeResult{}, Wrap(fmt.Sprintf("imbalance.Compute:query:%v", err), ErrInternal)
	}
	if len(rows) == 0 {
		return ComputeResult{Action: "no_data", Note: "no depth_snapshot rows for this code"}, nil
	}
	var bidTotal, askTotal decimal.Decimal
	levelsUsed := 0
	for _, r := range rows {
		if r.Side == "buy" {
			bidTotal = r.Total
			levelsUsed++
		} else if r.Side == "sell" {
			askTotal = r.Total
			levelsUsed++
		}
	}
	// If either side is zero, imbalance is +/-1 (or
	// undefined if both are zero). For G18.10 we treat
	// "one side zero" as extreme — that's a real
	// structural state, not data corruption.
	total := bidTotal.Add(askTotal)
	if total.IsZero() {
		return ComputeResult{Action: "below_threshold", Note: "both bid and ask volumes are 0"}, nil
	}
	// imbalance = |bid - ask| / (bid + ask)
	imbalance := bidTotal.Sub(askTotal).Div(total).Abs()
	// G22.8: was the ImbalanceThreshold const; now the
	// per-service field sourced from pankou_config.imbalance_threshold.
	if imbalance.LessThan(s.imbalanceThreshold) {
		return ComputeResult{
			Action: "below_threshold",
			Note:   fmt.Sprintf("imbalance=%s < %s", imbalance.String(), s.imbalanceThreshold.String()),
		}, nil
	}
	// Determine the signal type. Use the signed imbalance
	// (not abs) to pick buy_extreme vs sell_extreme.
	signed := bidTotal.Sub(askTotal).Div(total)
	signalType := model.ImbalanceSignalBuyExtreme
	if signed.IsNegative() {
		signalType = model.ImbalanceSignalSellExtreme
	}
	row := &model.OrderBookImbalance{
		TSCode:       tsCode,
		SignalTime:   signalTime,
		BidTotal:     bidTotal,
		AskTotal:     askTotal,
		ImbalancePct: imbalance,
		SignalType:   signalType,
		LevelsUsed:   levelsUsed,
	}
	if err := s.db.WithContext(ctx).Create(row).Error; err != nil {
		return ComputeResult{}, Wrap(fmt.Sprintf("imbalance.Compute:insert:%v", err), ErrInternal)
	}
	s.log.Info("imbalance signal",
		zap.String("ts_code", tsCode),
		zap.String("type", signalType),
		zap.String("imbalance", imbalance.String()),
		zap.String("bid_total", bidTotal.String()),
		zap.String("ask_total", askTotal.String()),
	)
	return ComputeResult{Action: "inserted", SignalID: row.ID}, nil
}

// GetByCode returns the recent imbalance events for tsCode
// in the (since, now] window, newest first. Used by the
// G18.10b REST handler / G18.10c frontend panel.
func (s *OrderBookImbalanceService) GetByCode(ctx context.Context, tsCode string, since time.Time) ([]model.OrderBookImbalance, error) {
	if tsCode == "" {
		return nil, Wrap("imbalance.GetByCode:empty-tsCode", ErrBadRequest)
	}
	var rows []model.OrderBookImbalance
	err := s.db.WithContext(ctx).
		Where("ts_code = ? AND signal_time >= ?", tsCode, since).
		Order("signal_time DESC").
		Find(&rows).Error
	if err != nil {
		return nil, Wrap(fmt.Sprintf("imbalance.GetByCode:%v", err), ErrInternal)
	}
	return rows, nil
}

// PankouSignalConfig is the signal-relevant subset of
// alphahunter.config.PankouConfig. Lifted to a sub-struct
// so service constructors don't need to import the full
// config package (avoids an import cycle) — main.go builds
// this from global.AH_CONFIG.PankouConfig at boot.
//
// G22.8: this struct is the wire format for the 3 signal
// thresholds (imbalance_threshold / spread_widening_ratio
// / dedup_seconds). The 6 poller timeouts (depth / large_order)
// are passed directly to the job layer (not the service
// layer) because the jobs own the context.WithTimeout call.
type PankouSignalConfig struct {
	ImbalanceThreshold  decimal.Decimal
	SpreadWideningRatio decimal.Decimal
	DedupSeconds        int
}

// SpreadSignalService computes spread-widening events.
//
// G20.3 cleanup: Window is the rolling baseline duration.
// Was a package const (SpreadWindowMinutes = 5); now a
// per-service field that operators can tune via
// pankou_config.spread_window in config.yaml. The const
// default-spread_window above is the package-level
// fallback used when no config is wired.
//
// G22.8: spreadWideningRatio is the curr/baseline ratio
// that fires a spread_widening event. Was a package
// const (SpreadWideningRatio = 1.5); now a per-service
// field sourced from pankou_config.spread_widening_ratio.
type SpreadSignalService struct {
	db  *gorm.DB
	log *zap.Logger
	// Window is the rolling baseline duration. Clamped
	// to >= 1m in NewSpreadSignalService so we always
	// get a meaningful baseline. Exported so main.go can
	// set it after construction; not safe to mutate
	// after the cron starts.
	Window time.Duration
	// spreadWideningRatio is the curr/baseline ratio
	// that fires a spread_widening event. Sourced from
	// pankou_config.spread_widening_ratio; falls back to
	// the SpreadWideningRatio const (1.5) when zero.
	spreadWideningRatio decimal.Decimal
	// bookLock is the G18.10 cleanup companion service
	// that writes a book_lock_signal row when the L1
	// is crossed/locked. Inline-called from Compute.
	// nil-safe: Compute handles nil by skipping the
	// book_lock write (the spread itself still works).
	bookLock *BookLockSignalService
}

// NewSpreadSignalService wires the service with the
// PankouConfig-derived window + ratio values. Pass 0
// (or the zero-value decimal) to fall back to the
// G18.10a defaults (5m window / 1.5 ratio).
func NewSpreadSignalService(db *gorm.DB, log *zap.Logger, window time.Duration, cfg PankouSignalConfig) *SpreadSignalService {
	if log == nil {
		log = zap.NewNop()
	}
	if window < time.Minute {
		window = defaultSpreadWindow
	}
	ratio := cfg.SpreadWideningRatio
	if ratio.IsZero() {
		ratio, _ = decimal.NewFromString(SpreadWideningRatio)
	}
	return &SpreadSignalService{
		db:                  db,
		log:                 log,
		Window:              window,
		spreadWideningRatio: ratio,
	}
}

// SetBookLockService wires the G18.10 cleanup companion
// service after construction. Called from main.go after
// both services are built. nil = book_lock writes are
// skipped (spread.Compute handles nil gracefully).
func (s *SpreadSignalService) SetBookLockService(bl *BookLockSignalService) {
	s.bookLock = bl
}

// Compute reads the latest depth_snapshot for tsCode,
// computes the (ask1-bid1)/mid spread, compares to the
// 5-minute rolling mean, and writes a row if the
// current spread is >= 1.5x the baseline.
//
// Note: depth_snapshot stores bid1/ask1 as the
// `price` column at (side='buy', level=1) and
// (side='sell', level=1) respectively. There's no
// separate `bid1` / `ask1` column on the row.
func (s *SpreadSignalService) Compute(ctx context.Context, tsCode string, signalTime time.Time) (ComputeResult, error) {
	if tsCode == "" {
		return ComputeResult{}, Wrap("spread.Compute:empty-tsCode", ErrBadRequest)
	}
	// Get the latest bid1 (price at side='buy', level=1)
	// and ask1 (price at side='sell', level=1) from the
	// most recent snapshot_time.
	type ba struct {
		Bid1 decimal.Decimal
		Ask1 decimal.Decimal
	}
	var curr ba
	err := s.db.WithContext(ctx).Raw(`
		SELECT
		  (SELECT price FROM depth_snapshot
		    WHERE ts_code = ? AND side = 'buy' AND level = 1
		      AND snapshot_time = (SELECT MAX(snapshot_time) FROM depth_snapshot WHERE ts_code = ?)
		    LIMIT 1) AS bid1,
		  (SELECT price FROM depth_snapshot
		    WHERE ts_code = ? AND side = 'sell' AND level = 1
		      AND snapshot_time = (SELECT MAX(snapshot_time) FROM depth_snapshot WHERE ts_code = ?)
		    LIMIT 1) AS ask1
	`, tsCode, tsCode, tsCode, tsCode).Scan(&curr).Error
	if err != nil {
		return ComputeResult{}, Wrap(fmt.Sprintf("spread.Compute:curr:%v", err), ErrInternal)
	}
	if curr.Bid1.IsZero() || curr.Ask1.IsZero() {
		return ComputeResult{Action: "no_data", Note: "no L1 bid/ask for this code"}, nil
	}
	if !curr.Ask1.GreaterThan(curr.Bid1) {
		// bid >= ask means crossed or locked book — this
		// is its own anomaly (G18.10 cleanup: book_lock
		// signal). Inline detect-and-write via the
		// BookLockSignalService so the historical pattern
		// is observable from the dashboard, not just a
		// transient log note. We still return below_threshold
		// for the spread signal itself (no row) — the
		// book_lock row carries the meaningful event.
		// bookLock may be nil in tests that don't wire it
		// (or during boot races); skip the write in that
		// case rather than nil-deref.
		note := fmt.Sprintf("crossed/locked book: bid=%s ask=%s", curr.Bid1.String(), curr.Ask1.String())
		if s.bookLock != nil {
			blResult, blErr := s.bookLock.DetectAndWrite(ctx, tsCode, curr.Bid1, curr.Ask1, signalTime)
			if blErr != nil {
				// don't fail the spread call on a book_lock
				// write error — log warn and continue with
				// the spread below_threshold result
				s.log.Warn("book_lock: write failed (non-fatal)",
					zap.String("ts_code", tsCode),
					zap.Error(blErr),
				)
			} else if blResult.Action == "inserted" {
				note = fmt.Sprintf("%s; book_lock inserted (id=%d)", note, blResult.SignalID)
			} else if blResult.Action == "deduped" {
				note = fmt.Sprintf("%s; book_lock deduped", note)
			}
		}
		return ComputeResult{
			Action: "below_threshold",
			Note:   note,
		}, nil
	}

	// current spread_pct
	mid := curr.Bid1.Add(curr.Ask1).Div(decimal.NewFromInt(2))
	currSpread := curr.Ask1.Sub(curr.Bid1).Div(mid)

	// baseline = average spread_pct over the last 5 minutes
	// of depth_snapshot L1 rows. We pull distinct
	// snapshot_times in the window, then fetch each
	// one's bid+ask to compute spread.
	var snapshotTimes []time.Time
	err = s.db.WithContext(ctx).Model(&model.DepthSnapshot{}).
		Where("ts_code = ? AND side = 'buy' AND level = 1", tsCode).
		Where("snapshot_time >= ? AND snapshot_time < ?",
			signalTime.Add(-s.Window),
			signalTime).
		Distinct("snapshot_time").
		Order("snapshot_time ASC").
		Pluck("snapshot_time", &snapshotTimes).Error
	if err != nil {
		return ComputeResult{}, Wrap(fmt.Sprintf("spread.Compute:basetimes:%v", err), ErrInternal)
	}
	// Need at least 3 distinct snapshot_times for a
	// meaningful baseline (1-2 is just noise). Skip if
	// we have less.
	if len(snapshotTimes) < 3 {
		return ComputeResult{
			Action: "below_threshold",
			Note:   fmt.Sprintf("insufficient history: %d snapshot(s) in last %s", len(snapshotTimes), s.Window),
		}, nil
	}
	// Fetch bid+ask for each snapshot_time, compute
	// spread_pct, average.
	type barow struct {
		SnapshotTime time.Time
		Side         string
		Price        decimal.Decimal
	}
	var baRows []barow
	err = s.db.WithContext(ctx).Model(&model.DepthSnapshot{}).
		Where("ts_code = ? AND level = 1", tsCode).
		Where("side IN ?", []string{"buy", "sell"}).
		Where("snapshot_time IN ?", snapshotTimes).
		Find(&baRows).Error
	if err != nil {
		return ComputeResult{}, Wrap(fmt.Sprintf("spread.Compute:baselines:%v", err), ErrInternal)
	}
	if len(baRows) == 0 {
		return ComputeResult{Action: "no_data", Note: "no baseline data"}, nil
	}
	// Group by snapshot_time → (bid, ask) → spread.
	byTS := map[time.Time]struct {
		bid, ask decimal.Decimal
		ok       bool
	}{}
	for _, r := range baRows {
		v := byTS[r.SnapshotTime]
		v.ok = true
		if r.Side == "buy" {
			v.bid = r.Price
		} else {
			v.ask = r.Price
		}
		byTS[r.SnapshotTime] = v
	}
	var sum decimal.Decimal
	count := 0
	for _, v := range byTS {
		if !v.ok || v.bid.IsZero() || v.ask.IsZero() {
			continue
		}
		if v.ask.LessThanOrEqual(v.bid) {
			continue
		}
		mid := v.bid.Add(v.ask).Div(decimal.NewFromInt(2))
		if mid.IsZero() {
			continue
		}
		s := v.ask.Sub(v.bid).Div(mid)
		sum = sum.Add(s)
		count++
	}
	if count < 3 {
		return ComputeResult{
			Action: "below_threshold",
			Note:   fmt.Sprintf("insufficient valid baselines: %d", count),
		}, nil
	}
	baseline := sum.Div(decimal.NewFromInt(int64(count)))
	if !baseline.IsPositive() {
		return ComputeResult{
			Action: "below_threshold",
			Note:   fmt.Sprintf("baseline is 0 (count=%d)", count),
		}, nil
	}
	ratio := currSpread.Div(baseline)
	// G22.8: was the SpreadWideningRatio const; now the
	// per-service field sourced from pankou_config.spread_widening_ratio.
	if ratio.LessThan(s.spreadWideningRatio) {
		return ComputeResult{
			Action: "below_threshold",
			Note: fmt.Sprintf("ratio=%s < %s (curr=%s baseline=%s)",
				ratio.String(), s.spreadWideningRatio.String(), currSpread.String(), baseline.String()),
		}, nil
	}
	// Persist
	row := &model.SpreadSignal{
		TSCode:            tsCode,
		SignalTime:        signalTime,
		Bid1:              curr.Bid1,
		Ask1:              curr.Ask1,
		CurrSpreadPct:     currSpread,
		BaselineSpreadPct: baseline,
		Ratio:             ratio,
		SignalType:        model.SpreadSignalWidening,
		WindowMinutes:     int(s.Window.Minutes()),
	}
	if err := s.db.WithContext(ctx).Create(row).Error; err != nil {
		return ComputeResult{}, Wrap(fmt.Sprintf("spread.Compute:insert:%v", err), ErrInternal)
	}
	s.log.Info("spread signal",
		zap.String("ts_code", tsCode),
		zap.String("curr_spread_pct", currSpread.String()),
		zap.String("baseline", baseline.String()),
		zap.String("ratio", ratio.String()),
	)
	return ComputeResult{Action: "inserted", SignalID: row.ID}, nil
}

// GetByCode returns the recent spread-widening events for
// tsCode in the (since, now] window, newest first.
func (s *SpreadSignalService) GetByCode(ctx context.Context, tsCode string, since time.Time) ([]model.SpreadSignal, error) {
	if tsCode == "" {
		return nil, Wrap("spread.GetByCode:empty-tsCode", ErrBadRequest)
	}
	var rows []model.SpreadSignal
	err := s.db.WithContext(ctx).
		Where("ts_code = ? AND signal_time >= ?", tsCode, since).
		Order("signal_time DESC").
		Find(&rows).Error
	if err != nil {
		return nil, Wrap(fmt.Sprintf("spread.GetByCode:%v", err), ErrInternal)
	}
	return rows, nil
}

// ensure unused import guard — math import is reserved
// for future G18.x follow-up that may use a different
// transform (log-return, etc). Keep the import live
// without breaking go vet.
var _ = math.Floor

// ensure unused errors import — fmt.Errorf may end up
// in helper paths in a future G18.x; keep the import live
// for consistency.
var _ = errors.New
