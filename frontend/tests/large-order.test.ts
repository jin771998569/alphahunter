import { describe, it, expect, vi, beforeEach } from 'vitest'

const { mockedGet } = vi.hoisted(() => ({ mockedGet: vi.fn() }))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import { fetchLargeOrderByCode, fmtMoney, toNum, type LargeOrderByCodeResp } from '@/api/large_order'

const mockedHttpGet = vi.mocked(mockedGet)

beforeEach(() => {
  mockedHttpGet.mockReset()
})

describe('toNum', () => {
  it('parses decimal-strings from the wire', () => {
    expect(toNum('10000000')).toBe(10_000_000)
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
  })
  it('returns null for non-finite numbers', () => {
    expect(toNum(NaN)).toBeNull()
  })
})

describe('fmtMoney', () => {
  it('formats >= 1e8 as 亿', () => {
    expect(fmtMoney(150_000_000)).toBe('1.50亿')
    expect(fmtMoney(1e8)).toBe('1.00亿')
  })
  it('formats 1e4..1e8 as 万', () => {
    expect(fmtMoney(50_000)).toBe('5.00万')
    expect(fmtMoney(10_000)).toBe('1.00万')
  })
  it('formats < 1e4 as integer', () => {
    expect(fmtMoney(1234)).toBe('1234')
  })
  it('returns "—" for null / undefined', () => {
    expect(fmtMoney(null)).toBe('—')
    expect(fmtMoney(undefined)).toBe('—')
  })
  it('handles negative amounts (L2 sell total)', () => {
    expect(fmtMoney(-1_500_000_000)).toBe('-15.00亿')
  })
})

describe('fetchLargeOrderByCode', () => {
  it('returns the parsed payload on 200', async () => {
    const payload: LargeOrderByCodeResp = {
      ts_code: '600519.SH',
      days: 1,
      count: 2,
      items: [
        { id: 1, ts_code: '600519.SH', trade_time: '2026-07-22', side: 'buy', price: '0', volume: '0', amount: '10000000', tier: '5m', order_type: '主力', created_at: '2026-07-22', updated_at: '2026-07-22' },
        { id: 2, ts_code: '600519.SH', trade_time: '2026-07-22', side: 'sell', price: '0', volume: '0', amount: '3000000', tier: '1m', order_type: '大单', created_at: '2026-07-22', updated_at: '2026-07-22' },
      ],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchLargeOrderByCode('600519.SH')
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/large-order/600519.SH', { params: {} })
  })

  it('forwards minutes as a query param when provided', async () => {
    mockedHttpGet.mockResolvedValue({ data: { ts_code: 'X', days: 7, count: 0, items: [] } })
    await fetchLargeOrderByCode('X', { minutes: 10080 })
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/large-order/X', { params: { minutes: 10080 } })
  })

  it('returns null on 404', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)
    expect(await fetchLargeOrderByCode('999999.SH')).toBeNull()
  })

  it('rethrows non-404 errors', async () => {
    const err = { response: { status: 502 } }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchLargeOrderByCode('X.SH')).rejects.toBe(err)
  })

  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchLargeOrderByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })

  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({ data: { ts_code: 'X', days: 1, count: 0, items: [] } })
    await fetchLargeOrderByCode('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/large-order/abcdef.sh')
  })
})
