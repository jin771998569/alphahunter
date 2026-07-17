import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useWatchlistStore } from '@/stores/watchlist'
import * as wlApi from '@/api/watchlist'

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
  vi.restoreAllMocks()
})

describe('useWatchlistStore', () => {
  it('starts empty and unloaded', () => {
    const wl = useWatchlistStore()
    expect(wl.items).toEqual([])
    expect(wl.loaded).toBe(false)
    expect(wl.loading).toBe(false)
  })

  it('load() fetches from backend and sets loaded=true', async () => {
    const listSpy = vi.spyOn(wlApi, 'listWatchlist').mockResolvedValue([
      { id: 1, user_id: 1, ts_code: '600519.SH', group_name: 'default', sort_order: 0, note: null, created_at: '' },
      { id: 2, user_id: 1, ts_code: '000001.SZ', group_name: 'default', sort_order: 1, note: null, created_at: '' },
    ])
    const wl = useWatchlistStore()
    await wl.load()

    expect(listSpy).toHaveBeenCalledTimes(1)
    expect(wl.items).toHaveLength(2)
    expect(wl.loaded).toBe(true)
  })

  it('load() is idempotent when already loaded', async () => {
    const listSpy = vi.spyOn(wlApi, 'listWatchlist').mockResolvedValue([])
    const wl = useWatchlistStore()
    await wl.load()
    await wl.load()
    expect(listSpy).toHaveBeenCalledTimes(1)
  })

  it('load({ force: true }) re-fetches even when loaded', async () => {
    const listSpy = vi.spyOn(wlApi, 'listWatchlist').mockResolvedValue([])
    const wl = useWatchlistStore()
    await wl.load()
    await wl.load(true)
    expect(listSpy).toHaveBeenCalledTimes(2)
  })

  it('add() calls backend and refreshes list', async () => {
    const addSpy = vi.spyOn(wlApi, 'addWatchlist').mockResolvedValue({ id: 99 })
    const listSpy = vi.spyOn(wlApi, 'listWatchlist').mockResolvedValue([
      { id: 99, user_id: 1, ts_code: '300750.SZ', group_name: 'default', sort_order: 0, note: null, created_at: '' },
    ])
    const wl = useWatchlistStore()
    await wl.add({ ts_code: '300750.SZ' })

    expect(addSpy).toHaveBeenCalledWith({ ts_code: '300750.SZ' })
    // load(true) is called inside add() to force-refresh the list
    expect(listSpy).toHaveBeenCalled()
    expect(wl.items).toHaveLength(1)
  })

  it('remove() filters local items by id', async () => {
    vi.spyOn(wlApi, 'removeWatchlist').mockResolvedValue()
    vi.spyOn(wlApi, 'listWatchlist').mockResolvedValueOnce([
      { id: 1, user_id: 1, ts_code: '600519.SH', group_name: 'default', sort_order: 0, note: null, created_at: '' },
      { id: 2, user_id: 1, ts_code: '000001.SZ', group_name: 'default', sort_order: 1, note: null, created_at: '' },
    ])
    const wl = useWatchlistStore()
    await wl.load()
    expect(wl.items).toHaveLength(2)

    await wl.remove(1)
    expect(wl.items).toHaveLength(1)
    expect(wl.items[0].id).toBe(2)
  })

  it('reset() clears items and loaded flag', async () => {
    vi.spyOn(wlApi, 'listWatchlist').mockResolvedValueOnce([
      { id: 1, user_id: 1, ts_code: '600519.SH', group_name: 'default', sort_order: 0, note: null, created_at: '' },
    ])
    const wl = useWatchlistStore()
    await wl.load()

    wl.reset()
    expect(wl.items).toEqual([])
    expect(wl.loaded).toBe(false)
  })
})
