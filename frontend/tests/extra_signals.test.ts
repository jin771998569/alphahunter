import { describe, it, expect, vi, beforeEach } from 'vitest'

// Mirror the G17.5 / G18.5 / G19.2 test pattern: mock the
// http client, never make a real network call. We only
// assert that the API client forwards params correctly
// and maps error status codes to the right return shape
// (null on 404, throw on everything else).

const { mockedGet } = vi.hoisted(() => ({
  mockedGet: vi.fn(),
}))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import {
  fetchImbalanceByCode,
  fetchSpreadSignalByCode,
  fetchBookLockByCode,
} from '@/api/extra_signals'

const mockedHttpGet = vi.mocked(mockedGet)

beforeEach(() => {
  mockedHttpGet.mockReset()
})

const sampleImbalance = {
  id: 1,
  ts_code: '600519.SH',
  signal_time: '2026-07-22T10:00:00Z',
  bid_total: '1000',
  ask_total: '100',
  imbalance_pct: '0.8182',
  signal_type: 'imbalance_buy_extreme',
  levels_used: 5,
  created_at: '2026-07-22T10:00:00Z',
}

const sampleSpread = {
  id: 1,
  ts_code: '600519.SH',
  signal_time: '2026-07-22T10:00:00Z',
  bid1: '100',
  ask1: '102',
  curr_spread_pct: '0.02',
  baseline_spread_pct: '0.001',
  ratio: '20',
  signal_type: 'spread_widening',
  window_minutes: 5,
  created_at: '2026-07-22T10:00:00Z',
}

describe('fetchImbalanceByCode', () => {
  it('returns the parsed payload on 200', async () => {
    const payload = { ts_code: '600519.SH', minutes: 60, count: 1, items: [sampleImbalance] }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchImbalanceByCode('600519.SH', { minutes: 60 })
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith(
      '/v1/orderbook-imbalance/600519.SH',
      { params: { minutes: 60 } },
    )
  })
  it('omits minutes when not provided (server default 60)', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', minutes: 60, count: 0, items: [] },
    })
    await fetchImbalanceByCode('X.SH')
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })
  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchImbalanceByCode('999999.SH')).toBeNull()
  })
  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchImbalanceByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })
  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', minutes: 60, count: 0, items: [] },
    })
    await fetchImbalanceByCode('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/orderbook-imbalance/abcdef.sh')
  })
  it('rethrows non-404 errors', async () => {
    const err = { response: { status: 500 }, message: 'internal' }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchImbalanceByCode('X.SH')).rejects.toBe(err)
  })
})

describe('fetchSpreadSignalByCode', () => {
  it('returns the parsed payload on 200', async () => {
    const payload = { ts_code: '600519.SH', minutes: 60, count: 1, items: [sampleSpread] }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchSpreadSignalByCode('600519.SH', { minutes: 60 })
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith(
      '/v1/spread-signal/600519.SH',
      { params: { minutes: 60 } },
    )
  })
  it('omits minutes when not provided', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', minutes: 60, count: 0, items: [] },
    })
    await fetchSpreadSignalByCode('X.SH')
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })
  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchSpreadSignalByCode('999999.SH')).toBeNull()
  })
  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchSpreadSignalByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })
  it('rethrows 500 errors', async () => {
    const err = { response: { status: 500 } }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchSpreadSignalByCode('X.SH')).rejects.toBe(err)
  })
})

// G18.10 cleanup: book_lock (L1 crossed/locked) — same
// shape as the sibling fetchers, third panel under
// 派生信号 · 订单簿.
const sampleBookLock = {
  id: 1,
  ts_code: '600519.SH',
  signal_time: '2026-07-22T10:00:00Z',
  bid1: '100.05',
  ask1: '100.00',
  lock_type: 'crossed',
  created_at: '2026-07-22T10:00:00Z',
}

describe('fetchBookLockByCode', () => {
  it('returns the parsed payload on 200', async () => {
    const payload = { ts_code: '600519.SH', minutes: 60, count: 1, items: [sampleBookLock] }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchBookLockByCode('600519.SH', { minutes: 60 })
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith(
      '/v1/book-lock/600519.SH',
      { params: { minutes: 60 } },
    )
  })
  it('omits minutes when not provided (server default 60)', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', minutes: 60, count: 0, items: [] },
    })
    await fetchBookLockByCode('X.SH')
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })
  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchBookLockByCode('999999.SH')).toBeNull()
  })
  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchBookLockByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })
  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', minutes: 60, count: 0, items: [] },
    })
    await fetchBookLockByCode('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/book-lock/abcdef.sh')
  })
  it('rethrows non-404 errors', async () => {
    const err = { response: { status: 500 }, message: 'internal' }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchBookLockByCode('X.SH')).rejects.toBe(err)
  })
})
