import { describe, it, expect, vi, beforeEach } from 'vitest'

// Mock the http client. We never want a real network call in
// unit tests; we only care that the API client forwards params
// correctly and maps error status codes to the right return
// shape (null on 404, throw on everything else).
const { mockedGet } = vi.hoisted(() => ({ mockedGet: vi.fn() }))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import { fetchDepthByCode, fetchDepthHistory, fetchDepthAggregateByCode, toNum, type DepthByCodeResp, type DepthHistoryResp } from '@/api/depth'

const mockedHttpGet = vi.mocked(mockedGet)

beforeEach(() => {
  mockedHttpGet.mockReset()
})

describe('toNum', () => {
  it('parses decimal-strings from the wire', () => {
    expect(toNum('1700.50')).toBe(1700.5)
    expect(toNum('-0.05')).toBe(-0.05)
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

describe('fetchDepthByCode', () => {
  it('returns the parsed payload on 200', async () => {
    const payload: DepthByCodeResp = {
      ts_code: '600519.SH',
      snapshot_time: '2026-07-22T10:00:00Z',
      count: 2,
      items: [
        { id: 1, ts_code: '600519.SH', snapshot_time: '2026-07-22T10:00:00Z', side: 'buy', level: 1, price: '1700.50', volume: '100', order_count: 5, created_at: '2026-07-22T10:00:00Z' },
        { id: 2, ts_code: '600519.SH', snapshot_time: '2026-07-22T10:00:00Z', side: 'sell', level: 1, price: '1701.00', volume: '150', order_count: 7, created_at: '2026-07-22T10:00:00Z' },
      ],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchDepthByCode('600519.SH')
    expect(got).toEqual(payload)
    // fetchDepthByCode has no query params (latest snapshot only),
    // so http.get is called with just the URL — unlike
    // fetchDepthHistory which passes {params: ...} (possibly empty).
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/depth/600519.SH')
  })

  it('returns null on 404 (no snapshot yet for the code)', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)
    expect(await fetchDepthByCode('999999.SH')).toBeNull()
  })

  it('rethrows non-404 errors so the global interceptor can show a toast', async () => {
    const err = { response: { status: 500 }, message: 'internal' }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchDepthByCode('600000.SH')).rejects.toBe(err)
  })

  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchDepthByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })
})

describe('fetchDepthHistory', () => {
  it('forwards minutes as a query param when provided', async () => {
    const payload: DepthHistoryResp = {
      ts_code: 'X.SH',
      minutes: 60,
      count: 0,
      items: [],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchDepthHistory('X.SH', { minutes: 60 })
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/depth/X.SH/history', { params: { minutes: 60 } })
  })

  it('omits params when not provided', async () => {
    mockedHttpGet.mockResolvedValue({ data: { ts_code: 'X.SH', minutes: 30, count: 0, items: [] } })
    await fetchDepthHistory('X.SH')
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })

  it('returns null on 404', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)
    expect(await fetchDepthHistory('X.SH')).toBeNull()
  })

  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchDepthHistory('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })

  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({ data: { ts_code: 'X.SH', minutes: 30, count: 0, items: [] } })
    await fetchDepthHistory('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/depth/abcdef.sh/history')
  })
})

// G18.x.b: depth volume profile (per-period buy/sell
// volume). Same shape as the sibling fetchers — 404→null,
// non-404→throw, URL-encoded ts_code, period token
// forwarded as a query param.

const sampleDepthBucket = {
  bucket_start: '2026-07-22T10:00:00Z',
  bid_volume_total: '500',
  ask_volume_total: '300',
  bid_amount_total: '50000',
  ask_amount_total: '30000',
  bid_order_count: 5,
  ask_order_count: 3,
  snapshot_count: 6,
}

describe('fetchDepthAggregateByCode', () => {
  it('returns the parsed payload on 200', async () => {
    const payload = {
      ts_code: '600519.SH',
      period: '5m',
      minutes: 60,
      count: 1,
      items: [sampleDepthBucket],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchDepthAggregateByCode('600519.SH', { period: '5m' })
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith(
      '/v1/depth/600519.SH/aggregate',
      { params: { period: '5m' } },
    )
  })

  it('omits period when not provided (server default 5m)', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', period: '5m', minutes: 60, count: 0, items: [] },
    })
    await fetchDepthAggregateByCode('X.SH')
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })

  it('forwards 1m / 15m period tokens correctly', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', period: '1m', minutes: 30, count: 0, items: [] },
    })
    await fetchDepthAggregateByCode('X.SH', { period: '1m' })
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: { period: '1m' } })

    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', period: '15m', minutes: 120, count: 0, items: [] },
    })
    await fetchDepthAggregateByCode('X.SH', { period: '15m' })
    expect(mockedHttpGet.mock.calls[1][1]).toEqual({ params: { period: '15m' } })
  })

  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchDepthAggregateByCode('999999.SH')).toBeNull()
  })

  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchDepthAggregateByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })

  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', period: '5m', minutes: 60, count: 0, items: [] },
    })
    await fetchDepthAggregateByCode('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/depth/abcdef.sh/aggregate')
  })

  it('rethrows non-404 errors', async () => {
    const err = { response: { status: 500 }, message: 'internal' }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchDepthAggregateByCode('X.SH')).rejects.toBe(err)
  })
})
