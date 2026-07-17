// Position API client (Phase G7.4).
//
// 嵌套在 portfolio 下：/v1/portfolios/:id/positions 和 summary。

import { del, get, post } from './http'

export interface PositionView {
  id: number
  portfolio_id: number
  ts_code: string
  shares: number
  avg_cost: string
  open_date?: string | null
  current_price: string
  cost_basis: string
  market_value: string
  unrealized_pl: string
  pl_pct: string
}

export interface AddPositionRequest {
  ts_code: string
  shares: number
  avg_cost: string
  open_date?: string
}

export interface PortfolioSummary {
  portfolio_id: number
  position_count: number
  total_cost_basis: string
  total_market_value: string
  total_unrealized_pl: string
  pl_pct: string
  positions: PositionView[]
}

export async function listPositions(portfolioId: number): Promise<PositionView[]> {
  return get<PositionView[]>(`/v1/portfolios/${portfolioId}/positions`)
}

export async function addPosition(
  portfolioId: number,
  req: AddPositionRequest
): Promise<{ id: number }> {
  return post<{ id: number }>(`/v1/portfolios/${portfolioId}/positions`, req)
}

export async function removePosition(portfolioId: number, posId: number): Promise<void> {
  await del(`/v1/portfolios/${portfolioId}/positions/${posId}`)
}

export async function getPortfolioSummary(portfolioId: number): Promise<PortfolioSummary> {
  return get<PortfolioSummary>(`/v1/portfolios/${portfolioId}/summary`)
}
