import { beforeEach, describe, expect, it, vi } from 'vitest'

import { fetchKLine, fetchRealtime, fetchStocks } from '@/api/market'
import { http } from '@/api/http'

beforeEach(() => {
  vi.restoreAllMocks()
})

describe('market API adapters', () => {
  it('maps the Go quote batch response to the UI contract', async () => {
    vi.spyOn(http, 'get').mockResolvedValueOnce({
      data: {
        items: [{ ts_code: '600519.SH', price: 1500 }],
        total: 1,
        skipped: [],
      },
    } as never)

    const result = await fetchRealtime(['600519.SH'])

    expect(http.get).toHaveBeenCalledWith('/v1/stocks/quote', {
      params: { codes: '600519.SH' },
    })
    expect(result).toEqual({
      codes: ['600519.SH'],
      quotes: [{ ts_code: '600519.SH', price: 1500 }],
    })
  })

  it('maps K-line items and sends only Go query parameters', async () => {
    vi.spyOn(http, 'get').mockResolvedValueOnce({
      data: {
        ts_code: '600519.SH',
        period: 'daily',
        items: [
          { trade_time: '2026-07-16', close: 1490 },
          { trade_time: '2026-07-17', close: 1500 },
        ],
      },
    } as never)

    const result = await fetchKLine('600519.SH', {
      freq: 'daily',
      start: '2026-01-01',
      end: '2026-07-18',
      adj: 'qfq',
      limit: 1,
    })

    expect(http.get).toHaveBeenCalledWith('/v1/stocks/600519.SH/kline', {
      params: {
        period: 'daily',
        start: '2026-01-01',
        end: '2026-07-18',
      },
    })
    expect(result).toEqual({
      ts_code: '600519.SH',
      freq: 'daily',
      adj: 'qfq',
      points: [{ trade_time: '2026-07-17', close: 1500 }],
    })
  })

  it('uses limit and offset for stock-list pagination', async () => {
    vi.spyOn(http, 'get').mockResolvedValueOnce({
      data: { items: [], total: 0, limit: 25, offset: 50 },
    } as never)

    const result = await fetchStocks({ market: 'SH', is_active: 1, limit: 25, offset: 50 })

    expect(http.get).toHaveBeenCalledWith('/v1/stocks', {
      params: { market: 'SH', is_active: 1, limit: 25, offset: 50 },
    })
    expect(result).toEqual({ items: [], total: 0, limit: 25, offset: 50 })
  })
})
