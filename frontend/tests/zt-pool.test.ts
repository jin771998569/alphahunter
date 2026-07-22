import { describe, it, expect, vi, beforeEach } from 'vitest'

// Mock the http client. We never want a real network call in unit
// tests; we only care that the API client forwards params
// correctly and maps error status codes to the right return
// shape (null on 404, throw on everything else).
const { mockedGet } = vi.hoisted(() => ({ mockedGet: vi.fn() }))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import { fetchZtPoolByDate, fetchZtPoolByCode, toNum, type ZtPoolRow } from '@/api/zt_pool'

const mockedHttpGet = vi.mocked(mockedGet)

beforeEach(() => {
  mockedHttpGet.mockReset()
})

describe('toNum', () => {
  it('parses decimal-strings from the wire', () => {
    expect(toNum('19.9500')).toBe(19.95)
    expect(toNum('0')).toBe(0)
  })
  it('returns null for null / undefined / empty / "null"', () => {
    expect(toNum(null)).toBeNull()
    expect(toNum(undefined)).toBeNull()
    expect(toNum('')).toBeNull()
    expect(toNum('null')).toBeNull()
  })
  it('returns the number when already numeric', () => {
    expect(toNum(3.14)).toBe(3.14)
  })
  it('returns null for non-finite numbers', () => {
    expect(toNum(NaN)).toBeNull()
  })
  it('returns null for non-string non-number', () => {
    expect(toNum({} as unknown)).toBeNull()
  })
})

describe('fetchZtPoolByDate', () => {
  it('returns the parsed payload on 200', async () => {
    const payload = {
      trade_date: '2026-07-22',
      count: 1,
      items: [
        { id: 1, trade_date: '2026-07-22', ts_code: '600519.SH', zt_days: 3, price: '1700.50' } as ZtPoolRow,
      ],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchZtPoolByDate('2026-07-22')
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/zt-pool', {
      params: { date: '2026-07-22' },
    })
  })

  it('returns null on 404 (no 涨停 for the date)', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)
    expect(await fetchZtPoolByDate('2026-07-22')).toBeNull()
  })

  it('rethrows non-404 errors', async () => {
    const err = { response: { status: 500 } }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchZtPoolByDate('2026-07-22')).rejects.toBe(err)
  })

  it('returns null without a network call when date is empty', async () => {
    expect(await fetchZtPoolByDate('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })
})

describe('fetchZtPoolByCode', () => {
  it('forwards tsCode in the path with default days omitted', async () => {
    const payload = {
      ts_code: '600519.SH',
      days: 30,
      count: 1,
      items: [
        { id: 1, trade_date: '2026-07-22', ts_code: '600519.SH', zt_days: 1 } as ZtPoolRow,
      ],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchZtPoolByCode('600519.SH')
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/zt-pool/code/600519.SH', {
      params: {},
    })
  })

  it('forwards days as a query param when provided', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', days: 60, count: 0, items: [] },
    })
    await fetchZtPoolByCode('000001.SZ', { days: 60 })
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/zt-pool/code/000001.SZ', {
      params: { days: 60 },
    })
  })

  it('returns null on 404 (no 涨停 history for the code)', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)
    expect(await fetchZtPoolByCode('999999.SH')).toBeNull()
  })

  it('rethrows non-404 errors', async () => {
    const err = { response: { status: 502 } }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchZtPoolByCode('000001.SZ')).rejects.toBe(err)
  })

  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchZtPoolByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })

  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', days: 30, count: 0, items: [] },
    })
    await fetchZtPoolByCode('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/zt-pool/code/abcdef.sh')
  })
})
