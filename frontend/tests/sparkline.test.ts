import { describe, it, expect, vi, beforeEach } from 'vitest'
import { generateDevSparkline, fetchSparkline } from '@/api/sparkline'
import type { KLinePoint } from '@/api/market'

// Mock the underlying kline API so we can control success/failure scenarios
// without hitting the real backend.
vi.mock('@/api/market', () => ({
  fetchKLine: vi.fn(),
}))

import { fetchKLine } from '@/api/market'

const mockedFetchKLine = vi.mocked(fetchKLine)

/** Build a KLinePoint with sensible defaults for the fields fetchSparkline
 *  doesn't read. Only `close` matters for the produced number[].
 */
function pt(date: string, close: number): KLinePoint {
  return {
    ts_code: 'TEST.SH',
    trade_date: date,
    open: close,
    high: close,
    low: close,
    close,
    pre_close: close,
    change_pct: null,
    vol: null,
    amount: null,
    turnover_rate: null,
  }
}

beforeEach(() => {
  mockedFetchKLine.mockReset()
})

describe('generateDevSparkline', () => {
  it('is deterministic for the same seed', () => {
    const a = generateDevSparkline(42, 30)
    const b = generateDevSparkline(42, 30)
    expect(a).toEqual(b)
  })

  it('returns different sequences for different seeds', () => {
    const a = generateDevSparkline(1, 30)
    const b = generateDevSparkline(2, 30)
    expect(a).not.toEqual(b)
  })

  it('returns exactly the requested number of points', () => {
    expect(generateDevSparkline(7, 20)).toHaveLength(20)
    expect(generateDevSparkline(7, 90)).toHaveLength(90)
  })

  it('produces finite numbers (no NaN / Infinity)', () => {
    const series = generateDevSparkline(0, 100)
    for (const v of series) {
      expect(Number.isFinite(v)).toBe(true)
    }
  })
})

describe('fetchSparkline', () => {
  it('returns empty array for empty tsCode', async () => {
    expect(await fetchSparkline('', 60)).toEqual([])
    expect(mockedFetchKLine).not.toHaveBeenCalled()
  })

  it('extracts close prices from kline response', async () => {
    mockedFetchKLine.mockResolvedValueOnce({
      ts_code: '600519.SH',
      freq: 'daily',
      adj: 'qfq',
      points: [pt('2026-01-01', 105), pt('2026-01-02', 112), pt('2026-01-03', 118)],
    })
    const out = await fetchSparkline('600519.SH', 60)
    expect(out).toEqual([105, 112, 118])
  })

  it('filters out non-positive close prices (defensive against bad upstream data)', async () => {
    mockedFetchKLine.mockResolvedValueOnce({
      ts_code: 'BAD.SH',
      freq: 'daily',
      adj: 'qfq',
      points: [pt('2026-01-01', 0), pt('2026-01-02', 112), pt('2026-01-03', -1)],
    })
    const out = await fetchSparkline('BAD.SH', 60)
    expect(out).toEqual([112])
  })

  it('truncates to the last N points when upstream returns more', async () => {
    const points = Array.from({ length: 100 }, (_, i) => pt(`2025-${String(i + 1).padStart(2, '0')}-01`, 105 + i))
    mockedFetchKLine.mockResolvedValueOnce({
      ts_code: 'X.SH',
      freq: 'daily',
      adj: 'qfq',
      points,
    })
    const out = await fetchSparkline('X.SH', 60)
    expect(out).toHaveLength(60)
    // Last 60 closes are 105+40..105+99
    expect(out[0]).toBe(145)
    expect(out[59]).toBe(204)
  })

  it('returns empty array on fetch failure (graceful degradation)', async () => {
    mockedFetchKLine.mockRejectedValueOnce(new Error('network down'))
    const out = await fetchSparkline('600519.SH', 60)
    expect(out).toEqual([])
  })

  it('returns empty array when upstream returns no points', async () => {
    mockedFetchKLine.mockResolvedValueOnce({
      ts_code: 'EMPTY.SH',
      freq: 'daily',
      adj: 'qfq',
      points: [],
    })
    const out = await fetchSparkline('EMPTY.SH', 60)
    expect(out).toEqual([])
  })

  it('passes a sensible date range (start = ~90 days back, end = today)', async () => {
    mockedFetchKLine.mockResolvedValueOnce({
      ts_code: 'X.SH',
      freq: 'daily',
      adj: 'qfq',
      points: [],
    })
    const before = Date.now()
    await fetchSparkline('X.SH', 60)
    const after = Date.now()

    expect(mockedFetchKLine).toHaveBeenCalledTimes(1)
    const [tsCode, params] = mockedFetchKLine.mock.calls[0]
    expect(tsCode).toBe('X.SH')
    expect(params.freq).toBe('daily')
    // start / end in YYYY-MM-DD format
    expect(params.start).toMatch(/^\d{4}-\d{2}-\d{2}$/)
    expect(params.end).toMatch(/^\d{4}-\d{2}-\d{2}$/)
    // end should be today
    const endDate = new Date(params.end!)
    expect(endDate.getTime()).toBeGreaterThanOrEqual(before - 24 * 60 * 60 * 1000)
    expect(endDate.getTime()).toBeLessThanOrEqual(after + 24 * 60 * 60 * 1000)
  })
})
