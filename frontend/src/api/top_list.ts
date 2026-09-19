// Top-list (龙虎榜) API client (Phase G17.5).
//
// Mirrors the G17.4 backend endpoint shape:
//   GET /v1/top-list?date=YYYY-MM-DD           → daily list
//   GET /v1/top-list/code/:tsCode?days=N      → per-stock history
//
// Decimal fields (close, amount, net_amount, ...) come from
// decimal.NullDecimal in Go. With `omitempty` on the model tag,
// unset decimals are dropped from the wire (becomes `undefined` in
// JS) — set decimals serialize as JSON strings ("1234.5600"), not
// numbers, to preserve precision across the boundary. Components
// should use `toNum(row.close)` to coerce to a number for display.

import { http } from './http'

export interface TopListRow {
  id: number
  trade_date: string
  ts_code: string
  name?: string | null
  /** Closing price on the day, as decimal-string or null. */
  close?: string | null
  /** Day-over-day pct change, e.g. 9.98. As decimal-string. */
  pct_change?: string | null
  /** Turnover rate %, decimal-string. */
  turnover_rate?: string | null
  /** Total turnover amount, decimal-string (元). */
  amount?: string | null
  /** Total sell amount (龙虎榜席位合计), decimal-string. */
  l_sell?: string | null
  /** Total buy amount, decimal-string. */
  l_buy?: string | null
  /** l_sell + l_buy, decimal-string. */
  l_amount?: string | null
  /** Net buy amount (l_buy - l_sell), decimal-string. */
  net_amount?: string | null
  /** Net amount / total turnover, pct. */
  net_rate?: string | null
  /** l_amount / total turnover, pct. */
  amount_rate?: string | null
  /** Free-float market cap, decimal-string. */
  float_values?: string | null
  /** Upstream reason for hitting the top list (涨幅/振幅/换手率 etc). */
  reason?: string | null
  /** Buyer seat name (机构 / 营业部 / 沪股通). NULL when unset. */
  net_buy_actor?: string | null
  /** Seller seat name, when distinct from buyer. */
  net_sell_actor?: string | null
  created_at: string
  updated_at: string
}

export interface TopListByDateResp {
  trade_date: string
  /** G25.2: fallback=1 时，实际数据日期可能早于请求日期（周末→周五） */
  requested_date?: string
  fallback?: boolean
  count: number
  items: TopListRow[]
}

/** G25.2: 周汇总视图的一行（每股聚合） */
export interface TopListWeeklyItem {
  TSCode: string
  Name: { String?: string; Valid?: boolean } | null
  BoardDays: number
  TotalBuy: string | null
  TotalSell: string | null
  TotalNet: string | null
  TotalAmount: string | null
  LastClose: string | null
  LastPctChange: string | null
  LastTradeDate: string
  Reasons: string[]
}

export interface TopListWeeklyResp {
  week_start: string
  week_end: string
  trade_days: number
  stock_count: number
  total_net: string | null
  items: TopListWeeklyItem[]
}

export interface TopListByCodeResp {
  ts_code: string
  days: number
  count: number
  items: TopListRow[]
}

/**
 * Coerce a decimal-string-or-null from the wire to a JS number.
 * Returns null for missing / unparseable values so the UI can
 * render a fallback ("—") without throwing.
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
 * Fetch the full top_list snapshot for a date. 404 → returns
 * null (lets callers render an empty state without throwing).
 *
 * G25.2: fallback=true 时后端会往回找最近有数据的交易日（≤10 天，
 * 周末/节假日 → 周五），响应 trade_date 为实际数据日期。
 *
 * @param date YYYY-MM-DD. Empty / null → null without a request.
 */
export async function fetchTopListByDate(date: string, fallback = false): Promise<TopListByDateResp | null> {
  if (!date) return null
  try {
    const resp = await http.get<TopListByDateResp>('/v1/top-list', {
      params: fallback ? { date, fallback: 1 } : { date },
    })
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}

/**
 * G25.2: 周汇总 — aggregate the calendar week (Mon..Sun) containing
 * `week` per stock. week empty → server defaults to today.
 * 404 → null.
 */
export async function fetchTopListWeekly(week?: string): Promise<TopListWeeklyResp | null> {
  try {
    const resp = await http.get<TopListWeeklyResp>('/v1/top-list/weekly', {
      params: week ? { week } : {},
    })
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}

export interface TopListByCodeOptions {
  days?: number
}

/**
 * Fetch the most recent N daily snapshots for a ts_code, oldest
 * first. Used by the per-stock history strip in
 * StockDetailView. 404 → null.
 *
 * @param tsCode Stock code, e.g. "600519.SH". Empty → null.
 * @param opts.days Lookback window, default 30, clamped to [1, 365]
 *   by the backend.
 */
export async function fetchTopListByCode(
  tsCode: string,
  opts: TopListByCodeOptions = {},
): Promise<TopListByCodeResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.days != null) params.days = opts.days
  try {
    const resp = await http.get<TopListByCodeResp>(
      `/v1/top-list/code/${encodeURIComponent(tsCode)}`,
      { params },
    )
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}
