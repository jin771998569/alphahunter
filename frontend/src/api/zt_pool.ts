// Limit-up pool (涨停板) API client (Phase G17.5).
//
// Mirrors the G17.4 backend endpoint shape:
//   GET /v1/zt-pool?date=YYYY-MM-DD             → daily list
//   GET /v1/zt-pool/code/:tsCode?days=N        → per-stock history
//
// Decimal fields use the same wire convention as top_list:
// unset → omitted, set → JSON string. Use `toNum(row.price)` to
// coerce. Time-of-day fields (first_zt_time / last_zt_time) are
// HH:MM:SS strings, not durations.

import { http } from './http'

export interface ZtPoolRow {
  id: number
  trade_date: string
  ts_code: string
  name?: string | null
  /** Closing price on the limit-up day, decimal-string. */
  price?: string | null
  /** Day-over-day change (typically 9.98 / 19.95 / 29.93). */
  pct_change?: string | null
  /** Turnover rate %, decimal-string. */
  turnover_rate?: string | null
  /** Total turnover amount, decimal-string (元). */
  amount?: string | null
  /** First time the stock hit the limit, HH:MM:SS. */
  first_zt_time?: string | null
  /** Last time the limit held (回封时间), HH:MM:SS. */
  last_zt_time?: string | null
  /** Consecutive limit-up days (1 = single hit, 2+ = 连板). */
  zt_days: number
  /** Upstream 涨停原因 (题材 / 公告 / etc). */
  zt_reason?: string | null
  /** 封单金额 queued at the limit price, decimal-string. */
  limit_amount?: string | null
  /** 封单手数, decimal-string. */
  limit_count?: string | null
  created_at: string
  updated_at: string
}

export interface ZtPoolByDateResp {
  trade_date: string
  count: number
  items: ZtPoolRow[]
}

export interface ZtPoolByCodeResp {
  ts_code: string
  days: number
  count: number
  items: ZtPoolRow[]
}

/**
 * Coerce a decimal-string-or-null from the wire to a JS number.
 * Returns null for missing / unparseable values.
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
 * Fetch the full zt_pool snapshot for a date. 404 → null.
 *
 * @param date YYYY-MM-DD. Empty / null → null without a request.
 */
export async function fetchZtPoolByDate(date: string): Promise<ZtPoolByDateResp | null> {
  if (!date) return null
  try {
    const resp = await http.get<ZtPoolByDateResp>('/v1/zt-pool', {
      params: { date },
    })
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}

export interface ZtPoolByCodeOptions {
  days?: number
}

/**
 * Fetch the most recent N daily snapshots for a ts_code, oldest
 * first. Used by the per-stock history strip in
 * StockDetailView. 404 → null.
 */
export async function fetchZtPoolByCode(
  tsCode: string,
  opts: ZtPoolByCodeOptions = {},
): Promise<ZtPoolByCodeResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.days != null) params.days = opts.days
  try {
    const resp = await http.get<ZtPoolByCodeResp>(
      `/v1/zt-pool/code/${encodeURIComponent(tsCode)}`,
      { params },
    )
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}
