import { describe, it, expect, vi, beforeEach } from 'vitest'

// Mirror the G17.5 / G18.5 / G19.2 / G21.3 test pattern: mock
// the http client, never make a real network call. We only
// assert that the API client forwards params correctly and
// maps error status codes to the right return shape (null
// on 404 / 503, throw on everything else).

const { mockedGet } = vi.hoisted(() => ({
  mockedGet: vi.fn(),
}))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import {
  fetchPaperTradeSummary,
  fetchPaperTradeWinRate,
  fetchPaperTradeEquityCurve,
  toNum,
} from '@/api/paper_trade'

const mockedHttpGet = vi.mocked(mockedGet)

beforeEach(() => {
  mockedHttpGet.mockReset()
})

describe('toNum', () => {
  it('parses decimal-strings from the wire', () => {
    expect(toNum('0.6670')).toBe(0.667)
    expect(toNum('1000000')).toBe(1000000)
  })
  it('returns null for null / undefined / empty', () => {
    expect(toNum(null)).toBeNull()
    expect(toNum(undefined)).toBeNull()
    expect(toNum('')).toBeNull()
  })
  it('returns the number when already numeric', () => {
    expect(toNum(0.5)).toBe(0.5)
    expect(toNum(0)).toBe(0)
  })
})

describe('fetchPaperTradeSummary', () => {
  it('returns the parsed summary on 200', async () => {
    const payload = {
      portfolio_id: 1,
      portfolio_name: 'ai_paper_trade',
      initial_cash: '1000000',
      position_count: 0,
      total_cost_basis: '0',
      total_market_value: '0',
      total_unrealized_pl: '0',
      pl_pct: '0',
      transaction_count: 0,
      auto_trade_count: 0,
      manual_trade_count: 0,
    }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchPaperTradeSummary()
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/paper-trade/summary')
  })
  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchPaperTradeSummary()).toBeNull()
  })
  it('returns null on 503 (service unavailable)', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 503 } })
    expect(await fetchPaperTradeSummary()).toBeNull()
  })
  it('rethrows non-404/503 errors', async () => {
    const err = { response: { status: 500 }, message: 'internal' }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchPaperTradeSummary()).rejects.toBe(err)
  })
})

describe('fetchPaperTradeWinRate', () => {
  it('forwards days as a query param when provided', async () => {
    const payload = {
      days: 5,
      total_signals: 3,
      wins: 2,
      losses: 1,
      holds: 0,
      win_rate: '0.6667',
      avg_pnl_pct: '1.5',
      by_action: { buy: { total: 2, wins: 1, losses: 1, avg_pnl_pct: '0' } },
    }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchPaperTradeWinRate(5)
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/paper-trade/win-rate', { params: { days: 5 } })
  })
  it('omits days when not provided (server default 5)', async () => {
    mockedHttpGet.mockResolvedValue({ data: {} })
    await fetchPaperTradeWinRate()
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })
  it('returns null on 404 (no auto-trades yet)', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchPaperTradeWinRate(5)).toBeNull()
  })
  it('rethrows 500 errors', async () => {
    const err = { response: { status: 500 } }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchPaperTradeWinRate(5)).rejects.toBe(err)
  })
})

describe('fetchPaperTradeEquityCurve', () => {
  it('forwards days as a query param when provided', async () => {
    const payload = {
      days: 30,
      count: 30,
      points: [
        { date: '2026-06-24T00:00:00Z', total_value: '1000000', bench_value: '1000000' },
        { date: '2026-06-25T00:00:00Z', total_value: '1010000', bench_value: '1005000' },
      ],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchPaperTradeEquityCurve(30)
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/paper-trade/equity-curve', { params: { days: 30 } })
  })
  it('omits days when not provided (server default 30)', async () => {
    mockedHttpGet.mockResolvedValue({ data: { days: 30, count: 0, points: [] } })
    await fetchPaperTradeEquityCurve()
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })
  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchPaperTradeEquityCurve(30)).toBeNull()
  })
  it('returns null on 503', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 503 } })
    expect(await fetchPaperTradeEquityCurve(30)).toBeNull()
  })
})

// G20.3 ext: min_confidence query param forwarding.
describe('fetchPaperTradeWinRate with minConfidence', () => {
  it('omits min_confidence when not provided or 0', async () => {
    mockedHttpGet.mockResolvedValue({ data: { days: 5, total_signals: 0, wins: 0, losses: 0, holds: 0, win_rate: '0', avg_pnl_pct: '0', by_action: {} } })
    await fetchPaperTradeWinRate(5)
    expect(mockedHttpGet).toHaveBeenLastCalledWith('/v1/paper-trade/win-rate', { params: { days: 5 } })
    await fetchPaperTradeWinRate(5, 0)
    expect(mockedHttpGet).toHaveBeenLastCalledWith('/v1/paper-trade/win-rate', { params: { days: 5 } })
  })
  it('forwards min_confidence when > 0', async () => {
    mockedHttpGet.mockResolvedValue({ data: { days: 5, total_signals: 0, wins: 0, losses: 0, holds: 0, win_rate: '0', avg_pnl_pct: '0', by_action: {} } })
    await fetchPaperTradeWinRate(5, 0.7)
    expect(mockedHttpGet).toHaveBeenLastCalledWith('/v1/paper-trade/win-rate', { params: { days: 5, min_confidence: 0.7 } })
  })
})

describe('fetchPaperTradeEquityCurve with minConfidence', () => {
  it('forwards min_confidence when > 0', async () => {
    mockedHttpGet.mockResolvedValue({ data: { days: 30, count: 0, points: [] } })
    await fetchPaperTradeEquityCurve(30, 0.8)
    expect(mockedHttpGet).toHaveBeenLastCalledWith('/v1/paper-trade/equity-curve', { params: { days: 30, min_confidence: 0.8 } })
  })
  it('omits min_confidence when 0', async () => {
    mockedHttpGet.mockResolvedValue({ data: { days: 30, count: 0, points: [] } })
    await fetchPaperTradeEquityCurve(30, 0)
    expect(mockedHttpGet).toHaveBeenLastCalledWith('/v1/paper-trade/equity-curve', { params: { days: 30 } })
  })
})
