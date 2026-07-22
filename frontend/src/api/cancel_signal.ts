// Cancel-signal (撤单代理信号) API client (Phase G18.5).
//
// Same shape as depth.ts / large_order.ts. 404 → null
// (no cancel events in the window), non-404 → throw.

import { http } from './http'

export interface CancelSignalRow {
  id: number
  ts_code: string
  signal_time: string
  side: 'buy' | 'sell' | string
  level: number
  price: string
  volume_before: string
  volume_after: string
  volume_drop: string
  signal_type: 'rapid_drop' | 'sudden_clear' | string
  created_at: string
}

export interface CancelSignalByCodeResp {
  ts_code: string
  minutes: number
  count: number
  items: CancelSignalRow[]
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
 * Fetch cancel signals for tsCode in the last N minutes.
 * minutes defaults to 60, clamped server-side to [1, 1440].
 * 404 → null.
 */
export async function fetchCancelSignalByCode(
  tsCode: string,
  opts: { minutes?: number } = {},
): Promise<CancelSignalByCodeResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.minutes != null) params.minutes = opts.minutes
  try {
    const resp = await http.get<CancelSignalByCodeResp>(
      `/v1/cancel-signal/${encodeURIComponent(tsCode)}`,
      { params },
    )
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}
