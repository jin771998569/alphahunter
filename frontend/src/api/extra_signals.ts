// G18.10 extra signals (orderbook imbalance + spread
// widening) + G18.10 cleanup book_lock — api client.
//
// Mirrors the G18.5 / G19.4 / G20.3b / G21.3 shape: 404
// → null, non-404 → throw. The wire format from the Go
// service is straight GORM (decimal-string for amounts,
// integer for IDs, RFC3339-ish for timestamps).
//
// Three endpoints back this client (see server/api/v1/extra_signals.go):
//   GET /v1/orderbook-imbalance/:tsCode?minutes=N  → 404 on empty
//   GET /v1/spread-signal/:tsCode?minutes=N         → 404 on empty
//   GET /v1/book-lock/:tsCode?minutes=N             → 404 on empty

import { http } from './http'

export interface ImbalanceRow {
  id: number
  ts_code: string
  signal_time: string
  bid_total: string
  ask_total: string
  imbalance_pct: string
  signal_type: 'imbalance_buy_extreme' | 'imbalance_sell_extreme' | string
  levels_used: number
  created_at: string
}

export interface SpreadSignalRow {
  id: number
  ts_code: string
  signal_time: string
  bid1: string
  ask1: string
  curr_spread_pct: string
  baseline_spread_pct: string
  ratio: string
  signal_type: 'spread_widening' | string
  window_minutes: number
  created_at: string
}

// G18.10 cleanup: book_lock rows record when the L1
// order book is in a non-tradeable state (bid >= ask).
// Companion to imbalance + spread. The lock_type
// well-known values are `crossed` (bid > ask) and
// `locked` (bid == ask); `unknown` reserved.
export interface BookLockRow {
  id: number
  ts_code: string
  signal_time: string
  bid1: string
  ask1: string
  lock_type: 'crossed' | 'locked' | 'unknown' | string
  created_at: string
}

export interface ImbalanceByCodeResp {
  ts_code: string
  minutes: number
  count: number
  items: ImbalanceRow[]
}

export interface SpreadSignalByCodeResp {
  ts_code: string
  minutes: number
  count: number
  items: SpreadSignalRow[]
}

export interface BookLockByCodeResp {
  ts_code: string
  minutes: number
  count: number
  items: BookLockRow[]
}

/**
 * Fetch the recent imbalance events for tsCode.
 * minutes defaults to 60 (1h), clamped server-side
 * to [1, 1440]. 404 → null (no signals in window;
 * the panel renders an empty state).
 */
export async function fetchImbalanceByCode(
  tsCode: string,
  opts: { minutes?: number } = {},
): Promise<ImbalanceByCodeResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.minutes != null) params.minutes = opts.minutes
  try {
    const resp = await http.get<ImbalanceByCodeResp>(
      `/v1/orderbook-imbalance/${encodeURIComponent(tsCode)}`,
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
 * Fetch the recent spread-widening events for tsCode.
 * Same shape and error semantics as fetchImbalanceByCode.
 */
export async function fetchSpreadSignalByCode(
  tsCode: string,
  opts: { minutes?: number } = {},
): Promise<SpreadSignalByCodeResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.minutes != null) params.minutes = opts.minutes
  try {
    const resp = await http.get<SpreadSignalByCodeResp>(
      `/v1/spread-signal/${encodeURIComponent(tsCode)}`,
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
 * Fetch the recent book-lock events (G18.10 cleanup) for
 * tsCode. Same shape and error semantics as the siblings.
 * Book-lock events are usually sparse (only fires on
 * crossed/locked L1), so 404 is the common state.
 */
export async function fetchBookLockByCode(
  tsCode: string,
  opts: { minutes?: number } = {},
): Promise<BookLockByCodeResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.minutes != null) params.minutes = opts.minutes
  try {
    const resp = await http.get<BookLockByCodeResp>(
      `/v1/book-lock/${encodeURIComponent(tsCode)}`,
      { params },
    )
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}
