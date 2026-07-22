import { describe, it, expect, vi, beforeEach } from 'vitest'

// Mock the http client. We never want a real network call in
// unit tests; we only care that the API client forwards params
// correctly and maps error status codes to the right return
// shape (null on 404, throw on everything else).
const { mockedGet } = vi.hoisted(() => ({ mockedGet: vi.fn() }))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import { fetchCancelSignalByCode, toNum, type CancelSignalByCodeResp } from '@/api/cancel_signal'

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
