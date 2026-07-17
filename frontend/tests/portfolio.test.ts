import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { usePortfolioStore } from '@/stores/portfolio'
import * as pfApi from '@/api/portfolio'

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
  vi.restoreAllMocks()
})

describe('usePortfolioStore', () => {
  it('starts empty and unloaded', () => {
    const s = usePortfolioStore()
    expect(s.items).toEqual([])
    expect(s.loaded).toBe(false)
  })

  it('load() fetches and sets loaded=true', async () => {
    vi.spyOn(pfApi, 'listPortfolios').mockResolvedValue([
      {
        id: 1,
        user_id: 1,
        name: 'Paper',
        initial_cash: '100000',
        created_at: '2026-01-01T00:00:00Z',
      },
    ])
    const s = usePortfolioStore()
    await s.load()

    expect(s.items).toHaveLength(1)
    expect(s.loaded).toBe(true)
  })

  it('load() is idempotent', async () => {
    const spy = vi.spyOn(pfApi, 'listPortfolios').mockResolvedValue([])
    const s = usePortfolioStore()
    await s.load()
    await s.load()
    expect(spy).toHaveBeenCalledTimes(1)
  })

  it('create() calls backend and returns the new portfolio', async () => {
    vi.spyOn(pfApi, 'createPortfolio').mockResolvedValue({ id: 42 })
    vi.spyOn(pfApi, 'listPortfolios').mockResolvedValue([
      {
        id: 42,
        user_id: 1,
        name: 'New',
        initial_cash: '50000',
        created_at: '2026-01-02T00:00:00Z',
      },
    ])
    const s = usePortfolioStore()
    const result = await s.create({ name: 'New', initial_cash: '50000' })

    expect(result.id).toBe(42)
    expect(s.items).toHaveLength(1)
  })

  it('update() calls backend and refreshes list', async () => {
    vi.spyOn(pfApi, 'updatePortfolio').mockResolvedValue()
    const listSpy = vi.spyOn(pfApi, 'listPortfolios').mockResolvedValue([
      { id: 1, user_id: 1, name: 'Renamed', initial_cash: '200000', created_at: '' },
    ])
    const s = usePortfolioStore()
    await s.update(1, { name: 'Renamed', initial_cash: '200000' })

    expect(listSpy).toHaveBeenCalled()
    expect(s.items[0].name).toBe('Renamed')
  })

  it('remove() filters local items by id', async () => {
    vi.spyOn(pfApi, 'deletePortfolio').mockResolvedValue()
    vi.spyOn(pfApi, 'listPortfolios').mockResolvedValueOnce([
      { id: 1, user_id: 1, name: 'A', initial_cash: '100', created_at: '' },
      { id: 2, user_id: 1, name: 'B', initial_cash: '200', created_at: '' },
    ])
    const s = usePortfolioStore()
    await s.load()
    expect(s.items).toHaveLength(2)

    await s.remove(1)
    expect(s.items).toHaveLength(1)
    expect(s.items[0].id).toBe(2)
  })

  it('reset() clears items + loaded flag', async () => {
    vi.spyOn(pfApi, 'listPortfolios').mockResolvedValueOnce([
      { id: 1, user_id: 1, name: 'A', initial_cash: '100', created_at: '' },
    ])
    const s = usePortfolioStore()
    await s.load()

    s.reset()
    expect(s.items).toEqual([])
    expect(s.loaded).toBe(false)
  })
})
