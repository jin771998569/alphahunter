// 基本面 / 行业 API client
import { get } from './http'

export interface FinancialSnapshot {
  ts_code: string
  report_date: string | null
  income: Record<string, number | null>
  balance: Record<string, number | null>
  cashflow: Record<string, number | null>
  indicator: Record<string, number | null>
}

export interface FinancialHistoryItem {
  report_date: string
  announce_date: string | null
  total_revenue: number | null
  revenue: number | null
  op_profit: number | null
  net_profit: number | null
  np_parent: number | null
  np_parent_yoy: number | null
  eps: number | null
}

export async function fetchFinancial(tsCode: string): Promise<FinancialSnapshot> {
  return get<FinancialSnapshot>(`/v1/stocks/${encodeURIComponent(tsCode)}/financial`)
}

export async function fetchFinancialHistory(
  tsCode: string,
  limit = 20
): Promise<{ ts_code: string; items: FinancialHistoryItem[] }> {
  return get(`/v1/stocks/${encodeURIComponent(tsCode)}/financial/history`, {
    params: { limit },
  })
}

export interface IndustryStock {
  ts_code: string
  name: string
  market: string
  industry: string | null
}

export async function fetchIndustryStocks(
  industry: string,
  limit = 50
): Promise<{ industry: string; items: IndustryStock[] }> {
  return get('/v1/industry/' + encodeURIComponent(industry) + '/stocks', {
    params: { limit },
  })
}
