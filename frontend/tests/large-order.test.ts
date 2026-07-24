import { describe, it, expect, vi, beforeEach } from 'vitest'

const { mockedGet } = vi.hoisted(() => ({ mockedGet: vi.fn() }))

vi.mock('@/api/http', () => ({
  http: { get: mockedGet },
}))

import { fetchLargeOrderByCode, fmtMoney, toNum, type LargeOrderByCodeResp, type LargeOrderRow } from '@/api/large_order'
import { aggregateLargeOrderByDate, totalNetFlow, lastDataDay } from '@/utils/large_order_aggregates'

const mockedHttpGet = vi.mocked(mockedGet)

beforeEach(() => {
  mockedHttpGet.mockReset()
})

describe('toNum', () => {
  it('parses decimal-strings from the wire', () => {
    expect(toNum('10000000')).toBe(10_000_000)
    expect(toNum('-0.05')).toBe(-0.05)
  })
  it('returns null for null / undefined / empty', () => {
    expect(toNum(null)).toBeNull()
    expect(toNum(undefined)).toBeNull()
    expect(toNum('')).toBeNull()
    expect(toNum('null')).toBeNull()
  })
  it('returns the number when already numeric', () => {
    expect(toNum(42)).toBe(42)
  })
  it('returns null for non-finite numbers', () => {
    expect(toNum(NaN)).toBeNull()
  })
})

describe('fmtMoney', () => {
  it('formats >= 1e8 as 亿', () => {
    expect(fmtMoney(150_000_000)).toBe('1.50亿')
    expect(fmtMoney(1e8)).toBe('1.00亿')
  })
  it('formats 1e4..1e8 as 万', () => {
    expect(fmtMoney(50_000)).toBe('5.00万')
    expect(fmtMoney(10_000)).toBe('1.00万')
  })
  it('formats < 1e4 as integer', () => {
    expect(fmtMoney(1234)).toBe('1234')
  })
  it('returns "—" for null / undefined', () => {
    expect(fmtMoney(null)).toBe('—')
    expect(fmtMoney(undefined)).toBe('—')
  })
  it('handles negative amounts (L2 sell total)', () => {
    expect(fmtMoney(-1_500_000_000)).toBe('-15.00亿')
  })
})

describe('fetchLargeOrderByCode', () => {
  it('returns the parsed payload on 200', async () => {
    const payload: LargeOrderByCodeResp = {
      ts_code: '600519.SH',
      days: 1,
      count: 2,
      items: [
        { id: 1, ts_code: '600519.SH', trade_time: '2026-07-22', side: 'buy', price: '0', volume: '0', amount: '10000000', tier: '5m', order_type: '主力', created_at: '2026-07-22', updated_at: '2026-07-22' },
        { id: 2, ts_code: '600519.SH', trade_time: '2026-07-22', side: 'sell', price: '0', volume: '0', amount: '3000000', tier: '1m', order_type: '大单', created_at: '2026-07-22', updated_at: '2026-07-22' },
      ],
    }
    mockedHttpGet.mockResolvedValue({ data: payload })

    const got = await fetchLargeOrderByCode('600519.SH')
    expect(got).toEqual(payload)
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/large-order/600519.SH', { params: {} })
  })

  it('forwards minutes as a query param when provided', async () => {
    mockedHttpGet.mockResolvedValue({ data: { ts_code: 'X', days: 7, count: 0, items: [] } })
    await fetchLargeOrderByCode('X', { minutes: 10080 })
    expect(mockedHttpGet).toHaveBeenCalledWith('/v1/large-order/X', { params: { minutes: 10080 } })
  })

  it('returns null on 404', async () => {
    const err = { response: { status: 404 } }
    mockedHttpGet.mockRejectedValue(err)
    expect(await fetchLargeOrderByCode('999999.SH')).toBeNull()
  })

  it('rethrows non-404 errors', async () => {
    const err = { response: { status: 502 } }
    mockedHttpGet.mockRejectedValue(err)
    await expect(fetchLargeOrderByCode('X.SH')).rejects.toBe(err)
  })

  it('returns null without a network call when tsCode is empty', async () => {
    expect(await fetchLargeOrderByCode('')).toBeNull()
    expect(mockedHttpGet).not.toHaveBeenCalled()
  })

  it('URL-encodes tsCode', async () => {
    mockedHttpGet.mockResolvedValue({ data: { ts_code: 'X', days: 1, count: 0, items: [] } })
    await fetchLargeOrderByCode('abcdef.sh')
    expect(mockedHttpGet.mock.calls[0][0]).toBe('/v1/large-order/abcdef.sh')
  })
})

/** Build a LargeOrderRow for a given date and side. The
 *  source's `price`/`volume` fields are always 0 (daily
 *  aggregate per tier; per-fill breakdown not exposed), so
 *  they're hardcoded here. `tier`/`order_type` are arbitrary
 *  labels — the aggregator doesn't look at them. */
function loRow(date: string, side: 'buy' | 'sell' | '', amount: number, tier = '主力', orderType = '主力'): LargeOrderRow {
  return {
    id: 0,
    ts_code: 'X.SH',
    trade_time: date,
    side,
    price: '0',
    volume: '0',
    amount: String(amount),
    tier,
    order_type: orderType,
    created_at: date,
    updated_at: date,
  }
}

describe('aggregateLargeOrderByDate', () => {
  // Pin "today" to 2026-07-22T00:00:00Z so the window is
  // deterministic. Default 14 days = [2026-07-09, 2026-07-22].
  const today = new Date('2026-07-22T00:00:00Z')

  it('returns 14 empty days when items is empty', () => {
    const out = aggregateLargeOrderByDate([], { daysAgo: 14, today })
    expect(out).toHaveLength(14)
    expect(out[0].date).toBe('2026-07-09')
    expect(out[13].date).toBe('2026-07-22')
    expect(out.every((d) => !d.has_data)).toBe(true)
  })

  it('aggregates buy and sell amounts per day', () => {
    const items: LargeOrderRow[] = [
      loRow('2026-07-22', 'buy', 10_000_000, '主力', '主力'),
      loRow('2026-07-22', 'sell', 3_000_000, '大单', '大单'),
      loRow('2026-07-22', 'buy', 5_000_000, '中单', '中单'),
      loRow('2026-07-22', 'sell', 2_000_000, '小单', '小单'),
    ]
    const out = aggregateLargeOrderByDate(items, { daysAgo: 14, today })
    const d = out.find((x) => x.date === '2026-07-22')!
    expect(d.buy_amount).toBe(15_000_000)
    expect(d.sell_amount).toBe(5_000_000)
    expect(d.net_amount).toBe(10_000_000) // buy - sell
    expect(d.count).toBe(4)
    expect(d.has_data).toBe(true)
  })

  it('keeps empty days visible with has_data=false so the bar chart shows gaps', () => {
    const items: LargeOrderRow[] = [
      loRow('2026-07-22', 'buy', 5_000_000, '主力', '主力'),
      loRow('2026-07-15', 'sell', 2_000_000, '大单', '大单'),
    ]
    const out = aggregateLargeOrderByDate(items, { daysAgo: 14, today })
    expect(out).toHaveLength(14)
    const hasDataDays = out.filter((d) => d.has_data)
    expect(hasDataDays.map((d) => d.date)).toEqual(['2026-07-15', '2026-07-22'])
    // 12 days should be has_data=false padding
    expect(out.filter((d) => !d.has_data)).toHaveLength(12)
  })

  it('handles a single side on a day (all buy or all sell)', () => {
    const allBuy = [loRow('2026-07-22', 'buy', 8_000_000, '主力', '主力')]
    const out1 = aggregateLargeOrderByDate(allBuy, { daysAgo: 14, today })
    const d1 = out1.find((x) => x.date === '2026-07-22')!
    expect(d1.buy_amount).toBe(8_000_000)
    expect(d1.sell_amount).toBe(0)
    expect(d1.net_amount).toBe(8_000_000)

    const allSell = [loRow('2026-07-22', 'sell', 8_000_000, '主力', '主力')]
    const out2 = aggregateLargeOrderByDate(allSell, { daysAgo: 14, today })
    const d2 = out2.find((x) => x.date === '2026-07-22')!
    expect(d2.buy_amount).toBe(0)
    expect(d2.sell_amount).toBe(8_000_000)
    expect(d2.net_amount).toBe(-8_000_000)
  })

  it('ignores rows outside the window', () => {
    const items: LargeOrderRow[] = [
      loRow('2026-07-22', 'buy', 5_000_000, '主力', '主力'),  // in-window (today)
      loRow('2026-07-08', 'buy', 1_000_000, '主力', '主力'),  // out: < 14 days ago
      loRow('2026-07-25', 'buy', 1_000_000, '主力', '主力'),  // out: > today
    ]
    const out = aggregateLargeOrderByDate(items, { daysAgo: 14, today })
    const hasDataCount = out.filter((d) => d.has_data).length
    expect(hasDataCount).toBe(1)
  })

  it('skips rows with empty side and unparseable amount without throwing', () => {
    const items: LargeOrderRow[] = [
      loRow('2026-07-22', '', 5_000_000, '主力', '主力'),       // side empty, count
      { ...loRow('2026-07-22', 'buy', 1_000_000), amount: 'not-a-number' },  // bad amount → skip
      loRow('2026-07-22', 'buy', 2_000_000, '主力', '主力'),   // good
      { ...loRow('2026-07-22', 'buy', 1_000_000), trade_time: '' },  // bad date → skip
    ]
    const out = aggregateLargeOrderByDate(items, { daysAgo: 14, today })
    const d = out.find((x) => x.date === '2026-07-22')!
    expect(d.buy_amount).toBe(2_000_000) // only the good row
    expect(d.sell_amount).toBe(0)
    // count includes the empty-side row (counted but not added
    // to either side) + the good row. The bad-amount and
    // bad-date rows are skipped entirely.
    expect(d.count).toBe(2)
  })

  it('clamps daysAgo to [1, 60]', () => {
    const out1 = aggregateLargeOrderByDate([], { daysAgo: 0, today })
    expect(out1).toHaveLength(1)
    const out2 = aggregateLargeOrderByDate([], { daysAgo: 999, today })
    expect(out2).toHaveLength(60)
  })
})

describe('totalNetFlow', () => {
  it('sums net_amount across days', () => {
    const days = [
      { date: '2026-07-20', buy_amount: 0, sell_amount: 0, net_amount: 5_000_000, count: 1, has_data: true },
      { date: '2026-07-21', buy_amount: 0, sell_amount: 0, net_amount: -3_000_000, count: 1, has_data: true },
      { date: '2026-07-22', buy_amount: 0, sell_amount: 0, net_amount: 8_000_000, count: 1, has_data: true },
    ]
    expect(totalNetFlow(days)).toBe(10_000_000)
  })

  it('returns 0 for empty input', () => {
    expect(totalNetFlow([])).toBe(0)
  })

  it('returns 0 when all days are padding (has_data=false)', () => {
    const days = [
      { date: '2026-07-20', buy_amount: 0, sell_amount: 0, net_amount: 0, count: 0, has_data: false },
      { date: '2026-07-21', buy_amount: 0, sell_amount: 0, net_amount: 0, count: 0, has_data: false },
    ]
    expect(totalNetFlow(days)).toBe(0)
  })
})

describe('lastDataDay', () => {
  it('returns the most recent day with data', () => {
    const days = [
      { date: '2026-07-20', buy_amount: 0, sell_amount: 0, net_amount: 1, count: 1, has_data: true },
      { date: '2026-07-21', buy_amount: 0, sell_amount: 0, net_amount: 0, count: 0, has_data: false },
      { date: '2026-07-22', buy_amount: 0, sell_amount: 0, net_amount: 5, count: 1, has_data: true },
    ]
    expect(lastDataDay(days)?.date).toBe('2026-07-22')
  })

  it('returns null when no day has data', () => {
    const days = [
      { date: '2026-07-21', buy_amount: 0, sell_amount: 0, net_amount: 0, count: 0, has_data: false },
    ]
    expect(lastDataDay(days)).toBeNull()
  })
})
