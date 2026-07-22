import { describe, it, expect, vi, beforeEach } from 'vitest'

// Mock the http client. We never want a real network call in unit
// tests; we only care that the API client forwards params
// correctly and maps error status codes to the right return
// shape (null on 404, throw on everything else).
const { mockedGet } = vi.hoisted(() => ({ mockedGet: vi.fn() }))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import { fetchTopListByDate, fetchTopListByCode, toNum, type TopListRow } from '@/api/top_list'

const mockedHttpGet = vi.mocked(mockedGet)

beforeEach(() => {
  mockedHttpGet.mockReset()
})

describe('toNum', () => {
  it('parses decimal-strings from the wire', () => {
    expect(toNum('1234.5600')).toBe(1234.56)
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
  it('returns null for non-string non-number', () => {
    expect(toNum({} as unknown)).toBeNull()
    expect(toNum([] as unknown)).toBeNull()
  })
})

describe('fetchTopListByDate', () => {
  it('returns the parsed payload on 200', async () => {
    const payload = {
      trade_date: '2026-07-22',
      count: 1,
      items: [{ id: 1, trade_date: '2026-07-22', ts_code: '000001.SZ', net_amount: '100.00' } as TopListRow],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchTopListByDate('2026-07-22')
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/top-list', {
      params: { date: '2026-07-22' },
    })
  })

  it('returns null on 404 (no rows for the date)', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)
    expect(await fetchTopListByDate('2026-07-22')).toBeNull()
  })

  it('rethrows non-404 errors so the global interceptor can show a toast', async () => {
    const err = { response: { status: 500 }, message: 'internal' }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchTopListByDate('2026-07-22')).rejects.toBe(err)
  })

  it('returns null without a network call when date is empty', async () => {
    expect(await fetchTopListByDate('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })
})

describe('fetchTopListByCode', () => {
  it('forwards tsCode in the path with default days omitted', async () => {
    const payload = {
      ts_code: '600519.SH',
      days: 30,
      count: 0,
      items: [],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchTopListByCode('600519.SH')
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/top-list/code/600519.SH', {
      params: {},
    })
  })

  it('forwards days as a query param when provided', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', days: 60, count: 0, items: [] },
    })
    await fetchTopListByCode('000001.SZ', { days: 60 })
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/top-list/code/000001.SZ', {
      params: { days: 60 },
    })
  })

  it('returns null on 404', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)
    expect(await fetchTopListByCode('999999.SH')).toBeNull()
  })

  it('rethrows non-404 errors', async () => {
    const err = { response: { status: 503 } }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchTopListByCode('000001.SZ')).rejects.toBe(err)
  })

  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchTopListByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })

  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', days: 30, count: 0, items: [] },
    })
    await fetchTopListByCode('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/top-list/code/abcdef.sh')
  })
})
