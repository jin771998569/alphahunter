import { describe, it, expect, vi, beforeEach } from 'vitest'

// Mirror the G17.5 / G18.5 / G19.5 test pattern: mock the http
// client, never make a real network call. We only assert that
// the API client forwards params correctly and maps error
// status codes to the right return shape (null on 404, throw
// on everything else).

const { mockedGet, mockedPost } = vi.hoisted(() => ({
  mockedGet: vi.fn(),
  mockedPost: vi.fn(),
}))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet, post: mockedPost },
}))

import {
  fetchAIPickByDate,
  fetchAIPickByCode,
  fetchAIPickLatestByCode,
  postAIPickGenerate,
  toNum,
  type AIPickRow,
} from '@/api/ai_pick'

const mockedHttpGet = vi.mocked(mockedGet)
const mockedHttpPost = vi.mocked(mockedPost)

beforeEach(() => {
  mockedHttpGet.mockReset()
  mockedHttpPost.mockReset()
})

describe('toNum', () => {
  it('parses decimal-strings from the wire', () => {
    expect(toNum('0.7500')).toBe(0.75)
    expect(toNum('1.0000')).toBe(1)
  })
  it('returns null for null / undefined / empty', () => {
    expect(toNum(null)).toBeNull()
    expect(toNum(undefined)).toBeNull()
    expect(toNum('')).toBeNull()
    expect(toNum('null')).toBeNull()
  })
  it('returns the number when already numeric', () => {
    expect(toNum(0.5)).toBe(0.5)
    expect(toNum(0)).toBe(0)
  })
  it('returns null for non-finite numbers', () => {
    expect(toNum(NaN)).toBeNull()
    expect(toNum(Infinity)).toBeNull()
  })
})

describe('fetchAIPickByDate', () => {
  it('returns the parsed payload on 200', async () => {
    const payload = {
      date: '2026-07-22',
      count: 2,
      items: [
        { id: 1, ts_code: '600519.SH', pick_date: '2026-07-22', action: 'buy', confidence: '0.75', reason: '突破', model_name: 'mock', provider_name: 'mock', prompt_tokens: 0, completion_tokens: 0, raw_response: '{}', pick_time: '2026-07-22T22:00:00Z', created_at: '2026-07-22T22:00:00Z', updated_at: '2026-07-22T22:00:00Z' } as AIPickRow,
        { id: 2, ts_code: '000001.SZ', pick_date: '2026-07-22', action: 'hold', confidence: '0.5', reason: '震荡', model_name: 'mock', provider_name: 'mock', prompt_tokens: 0, completion_tokens: 0, raw_response: '{}', pick_time: '2026-07-22T22:00:01Z', created_at: '2026-07-22T22:00:01Z', updated_at: '2026-07-22T22:00:01Z' } as AIPickRow,
      ],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchAIPickByDate('2026-07-22')
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/ai-pick', { params: { date: '2026-07-22' } })
  })
  it('omits params when date is empty', async () => {
    mockedHttpGet.mockResolvedValue({ data: { date: '2026-07-22', count: 0, items: [] } })
    await fetchAIPickByDate()
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })
  it('returns null on 404', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)
    expect(await fetchAIPickByDate('2026-07-22')).toBeNull()
  })
  it('rethrows non-404 errors', async () => {
    const err = { response: { status: 500 }, message: 'internal' }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchAIPickByDate('2026-07-22')).rejects.toBe(err)
  })
})

describe('fetchAIPickByCode', () => {
  it('forwards days as a query param when provided', async () => {
    const payload = { ts_code: '600519.SH', days: 7, count: 1, items: [] }
    mockedHttpGet.mockResolvedValue({ data: payload })
    const got = await fetchAIPickByCode('600519.SH', { days: 7 })
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/ai-pick/code/600519.SH', { params: { days: 7 } })
  })
  it('omits days when not provided', async () => {
    mockedHttpGet.mockResolvedValue({ data: { ts_code: 'X', days: 30, count: 0, items: [] } })
    await fetchAIPickByCode('X.SH')
    expect(mockedHttpGet.mock.calls[0][1]).toEqual({ params: {} })
  })
  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchAIPickByCode('999999.SH')).toBeNull()
  })
  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchAIPickByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })
  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({ data: { ts_code: 'X', days: 30, count: 0, items: [] } })
    await fetchAIPickByCode('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/ai-pick/code/abcdef.sh')
  })
})

describe('fetchAIPickLatestByCode', () => {
  it('returns the parsed row on 200', async () => {
    const row = { id: 1, ts_code: '600519.SH' } as AIPickRow
    mockedHttpGet.mockResolvedValue({ data: row })
    const got = await fetchAIPickLatestByCode('600519.SH')
    expect(got).toEqual(row)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/ai-pick/code/600519.SH/latest')
  })
  it('returns null on 404', async () => {
    mockedHttpGet.mockRejectedValue({ response: { status: 404 } })
    expect(await fetchAIPickLatestByCode('999999.SH')).toBeNull()
  })
  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchAIPickLatestByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })
})

describe('postAIPickGenerate', () => {
  it('posts ts_code and as_of to /generate', async () => {
    const row = { id: 1, ts_code: '600519.SH' } as AIPickRow
    mockedHttpPost.mockResolvedValue({ data: row })
    const got = await postAIPickGenerate({ ts_code: '600519.SH', as_of: '2026-07-22' })
    expect(got).toEqual(row)
    expect(mockedHttpPost).toHaveBeenCalledWith('/v1/ai-pick/generate', {
      ts_code: '600519.SH',
      as_of: '2026-07-22',
    })
  })
  it('omits as_of when not provided (server defaults to today)', async () => {
    mockedHttpPost.mockResolvedValue({ data: {} as AIPickRow })
    await postAIPickGenerate({ ts_code: '600519.SH' })
    expect(mockedHttpPost.mock.calls[0][1]).toEqual({ ts_code: '600519.SH' })
  })
})
