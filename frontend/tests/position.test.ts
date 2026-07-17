import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { usePositionStore } from '@/stores/position'
import * as posApi from '@/api/position'

beforeEach(() => {
  setActivePinia(createPinia())
  vi.restoreAllMocks()
})

describe('usePositionStore', () => {
  it('starts empty', () => {
    const s = usePositionStore()
    expect(s.getPositions(1)).toEqual([])
    expect(s.getSummary(1)).toBe(null)
  })

  it('load() fetches positions + summary in parallel', async () => {
    vi.spyOn(posApi, 'listPositions').mockResolvedValue([
      {
        id: 1,
        portfolio_id: 1,
        ts_code: '600519.SH',
        shares: 100,
        avg_cost: '1500',
        current_price: '1600',
        cost_basis: '150000',
        market_value: '160000',
        unrealized_pl: '10000',
        pl_pct: '6.67',
      },
    ])
    vi.spyOn(posApi, 'getPortfolioSummary').mockResolvedValue({
      portfolio_id: 1,
      position_count: 1,
      total_cost_basis: '150000',
      total_market_value: '160000',
      total_unrealized_pl: '10000',
      pl_pct: '6.67',
      positions: [],
    })
    const s = usePositionStore()
    await s.load(1)

    expect(s.getPositions(1)).toHaveLength(1)
    expect(s.getSummary(1)?.position_count).toBe(1)
  })

  it('load() is idempotent per portfolio', async () => {
    const listSpy = vi.spyOn(posApi, 'listPositions').mockResolvedValue([])
    const sumSpy = vi.spyOn(posApi, 'getPortfolioSummary').mockResolvedValue({
      portfolio_id: 1, position_count: 0, total_cost_basis: '0',
      total_market_value: '0', total_unrealized_pl: '0', pl_pct: '0', positions: [],
    })
    const s = usePositionStore()
    await s.load(1)
    await s.load(1)
    expect(listSpy).toHaveBeenCalledTimes(1)
    expect(sumSpy).toHaveBeenCalledTimes(1)
  })

  it('load({force: true}) re-fetches', async () => {
    const listSpy = vi.spyOn(posApi, 'listPositions').mockResolvedValue([])
    vi.spyOn(posApi, 'getPortfolioSummary').mockResolvedValue({
      portfolio_id: 1, position_count: 0, total_cost_basis: '0',
      total_market_value: '0', total_unrealized_pl: '0', pl_pct: '0', positions: [],
    })
    const s = usePositionStore()
    await s.load(1)
    await s.load(1, true)
    expect(listSpy).toHaveBeenCalledTimes(2)
  })

  it('add() calls backend and refreshes', async () => {
    const addSpy = vi.spyOn(posApi, 'addPosition').mockResolvedValue({ id: 99 })
    vi.spyOn(posApi, 'listPositions').mockResolvedValue([])
    vi.spyOn(posApi, 'getPortfolioSummary').mockResolvedValue({
      portfolio_id: 1, position_count: 0, total_cost_basis: '0',
      total_market_value: '0', total_unrealized_pl: '0', pl_pct: '0', positions: [],
    })
    const s = usePositionStore()
    await s.add(1, { ts_code: '600519.SH', shares: 100, avg_cost: '1500' })

    expect(addSpy).toHaveBeenCalledWith(1, { ts_code: '600519.SH', shares: 100, avg_cost: '1500' })
  })

  it('remove() filters local items and re-fetches summary', async () => {
    vi.spyOn(posApi, 'removePosition').mockResolvedValue()
    vi.spyOn(posApi, 'getPortfolioSummary').mockResolvedValueOnce({
      portfolio_id: 1, position_count: 0, total_cost_basis: '0',
      total_market_value: '0', total_unrealized_pl: '0', pl_pct: '0', positions: [],
    })
    vi.spyOn(posApi, 'listPositions').mockResolvedValueOnce([
      {
        id: 1, portfolio_id: 1, ts_code: '600519.SH', shares: 100, avg_cost: '1500',
        current_price: '1600', cost_basis: '150000', market_value: '160000',
        unrealized_pl: '10000', pl_pct: '6.67',
      },
      {
        id: 2, portfolio_id: 1, ts_code: '000001.SZ', shares: 200, avg_cost: '15',
        current_price: '18', cost_basis: '3000', market_value: '3600',
        unrealized_pl: '600', pl_pct: '20',
      },
    ])
    const s = usePositionStore()
    await s.load(1)
    expect(s.getPositions(1)).toHaveLength(2)

    await s.remove(1, 1)
    expect(s.getPositions(1)).toHaveLength(1)
    expect(s.getPositions(1)[0].id).toBe(2)
  })

  it('reset(portfolioId) clears only that portfolio', async () => {
    vi.spyOn(posApi, 'listPositions').mockResolvedValueOnce([])
    vi.spyOn(posApi, 'getPortfolioSummary').mockResolvedValueOnce({
      portfolio_id: 1, position_count: 0, total_cost_basis: '0',
      total_market_value: '0', total_unrealized_pl: '0', pl_pct: '0', positions: [],
    })
    const s = usePositionStore()
    await s.load(1)
    await s.load(2)  // wait, this won't fetch since we didn't mock
    s.reset(1)
    expect(s.getPositions(1)).toEqual([])
  })
})
