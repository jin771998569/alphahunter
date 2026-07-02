import { get, post } from './http'

// DecisionDashboard mirrors model.DecisionDashboard from the backend.
// Keep this in sync — if the backend adds fields, add them here.
export interface DecisionDashboard {
  score: number
  action: string
  trend: string
  confidence: number
  summary?: string
  key_points?: string[]
  risks?: Array<{ title: string; detail?: string; severity: number }>
  catalysts?: Array<{ title: string; detail?: string; magnitude: number }>
  action_checklist?: Array<{ kind: string; detail: string; priority: number }>
  reasoning?: string
}

// AnalysisReport mirrors model.AnalysisReport. The JSON column
// (dashboard) is delivered as a string here; the detail view parses it.
export interface AnalysisReport {
  id: number
  ts_code: string
  as_of: string
  provider?: string
  model?: string
  status: 'pending' | 'running' | 'success' | 'failed'
  score: number
  action?: string
  trend?: string
  confidence?: string | null
  dashboard?: string
  raw_prompt?: string
  raw_response?: string
  prompt_tokens?: number
  output_tokens?: number
  latency_ms?: number
  err_message?: string
  created_at: string
  updated_at: string
}

export interface CreateAnalysisRequest {
  ts_code: string
  as_of?: string
  provider?: string
  lookback_days?: number
  news_limit?: number
}

export interface ListResponse {
  items: AnalysisReport[]
  total: number
  limit: number
  offset: number
}

/** GET /api/v1/analyses — list recent reports. */
export function listAnalyses(params: {
  ts_code?: string
  status?: string
  limit?: number
  offset?: number
} = {}): Promise<ListResponse> {
  const q: Record<string, string | number> = {}
  if (params.ts_code) q.ts_code = params.ts_code
  if (params.status) q.status = params.status
  if (params.limit != null) q.limit = params.limit
  if (params.offset != null) q.offset = params.offset
  return get<ListResponse>('/v1/analyses', { params: q })
}

/** GET /api/v1/analyses/:id — fetch one report. */
export function getAnalysis(id: number): Promise<AnalysisReport> {
  return get<AnalysisReport>(`/v1/analyses/${id}`)
}

/** POST /api/v1/analyses — kick off a sync analysis run. */
export function createAnalysis(req: CreateAnalysisRequest): Promise<AnalysisReport> {
  return post<AnalysisReport>('/v1/analyses', req)
}

/** Parse the dashboard JSON column safely. Returns null on bad JSON. */
export function parseDashboard(raw: string | undefined): DecisionDashboard | null {
  if (!raw) return null
  try {
    return JSON.parse(raw) as DecisionDashboard
  } catch {
    return null
  }
}