import { beforeEach, describe, expect, it, vi } from 'vitest'

import { fetchKLine, fetchRealtime, fetchStocks } from '@/api/market'
import { http } from '@/api/http'

beforeEach(() => {
  vi.restoreAllMocks()
})

describe('market API adapters', () => {
  it('maps the Go quote batch response to the UI contract', async () => {
    // G24.4: 后端 wire 的数值字段是字符串（decimal 序列化），adapters
    // 必须强转成 number；wire 没有 change_pct，用 price/pre_close 现算。
    vi.spyOn(http, 'get').mockResolvedValueOnce({
      data: {
        items: [
          {
            ts_code: '600519.SH',
            snapshot_time: '2026-09-18T16:14:36+08:00',
            price: '1257.12',
            open: '1262.99',
            high: '1265.88',
            low: '1256.1',
            pre_close: '1266.98',
            vol: '24891',
            amount: '3135850000',
            bid1: '1257.12',
            ask1: '1257.13',
          },
        ],
        total: 1,
        skipped: [],
      },
    } as never)

    const result = await fetchRealtime(['600519.SH'])

    expect(http.get).toHaveBeenCalledWith('/v1/stocks/quote', {
      params: { codes: '600519.SH' },
    })
    expect(result.codes).toEqual(['600519.SH'])
    expect(result.quotes).toHaveLength(1)
    const q = result.quotes[0]
    expect(q.price).toBe(1257.12)
    expect(q.open).toBe(1262.99)
    expect(q.pre_close).toBe(1266.98)
    expect(q.source).toBe('')
    // (1257.12 - 1266.98) / 1266.98 * 100 ≈ -0.778%
    expect(q.change_pct).toBeCloseTo(-0.778, 2)
  })

  it('maps K-line items and sends only Go query parameters', async () => {
    vi.spyOn(http, 'get').mockResolvedValueOnce({
      data: {
        ts_code: '600519.SH',
        period: 'daily',
        items: [
          { trade_time: '2026-07-16', close: '1490' },
          { trade_time: '2026-07-17', close: '1500' },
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
    // G24.4: close 是字符串 wire 格式，points 里必须已是 number；
    // 缺省的数值字段强转成 null（而不是 undefined）
    expect(result).toEqual({
      ts_code: '600519.SH',
      freq: 'daily',
      adj: 'qfq',
      points: [
        {
          trade_time: '2026-07-17',
          close: 1500,
          open: null,
          high: null,
          low: null,
          pre_close: null,
          change_pct: null,
          vol: null,
          amount: null,
          turnover_rate: null,
        },
      ],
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
