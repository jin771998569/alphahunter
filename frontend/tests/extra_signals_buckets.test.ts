import { describe, it, expect } from 'vitest'

// Pure-function tests for the G18.10/11c extra-signals
// bucket helper. Mirrors the cancel-signal bucket test
// pattern (G18.11a) — same "now" fixture, same boundary
// semantics (UTC minute alignment, partial-current-bucket
// excluded, empty buckets visible).

import {
  bucketExtraSignals,
  mergeExtraSignalRows,
  type ExtraSignalItem,
  type ExtraSignalKind,
} from '@/utils/extra_signals_buckets'
import type { ImbalanceRow, SpreadSignalRow, BookLockRow } from '@/api/extra_signals'

// Tag an item with a kind. The bucketing function only reads
// `signal_time` and `kind`; this is the only setup the tests
// need.
function item(kind: ExtraSignalKind, isoTime: string): ExtraSignalItem {
  return { kind, signal_time: isoTime }
}

describe('bucketExtraSignals', () => {
  // Same reference time as the cancel-signal tests so the
  // boundary behavior is consistent and easy to reason
  // about. now=10:30 means the current bucket is 10:30-10:35
  // and the most recent completed bucket is 10:25-10:30.
  const now = new Date('2026-07-22T10:30:00Z')

  it('returns an empty contiguous array when items is empty', () => {
    const out = bucketExtraSignals([], { bucket_minutes: 5, window_minutes: 30, now })
    expect(out).toHaveLength(6) // 30 / 5 = 6 buckets
    expect(out.every((b) => b.total === 0)).toBe(true)
    expect(out.every((b) => b.imbalance === 0 && b.spread === 0 && b.book_lock === 0)).toBe(true)
  })

  it('counts each kind into its own bucket slot', () => {
    const items: ExtraSignalItem[] = [
      item('imbalance', '2026-07-22T10:25:10Z'),
      item('imbalance', '2026-07-22T10:25:30Z'),
      item('spread',    '2026-07-22T10:25:45Z'),
      item('book_lock', '2026-07-22T10:25:50Z'),
      // 10:20 bucket
      item('spread',    '2026-07-22T10:21:00Z'),
      item('book_lock', '2026-07-22T10:22:00Z'),
    ]
    const out = bucketExtraSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    expect(out).toHaveLength(6)
    const b1025 = out.find((b) => b.bucket_start === '2026-07-22T10:25:00.000Z')!
    expect(b1025.imbalance).toBe(2)
    expect(b1025.spread).toBe(1)
    expect(b1025.book_lock).toBe(1)
    expect(b1025.total).toBe(4)
    const b1020 = out.find((b) => b.bucket_start === '2026-07-22T10:20:00.000Z')!
    expect(b1020.imbalance).toBe(0)
    expect(b1020.spread).toBe(1)
    expect(b1020.book_lock).toBe(1)
    expect(b1020.total).toBe(2)
  })

  it('keeps empty buckets visible so the bar chart shows a contiguous x-axis', () => {
    const items: ExtraSignalItem[] = [
      item('imbalance', '2026-07-22T10:05:00Z'),
      item('spread',    '2026-07-22T10:20:00Z'),
    ]
    const out = bucketExtraSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    // 6 buckets (10:00..10:25), all should be present.
    expect(out).toHaveLength(6)
    const starts = out.map((b) => b.bucket_start)
    expect(starts).toEqual([
      '2026-07-22T10:00:00.000Z',
      '2026-07-22T10:05:00.000Z',
      '2026-07-22T10:10:00.000Z',
      '2026-07-22T10:15:00.000Z',
      '2026-07-22T10:20:00.000Z',
      '2026-07-22T10:25:00.000Z',
    ])
    const b1010 = out.find((b) => b.bucket_start === '2026-07-22T10:10:00.000Z')!
    expect(b1010.total).toBe(0)
  })

  it('ignores events outside the window (too old)', () => {
    const items: ExtraSignalItem[] = [
      item('imbalance', '2026-07-22T09:55:00Z'), // 35 min before now, outside
      item('imbalance', '2026-07-22T10:00:00Z'), // exactly on firstBucketStart, included
    ]
    const out = bucketExtraSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    // 35min event is before filterStart=10:00, dropped
    const total = out.reduce((acc, b) => acc + b.total, 0)
    expect(total).toBe(1)
  })

  it('excludes the partial "current" bucket (containing now)', () => {
    // now=10:30 → current bucket is 10:30-10:35, should NOT
    // appear. Events in 10:30-10:35 are dropped.
    const items: ExtraSignalItem[] = [
      item('imbalance', '2026-07-22T10:30:30Z'), // in partial bucket — should be dropped
      item('spread',    '2026-07-22T10:29:00Z'), // in 10:25-10:30 — should be kept
    ]
    const out = bucketExtraSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    // 6 buckets from 10:00 to 10:25 inclusive. 10:30 not in
    // the list (it's the partial current bucket).
    const starts = out.map((b) => b.bucket_start)
    expect(starts).not.toContain('2026-07-22T10:30:00.000Z')
    const b1025 = out.find((b) => b.bucket_start === '2026-07-22T10:25:00.000Z')!
    expect(b1025.spread).toBe(1)
    expect(b1025.imbalance).toBe(0)
  })

  it('clamps bucket_minutes to [1, 60]', () => {
    const out1 = bucketExtraSignals([], { bucket_minutes: 0, window_minutes: 10, now })
    // bucket_minutes=0 → 1, window=10 → 10 buckets
    expect(out1).toHaveLength(10)
    const out2 = bucketExtraSignals([], { bucket_minutes: 999, window_minutes: 60, now })
    // bucket_minutes=999 → 60, window=60 → 1 bucket
    expect(out2).toHaveLength(1)
  })

  it('clamps window_minutes to [bucket_minutes, 1440]', () => {
    // window_minutes < bucket_minutes → bucket_minutes
    const out1 = bucketExtraSignals([], { bucket_minutes: 30, window_minutes: 5, now })
    expect(out1).toHaveLength(1)
    // window_minutes > 1440 → 1440
    const out2 = bucketExtraSignals([], { bucket_minutes: 60, window_minutes: 9999, now })
    expect(out2).toHaveLength(24) // 1440 / 60
  })

  it('handles invalid signal_time gracefully (skips)', () => {
    const items = [
      item('imbalance', 'not-a-date'),
      item('imbalance', '2026-07-22T10:25:00Z'),
    ] as unknown as ExtraSignalItem[]
    const out = bucketExtraSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    const total = out.reduce((acc, b) => acc + b.total, 0)
    expect(total).toBe(1) // only the valid one
  })

  it('returns 1 bucket when window_minutes === bucket_minutes', () => {
    const out = bucketExtraSignals([], { bucket_minutes: 5, window_minutes: 5, now })
    expect(out).toHaveLength(1)
  })
})

describe('mergeExtraSignalRows', () => {
  it('tags each row with the source kind and merges into a flat array', () => {
    const imb: ImbalanceRow[] = [
      { id: 1, ts_code: 'X', signal_time: '2026-07-22T10:00:00Z', bid_total: '100', ask_total: '50', imbalance_pct: '0.3', signal_type: 'imbalance_buy_extreme', levels_used: 5, created_at: '2026-07-22T10:00:00Z' },
    ]
    const sp: SpreadSignalRow[] = [
      { id: 1, ts_code: 'X', signal_time: '2026-07-22T10:00:00Z', bid1: '100', ask1: '102', curr_spread_pct: '0.02', baseline_spread_pct: '0.001', ratio: '20', signal_type: 'spread_widening', window_minutes: 5, created_at: '2026-07-22T10:00:00Z' },
    ]
    const bl: BookLockRow[] = [
      { id: 1, ts_code: 'X', signal_time: '2026-07-22T10:00:00Z', bid1: '100.05', ask1: '100.00', lock_type: 'crossed', created_at: '2026-07-22T10:00:00Z' },
    ]
    const merged = mergeExtraSignalRows(imb, sp, bl)
    expect(merged).toHaveLength(3)
    expect(merged[0].kind).toBe('imbalance')
    expect(merged[1].kind).toBe('spread')
    expect(merged[2].kind).toBe('book_lock')
  })

  it('treats null / undefined inputs as empty lists', () => {
    expect(mergeExtraSignalRows(null, undefined, null)).toEqual([])
    expect(mergeExtraSignalRows([], [], [])).toEqual([])
  })

  it('a single list maps to a single-kind merged array', () => {
    const sp: SpreadSignalRow[] = [
      { id: 1, ts_code: 'X', signal_time: '2026-07-22T10:00:00Z', bid1: '100', ask1: '102', curr_spread_pct: '0.02', baseline_spread_pct: '0.001', ratio: '20', signal_type: 'spread_widening', window_minutes: 5, created_at: '2026-07-22T10:00:00Z' },
    ]
    const merged = mergeExtraSignalRows(undefined, sp, undefined)
    expect(merged).toHaveLength(1)
    expect(merged[0].kind).toBe('spread')
  })
})
