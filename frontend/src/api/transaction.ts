// Transaction API client (Phase G7.6).
//
// 嵌套在 portfolio 下：/v1/portfolios/:id/transactions。
// buy / sell 录一笔 + 拉历史（含每笔 sell 的 realized P&L）。

import { get, post } from './http'

export interface RecordTransactionRequest {
  ts_code: string
  action: 'buy' | 'sell'
  shares: number
  price: string
  fee?: string
  trans_date?: string
  note?: string
}

export interface RecordTransactionResult {
  id: number
  new_shares: number
  new_avg_cost: string
  realized_pl: string
  transaction_id: number
}

export interface TransactionView {
  id: number
  portfolio_id: number
  ts_code: string
  action: string
  shares: number
  price: string
  fee: string
  trans_date: string
  note?: string | null
  created_at: string
  realized_pl: string
  avg_cost_at_sell?: string
}

export async function recordTransaction(
  portfolioId: number,
  req: RecordTransactionRequest
): Promise<RecordTransactionResult> {
  return post<RecordTransactionResult>(
    `/v1/portfolios/${portfolioId}/transactions`,
    {
      ts_code: req.ts_code,
      action: req.action,
      shares: req.shares,
      price: req.price,
      fee: req.fee ?? '0',
      trans_date: req.trans_date,
      note: req.note,
    }
  )
}

export async function listTransactions(portfolioId: number): Promise<TransactionView[]> {
  return get<TransactionView[]>(`/v1/portfolios/${portfolioId}/transactions`)
}
