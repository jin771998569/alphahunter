// Depth (十档) API client (Phase G18.5).
//
// Mirrors the G17.5 top_list.ts / zt_pool.ts shape. 404 → null
// (poller hasn't ticked the code yet), non-404 → throw.

import { http } from './http'

export interface DepthRow {
  id: number
  ts_code: string
  snapshot_time: string
  side: 'buy' | 'sell' | string
  level: number
  price: string
  volume: string
  order_count: number
  created_at: string
}

export interface DepthByCodeResp {
  ts_code: string
  snapshot_time: string
  count: number
  items: DepthRow[]
}

export interface DepthHistoryResp {
  ts_code: string
  minutes: number
  count: number
  items: DepthRow[]
}

/**
 * Coerce a decimal-string-or-null from the wire to a JS number.
 * Returns null for missing / unparseable values. Same convention
 * as top_list.ts / zt_pool.ts — see that file for the schema
 * rationale (decimal.NullDecimal + omitempty).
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
 * Fetch the latest depth snapshot for tsCode. ~20 rows
 * (2 side × 10 level). 404 → null.
 */
export async function fetchDepthByCode(tsCode: string): Promise<DepthByCodeResp | null> {
  if (!tsCode) return null
  try {
    const resp = await http.get<DepthByCodeResp>(
      `/v1/depth/${encodeURIComponent(tsCode)}`,
    )
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}

export interface DepthHistoryOptions {
  minutes?: number
}

/**
 * Fetch time-windowed depth history for tsCode. minutes
 * defaults to 30, clamped server-side to [1, 1440]. 404 → null.
 */
export async function fetchDepthHistory(
  tsCode: string,
  opts: DepthHistoryOptions = {},
): Promise<DepthHistoryResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.minutes != null) params.minutes = opts.minutes
  try {
    const resp = await http.get<DepthHistoryResp>(
      `/v1/depth/${encodeURIComponent(tsCode)}/history`,
      { params },
    )
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}
