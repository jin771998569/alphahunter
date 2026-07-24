// Pure helpers for the 大单 side-flow (按买卖方向汇总) view
// (Phase G18.11b).
//
// The G18.x large_order data shape is daily-aggregated per tier
// (主力/大单/中单/小单) — one row per (ts_code, trade_time, tier),
// tagged buy or sell based on the per-tier net sign. The
// StockDetail 盘口 panel needs these rows aggregated by date,
// with buy and sell amounts separated, to drive a stacked bar
// chart showing "which days the 大单 was on the buy side vs
// the sell side".
//
// All helpers are pure so they can be unit-tested in isolation
// and benchmarked. No I/O, no clock side-effects.

import type { LargeOrderRow } from '@/api/large_order'

/**
 * One day's side-flow aggregate. Fields:
 *   - date: YYYY-MM-DD string (the bucket key)
 *   - buy_amount:  sum of amount where side='buy' (in 元)
 *   - sell_amount: sum of amount where side='sell' (in 元)
 *   - net_amount:  buy_amount - sell_amount (positive = 大单
 *                  is net buying → typically a bullish signal
 *                  on the day; negative = net selling → bearish)
 *   - count:       number of underlying rows (4 typical for a
 *                  full day: 主力/大单/中单/小单)
 *   - has_data:    true if any rows were aggregated into this
 *                  day (false for empty padding days)
 *
 * The amount fields are JS numbers (in 元). The wire sends
 * decimal strings; the aggregator coerces via Number() which
 * is fine for the magnitudes we care about (10^4..10^9 元).
 */
export interface LargeOrderDayAgg {
  date: string
  buy_amount: number
  sell_amount: number
  net_amount: number
  count: number
  has_data: boolean
}

/**
 * Aggregate daily-aggregated large_order rows by date, with
 * buy/sell amount split.
 *
 * Returns a contiguous array covering `[today - daysAgo, today]`
 * so empty days are visible (e.g. "Friday had no 大单, Thursday
 * was a buy day"). The padding days have has_data=false so the
 * caller can render them differently (e.g. as muted empty bars
 * or skip them).
 *
 * @param items    Raw large_order rows (any order, may be empty)
 * @param opts.daysAgo  How many days back from today. Clamped
 *                 to [1, 60]. Default 14.
 * @param opts.today    Reference "today" — caller-supplied for
 *                 testability. Defaults to `new Date()`.
 *
 * Date bucketing: rows are grouped by the YYYY-MM-DD prefix of
 * `trade_time` (which the wire sends as ISO datetime). The
 * prefix is the LEFT edge of the UTC day; the UI converts to
 * local time for display.
 */
export function aggregateLargeOrderByDate(
  items: LargeOrderRow[],
  opts: { daysAgo?: number; today?: Date } = {},
): LargeOrderDayAgg[] {
  const days = clamp(Math.floor(opts.daysAgo ?? 14), 1, 60)
  const today = opts.today ?? new Date()
  const todayMs = floorToDay(today).getTime()
  const startMs = todayMs - (days - 1) * 24 * 60 * 60_000

  // Aggregate into a Map keyed by YYYY-MM-DD string.
  const agg = new Map<string, LargeOrderDayAgg>()

  for (const r of items ?? []) {
    const dateKey = (r.trade_time || '').slice(0, 10) // YYYY-MM-DD
    if (!dateKey) continue
    const t = new Date(dateKey + 'T00:00:00Z').getTime()
    if (!Number.isFinite(t)) continue
    if (t < startMs || t > todayMs) continue
    const amount = Number(r.amount)
    if (!Number.isFinite(amount)) continue
    let entry = agg.get(dateKey)
    if (!entry) {
      entry = {
        date: dateKey,
        buy_amount: 0,
        sell_amount: 0,
        net_amount: 0,
        count: 0,
        has_data: true,
      }
      agg.set(dateKey, entry)
    }
    entry.count += 1
    if (r.side === 'buy') entry.buy_amount += amount
    else if (r.side === 'sell') entry.sell_amount += amount
    // rows with side === '' (zero net) are counted but not
    // added to either side; they show up only in `count`.
  }

  // Compute net for the populated days.
  for (const e of agg.values()) {
    e.net_amount = e.buy_amount - e.sell_amount
  }

  // Walk [startMs, todayMs] day-by-day, filling empty days.
  const out: LargeOrderDayAgg[] = []
  for (let k = 0; k < days; k++) {
    const dayMs = startMs + k * 24 * 60 * 60_000
    const dateKey = isoDate(dayMs)
    const existing = agg.get(dateKey)
    if (existing) {
      out.push(existing)
    } else {
      out.push({
        date: dateKey,
        buy_amount: 0,
        sell_amount: 0,
        net_amount: 0,
        count: 0,
        has_data: false,
      })
    }
  }
  return out
}

/**
 * Sum the `net_amount` across the window. Returns a single
 * number (in 元) suitable for the "近 N 日净额" stat card. The
 * caller can then format with the same `fmtMoney` helper the
 * rest of the dashboard uses.
 */
export function totalNetFlow(days: LargeOrderDayAgg[]): number {
  let n = 0
  for (const d of days) n += d.net_amount
  return n
}

/**
 * Find the most recent day with data (has_data=true). Returns
 * null if the window is empty. Used by the UI to surface "今日
 * 净额" or "末日 净额" depending on whether today is in the
 * data set.
 */
export function lastDataDay(days: LargeOrderDayAgg[]): LargeOrderDayAgg | null {
  for (let i = days.length - 1; i >= 0; i--) {
    if (days[i].has_data) return days[i]
  }
  return null
}

/** YYYY-MM-DD string for a UTC ms timestamp. */
function isoDate(ms: number): string {
  return new Date(ms).toISOString().slice(0, 10)
}

/** Strip time-of-day, keeping just the UTC day boundary. */
function floorToDay(d: Date): Date {
  return new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate()))
}

/** Clamp x to [lo, hi] (no-op if already in range). */
function clamp(x: number, lo: number, hi: number): number {
  if (!Number.isFinite(x)) return lo
  if (x < lo) return lo
  if (x > hi) return hi
  return x
}
