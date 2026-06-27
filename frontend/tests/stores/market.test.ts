import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

import { useMarketStore } from '@/stores/market'

vi.mock('@/api/market', () => ({
  fetchIndices: vi.fn(),
  fetchSectors: vi.fn(),
  fetchRealtime: vi.fn(),
}))

const { fetchIndices, fetchSectors, fetchRealtime } = await import('@/api/market')

beforeEach(() => {
  setActivePinia(createPinia())
  vi.clearAllMocks()
})

describe('useMarketStore', () => {
  it('loadIndices populates indices', async () => {
    ;(fetchIndices as ReturnType<typeof vi.fn>).mockResolvedValue({
      items: [
        { ts_code: '000300.SH', name: '沪深300', market: 'SH', publisher: '中证', category: null, list_date: null },
      ],
    })
    const store = useMarketStore()
    await store.loadIndices()
    expect(store.indices).toHaveLength(1)
    expect(store.indices[0].ts_code).toBe('000300.SH')
  })

  it('loadSectors populates sectors', async () => {
    ;(fetchSectors as ReturnType<typeof vi.fn>).mockResolvedValue({
      items: [{ code: 'BK0446', name: '白酒', level: 2, parent_code: 'BK0400' }],
    })
    const store = useMarketStore()
    await store.loadSectors()
    expect(store.sectors).toHaveLength(1)
    expect(store.sectors[0].name).toBe('白酒')
  })

  it('setWatchCodes stores list', () => {
    const store = useMarketStore()
    store.setWatchCodes(['600519.SH', '000001.SZ'])
    expect(store.watchCodes).toEqual(['600519.SH', '000001.SZ'])
  })

  it('refreshRealtime updates quotes and timestamp', async () => {
    ;(fetchRealtime as ReturnType<typeof vi.fn>).mockResolvedValue({
      codes: ['600519.SH'],
      quotes: [
        {
          ts_code: '600519.SH',
          price: 1680.5,
          open: 1670,
          high: 1690,
          low: 1665,
          pre_close: 1668,
          vol: 10000,
          amount: 1.68e9,
          bid1: null,
          ask1: null,
          bid1_vol: null,
          ask1_vol: null,
          snapshot_time: '2024-01-02T00:00:00',
          source: 'akshare',
        },
      ],
    })
    const store = useMarketStore()
    store.setWatchCodes(['600519.SH'])

    const before = Date.now()
    await store.refreshRealtime()
    const after = Date.now()

    expect(store.quotes['600519.SH'].price).toBe(1680.5)
    expect(store.quotesUpdatedAt).toBeGreaterThanOrEqual(before)
    expect(store.quotesUpdatedAt).toBeLessThanOrEqual(after)
  })

  it('refreshRealtime with empty watchCodes clears quotes', async () => {
    ;(fetchRealtime as ReturnType<typeof vi.fn>).mockResolvedValue({ codes: [], quotes: [] })
    const store = useMarketStore()
    await store.refreshRealtime()
    expect(store.quotes).toEqual({})
  })

  it('refreshRealtime surfaces error in store.error', async () => {
    ;(fetchRealtime as ReturnType<typeof vi.fn>).mockRejectedValue(new Error('network down'))
    const store = useMarketStore()
    store.setWatchCodes(['600519.SH'])
    await store.refreshRealtime()
    expect(store.error).toBe('network down')
  })
})
