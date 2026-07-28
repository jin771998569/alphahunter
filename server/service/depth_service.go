package service

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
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

// DepthBucket is the per-period volume aggregate returned by
// Aggregate. One row per (ts_code, bucket_start) covering
// the [since, now) window. Fields:
//
//   - bucket_start:      UTC minute-aligned left edge
//   - bid_volume_total:  sum of volume (in 手) for side='buy',
//                        all levels, all snapshots in the bucket
//   - ask_volume_total:  same for side='sell'
//   - bid_amount_total:  sum of price × volume for buy side
//                        (the "money waiting on the bid")
//   - ask_amount_total:  same for ask side
//   - bid_order_count:   sum of order_count for buy side
//   - ask_order_count:   same for ask side
//   - snapshot_count:    distinct snapshot_time values in the
//                        bucket — useful for "how many ticks
//                        fired" telemetry
//
// G18.x.a: this is the "volume profile over time" series.
// The frontend G18.x.b renders bid/ask volume as a stacked
// bar chart (one bar per bucket) so the operator can see
// "did the bid stack grow or shrink over the last 60 min".
//
// Volume / amount are decimal — same units as the source
// (手 for volume, 元 for amount at price × volume).
type DepthBucket struct {
	BucketStart     time.Time
	BidVolumeTotal  decimal.Decimal
	AskVolumeTotal  decimal.Decimal
	BidAmountTotal  decimal.Decimal
	AskAmountTotal  decimal.Decimal
	BidOrderCount   int64
	AskOrderCount   int64
	SnapshotCount   int
}

// Aggregate buckets the [now - windowMinutes, now) depth
// history for tsCode into fixed-width UTC-aligned buckets
// and returns per-bucket buy/sell totals. Used by the
// G18.x.b frontend "volume profile over time" panel
// (G18.x.a follow-up).
//
// Design notes:
//
//   - **No new table, no new cron.** The G18.3 hot poller
//     already writes 1 depth_snapshot per (ts_code, side,
//     level) every 10s. Aggregate reads from the same
//     table — zero new IO, zero new scheduling.
//
//   - **Single SQL fetch + in-memory bucket.** At 60min ×
//     6 ticks/min × 20 rows = 7200 rows per code per
//     minute-resolution aggregation, or 60min × 6 ticks/min
//     × 20 rows = 7200 rows (same) for 1min bucket. Worst
//     case is 24h × 6 × 20 = 2880 × 20 = 57,600 rows for
//     a 1-day 1m window. All under 100k rows, well within
//     in-memory bucketing cost on Go map[time.Time]*struct.
//
//   - **UTC minute alignment** (same as G18.11a
//     bucketCancelSignals + G18.10/11c bucketExtraSignals)
//     so the same instant always lands in the same bucket
//     regardless of when the function is called. The UI
//     converts bucket_start to local time for display.
//
//   - **Partial "current" bucket excluded** — events at
//     e.g. 10:30:30 won't show up in the 10:30-10:35
//     bucket when caller passes now=10:30. This keeps
//     bar heights comparable.
//
//   - **Empty buckets are emitted** so the bar chart
//     shows a contiguous x-axis (e.g. 10:00-10:05 had 0
//     ticks, 10:05-10:10 had 3 ticks).
//
// bucketMinutes clamped to [1, 60]. windowMinutes
// clamped to [bucketMinutes, 1440] (matches the G18.4
// depth/history clamp; the depth table is 1h TTL per
// G18.3 housekeeping so larger windows are no-ops).
func (s *DepthService) Aggregate(
	ctx context.Context,
	tsCode string,
	bucketMinutes int,
	windowMinutes int,
) ([]DepthBucket, error) {
	// Delegate to the time-pinnable variant with the
	// current wall clock. Tests use aggregateWithNow
	// directly to pin time and avoid cross-minute-boundary
	// flakiness.
	return s.aggregateWithNow(ctx, tsCode, bucketMinutes, windowMinutes, time.Now())
}

// aggregateWithNow is the testable variant of Aggregate
// — caller supplies `now` so the partial-current-bucket
// boundary and the bucket math are deterministic. Public
// callers (handlers) go through Aggregate; tests call
// this directly with a fixed `now` to avoid wall-clock
// drift across the test setup / Aggregate call boundary.
func (s *DepthService) aggregateWithNow(
	ctx context.Context,
	tsCode string,
	bucketMinutes int,
	windowMinutes int,
	now time.Time,
) ([]DepthBucket, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	bm := bucketMinutes
	if bm < 1 {
		bm = 1
	}
	if bm > 60 {
		bm = 60
	}
	wm := windowMinutes
	if wm < bm {
		wm = bm
	}
	if wm > 1440 {
		wm = 1440
	}

	bucketMs := int64(bm) * 60_000
	windowMs := int64(wm) * 60_000
	// Exclude partial current bucket (same boundary as
	// the G18.11a / G18.10/11c bucket helpers).
	currentBucketStartMs := (now.UnixMilli() / bucketMs) * bucketMs
	firstBucketStartMs := currentBucketStartMs - windowMs
	filterStart := time.UnixMilli(firstBucketStartMs)
	filterEnd := time.UnixMilli(currentBucketStartMs)

	// Single fetch: GORM's (ts_code, snapshot_time)
	// composite index covers the WHERE, and the index
	// ordering matches our ORDER BY so the planner
	// returns rows in chronological order without a sort.
	// Bound the row count to 200k as a sanity check — at
	// 20 rows/snapshot and 10s hot tick, 200k = 16.7h of
	// snapshots for a single code, well above the
	// retention cap. If we see this fire, the cron is
	// going wild or retention is broken.
	var rows []model.DepthSnapshot
	if err := s.db.WithContext(ctx).
		Where("ts_code = ? AND snapshot_time >= ? AND snapshot_time < ?", tsCode, filterStart, filterEnd).
		Order("snapshot_time asc, side asc, level asc").
		Limit(200000).
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("Depth.Aggregate: %v", err), ErrInternal)
	}

	// Walk rows and aggregate into per-bucket, per-side
	// sums. We use a single Map keyed by
	// bucket_start_unix_ms (int64) so we don't allocate
	// a time.Time per lookup.
	type bucketAcc struct {
		bucketStart    time.Time
		bidVol         decimal.Decimal
		askVol         decimal.Decimal
		bidAmt         decimal.Decimal
		askAmt         decimal.Decimal
		bidOrderCount  int64
		askOrderCount  int64
		snapshotTimes  map[int64]struct{} // dedup snapshot_time per bucket
	}
	accByBucket := make(map[int64]*bucketAcc, 64)
	// Track the leftmost / rightmost populated bucket so
	// we can range-walk later. Empty buckets BETWEEN
	// populated ones are still emitted; buckets OUTSIDE
	// [firstBucketStart, lastBucketStart] are skipped.
	var (
		firstSeenMs int64 = -1
		lastSeenMs  int64 = -1
	)

	for _, r := range rows {
		tsMs := r.SnapshotTime.UnixMilli()
		// Drop any rows that landed in the partial current
		// bucket (defensive — the SQL already excluded
		// them, but the comparison is cheap).
		if tsMs >= currentBucketStartMs {
			continue
		}
		bucketKey := (tsMs / bucketMs) * bucketMs
		acc, ok := accByBucket[bucketKey]
		if !ok {
			acc = &bucketAcc{
				bucketStart:   time.UnixMilli(bucketKey),
				snapshotTimes: make(map[int64]struct{}, 8),
			}
			accByBucket[bucketKey] = acc
		}
		// Price × volume (in 元) for the amount metric.
		// Multiply first to keep precision, sum at the end.
		amt := r.Price.Mul(r.Volume)
		switch r.Side {
		case "buy":
			acc.bidVol = acc.bidVol.Add(r.Volume)
			acc.bidAmt = acc.bidAmt.Add(amt)
			acc.bidOrderCount += int64(r.OrderCount)
		case "sell":
			acc.askVol = acc.askVol.Add(r.Volume)
			acc.askAmt = acc.askAmt.Add(amt)
			acc.askOrderCount += int64(r.OrderCount)
		default:
			// Unknown side (defensive — the G18.1 source
			// adapter only emits 'buy'/'sell'). Skip without
			// counting rather than corrupting the bid/ask
			// sums.
			continue
		}
		// Dedup snapshot_time per bucket so the
		// snapshot_count reflects distinct ticks, not
		// 20x-per-tick (one per level per side).
		acc.snapshotTimes[tsMs] = struct{}{}
		if firstSeenMs == -1 || bucketKey < firstSeenMs {
			firstSeenMs = bucketKey
		}
		if bucketKey > lastSeenMs {
			lastSeenMs = bucketKey
		}
	}

	// No data → return empty slice. Caller maps this to
	// 404 (matches the G18.4 / G18.10b "no events" path).
	if len(accByBucket) == 0 {
		return []DepthBucket{}, nil
	}

	// Walk [firstSeenMs, lastSeenMs] in bucketMs steps
	// and emit one row per bucket (including empty ones
	// between first and last). Buckets outside
	// [firstBucketStart, lastBucketStart] are skipped —
	// they're the partial current bucket, already
	// excluded by SQL.
	lastBucketStart := lastSeenMs
	firstBucketStart := firstSeenMs
	out := make([]DepthBucket, 0, (lastBucketStart-firstBucketStart)/bucketMs+1)
	for k := firstBucketStart; k <= lastBucketStart; k += bucketMs {
		acc, ok := accByBucket[k]
		if !ok {
			out = append(out, DepthBucket{
				BucketStart: time.UnixMilli(k),
			})
			continue
		}
		out = append(out, DepthBucket{
			BucketStart:    acc.bucketStart,
			BidVolumeTotal: acc.bidVol,
			AskVolumeTotal: acc.askVol,
			BidAmountTotal: acc.bidAmt,
			AskAmountTotal: acc.askAmt,
			BidOrderCount:  acc.bidOrderCount,
			AskOrderCount:  acc.askOrderCount,
			SnapshotCount:  len(acc.snapshotTimes),
		})
	}
	return out, nil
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
