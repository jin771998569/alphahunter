import { get, post } from './http'

// StrategyInfo mirrors service.StrategyInfo.
export interface StrategyInfo {
  id: string
  name: string
  category: string
}

// Metrics mirrors service.Metrics (subset; rest are JSON-parsed by caller).
export interface Metrics {
  total_return: number
  annual_return: number
  volatility: number
  sharpe: number
  max_drawdown: number
  win_rate: number
  num_trades: number
  num_buy_trades: number
  num_sell_trades: number
  avg_win: number
  avg_loss: number
  profit_factor: number
  final_equity: number
}

// EquityPoint mirrors service.EquityPoint.
export interface EquityPoint {
  date: string
  cash: number
  pos_qty: number
  price: number
  equity: number
}

// Trade mirrors model.BacktestTrade.
export interface Trade {
  id: number
  run_id: number
  trade_date: string
  side: 'buy' | 'sell'
  price?: number
  qty?: number
  notional?: number
  commission?: number
  cash_after?: number
  position_after?: number
  avg_cost_after?: number
  realized_pnl?: number
  note?: string
}

// BacktestRun mirrors model.BacktestRun. metrics and equity_curve
// are JSON strings — caller parses them with parseMetrics /
// parseEquity.
export interface BacktestRun {
  id: number
  ts_code: string
  strategy: string
  start_date: string
  end_date: string
  initial_cash?: number
  allow_fractional: boolean
  final_equity?: number
  metrics?: string
  equity_curve?: string
  created_at: string
}

// RunBacktestRequest is the body of POST /backtest/run.
export interface RunBacktestRequest {
  ts_code: string
  strategy: string
  start_date: string
  end_date: string
  initial_cash: number
  allow_fractional?: boolean
  commission_rate?: number
}

// RunBacktestResponse wraps the run + child trades.
export interface RunBacktestResponse {
  run: BacktestRun
  trades?: Trade[]
}

// ListRunsResponse is the standard paginated wrapper.
export interface ListRunsResponse {
  items: BacktestRun[]
  total: number
  limit: number
  offset: number
}

// GetRunResponse wraps one run + its trades.
export interface GetRunResponse {
  run: BacktestRun
  trades: Trade[]
}

/** GET /api/v1/backtest/strategies */
export function listBacktestStrategies(): Promise<{ items: StrategyInfo[] }> {
  return get<{ items: StrategyInfo[] }>('/v1/backtest/strategies')
}

/** POST /api/v1/backtest/run */
export function runBacktest(req: RunBacktestRequest): Promise<RunBacktestResponse> {
  return post<RunBacktestResponse>('/v1/backtest/run', req)
}

/** GET /api/v1/backtest/runs */
export function listBacktestRuns(params: {
  ts_code?: string
  strategy?: string
  limit?: number
  offset?: number
} = {}): Promise<ListRunsResponse> {
  const q: Record<string, string | number> = {}
  if (params.ts_code) q.ts_code = params.ts_code
  if (params.strategy) q.strategy = params.strategy
  if (params.limit != null) q.limit = params.limit
  if (params.offset != null) q.offset = params.offset
  return get<ListRunsResponse>('/v1/backtest/runs', { params: q })
}

/** GET /api/v1/backtest/runs/:id */
export function getBacktestRun(id: number): Promise<GetRunResponse> {
  return get<GetRunResponse>(`/v1/backtest/runs/${id}`)
}

/** Parse the JSON `metrics` column safely. */
export function parseMetrics(raw?: string): Metrics | null {
  if (!raw) return null
  try {
    return JSON.parse(raw) as Metrics
  } catch {
    return null
  }
}

/** Parse the JSON `equity_curve` column safely. */
export function parseEquityCurve(raw?: string): EquityPoint[] | null {
  if (!raw) return null
  try {
    const arr = JSON.parse(raw)
    return Array.isArray(arr) ? (arr as EquityPoint[]) : null
  } catch {
    return null
  }
}

/** Tag color for Element Plus el-tag, based on total return sign. */
export function returnTagType(returnPct: number): 'success' | 'danger' | 'info' {
  if (returnPct > 0) return 'success'
  if (returnPct < 0) return 'danger'
  return 'info'
}

/** Format a decimal as a percentage string with two decimals. */
export function formatPct(p: number): string {
  if (Number.isNaN(p) || !Number.isFinite(p)) return '-'
  return `${(p * 100).toFixed(2)}%`
}

/** Format a number as ¥ with thousands separators. */
export function formatMoney(n: number): string {
  if (Number.isNaN(n) || !Number.isFinite(n)) return '-'
  return `¥${n.toFixed(2).replace(/\B(?=(\d{3})+(?!\d))/g, ',')}`
}