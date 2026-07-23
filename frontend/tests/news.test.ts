import { describe, it, expect, vi, beforeEach } from 'vitest'

// Mirror the G17.5 / G18.5 / G19.2 test pattern: mock the http
// client, never make a real network call. We only assert that
// the API client forwards params correctly and maps error
// status codes to the right return shape (null on 404, throw
// on everything else).

const { mockedGet } = vi.hoisted(() => ({
  mockedGet: vi.fn(),
}))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import {
  fetchNewsByDate,
  fetchNewsByCode,
  fetchNewsLatestByCode,
  type NewsRow,
} from '@/api/news'

const mockedHttpGet = vi.mocked(mockedGet)

beforeEach(() => {
  mockedHttpGet.mockReset()
})

const sampleRow: NewsRow = {
  id: 1,
  ts_code: '600519.SH',
  title: '贵州茅台 业绩增长 创新高',
  summary: '公司发布年报',
  url: 'https://example.com/a',
  source: 'eastmoney',
  sentiment: 'positive',
  category: '公司公告',
  pub_time: '2026-07-22T10:00:00Z',
  created_at: '2026-07-22T18:00:00Z',
  updated_at: '2026-07-22T18:00:00Z',
}

describe('fetchNewsByDate', () => {
  it('returns the parsed payload on 200', async () => {
    const payload = { date: '2026-07-22', count: 1, items: [sampleRow] }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchNewsByDate('2026-07-22')
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/news', { params: { date: '2026-07-22' } })
  })
  it('omits params when date is empty', async () => {
    mockedHttpGet.mockResolvedValue({ data: { date: '2026-07-22', count: 0, items: [] } })
    await fetchNewsByDate()
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })
  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchNewsByDate('2026-07-22')).toBeNull()
  })
  it('rethrows non-404 errors', async () => {
    const err = { response: { status: 500 }, message: 'internal' }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchNewsByDate('2026-07-22')).rejects.toBe(err)
  })
})

describe('fetchNewsByCode', () => {
  it('forwards days as a query param when provided', async () => {
    const payload = { ts_code: '600519.SH', days: 7, count: 1, items: [sampleRow] }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchNewsByCode('600519.SH', { days: 7 })
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/news/code/600519.SH', { params: { days: 7 } })
  })
  it('omits days when not provided', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', days: 7, count: 0, items: [] },
    })
    await fetchNewsByCode('X.SH')
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })
  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchNewsByCode('999999.SH')).toBeNull()
  })
  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchNewsByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })
  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({ data: { ts_code: 'X', days: 7, count: 0, items: [] } })
    await fetchNewsByCode('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/news/code/abcdef.sh')
  })
})

describe('fetchNewsLatestByCode', () => {
  it('forwards limit as a query param when provided', async () => {
    const payload = { ts_code: '600519.SH', limit: 5, count: 1, items: [sampleRow] }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchNewsLatestByCode('600519.SH', { limit: 5 })
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith(
      '/v1/news/code/600519.SH/latest',
      { params: { limit: 5 } },
    )
  })
  it('omits limit when not provided (server default 10)', async () => {
    mockedHttpGet.mockResolvedValue({
      data: { ts_code: 'X', limit: 10, count: 0, items: [] },
    })
    await fetchNewsLatestByCode('X.SH')
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })
  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchNewsLatestByCode('999999.SH')).toBeNull()
  })
  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchNewsLatestByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })
})
