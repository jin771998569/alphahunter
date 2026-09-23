import { beforeEach, describe, expect, it, vi } from 'vitest'

const { mockedGet } = vi.hoisted(() => ({ mockedGet: vi.fn() }))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import {
  fetchScreenIndustries,
  fetchScreenResults,
  fetchScreenRun,
  fetchScreenRuns,
} from '@/api/screener'

beforeEach(() => mockedGet.mockReset())

describe('screener API', () => {
  it('loads run list and forwards date', async () => {
    const payload = { date: '2026-09-22', count: 1, items: [{ id: 1, status: 'done' }] }
    mockedGet.mockResolvedValue({ data: payload })
    await expect(fetchScreenRuns('2026-09-22')).resolves.toEqual(payload)
    expect(mockedGet).toHaveBeenCalledWith('/v1/screen/runs', { params: { date: '2026-09-22' } })
  })

  it('loads one run, industry rows, and ranked candidates', async () => {
    mockedGet
      .mockResolvedValueOnce({ data: { id: 7, status: 'done' } })
      .mockResolvedValueOnce({ data: { count: 1, items: [] } })
      .mockResolvedValueOnce({ data: { run_id: 7, count: 1, items: [{ ts_code: '000001.SZ', composite_score: 81 }] } })
    await fetchScreenRun(7)
    await fetchScreenIndustries('2026-09-22')
    await fetchScreenResults(7)
    expect(mockedGet.mock.calls).toEqual([
      ['/v1/screen/runs/7'],
      ['/v1/screen/industries', { params: { date: '2026-09-22' } }],
      ['/v1/screen/results', { params: { run_id: 7 } }],
    ])
  })

  it('keeps empty data as a valid response', async () => {
    mockedGet.mockResolvedValue({ data: { count: 0, items: [] } })
    await expect(fetchScreenResults(7)).resolves.toEqual({ count: 0, items: [] })
  })
})
