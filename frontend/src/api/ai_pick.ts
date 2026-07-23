// AI 选股 (Phase G19.2) — api client.
//
// Mirrors the G17.5 / G18.5 / G19.1 shape: 404 → null,
// non-404 → throw. The wire format from the Go service is
// straight GORM (decimal-string for Confidence, integer
// for IDs, RFC3339-ish for timestamps) so the toNum /
// parseDate helpers match the G17.5 convention.

import { http } from './http'

export interface AIPickRow {
  id: number
  ts_code: string
  pick_date: string
  action: 'buy' | 'sell' | 'hold' | string
  confidence: string
  reason: string
  model_name: string
  provider_name: string
  prompt_tokens: number
  completion_tokens: number
  raw_response: string
  pick_time: string
  created_at: string
  updated_at: string
}

export interface AIPickByDateResp {
  date: string
  count: number
  items: AIPickRow[]
}

export interface AIPickByCodeResp {
  ts_code: string
  days: number
  count: number
  items: AIPickRow[]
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
 * Fetch every AI pick generated for a date. date defaults
 * to today (server-side). 404 → null.
 */
export async function fetchAIPickByDate(
  date?: string,
): Promise<AIPickByDateResp | null> {
  const params: Record<string, string> = {}
  if (date) params.date = date
  try {
    const resp = await http.get<AIPickByDateResp>('/v1/ai-pick', { params })
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}

/**
 * Fetch AI pick history for tsCode in the last N days.
 * days defaults to 30, clamped server-side to [1, 365].
 * 404 → null.
 */
export async function fetchAIPickByCode(
  tsCode: string,
  opts: { days?: number } = {},
): Promise<AIPickByCodeResp | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.days != null) params.days = opts.days
  try {
    const resp = await http.get<AIPickByCodeResp>(
      `/v1/ai-pick/code/${encodeURIComponent(tsCode)}`,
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
 * Fetch the most recent AI pick for tsCode. 404 → null.
 */
export async function fetchAIPickLatestByCode(
  tsCode: string,
): Promise<AIPickRow | null> {
  if (!tsCode) return null
  try {
    const resp = await http.get<AIPickRow>(
      `/v1/ai-pick/code/${encodeURIComponent(tsCode)}/latest`,
    )
    return resp.data
  } catch (e) {
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}

export interface GeneratePickRequest {
  ts_code: string
  as_of?: string
}

/**
 * Trigger an LLM pick generation for tsCode. as_of
 * defaults to today. Returns the new row. The dev
 * mock LLM echoes the prompt rather than returning
 * JSON, so action is 'unknown' on dev — real LLM
 * returns proper JSON and the action field
 * populates correctly.
 */
export async function postAIPickGenerate(req: GeneratePickRequest): Promise<AIPickRow> {
  const resp = await http.post<AIPickRow>('/v1/ai-pick/generate', req)
  return resp.data
}
