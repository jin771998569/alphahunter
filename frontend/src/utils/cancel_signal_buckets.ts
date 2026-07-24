// Pure helpers for the cancel-signal time-bucket histogram
// (Phase G18.11a). The G18.5 cancel_signal API returns raw event
// rows; the bar chart in StockDetail needs them aggregated into
// fixed-width time buckets so a user can see "which 5-minute
// window had the most 主力撤单".
//
// We do the bucketing client-side (no new backend endpoint) for
// two reasons:
//   1. The 60-minute window the parent already fetches is small
//      enough to bucket in JS without measurable cost.
//   2. Avoiding a new endpoint keeps the cancel_signal schema
//      stable — only one writer (the G18.3 poller) and one
//      reader (the StockDetail view) need to agree on shape.
//
// All helpers are pure so they can be unit-tested in isolation
// and benchmarked. No I/O, no clock side-effects (the caller
// passes `now` for testability).

import type { CancelSignalRow } from '@/api/cancel_signal'

/**
 * One time-bucket aggregate. Fields:
 *   - bucket_start: ISO timestamp of the bucket's left edge
 *     (UTC, but formatted as local time in the UI tooltip)
 *   - total:        count of all signals in this bucket
 *   - rapid_drop:   count of rapid_drop signals
 *   - sudden_clear: count of sudden_clear signals
 *   - total_volume_drop: sum of volume_drop (in 手) across
 *     all signals in the bucket — useful for spotting "which
 *     5min had the most 主力撤单 volume" not just count
 */
export interface CancelSignalBucket {
  bucket_start: string
  total: number
  rapid_drop: number
  sudden_clear: number
  total_volume_drop: number
}

/**
 * Aggregate cancel signals into fixed-width time buckets.
 *
 * Returns a contiguous array covering `[now - windowMs, now)`
 * so empty buckets are visible (e.g. "10:00-10:05 had 0 cancels,
 * 10:05-10:10 had 3") — this is what makes the bar chart useful:
 * the gaps are as informative as the bars.
 *
 * **The partial "current" bucket (the one containing `now`) is
 * excluded** — events at e.g. 10:30:30 won't show up in the
 * 10:30-10:35 bucket because we're still mid-bucket. This keeps
 * the bar chart's heights comparable: every visible bucket is
 * a complete 5-min window.
 *
 * @param items          Raw cancel_signal rows (any order, may
 *                       be empty)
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
export function bucketCancelSignals(
  items: CancelSignalRow[],
  opts: { bucket_minutes?: number; window_minutes?: number; now?: Date } = {},
): CancelSignalBucket[] {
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

  // The "current" bucket is the one containing now. We
  // exclude it so the bar chart only shows complete
  // windows. lastBucketStart is the left edge of the
  // most-recently-completed bucket; firstBucketStart is
  // numBuckets buckets before it.
  const currentBucketStart = Math.floor(now.getTime() / bucketMs) * bucketMs
  const lastBucketStart = currentBucketStart - bucketMs
  const firstBucketStart = lastBucketStart - (numBuckets - 1) * bucketMs
  // Event filter window: [firstBucketStart, currentBucketStart).
  const filterStart = firstBucketStart
  const filterEnd = currentBucketStart

  // Aggregate into a Map keyed by bucket start (ms). Map
  // preserves insertion order in JS so iterating later gives
  // chronological order.
  const agg = new Map<number, CancelSignalBucket>()

  for (const r of items ?? []) {
    const t = new Date(r.signal_time).getTime()
    if (!Number.isFinite(t)) continue
    if (t < filterStart || t >= filterEnd) continue
    const key = Math.floor(t / bucketMs) * bucketMs
    let b = agg.get(key)
    if (!b) {
      b = {
        bucket_start: new Date(key).toISOString(),
        total: 0,
        rapid_drop: 0,
        sudden_clear: 0,
        total_volume_drop: 0,
      }
      agg.set(key, b)
    }
    b.total += 1
    if (r.signal_type === 'rapid_drop') b.rapid_drop += 1
    else if (r.signal_type === 'sudden_clear') b.sudden_clear += 1
    const drop = Number(r.volume_drop)
    if (Number.isFinite(drop)) b.total_volume_drop += drop
  }

  // Walk [firstBucketStart, lastBucketStart] inclusive,
  // filling empty buckets so the bar chart shows a
  // contiguous time axis.
  const out: CancelSignalBucket[] = []
  for (let k = 0; k < numBuckets; k++) {
    const bucketStart = firstBucketStart + k * bucketMs
    const existing = agg.get(bucketStart)
    if (existing) {
      out.push(existing)
    } else {
      out.push({
        bucket_start: new Date(bucketStart).toISOString(),
        total: 0,
        rapid_drop: 0,
        sudden_clear: 0,
        total_volume_drop: 0,
      })
    }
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
