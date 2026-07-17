import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useSnapshotStore } from '@/stores/snapshot'
import * as snapApi from '@/api/snapshot'

beforeEach(() => {
  setActivePinia(createPinia())
  vi.restoreAllMocks()
})

describe('useSnapshotStore', () => {
  it('starts empty', () => {
    const s = useSnapshotStore()
    expect(s.getSnapshots(1)).toEqual([])
    expect(s.loading).toBe(false)
    expect(s.error).toBe(null)
  })

  it('load() fetches snapshots for a portfolio', async () => {
    vi.spyOn(snapApi, 'listSnapshots').mockResolvedValue([
      {
        id: 1,
        portfolio_id: 1,
        snapshot_date: '2026-07-15',
        position_count: 1,
        total_cost_basis: '150000',
        total_market_value: '160000',
        total_unrealized_pl: '10000',
        pl_pct: '6.67',
        created_at: '2026-07-15T16:45:00Z',
      },
      {
        id: 2,
        portfolio_id: 1,
        snapshot_date: '2026-07-16',
        position_count: 1,
        total_cost_basis: '150000',
        total_market_value: '170000',
        total_unrealized_pl: '20000',
        pl_pct: '13.33',
        created_at: '2026-07-16T16:45:00Z',
      },
    ])
    const s = useSnapshotStore()
    await s.load(1)

    expect(s.getSnapshots(1)).toHaveLength(2)
    expect(s.getSnapshots(1)[1].total_market_value).toBe('170000')
  })

  it('load() passes from / to through to API', async () => {
    const spy = vi.spyOn(snapApi, 'listSnapshots').mockResolvedValue([])
    const s = useSnapshotStore()
    await s.load(1, { from: '2026-07-01', to: '2026-07-31' })
    expect(spy).toHaveBeenCalledWith(1, '2026-07-01', '2026-07-31')
  })

  it('load() is idempotent per portfolio without force', async () => {
    const spy = vi.spyOn(snapApi, 'listSnapshots').mockResolvedValue([])
    const s = useSnapshotStore()
    await s.load(1)
    await s.load(1)
    expect(spy).toHaveBeenCalledTimes(1)
  })

  it('load({force: true}) re-fetches', async () => {
    const spy = vi.spyOn(snapApi, 'listSnapshots').mockResolvedValue([])
    const s = useSnapshotStore()
    await s.load(1)
    await s.load(1, { force: true })
    expect(spy).toHaveBeenCalledTimes(2)
  })

  it('take() posts and re-fetches snapshots for that portfolio', async () => {
    const postSpy = vi.spyOn(snapApi, 'takeSnapshot').mockResolvedValue({
      id: 3,
      portfolio_id: 1,
      snapshot_date: '2026-07-17',
      position_count: 1,
      total_cost_basis: '150000',
      total_market_value: '175000',
      total_unrealized_pl: '25000',
      pl_pct: '16.67',
      created_at: '2026-07-17T16:45:00Z',
    })
    const listSpy = vi.spyOn(snapApi, 'listSnapshots').mockResolvedValueOnce([
      {
        id: 3,
        portfolio_id: 1,
        snapshot_date: '2026-07-17',
        position_count: 1,
        total_cost_basis: '150000',
        total_market_value: '175000',
        total_unrealized_pl: '25000',
        pl_pct: '16.67',
        created_at: '2026-07-17T16:45:00Z',
      },
    ])
    const s = useSnapshotStore()
    const view = await s.take(1)

    expect(postSpy).toHaveBeenCalledWith(1)
    expect(view?.total_market_value).toBe('175000')
    expect(listSpy).toHaveBeenCalledTimes(1)
    expect(s.getSnapshots(1)).toHaveLength(1)
  })

  it('take() captures error message on failure', async () => {
    vi.spyOn(snapApi, 'takeSnapshot').mockRejectedValue(new Error('boom'))
    const s = useSnapshotStore()
    const view = await s.take(1)
    expect(view).toBe(null)
    expect(s.error).toBe('boom')
  })

  it('reset(portfolioId) clears only that portfolio', async () => {
    vi.spyOn(snapApi, 'listSnapshots').mockResolvedValueOnce([
      {
        id: 1,
        portfolio_id: 1,
        snapshot_date: '2026-07-15',
        position_count: 0,
        total_cost_basis: '0',
        total_market_value: '0',
        total_unrealized_pl: '0',
        pl_pct: '0',
        created_at: '2026-07-15T16:45:00Z',
      },
    ])
    const s = useSnapshotStore()
    await s.load(1)
    expect(s.getSnapshots(1)).toHaveLength(1)
    s.reset(1)
    expect(s.getSnapshots(1)).toEqual([])
  })
})
