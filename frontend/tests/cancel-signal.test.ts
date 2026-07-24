import { describe, it, expect, vi, beforeEach } from 'vitest'

// Mock the http client. We never want a real network call in
// unit tests; we only care that the API client forwards params
// correctly and maps error status codes to the right return
// shape (null on 404, throw on everything else).
const { mockedGet } = vi.hoisted(() => ({ mockedGet: vi.fn() }))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import { fetchCancelSignalByCode, toNum, type CancelSignalByCodeResp, type CancelSignalRow } from '@/api/cancel_signal'
import { bucketCancelSignals } from '@/utils/cancel_signal_buckets'

const mockedHttpGet = vi.mocked(mockedGet)

beforeEach(() => {
  mockedHttpGet.mockReset()
})

describe('toNum', () => {
  it('parses decimal-strings from the wire', () => {
    expect(toNum('100')).toBe(100)
    expect(toNum('0')).toBe(0)
    expect(toNum('-50.5')).toBe(-50.5)
  })
  it('returns null for null / undefined / empty', () => {
    expect(toNum(null)).toBeNull()
    expect(toNum(undefined)).toBeNull()
    expect(toNum('')).toBeNull()
    expect(toNum('null')).toBeNull()
  })
  it('returns the number when already numeric', () => {
    expect(toNum(42)).toBe(42)
    expect(toNum(0)).toBe(0)
  })
  it('returns null for non-finite numbers', () => {
    expect(toNum(NaN)).toBeNull()
    expect(toNum(Infinity)).toBeNull()
  })
})

describe('fetchCancelSignalByCode', () => {
  it('returns the parsed payload on 200', async () => {
    const payload: CancelSignalByCodeResp = {
      ts_code: '600519.SH',
      minutes: 60,
      count: 2,
      items: [
        {
          id: 1,
          ts_code: '600519.SH',
          signal_time: '2026-07-22T10:00:00Z',
          side: 'buy',
          level: 1,
          price: '1700.50',
          volume_before: '200',
          volume_after: '50',
          volume_drop: '150',
          signal_type: 'rapid_drop',
          created_at: '2026-07-22T10:00:00Z',
        },
        {
          id: 2,
          ts_code: '600519.SH',
          signal_time: '2026-07-22T10:05:00Z',
          side: 'sell',
          level: 2,
          price: '1701.00',
          volume_before: '300',
          volume_after: '0',
          volume_drop: '300',
          signal_type: 'sudden_clear',
          created_at: '2026-07-22T10:05:00Z',
        },
      ],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchCancelSignalByCode('600519.SH')
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/cancel-signal/600519.SH', { params: {} })
  })

  it('forwards minutes as a query param when provided', async () => {
    const payload: CancelSignalByCodeResp = {
      ts_code: 'X.SH',
      minutes: 120,
      count: 0,
      items: [],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchCancelSignalByCode('X.SH', { minutes: 120 })
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/cancel-signal/X.SH', { params: { minutes: 120 } })
  })

  it('returns null on 404 (no cancel events in the window)', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)
    expect(await fetchCancelSignalByCode('999999.SH')).toBeNull()
  })

  it('rethrows non-404 errors so the global interceptor can show a toast', async () => {
    const err = { response: { status: 500 }, message: 'internal' }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchCancelSignalByCode('600000.SH')).rejects.toBe(err)
  })

  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchCancelSignalByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })

  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({ data: { ts_code: 'x', minutes: 60, count: 0, items: [] } })
    await fetchCancelSignalByCode('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/cancel-signal/abcdef.sh')
  })
})

/** Build a CancelSignalRow at a given ISO time with optional
 *  overrides. Used by the bucketCancelSignals tests. */
function row(isoTime: string, type: 'rapid_drop' | 'sudden_clear', drop = 100, side: 'buy' | 'sell' = 'buy', level = 1): CancelSignalRow {
  return {
    id: 0,
    ts_code: 'X.SH',
    signal_time: isoTime,
    side,
    level,
    price: '100.00',
    volume_before: '200',
    volume_after: '100',
    volume_drop: String(drop),
    signal_type: type,
    created_at: isoTime,
  }
}

describe('bucketCancelSignals', () => {
  // The bucketing function uses UTC minute boundaries and
  // a caller-supplied `now` so the tests can pin time.
  // Reference: 2026-07-22T10:30:00Z.
  const now = new Date('2026-07-22T10:30:00Z')

  it('returns an empty contiguous array when items is empty', () => {
    const out = bucketCancelSignals([], { bucket_minutes: 5, window_minutes: 30, now })
    expect(out).toHaveLength(6) // 30 / 5 = 6 buckets
    expect(out.every((b) => b.total === 0)).toBe(true)
  })

  it('buckets events by 5-minute windows', () => {
    const items: CancelSignalRow[] = [
      row('2026-07-22T10:25:10Z', 'rapid_drop'),     // bucket 10:25
      row('2026-07-22T10:25:30Z', 'sudden_clear'),   // bucket 10:25
      row('2026-07-22T10:28:00Z', 'rapid_drop'),     // bucket 10:25 (still 10:25-10:30)
      row('2026-07-22T10:11:00Z', 'rapid_drop'),     // bucket 10:10
    ]
    const out = bucketCancelSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    expect(out).toHaveLength(6)
    // 10:25 bucket: 3 signals (2 rapid, 1 sudden)
    const b1025 = out.find((b) => b.bucket_start === '2026-07-22T10:25:00.000Z')!
    expect(b1025.total).toBe(3)
    expect(b1025.rapid_drop).toBe(2)
    expect(b1025.sudden_clear).toBe(1)
    // 10:10 bucket: 1 signal
    const b1010 = out.find((b) => b.bucket_start === '2026-07-22T10:10:00.000Z')!
    expect(b1010.total).toBe(1)
    expect(b1010.rapid_drop).toBe(1)
  })

  it('keeps empty buckets visible so the bar chart shows a contiguous x-axis', () => {
    const items: CancelSignalRow[] = [
      row('2026-07-22T10:05:00Z', 'rapid_drop'),  // bucket 10:05
      row('2026-07-22T10:20:00Z', 'sudden_clear'), // bucket 10:20
    ]
    const out = bucketCancelSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    // 6 buckets (10:00..10:25), all should be present.
    // Note: the partial current bucket (10:30-10:35) is excluded
    // by design — see cancel_signal_buckets.ts docstring.
    expect(out).toHaveLength(6)
    const counts = out.map((b) => b.total)
    expect(counts).toEqual([0, 1, 0, 0, 1, 0])
    // Bucket start times are the LEFT edge of each window.
    expect(out.map((b) => b.bucket_start)).toEqual([
      '2026-07-22T10:00:00.000Z',
      '2026-07-22T10:05:00.000Z',
      '2026-07-22T10:10:00.000Z',
      '2026-07-22T10:15:00.000Z',
      '2026-07-22T10:20:00.000Z',
      '2026-07-22T10:25:00.000Z',
    ])
  })

  it('sums volume_drop per bucket', () => {
    const items: CancelSignalRow[] = [
      row('2026-07-22T10:25:10Z', 'rapid_drop', 100),
      row('2026-07-22T10:26:30Z', 'sudden_clear', 250),
      row('2026-07-22T10:27:00Z', 'rapid_drop', 50),
    ]
    const out = bucketCancelSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    const b1025 = out.find((b) => b.bucket_start === '2026-07-22T10:25:00.000Z')!
    expect(b1025.total_volume_drop).toBe(400)
  })

  it('ignores events outside the window', () => {
    const items: CancelSignalRow[] = [
      row('2026-07-22T10:25:00Z', 'rapid_drop'),  // in-window (10:00-10:30)
      row('2026-07-22T09:55:00Z', 'rapid_drop'),  // out: < 10:00
      row('2026-07-22T10:30:30Z', 'rapid_drop'),  // out: > 10:30 (next bucket)
    ]
    const out = bucketCancelSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    const totals = out.map((b) => b.total).reduce((a, b) => a + b, 0)
    expect(totals).toBe(1)
  })

  it('clamps bucket_minutes to [1, 60]', () => {
    const out1 = bucketCancelSignals([], { bucket_minutes: 0, window_minutes: 10, now })
    expect(out1).toHaveLength(10) // clamped to 1 min bucket
    const out2 = bucketCancelSignals([], { bucket_minutes: 999, window_minutes: 60, now })
    expect(out2).toHaveLength(1) // clamped to 60 min bucket
  })

  it('clamps window_minutes to [bucket_minutes, 1440]', () => {
    // bucket=5, window=2 -> clamped to 5 → 1 bucket
    const out1 = bucketCancelSignals([], { bucket_minutes: 5, window_minutes: 2, now })
    expect(out1).toHaveLength(1)
    // bucket=5, window=9999 -> clamped to 1440 → 288 buckets
    const out2 = bucketCancelSignals([], { bucket_minutes: 5, window_minutes: 9999, now })
    expect(out2).toHaveLength(288)
  })

  it('skips events with unparseable signal_time without throwing', () => {
    const items: CancelSignalRow[] = [
      row('not-a-date', 'rapid_drop'),
      row('2026-07-22T10:25:00Z', 'rapid_drop'),
    ]
    const out = bucketCancelSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    const totals = out.map((b) => b.total).reduce((a, b) => a + b, 0)
    expect(totals).toBe(1)
  })

  it('treats unknown signal_type as 0 in both type counters but still counts in total', () => {
    const items: CancelSignalRow[] = [
      { ...row('2026-07-22T10:25:00Z', 'rapid_drop'), signal_type: 'mystery' as never },
    ]
    const out = bucketCancelSignals(items, { bucket_minutes: 5, window_minutes: 30, now })
    const b = out.find((b) => b.bucket_start === '2026-07-22T10:25:00.000Z')!
    expect(b.total).toBe(1)
    expect(b.rapid_drop).toBe(0)
    expect(b.sudden_clear).toBe(0)
  })
})
