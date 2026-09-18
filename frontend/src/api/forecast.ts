// AI 预测 API client (Phase G13.x).
//
// The backend is the static / onnx runtime boundary wired in G13.3
// (server/forecast). Persistence (G13.4) made this client useful in
// the rank view — previously GET /v1/forecast/rank always returned an
// empty list because the prediction table stayed empty.
import { get } from './http'

// direction is the backend int16 (-1 down, 0 flat, +1 up). The UI
// always reads via directionLabel / directionTagType so values outside
// the canonical set are tolerated instead of forcing a runtime cast.
export type ForecastDirection = number

export interface ForecastPrediction {
  direction: ForecastDirection
  prob_up: number
  prob_down: number
  confidence: number
}

export interface ForecastResp {
  ts_code: string
  horizon: number
  model_name: string
  version: string
  // "static" | "onnx" — see Phase G13.3 wording in initialize/forecast_manager.go.
  runtime: string
  features: Record<string, number>
  prediction: ForecastPrediction
  feature_count: number
  predicted_at: string
}

export async function fetchForecast(
  tsCode: string,
  params?: { horizon?: number; model_name?: string; version?: string }
): Promise<ForecastResp> {
  return get<ForecastResp>(
    `/v1/forecast/${encodeURIComponent(tsCode)}`,
    { params }
  )
}

export interface ForecastRankItem {
  ts_code: string
  name: string
  direction: ForecastDirection
  prob_up: number
  prob_down: number
  confidence: number
}

export interface ForecastRankResp {
  horizon: number
  model_name: string
  version: string
  /** G24.4: static / onnx — 与单股预测接口对齐，用于提示兜底模型 */
  runtime?: string
  items: ForecastRankItem[]
}

export async function fetchForecastRank(params?: {
  horizon?: number
  limit?: number
  model_name?: string
  version?: string
}): Promise<ForecastRankResp> {
  return get<ForecastRankResp>('/v1/forecast/rank', { params })
}

// ---- presentation helpers ----

// directionLabel turns the signed int16 from the API into a Chinese
// label + direction marker. Tested independently so the page template
// stays a thin wrapper.
export function directionLabel(direction: number): string {
  if (direction === 1) return '看涨 ▲'
  if (direction === -1) return '看跌 ▼'
  return '震荡 ◆'
}

// directionTagType maps direction to el-tag's `type` slot. Uses the
// same danger/success/info vocabulary as the buy/sell/hold tags in
// AnalysesView so the page reads as one design system.
export function directionTagType(direction: number): 'danger' | 'success' | 'info' {
  if (direction === 1) return 'danger'
  if (direction === -1) return 'success'
  return 'info'
}
