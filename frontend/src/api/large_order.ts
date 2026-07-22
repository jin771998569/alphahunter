// Large order (大单) API client (Phase G18.5).
//
// Same shape as top_list.ts / zt_pool.ts / depth.ts. 404 → null
// (no large order history for the code), non-404 → throw.

import { http } from './http'

export interface LargeOrderRow {
  id: number
  ts_code: string
  trade_time: string
  side: 'buy' | 'sell' | string
  price: string
  volume: string
  amount: string
  tier: '5m' | '1m' | '500k' | '200k' | string
  order_type: string
  created_at: string
  updated_at: string
}

export interface LargeOrderByCodeResp {
  ts_code: string
  days: number
  count: number
  items: LargeOrderRow[]
}

/**
 * Coerce a decimal-string-or-null from the wire to a JS number.
 * Returns null for missing / unparseable values. See
 * top_list.ts for the schema rationale.
 */
export function toNum(v: unknown): number | null {
  if (v == null) return null
  if (typeof v === 'number') return Number.isFinite(v) ? v : null
  if (typeof v === 'string') {
    if (v === '' || v.toLowerCase() === 'null') return null
    const n = Number(v)
    return Number.isFinite(n) ? n : null
  }
  return null
}

/**
 * Format an amount in 元 as 亿/万 for the UI.
 * Mirrors the formatter in top_list.ts / zt_pool.ts / TopListView.
 */
export function fmtMoney(v: unknown, digits = 2): string {
  const n = toNum(v)
  if (n == null) return '—'
  if (Math.abs(n) >= 1e8) return `${(n / 1e8).toFixed(digits)}亿`
  if (Math.abs(n) >= 1e4) return `${(n / 1e4).toFixed(digits)}万`
  return n.toFixed(0)
}

/**
 * Fetch daily-aggregated large orders for tsCode. minutes
 * defaults to 1440 (1 day), capped server-side at 30 days.
 * The handler converts minutes → days internally. 404 → null.
 */
export async function fetchLargeOrderByCode(
  tsCode: string,
  opts: { minutes?: number } = {},
): Promise<LargeOrderByCodeResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.minutes != null) params.minutes = opts.minutes
  try {
    const resp = await http.get<LargeOrderByCodeResp>(
      `/v1/large-order/${encodeURIComponent(tsCode)}`,
      { params },
    )
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}
