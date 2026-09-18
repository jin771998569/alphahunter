import { get, post } from './http'

// SignalSummary mirrors service.SignalSummary on the backend.
// One entry covers both indicator signals and chart patterns —
// `source` distinguishes them, `direction` is the
// denormalized bullish / bearish / neutral tag.
export interface SignalSummary {
  index: number
  type: string
  source: 'indicator' | 'pattern'
  direction: 'bullish' | 'bearish' | 'neutral'
  strength: number
  note?: string
}

// OhlcBar is one bar of OHLCV in the trailing indicator window.
export interface OhlcBar {
  date: string
  open: number
  high: number
  low: number
  close: number
  vol: number
}

// IndicatorTail mirrors service.IndicatorTail.
export interface IndicatorTail {
  bars?: OhlcBar[]
  ma5: number[]
  ma10: number[]
  ma20: number[]
  macd?: { dif: number[]; dea: number[]; hist: number[] }
  kdj?: { k: number[]; d: number[]; j: number[] }
  boll?: { mid: number[]; up: number[]; dn: number[] }
  rsi14: number[]
}

// TechAnalysisResult mirrors service.TechAnalysisResult.
// signals / patterns are omitempty on the wire — absent when empty,
// so every consumer must null-guard (G25.1).
export interface TechAnalysisResult {
  ts_code: string
  trade_date: string
  last_close?: number
  composite_score: number
  recommendation: 'buy' | 'hold' | 'sell'
  signals?: SignalSummary[]
  patterns?: SignalSummary[]
  indicator_tail?: IndicatorTail
}

/** GET /api/v1/analysis/:ts_code — single-stock full analysis. */
export function getTechAnalysis(tsCode: string, days = 60): Promise<TechAnalysisResult> {
  return get<TechAnalysisResult>(`/v1/analysis/${tsCode}`, { params: { days } })
}

/** POST /api/v1/analysis/batch — multi-stock batch (<=20). */
export interface BatchTechResponse {
  items: TechAnalysisResult[]
  errors?: Array<{ ts_code: string; error: string }>
  success: number
  failed: number
}
export function batchTechAnalysis(
  tsCodes: string[],
  days = 60,
): Promise<BatchTechResponse> {
  return post<BatchTechResponse>('/v1/analysis/batch', { ts_codes: tsCodes, days })
}

/** Human-readable label for a recommendation value. */
export function recommendationLabel(rec: string): string {
  switch (rec) {
    case 'buy':
      return '🟢 买入'
    case 'sell':
      return '🔴 卖出'
    case 'hold':
      return '🟡 持有'
    default:
      return rec || '-'
  }
}

/** Human-readable label for a signal type identifier. */
export function signalLabel(type: string): string {
  // Translate a handful of the most common indicator.* and pattern.*
  // identifiers into Chinese for the UI. Unknown identifiers fall
  // back to the raw string so we never silently mistranslate.
  const m: Record<string, string> = {
    ma_golden_cross: 'MA 金叉',
    ma_death_cross: 'MA 死叉',
    macd_top_divergence: 'MACD 顶背离',
    macd_bottom_divergence: 'MACD 底背离',
    boll_break_up: 'BOLL 突破上轨',
    boll_break_down: 'BOLL 跌破下轨',
    kdj_golden: 'KDJ 金叉',
    kdj_death: 'KDJ 死叉',
    kdj_overbought: 'KDJ 超买',
    kdj_oversold: 'KDJ 超卖',
    rsi_overbought: 'RSI 超买',
    rsi_oversold: 'RSI 超卖',
    head_shoulders_top: '头肩顶',
    head_shoulders_bottom: '头肩底',
    double_top: '双顶',
    double_bottom: '双底',
    triangle_ascending: '上升三角形',
    triangle_descending: '下降三角形',
    triangle_symmetric: '收敛三角形',
    ascending_channel: '上升通道',
    descending_channel: '下降通道',
  }
  return m[type] || type
}

/** Tag color for Element Plus el-tag. */
export function directionTagType(dir: string): 'success' | 'danger' | 'info' {
  switch (dir) {
    case 'bullish':
      return 'success'
    case 'bearish':
      return 'danger'
    default:
      return 'info'
  }
}

/** Human-readable label for a signal direction value. */
export function directionLabel(dir: string): string {
  switch (dir) {
    case 'bullish':
      return '看多'
    case 'bearish':
      return '看空'
    default:
      return '中性'
  }
}