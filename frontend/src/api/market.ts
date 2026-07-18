/** 行情 / 股票 / K 线 API client。 */

import { get } from './http'

/* ---------------- Health ---------------- */

export interface HealthResp {
  status: 'ok' | string
  version: string
  environment: string
}

export async function fetchHealth(): Promise<HealthResp> {
  return get<HealthResp>('/v1/health')
}

/* ---------------- 实时行情 ---------------- */

export interface Quote {
  ts_code: string
  price: number | null
  open: number | null
  high: number | null
  low: number | null
  pre_close: number | null
  change_pct?: number | null
  vol: number | null
  amount: number | null
  bid1: number | null
  ask1: number | null
  bid1_vol: number | null
  ask1_vol: number | null
  snapshot_time: string | null
  source: string
}

export interface QuoteListResp {
  codes: string[]
  quotes: Quote[]
}

interface QuoteWireResponse {
  items: Quote[]
  total: number
  skipped?: string[]
}

export async function fetchRealtime(codes: string[]): Promise<QuoteListResp> {
  const raw = await get<QuoteWireResponse>('/v1/stocks/quote', {
    params: { codes: codes.join(',') },
  })
  return {
    codes: raw.items.map((item) => item.ts_code),
    quotes: raw.items,
  }
}

/* ---------------- 指数 / 板块 ---------------- */

export interface IndexInfo {
  ts_code: string
  name: string
  market: string | null
  publisher: string | null
  category: string | null
  list_date: string | null
}

export interface IndexListResp {
  items: IndexInfo[]
}

export async function fetchIndices(market?: string): Promise<IndexListResp> {
  return get<IndexListResp>('/v1/indices', {
    params: market ? { market } : undefined,
  })
}

export interface IndustryInfo {
  code: string
  name: string
  level: number
  parent_code: string | null
}

export interface IndustryListResp {
  items: IndustryInfo[]
}

export async function fetchSectors(level?: number): Promise<IndustryListResp> {
  return get<IndustryListResp>('/v1/industries', {
    params: level != null ? { level } : undefined,
  })
}

/* ---------------- 股票 ---------------- */

export interface StockItem {
  ts_code: string
  symbol: string
  name: string
  industry: string | null
  industry_code: string | null
  market: string
  list_date: string | null
  is_active: number
}

export interface StockListResp {
  total: number
  limit: number
  offset: number
  items: StockItem[]
}

export async function fetchStocks(params?: {
  market?: string
  is_active?: number
  limit?: number
  offset?: number
}): Promise<StockListResp> {
  return get<StockListResp>('/v1/stocks', { params })
}

export interface StockDetail extends StockItem {
  extra: Record<string, unknown> | null
}

export async function fetchStockDetail(tsCode: string): Promise<StockDetail> {
  return get<StockDetail>(`/v1/stocks/${encodeURIComponent(tsCode)}`)
}

/* ---------------- K 线 ---------------- */

export interface KLinePoint {
  ts_code: string
  trade_date?: string
  trade_time?: string
  open: number | null
  high: number | null
  low: number | null
  close: number | null
  pre_close: number | null
  change_pct: number | null
  vol: number | null
  amount: number | null
  turnover_rate: number | null
}

export interface KLineListResp {
  ts_code: string
  freq: 'daily' | '30m'
  adj: string
  points: KLinePoint[]
}

export interface KLineParams {
  freq?: 'daily' | '30m'
  start?: string
  end?: string
  adj?: string
  limit?: number
}

interface KLineWireResponse {
  ts_code: string
  period: 'daily' | '30m'
  items: KLinePoint[]
}

export async function fetchKLine(
  tsCode: string,
  params: KLineParams,
): Promise<KLineListResp> {
  const {
    freq = 'daily',
    start,
    end,
    adj = 'qfq',
    limit,
  } = params
  const raw = await get<KLineWireResponse>(`/v1/stocks/${encodeURIComponent(tsCode)}/kline`, {
    params: {
      period: freq,
      ...(start ? { start } : {}),
      ...(end ? { end } : {}),
    },
  })
  return {
    ts_code: raw.ts_code,
    freq: raw.period,
    adj,
    points: limit == null ? raw.items : raw.items.slice(-limit),
  }
}
