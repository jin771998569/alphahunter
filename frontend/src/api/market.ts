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

/**
 * G24.4：后端 decimal 字段全部序列化成 JSON 字符串（"1257.12"），
 * 但 Quote/KLinePoint 的类型契约是 number。视图层拿到字符串后一调
 * .toFixed 就抛 TypeError，Vue 渲染中断——行情看板首屏之后永久
 * 冻结在"等待同步 / —"。在 wire → domain 边界统一强转。
 */
function toNum(v: unknown): number | null {
  if (v == null || v === '') return null
  const n = typeof v === 'number' ? v : Number(v)
  return Number.isFinite(n) ? n : null
}

function coerceQuote(q: Quote): Quote {
  const price = toNum(q.price)
  const preClose = toNum(q.pre_close)
  return {
    ...q,
    price,
    open: toNum(q.open),
    high: toNum(q.high),
    low: toNum(q.low),
    pre_close: preClose,
    vol: toNum(q.vol),
    amount: toNum(q.amount),
    bid1: toNum(q.bid1),
    ask1: toNum(q.ask1),
    bid1_vol: toNum(q.bid1_vol),
    ask1_vol: toNum(q.ask1_vol),
    snapshot_time: q.snapshot_time ?? null,
    source: q.source ?? '',
    // wire 里没有 change_pct：用 price/pre_close 现算，涨跌列不再恒 —
    change_pct:
      q.change_pct != null
        ? toNum(q.change_pct)
        : price != null && preClose != null && preClose !== 0
          ? ((price - preClose) / preClose) * 100
          : null,
  }
}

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
    quotes: raw.items.map(coerceQuote),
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
  /** 模糊匹配 ts_code / symbol / name，供远端搜索框用 */
  keyword?: string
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
  // G24.4: kline 数值字段同样是字符串 wire 格式，统一在此强转
  const points = raw.items.map((p) => ({
    ...p,
    open: toNum(p.open),
    high: toNum(p.high),
    low: toNum(p.low),
    close: toNum(p.close),
    pre_close: toNum(p.pre_close),
    change_pct: toNum(p.change_pct),
    vol: toNum(p.vol),
    amount: toNum(p.amount),
    turnover_rate: toNum(p.turnover_rate),
  }))
  return {
    ts_code: raw.ts_code,
    freq: raw.period,
    adj,
    points: limit == null ? points : points.slice(-limit),
  }
}
