// Portfolio API client (Phase G7.3).
//
// CRUD for virtual portfolios. Position APIs are added in G7.4.

import { del, get, patch, post } from './http'

export interface Portfolio {
  id: number
  user_id: number
  name: string
  // 字符串形式的 decimal — JSON 不支持原生 decimal；
  // backend 用 shopspring/decimal 的 String() 序列化。
  initial_cash: string
  created_at: string
}

export interface CreatePortfolioRequest {
  name: string
  // 字符串形式的 decimal，e.g. "100000" / "100000.00"
  initial_cash: string
}

export interface UpdatePortfolioRequest {
  name: string
  initial_cash: string
}

export async function listPortfolios(): Promise<Portfolio[]> {
  return get<Portfolio[]>('/v1/portfolios')
}

export async function getPortfolio(id: number): Promise<Portfolio> {
  return get<Portfolio>(`/v1/portfolios/${id}`)
}

export async function createPortfolio(req: CreatePortfolioRequest): Promise<{ id: number }> {
  return post<{ id: number }>('/v1/portfolios', req)
}

export async function updatePortfolio(
  id: number,
  req: UpdatePortfolioRequest
): Promise<void> {
  await patch(`/v1/portfolios/${id}`, req)
}

export async function deletePortfolio(id: number): Promise<void> {
  await del(`/v1/portfolios/${id}`)
}
