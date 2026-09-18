// News / 公告流 (Phase G21.3) — api client.
//
// Mirrors the G17.5 / G18.5 / G19.2 shape: 404 → null,
// non-404 → throw. The wire format from the Go service is
// straight GORM (string for sentiment / category, RFC3339-ish
// for timestamps).
//
// Three endpoints back this client (see server/api/v1/news.go):
//   GET /v1/news?date=YYYY-MM-DD          → all news for a date
//   GET /v1/news/code/:tsCode?days=N      → history for one code
//   GET /v1/news/code/:tsCode/latest?limit=N → most recent N
//
// All three return 404 on empty, so the UI can render an
// "no data" empty state cleanly.

import { http } from './http'

export interface NewsRow {
  id: number
  ts_code: string
  title: string
  summary: string
  url: string
  source: string
  sentiment: 'positive' | 'negative' | 'neutral' | string
  category: string
  pub_time: string
  created_at: string
  updated_at: string
}

export interface NewsByDateResp {
  date: string
  /** G24.9: 窗口天数（date 为窗口末日，含当天），后端 clamp [1,30] */
  days: number
  count: number
  items: NewsRow[]
}

export interface NewsByCodeResp {
  ts_code: string
  days: number
  count: number
  items: NewsRow[]
}

export interface NewsLatestByCodeResp {
  ts_code: string
  limit: number
  count: number
  items: NewsRow[]
}

/**
 * Fetch news / 公告 in the `days`-day window ENDING on `date`
 * (inclusive). date defaults to today (server's UTC date); days
 * defaults to 1（仅当天），clamped server-side to [1, 30].
 * 404 → null.
 */
export async function fetchNewsByDate(date?: string, days?: number): Promise<NewsByDateResp | null> {
  const params: Record<string, string> = {}
  if (date) params.date = date
  if (days != null) params.days = String(days)
  try {
    const resp = await http.get<NewsByDateResp>('/v1/news', { params })
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}

/**
 * Fetch news / 公告 history for tsCode in the last N days.
 * days defaults to 7, clamped server-side to [1, 365].
 * 404 → null.
 */
export async function fetchNewsByCode(
  tsCode: string,
  opts: { days?: number } = {},
): Promise<NewsByCodeResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.days != null) params.days = opts.days
  try {
    const resp = await http.get<NewsByCodeResp>(
      `/v1/news/code/${encodeURIComponent(tsCode)}`,
      { params },
    )
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}

/**
 * Fetch the most recent N news items for tsCode. limit
 * defaults to 10, clamped server-side to [1, 50]. Used
 * by the G21.3 StockDetail news tab / panel.
 * 404 → null.
 */
export async function fetchNewsLatestByCode(
  tsCode: string,
  opts: { limit?: number } = {},
): Promise<NewsLatestByCodeResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.limit != null) params.limit = opts.limit
  try {
    const resp = await http.get<NewsLatestByCodeResp>(
      `/v1/news/code/${encodeURIComponent(tsCode)}/latest`,
      { params },
    )
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}
