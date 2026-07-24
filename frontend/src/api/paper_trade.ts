// Paper-trade analytics (Phase G20.3b) — api client.
//
// Mirrors the G17.5 / G18.5 / G19.2 / G21.3 shape: 404 → null
// for "no data" endpoints (win-rate), 200 always for the
// summary (EnsurePaperPortfolio auto-seeds an empty one),
// throw on non-404. The wire format from the Go service is
// straight GORM (decimal-string for monetary values, integer
// for counts, RFC3339-ish for timestamps).
//
// Three endpoints back this client (see server/api/v1/paper_trade.go):
//   GET /v1/paper-trade/summary
//   GET /v1/paper-trade/win-rate?days=N&min_confidence=X       (404 if no auto-trades)
//   GET /v1/paper-trade/equity-curve?days=N&min_confidence=X   (200 + empty points OK)
//
// G20.3 ext: min_confidence (0..1) filters auto-trade
// signals by ai_pick.confidence. 0 = no filter (default),
// 1 = only confidence=1 signals. Manual trades are always
// included in the equity curve.

import { http } from './http'

/**
 * Coerce a decimal-string-or-null from the wire to a JS
 * number. Returns null for missing / unparseable values.
 * Mirrors the G17.5 toNum helper (duplicated per-file to
 * avoid creating a shared util module just for one fn).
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

export interface PaperTradeSummary {
  portfolio_id: number
  portfolio_name: string
  initial_cash: string
  position_count: number
  total_cost_basis: string
  total_market_value: string
  total_unrealized_pl: string
  pl_pct: string
  transaction_count: number
  auto_trade_count: number
  manual_trade_count: number
  last_trade_date?: string
}

export interface ActionStats {
  total: number
  wins: number
  losses: number
  avg_pnl_pct: string
}

export interface WinRateReport {
  days: number
  total_signals: number
  wins: number
  losses: number
  holds: number
  win_rate: string
  avg_pnl_pct: string
  by_action: Record<string, ActionStats>
}

export interface EquityPoint {
  date: string
  total_value: string
  bench_value: string
}

export interface EquityCurveResp {
  days: number
  count: number
  points: EquityPoint[]
}

/**
 * Fetch the current paper portfolio snapshot. Always 200
 * — the server auto-seeds an empty paper portfolio on first
 * call, so the "no portfolio yet" case is just an empty
 * summary.
 */
export async function fetchPaperTradeSummary(): Promise<PaperTradeSummary | null> {
  try {
    const resp = await http.get<PaperTradeSummary>('/v1/paper-trade/summary')
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    // 404 only happens if the global service is nil
    // (db unavailable at boot); map to null so the
    // UI can render a graceful "service unavailable".
    if (status === 404 || status === 503) return null
    throw e
  }
}

/**
 * Fetch the win-rate report for the given window. days
 * defaults to 5 (one trading week), clamped server-side
 * to [1, 60]. minConfidence (G20.3 ext) defaults to 0
 * (no filter), clamped server-side to [0, 1].
 * 404 → null (no auto-trades yet in window; the dashboard
 * renders an empty state).
 */
export async function fetchPaperTradeWinRate(
  days?: number,
  minConfidence?: number,
): Promise<WinRateReport | null> {
  const params: Record<string, number> = {}
  if (days != null) params.days = days
  if (minConfidence != null && minConfidence > 0) params.min_confidence = minConfidence
  try {
    const resp = await http.get<WinRateReport>('/v1/paper-trade/win-rate', { params })
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404 || status === 503) return null
    throw e
  }
}

/**
 * Fetch the equity curve (paper portfolio value + 沪深 300
 * benchmark) for the last N days. days defaults to 30,
 * clamped server-side to [1, 180]. minConfidence (G20.3
 * ext) defaults to 0 (no filter), clamped server-side to
 * [0, 1]. Manual trades are always included.
 * Returns empty points on 200 (no history) or null on 404
 * (service unavailable).
 */
export async function fetchPaperTradeEquityCurve(
  days?: number,
  minConfidence?: number,
): Promise<EquityCurveResp | null> {
  const params: Record<string, number> = {}
  if (days != null) params.days = days
  if (minConfidence != null && minConfidence > 0) params.min_confidence = minConfidence
  try {
    const resp = await http.get<EquityCurveResp>('/v1/paper-trade/equity-curve', { params })
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404 || status === 503) return null
    throw e
  }
}
