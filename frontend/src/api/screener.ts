import { http } from '@/api/http'

export interface ScreenRun {
  id: number
  run_date: string
  profile: string
  universe_count: number
  filter_passed_count: number
  top_industries?: string[] | null
  status: string
  warnings?: string[] | null
  error?: string
}

export interface ScreenResult {
  id: number
  run_id: number
  run_date: string
  ts_code: string
  industry_code: string
  factor_scores?: Record<string, number> | null
  composite_score: number
  rank_in_run: number
  entered_ai: number
  ai_pick_id?: number | null
}

export interface IndustrySnapshot {
  id: number
  industry_code: string
  snapshot_date: string
  change_pct_1d?: number | null
  change_pct_5d?: number | null
  change_pct_20d?: number | null
  net_inflow?: number | null
  theme_heat?: number | null
  sentiment?: number | null
  prosperity?: number | null
  crowding?: number | null
  strength_score: number
  warnings?: string[] | null
  extra?: { industry_name?: string; member_count?: number } | null
}

export interface ScreenListResponse<T> {
  date?: string
  run_id?: number
  count: number
  items: T[]
}

export async function fetchScreenRuns(date?: string): Promise<ScreenListResponse<ScreenRun>> {
  const response = await http.get<ScreenListResponse<ScreenRun>>('/v1/screen/runs', {
    params: date ? { date } : {},
  })
  return response.data
}

export async function fetchScreenRun(id: number): Promise<ScreenRun> {
  const response = await http.get<ScreenRun>(`/v1/screen/runs/${id}`)
  return response.data
}

export async function fetchScreenIndustries(date?: string): Promise<ScreenListResponse<IndustrySnapshot>> {
  const response = await http.get<ScreenListResponse<IndustrySnapshot>>('/v1/screen/industries', {
    params: date ? { date } : {},
  })
  return response.data
}

export async function fetchScreenResults(runId: number): Promise<ScreenListResponse<ScreenResult>> {
  const response = await http.get<ScreenListResponse<ScreenResult>>('/v1/screen/results', {
    params: { run_id: runId },
  })
  return response.data
}
