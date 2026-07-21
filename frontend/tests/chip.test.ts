import { describe, it, expect, vi, beforeEach } from 'vitest'

// Mock the http client. We never want a real network call in unit
// tests; we only care that fetchChipDistribution forwards params
// correctly and maps error status codes to the right return shape.
const { mockedGet } = vi.hoisted(() => ({ mockedGet: vi.fn() }))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import { fetchChipDistribution, type ChipDistribution } from '@/api/chip'

const mockedHttpGet = vi.mocked(mockedGet)

beforeEach(() => {
  mockedHttpGet.mockReset()
})

describe('fetchChipDistribution', () => {
  it('returns the parsed payload on 200', async () => {
    const payload: ChipDistribution = {
      ts_code: '600519.SH',
      as_of: '2026-07-17',
      current_price: 1700.5,
      avg_cost: 1650.0,
      profit_ratio: 0.62,
      min_price: 1500,
      max_price: 1800,
      days: 120,
      bins_count: 80,
      cached: true,
      bins: [
        { price: 1500, ratio: 0.01 },
        { price: 1700, ratio: 0.18 },
        { price: 1800, ratio: 0.03 },
      ],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchChipDistribution('600519.SH')
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith(
      '/v1/chip/600519.SH',
      { params: {} },
    )
  })

  it('forwards days / bins as query params when provided', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', as_of: '2026-01-01', days: 60, bins_count: 40, bins: [], cached: false } as ChipDistribution,
    })
    await fetchChipDistribution('000001.SZ', { days: 60, bins: 40 })
    expect(mockedHttpGet).toHaveBeenCalledWith(
      '/v1/chip/000001.SZ',
      { params: { days: 60, bins: 40 } },
    )
  })

  it('omits params when not provided (lets backend apply its defaults)', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', as_of: '2026-01-01', days: 120, bins_count: 80, bins: [], cached: true } as ChipDistribution,
    })
    await fetchChipDistribution('000002.SZ')
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })

  it('returns null on 404 (no kline data / just-listed code)', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)

    const got = await fetchChipDistribution('999999.SH')
    expect(got).toBeNull()
  })

  it('rethrows non-404 errors so the global interceptor can show a toast', async () => {
    const err = { response: { status: 500 }, message: 'internal' }
    mockedHttpGet.mockRejectedValue(err)

    await expect(fetchChipDistribution('600000.SH')).rejects.toBe(err)
  })

  it('returns null without a network call when tsCode is empty', async () => {
    // No mock needed — empty tsCode should short-circuit before the
    // http.get call. If it doesn't, the mock would receive a call
    // and the assertion below would fail loudly.
    const got = await fetchChipDistribution('')
    expect(got).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })

  it('URL-encodes tsCode (e.g. lower-case paths)', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', as_of: '2026-01-01', days: 120, bins_count: 80, bins: [], cached: true } as ChipDistribution,
    })
    await fetchChipDistribution('abcdef.sh')
    // encodeURIComponent lower-cases stays the same; we mainly check
    // that the path is what we expect.
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/chip/abcdef.sh')
  })
})
