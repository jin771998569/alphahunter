// AI 预测 API client
import { get } from './http'

export interface ForecastResult {
  direction: 0 | 1
  prob_up: number
  prob_down: number
  confidence: number
}

export interface ForecastResp {
  ts_code: string
  horizon: number
  model_name: string
  version: string
  features: Record<string, number>
  prediction: ForecastResult
  feature_count: number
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
  direction: 0 | 1
  prob_up: number
  prob_down: number
  confidence: number
}

export async function fetchForecastRank(params?: {
  horizon?: number
  limit?: number
  model_name?: string
  version?: string
}): Promise<{
  horizon: number
  model_name: string
  version: string
  items: ForecastRankItem[]
}> {
  return get('/v1/forecast/rank', { params })
}
