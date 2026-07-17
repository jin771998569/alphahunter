// Portfolio snapshot API client (Phase G7.7).
//
// 嵌套在 portfolio 下：/v1/portfolios/:id/snapshots。
// daily 落库 + 拉历史（收益率曲线数据源）。

import { get, post } from './http'

export interface PortfolioSnapshot {
  id: number
  portfolio_id: number
  snapshot_date: string // YYYY-MM-DD
  position_count: number
  total_cost_basis: string
  total_market_value: string
  total_unrealized_pl: string
  pl_pct: string
  created_at: string
}

/** 拉 snapshot 历史（按 snapshot_date asc）；from / to 任意为 null 时该端开放。 */
export async function listSnapshots(
  portfolioId: number,
  from?: string | null,
  to?: string | null
): Promise<PortfolioSnapshot[]> {
  const params: Record<string, string> = {}
  if (from) params.from = from
  if (to) params.to = to
  return get<PortfolioSnapshot[]>(`/v1/portfolios/${portfolioId}/snapshots`, { params })
}

/** 手动落一条 snapshot（"调完仓立刻刷曲线"）。返回刚落的那条 row。 */
export async function takeSnapshot(portfolioId: number): Promise<PortfolioSnapshot> {
  return post<PortfolioSnapshot>(`/v1/portfolios/${portfolioId}/snapshots`, {})
}
