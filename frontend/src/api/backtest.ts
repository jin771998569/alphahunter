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
//
// As of G13.1, async runs expose additional lifecycle fields
// (status / started_at / finished_at / error_message). Synchronous
// runs leave them unset since the row is fully populated on
// creation.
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
  status?: string         // 'pending' | 'running' | 'success' | 'failed' (G13.1)
  started_at?: string     // G13.1
  finished_at?: string    // G13.1
  error_message?: string  // G13.1, populated when status='failed'
  created_at: string
}

// RunBacktestRequest is the body of POST /backtest/run AND
// POST /backtest/async-run — both endpoints accept the same
// payload shape.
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

// AsyncRunResponse is what POST /backtest/async-run returns:
// the row id and initial status. Caller polls GET
// /backtest/runs/:id until status leaves 'pending'.
export interface AsyncRunResponse {
  id: number
  status: string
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

/** POST /api/v1/backtest/async-run (Phase G13.1).
 *  Returns 202 Accepted with { id, status: 'pending' }; callers
 *  poll /backtest/runs/:id until status is 'success' or 'failed'. */
export function runBacktestAsync(req: RunBacktestRequest): Promise<AsyncRunResponse> {
  return post<AsyncRunResponse>('/v1/backtest/async-run', req)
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

// -----------------------------------------------------------------------------
// Async lifecycle helpers (Phase G13.1)
// -----------------------------------------------------------------------------

/** Status values for async backtest runs (mirrors model.BTStatus*).
 *  Synchronous runs don't expose status — they're always terminal. */
export type BacktestStatus = 'pending' | 'running' | 'success' | 'failed'

/** Whether a status is terminal (worker has finished). */
export function isTerminalStatus(s: string | undefined | null): boolean {
  return s === 'success' || s === 'failed'
}

/** Whether a status means "still in-flight" — caller should keep polling. */
export function isInFlightStatus(s: string | undefined | null): boolean {
  return s === 'pending' || s === 'running'
}

/** Element Plus el-tag color for a given backtest status.
 *  - pending/running → warning (yellow, attention)
 *  - success         → success (green)
 *  - failed          → danger  (red)
 *  - undefined/sync  → info    (grey; sync runs don't expose status)
 */
export function statusTagType(s: string | undefined | null): 'warning' | 'success' | 'danger' | 'info' {
  switch (s) {
    case 'pending':
    case 'running':
      return 'warning'
    case 'success':
      return 'success'
    case 'failed':
      return 'danger'
    default:
      return 'info'
  }
}

/** Human-readable Chinese label for a status value. */
export function statusLabel(s: string | undefined | null): string {
  switch (s) {
    case 'pending': return '排队中'
    case 'running': return '执行中'
    case 'success': return '已完成'
    case 'failed':  return '失败'
    default:        return '同步完成'
  }
}

/** Compute the poll interval (ms) for the next status check.
 *  Simple linear backoff: start at `base` ms, grow by `step` ms each
 *  tick, capped at `max` ms. `tick` is the number of polls already
 *  performed (0 for the first call).
 *
 *  Default profile: 1500ms → 2000ms → 2500ms → cap 5000ms. Tweak
 *  via the named params when a strategy runs longer than expected.
 */
export function nextPollDelayMs(
  tick: number,
  base = 1500,
  step = 500,
  max = 5000,
): number {
  const d = base + tick * step
  return d > max ? max : d
}

// -----------------------------------------------------------------------------
// Job progress events (Phase G22.7)
// -----------------------------------------------------------------------------

/** JobProgressEvent is the wire shape the G22.7 /ws/job endpoint
 *  emits inside ServerMessage.data. Field-for-field mirror of the
 *  Go-side alphahunter/core/wshub.JobProgressPayload; the
 *  composables/useJobProgress.ts uses this as the buffer element
 *  type.
 *
 *  - job_id:    numeric id of the job (BacktestRun.ID today; future
 *               cron-driven jobs reuse the same wire).
 *  - kind:      stable discriminator ("backtest" today; future:
 *               "ai_pick_generate", "extra_signals_sync", ...).
 *  - status:    one of "pending" | "running" | "success" | "failed"
 *               (mirrors model.BTStatus*).
 *  - progress:  0.0 → 1.0 lifecycle indicator. Coarse today
 *               (0.0 at running, 1.0 at terminal); future
 *               checkpoints can add granularity.
 *  - message:   optional human-readable note (server-provided;
 *               e.g. error message on failed).
 *  - ts:        ISO 8601 timestamp the server set at emit time.
 */
export interface JobProgressEvent {
  job_id: number
  kind: string
  status: 'pending' | 'running' | 'success' | 'failed' | string
  progress: number
  message: string
  ts: string
}

/** Whether a progress event marks a terminal state. Mirrors
 *  isTerminalStatus but for the WS-side payload. */
export function isProgressTerminal(ev: JobProgressEvent | null | undefined): boolean {
  return !!ev && (ev.status === 'success' || ev.status === 'failed')
}

/** Clamp progress to [0, 1] for safe rendering on an el-progress
 *  bar. The server should never emit out-of-range values but
 *  defensive clamping protects against a buggy publisher. */
export function clampProgress(p: number): number {
  if (Number.isNaN(p) || !Number.isFinite(p)) return 0
  if (p < 0) return 0
  if (p > 1) return 1
  return p
}

/** Element Plus el-progress `status` value for a given progress
 *  event. Mirrors the el-tag color from statusTagType so the bar
 *  turns green/red at the same time the pill does. */
export function progressBarStatus(
  ev: JobProgressEvent | null | undefined,
): 'success' | 'exception' | 'warning' {
  if (!ev) return 'warning'
  if (ev.status === 'success') return 'success'
  if (ev.status === 'failed') return 'exception'
  return 'warning'
}