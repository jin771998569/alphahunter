// Pure helpers for the extra-signals time-bucket histogram
// (Phase G18.10/11c). The G18.10 panel shows three lists
// (imbalance / spread / book_lock); the operator wants to see
// "how many of each kind of order-book anomaly fired in each
// 5-min window" — i.e. the bar chart pattern from G18.11a
// extended to all three types on one axis.
//
// We do the bucketing client-side (no new backend endpoint)
// for two reasons:
//   1. The data we bucket is small (60-min window × 3 types
//      ≤ 1000 rows total). Computing in JS is sub-ms.
//   2. Avoiding a new endpoint keeps the imbalance / spread /
//      book_lock schema stable — only the poller writes, only
//      the StockDetail view reads.
//
// The "kind" tag on each item is what makes this a
// multi-series bucket instead of three separate buckets.
// Caller merges the three fetch results into a single
// typed array; we count by kind.
//
// All helpers are pure so they can be unit-tested in isolation
// and benchmarked. No I/O, no clock side-effects (the caller
// passes `now` for testability).

import type { ImbalanceRow, SpreadSignalRow, BookLockRow } from '@/api/extra_signals'

/**
 * Tagged union of all three G18.10 signal types. Caller
 * constructs the array from the three API responses (one row
 * per fetch item, with `kind` set by the source list).
 *
 *   const merged: ExtraSignalItem[] = [
 *     ...(imbalanceData ?? []).map((r) => ({ kind: 'imbalance' as const, signal_time: r.signal_time })),
 *     ...(spreadData ?? []).map((r) => ({ kind: 'spread' as const, signal_time: r.signal_time })),
 *     ...(bookLockData ?? []).map((r) => ({ kind: 'book_lock' as const, signal_time: r.signal_time })),
 *   ]
 *
 * Only `signal_time` and `kind` are used by the bucket; we
 * accept the union rather than re-mapping to a stripped type
 * so callers can read other fields from the original rows
 * (e.g. for tooltips).
 */
export type ExtraSignalItem =
  | { kind: 'imbalance'; signal_time: string }
  | { kind: 'spread'; signal_time: string }
  | { kind: 'book_lock'; signal_time: string }

export type ExtraSignalKind = 'imbalance' | 'spread' | 'book_lock'

/**
 * One time-bucket aggregate across all three signal kinds.
 *
 *   - bucket_start: ISO timestamp of the bucket's left edge
 *     (UTC, but formatted as local time in the UI tooltip)
 *   - imbalance:   count of imbalance events in this bucket
 *   - spread:      count of spread-widening events
 *   - book_lock:   count of book-lock events
 *   - total:       sum of the three counts
 */
export interface ExtraSignalBucket {
  bucket_start: string
  imbalance: number
  spread: number
  book_lock: number
  total: number
}

/**
 * Aggregate extra signals (mixed kinds) into fixed-width
 * time buckets.
 *
 * Returns a contiguous array covering `[now - windowMs, now)`
 * so empty buckets are visible (e.g. "10:00-10:05 had 0
 * anomalies, 10:05-10:10 had 3") — this is what makes the
 * bar chart useful: the gaps are as informative as the bars.
 *
 * **The partial "current" bucket (the one containing `now`) is
 * excluded** — events at e.g. 10:30:30 won't show up in the
 * 10:30-10:35 bucket because we're still mid-bucket. This
 * keeps the bar chart's heights comparable: every visible
 * bucket is a complete window.
 *
 * @param items          Mixed extra_signal items, each tagged
 *                       with a `kind` (imbalance / spread /
 *                       book_lock). Any order, may be empty.
 * @param opts.bucket_minutes  Bucket width in minutes. Clamped
 *                       to [1, 60]. Default 5.
 * @param opts.window_minutes   Total lookback window from `now`
 *                       backward. Clamped to [bucket_minutes,
 *                       1440]. Default 60.
 * @param opts.now        Reference "now" — caller-supplied for
 *                       testability. Defaults to `new Date()`.
 *
 * Buckets are aligned to **UTC minute boundaries** (so the same
 * instant always lands in the same bucket, regardless of when
 * the function is called). The UI converts bucket_start to
 * local time for display.
 */
export function bucketExtraSignals(
  items: ExtraSignalItem[],
  opts: { bucket_minutes?: number; window_minutes?: number; now?: Date } = {},
): ExtraSignalBucket[] {
  const bucketMin = clamp(Math.floor(opts.bucket_minutes ?? 5), 1, 60)
  const windowMin = clamp(
    Math.floor(opts.window_minutes ?? 60),
    bucketMin,
    1440,
  )
  const now = opts.now ?? new Date()
  const bucketMs = bucketMin * 60_000
  const windowMs = windowMin * 60_000
  const numBuckets = Math.max(1, Math.round(windowMs / bucketMs))

  // Exclude the partial "current" bucket — see header.
  const currentBucketStart = Math.floor(now.getTime() / bucketMs) * bucketMs
  const lastBucketStart = currentBucketStart - bucketMs
  const firstBucketStart = lastBucketStart - (numBuckets - 1) * bucketMs
  const filterStart = firstBucketStart
  const filterEnd = currentBucketStart

  // Map keyed by bucket start (ms). Map preserves insertion
  // order in JS so iterating later gives chronological order.
  const agg = new Map<number, ExtraSignalBucket>()

  for (const it of items ?? []) {
    const t = new Date(it.signal_time).getTime()
    if (!Number.isFinite(t)) continue
    if (t < filterStart || t >= filterEnd) continue
    const key = Math.floor(t / bucketMs) * bucketMs
    let b = agg.get(key)
    if (!b) {
      b = {
        bucket_start: new Date(key).toISOString(),
        imbalance: 0,
        spread: 0,
        book_lock: 0,
        total: 0,
      }
      agg.set(key, b)
    }
    b[it.kind] += 1
    b.total += 1
  }

  // Walk [firstBucketStart, lastBucketStart] inclusive,
  // filling empty buckets so the bar chart shows a
  // contiguous time axis.
  const out: ExtraSignalBucket[] = []
  for (let k = 0; k < numBuckets; k++) {
    const bucketStart = firstBucketStart + k * bucketMs
    const existing = agg.get(bucketStart)
    if (existing) {
      out.push(existing)
    } else {
      out.push({
        bucket_start: new Date(bucketStart).toISOString(),
        imbalance: 0,
        spread: 0,
        book_lock: 0,
        total: 0,
      })
    }
  }
  return out
}

/**
 * Build a tagged `ExtraSignalItem[]` from the three API
 * responses. Each row only needs `signal_time` (the bucket
 * key) and the kind tag. The helper exists so the call site
 * is one line and the typing stays tight — without it the
 * `.map((r) => ({ ... }))` boilerplate shows up in every
 * call site and is easy to typo.
 */
export function mergeExtraSignalRows(
  imbalance?: ImbalanceRow[] | null,
  spread?: SpreadSignalRow[] | null,
  bookLock?: BookLockRow[] | null,
): ExtraSignalItem[] {
  const out: ExtraSignalItem[] = []
  for (const r of imbalance ?? []) {
    out.push({ kind: 'imbalance', signal_time: r.signal_time })
  }
  for (const r of spread ?? []) {
    out.push({ kind: 'spread', signal_time: r.signal_time })
  }
  for (const r of bookLock ?? []) {
    out.push({ kind: 'book_lock', signal_time: r.signal_time })
  }
  return out
}

/** Clamp x to [lo, hi] (no-op if already in range). */
function clamp(x: number, lo: number, hi: number): number {
  if (!Number.isFinite(x)) return lo
  if (x < lo) return lo
  if (x > hi) return hi
  return x
}
