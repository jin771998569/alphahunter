import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useTransactionStore } from '@/stores/transaction'
import * as txApi from '@/api/transaction'

beforeEach(() => {
  setActivePinia(createPinia())
  vi.restoreAllMocks()
})

describe('useTransactionStore', () => {
  it('starts empty', () => {
    const s = useTransactionStore()
    expect(s.getTransactions(1)).toEqual([])
    expect(s.loading).toBe(false)
    expect(s.error).toBe(null)
  })

  it('load() fetches transactions for a portfolio', async () => {
    vi.spyOn(txApi, 'listTransactions').mockResolvedValue([
      {
        id: 1,
        portfolio_id: 1,
        ts_code: '600519.SH',
        action: 'buy',
        shares: 100,
        price: '1500',
        fee: '5',
        trans_date: '2026-07-10',
        note: null,
        created_at: '2026-07-10T09:30:00Z',
        realized_pl: '0',
      },
      {
        id: 2,
        portfolio_id: 1,
        ts_code: '600519.SH',
        action: 'sell',
        shares: 50,
        price: '1700',
        fee: '3',
        trans_date: '2026-07-12',
        note: null,
        created_at: '2026-07-12T14:00:00Z',
        realized_pl: '10000',
        avg_cost_at_sell: '1500',
      },
    ])
    const s = useTransactionStore()
    await s.load(1)

    expect(s.getTransactions(1)).toHaveLength(2)
    expect(s.getTransactions(1)[1].action).toBe('sell')
  })

  it('load() is idempotent per portfolio without force', async () => {
    const spy = vi.spyOn(txApi, 'listTransactions').mockResolvedValue([])
    const s = useTransactionStore()
    await s.load(1)
    await s.load(1)
    expect(spy).toHaveBeenCalledTimes(1)
  })

  it('load({force: true}) re-fetches', async () => {
    const spy = vi.spyOn(txApi, 'listTransactions').mockResolvedValue([])
    const s = useTransactionStore()
    await s.load(1)
    await s.load(1, true)
    expect(spy).toHaveBeenCalledTimes(2)
  })

  it('record() posts and re-fetches transactions for that portfolio', async () => {
    const postSpy = vi.spyOn(txApi, 'recordTransaction').mockResolvedValue({
      id: 1,
      new_shares: 100,
      new_avg_cost: '1500',
      realized_pl: '0',
      transaction_id: 42,
    })
    const listSpy = vi.spyOn(txApi, 'listTransactions').mockResolvedValueOnce([
      {
        id: 42,
        portfolio_id: 1,
        ts_code: '600519.SH',
        action: 'buy',
        shares: 100,
        price: '1500',
        fee: '5',
        trans_date: '2026-07-10',
        note: null,
        created_at: '2026-07-10T09:30:00Z',
        realized_pl: '0',
      },
    ])
    const s = useTransactionStore()
    const res = await s.record(1, {
      ts_code: '600519.SH',
      action: 'buy',
      shares: 100,
      price: '1500',
      fee: '5',
    })

    expect(postSpy).toHaveBeenCalledWith(1, {
      ts_code: '600519.SH',
      action: 'buy',
      shares: 100,
      price: '1500',
      fee: '5',
    })
    expect(res.transaction_id).toBe(42)
    expect(listSpy).toHaveBeenCalledTimes(1)
    expect(s.getTransactions(1)).toHaveLength(1)
  })

  it('reset(portfolioId) clears only that portfolio', async () => {
    vi.spyOn(txApi, 'listTransactions').mockResolvedValueOnce([
      {
        id: 1,
        portfolio_id: 1,
        ts_code: '600519.SH',
        action: 'buy',
        shares: 100,
        price: '1500',
        fee: '0',
        trans_date: '2026-07-10',
        note: null,
        created_at: '2026-07-10T09:30:00Z',
        realized_pl: '0',
      },
    ])
    const s = useTransactionStore()
    await s.load(1)
    expect(s.getTransactions(1)).toHaveLength(1)
    s.reset(1)
    expect(s.getTransactions(1)).toEqual([])
  })

  it('load() captures error message on failure', async () => {
    vi.spyOn(txApi, 'listTransactions').mockRejectedValue(new Error('boom'))
    const s = useTransactionStore()
    await s.load(1)
    expect(s.error).toBe('boom')
    expect(s.loading).toBe(false)
  })
})
