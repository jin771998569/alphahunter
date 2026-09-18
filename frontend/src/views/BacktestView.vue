<script setup lang="ts">
import { ref, onMounted, nextTick, onBeforeUnmount, watch } from 'vue'
import { ElMessage } from 'element-plus'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, MarkPointComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import {
  listBacktestStrategies,
  runBacktest,
  runBacktestAsync,
  listBacktestRuns,
  getBacktestRun,
  parseMetrics,
  parseEquityCurve,
  formatPct,
  formatMoney,
  returnTagType,
  statusTagType,
  statusLabel,
  isInFlightStatus,
  isProgressTerminal,
  nextPollDelayMs,
  clampProgress,
  progressBarStatus,
  type StrategyInfo,
  type BacktestRun,
  type Metrics,
  type EquityPoint,
  type JobProgressEvent,
} from '@/api/backtest'
import { useJobProgress } from '@/composables/useJobProgress'

echarts.use([LineChart, GridComponent, TooltipComponent, MarkPointComponent, CanvasRenderer])

function defaultStart() {
  const d = new Date()
  d.setFullYear(d.getFullYear() - 1)
  return d.toISOString().slice(0, 10)
}
function defaultEnd() {
  return new Date().toISOString().slice(0, 10)
}

const form = ref({
  ts_code: '',
  strategy: 'ma_cross',
  start_date: defaultStart(),
  end_date: defaultEnd(),
  initial_cash: 100000,
  allow_fractional: true,
  commission_rate: 0.00025,
})

const mode = ref<'sync' | 'async'>('sync')

const strategies = ref<StrategyInfo[]>([])
const loading = ref(false)
const submitting = ref(false)

const recentRuns = ref<BacktestRun[]>([])
const selectedRun = ref<BacktestRun | null>(null)
const selectedMetrics = ref<Metrics | null>(null)
const selectedEquity = ref<EquityPoint[]>([])
const selectedTrades = ref<any[]>([])

const polling = ref(false)
let pollTick = 0
let pollTimeoutId: ReturnType<typeof setTimeout> | null = null

// G22.7.b: real-time progress via /ws/job. The composable opens
// the socket on mount and auto-reconnects on disconnect with
// backoff. `events` is the rolling buffer (most recent 50);
// `latestFor(jobId)` returns the latest event for a given job.
// `connected` reflects socket state. We always keep the WS
// alive so a user can submit multiple backtests in one session
// without re-handshaking.
const jobWS = useJobProgress({
  url: () => {
    const proto = window.location.protocol === 'https:' ? 'wss' : 'ws'
    return `${proto}://${window.location.host}/ws/job`
  },
})

// liveProgress tracks the latest progress (0-1) for the run
// currently being watched. Reset to 0 on each new submission.
// The bar derives from this; if WS never sends an event for
// the current run, the bar shows an indeterminate state.
const liveProgress = ref(0)
// liveMessage is the human-readable note the server attached
// to the most recent event (e.g. "kline fetched" or the error
// text on failure). Empty string when nothing has arrived yet.
const liveMessage = ref('')
// watchedJobId is the run id whose events we react to. We
// watch the buffer for events matching this id; the watcher
// updates liveProgress / liveMessage and finalizes on terminal.
let watchedJobId: number | null = null

function cancelPoll() {
  if (pollTimeoutId != null) {
    clearTimeout(pollTimeoutId)
    pollTimeoutId = null
  }
  polling.value = false
  pollTick = 0
}

async function startPoll(jobId: number) {
  cancelPoll()
  polling.value = true
  pollTick = 0
  const tick = async () => {
    try {
      const resp = await getBacktestRun(jobId)
      selectedRun.value = resp.run
      selectedTrades.value = resp.trades || []
      if (isInFlightStatus(resp.run.status)) {
        const delay = nextPollDelayMs(pollTick)
        pollTick += 1
        pollTimeoutId = setTimeout(tick, delay)
        return
      }
      // Terminal: defer to the shared finalizer. The WS path
      // may have already finalized this run — finalizeRun is
      // idempotent (re-renders the chart with the same data),
      // so calling it twice is harmless.
      await finalizeRun(resp.run, resp.trades || [])
      cancelPoll()
      await loadRecent()
    } catch {
      const delay = nextPollDelayMs(pollTick)
      pollTick += 1
      pollTimeoutId = setTimeout(tick, delay)
    }
  }
  pollTimeoutId = setTimeout(tick, 0)
}

// finalizeRun is the terminal-state handler shared by the poll
// and the WS paths. It loads the metrics + equity curve, renders
// the chart, shows the success / failure toast, and clears the
// in-flight UI bits. Idempotent — safe to call multiple times
// with the same row (the chart re-renders with the same data).
async function finalizeRun(run: BacktestRun, trades: any[]) {
  // Mark watchedJobId done so the WS watcher stops reacting.
  if (watchedJobId === run.id) watchedJobId = null
  selectedRun.value = run
  selectedTrades.value = trades
  if (run.status === 'success') {
    selectedMetrics.value = parseMetrics(run.metrics)
    selectedEquity.value = parseEquityCurve(run.equity_curve) || []
    await nextTick()
    const buyDates = trades
      .filter((t) => t.side === 'buy')
      .map((t) => t.trade_date)
    const sellDates = trades
      .filter((t) => t.side === 'sell')
      .map((t) => t.trade_date)
    renderEquityChart(selectedEquity.value, buyDates, sellDates)
    ElMessage.success(`异步回测完成：id=${run.id}`)
  } else if (run.status === 'failed') {
    selectedMetrics.value = null
    selectedEquity.value = []
    ElMessage.error(`异步回测失败：${run.error_message || '(no error message)'}`)
  }
  // Mark the bar full regardless of outcome — the UI should
  // not keep spinning after a terminal event.
  liveProgress.value = 1
  // The next tick is also when loadRecent() should refresh the
  // "recent runs" list. The callers do this themselves (poll
  // path includes it inline; the WS path also calls it).
}

// G22.7.b: react to WS events. The composable buffers every
// job_progress frame; we filter for the currently-watched run
// and update the live progress / message / status. On a
// terminal event we cancel the poll (it's redundant now) and
// fetch + render the final result via finalizeRun.
watch(
  () => jobWS.events.value,
  (evs) => {
    if (watchedJobId == null) return
    // Scan newest → oldest so the latest event wins.
    let latest: JobProgressEvent | null = null
    for (let i = evs.length - 1; i >= 0; i--) {
      if (evs[i].job_id === watchedJobId) {
        latest = evs[i]
        break
      }
    }
    if (!latest) return
    liveProgress.value = clampProgress(latest.progress)
    liveMessage.value = latest.message || ''
    // Mirror status into selectedRun so the existing pill
    // (statusTagType / statusLabel) updates without a DB fetch.
    // The terminal handler below does the real fetch.
    if (selectedRun.value && selectedRun.value.id === watchedJobId) {
      selectedRun.value = { ...selectedRun.value, status: latest.status }
    }
    if (isProgressTerminal(latest)) {
      // Cancel the poll — WS is authoritative now. The poll's
      // next tick would also see the terminal row, but it
      // would just re-call finalizeRun with the same data.
      cancelPoll()
      // Fetch the full row + trades for the chart. We
      // intentionally do this from the watcher (not from the
      // composable) so the composable stays wire-only.
      getBacktestRun(watchedJobId)
        .then((resp) => finalizeRun(resp.run, resp.trades || []))
        .then(() => loadRecent())
        .catch(() => {
          // Swallow — the poll fallback will retry shortly.
        })
    }
  },
  { deep: true },
)

const equityEl = ref<HTMLDivElement>()
let equityChart: echarts.ECharts | null = null

function getCssVar(name: string): string {
  if (typeof window === 'undefined') return ''
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
}

function renderEquityChart(equity: EquityPoint[], buyDates: string[], sellDates: string[]) {
  if (!equityEl.value) return
  if (!equityChart) {
    equityChart = echarts.init(equityEl.value, 'dark')
    window.addEventListener('resize', () => equityChart?.resize())
  }
  const dates = equity.map((e) => e.date)
  const values = equity.map((e) => e.equity)
  const upColor = getCssVar('--up') || '#f6465d'
  const downColor = getCssVar('--down') || '#2cbd7c'
  const brandColor = getCssVar('--brand') || '#5b8def'
  const areaColor = `${brandColor}33`
  equityChart.setOption({
    backgroundColor: 'transparent',
    title: { text: '净值曲线', left: 12, top: 8, textStyle: { fontSize: 13, color: getCssVar('--text-primary') } },
    tooltip: { trigger: 'axis' },
    grid: { left: 60, right: 24, top: 50, bottom: 40 },
    xAxis: {
      type: 'category',
      data: dates,
      axisLine: { lineStyle: { color: getCssVar('--border-primary') } },
      axisLabel: { color: getCssVar('--text-tertiary'), fontSize: 10 },
    },
    yAxis: {
      type: 'value',
      scale: true,
      splitLine: { lineStyle: { color: getCssVar('--border-secondary'), type: 'dashed' } },
      axisLabel: { color: getCssVar('--text-tertiary'), fontSize: 10, fontFamily: 'var(--font-mono)' },
    },
    series: [
      {
        name: '净值',
        type: 'line',
        data: values,
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1.5, color: brandColor },
        areaStyle: {
          color: {
            type: 'linear',
            x: 0,
            y: 0,
            x2: 0,
            y2: 1,
            colorStops: [
              { offset: 0, color: areaColor },
              { offset: 1, color: 'transparent' },
            ],
          },
        },
        markPoint: {
          data: [
            ...buyDates.map((d) => ({
              name: '买',
              coord: [d, 0],
              symbol: 'triangle',
              symbolSize: 9,
              itemStyle: { color: downColor }, // A 股：涨红跌绿，买入用 down 色（绿）
              label: { show: false },
            })),
            ...sellDates.map((d) => ({
              name: '卖',
              coord: [d, 0],
              symbol: 'triangle',
              symbolSize: 9,
              symbolRotate: 180,
              itemStyle: { color: upColor }, // 卖出用 up 色（红）
              label: { show: false },
            })),
          ],
        },
      },
    ],
  })
}

onBeforeUnmount(() => {
  cancelPoll()
  equityChart?.dispose()
})

const loadStrategies = async () => {
  try {
    const resp = await listBacktestStrategies()
    strategies.value = resp.items
  } catch (e) {
    console.error(e)
  }
}

const loadRecent = async () => {
  loading.value = true
  try {
    const resp = await listBacktestRuns({ limit: 20 })
    recentRuns.value = resp.items
  } catch (e) {
    console.error(e)
  } finally {
    loading.value = false
  }
}

const loadRunDetail = async (id: number) => {
  cancelPoll()
  // Hand the WS watcher's focus to the run the user clicked.
  // If the row is still in-flight, WS events will keep the
  // status chip / progress bar live; if it's already terminal,
  // the bar settles to 1.0 via the liveProgress sync below.
  watchedJobId = id
  // Re-subscribe on the off-chance the WS reconnect lost the
  // prior subscription. The composable dedupes via pendingSubs.
  jobWS.subscribe([id])
  try {
    const resp = await getBacktestRun(id)
    selectedRun.value = resp.run
    selectedMetrics.value = parseMetrics(resp.run.metrics)
    selectedEquity.value = parseEquityCurve(resp.run.equity_curve) || []
    selectedTrades.value = resp.trades
    // Sync the bar with the row's terminal state (if any).
    liveProgress.value = isInFlightStatus(resp.run.status) ? 0 : 1
    await nextTick()
    const buyDates = resp.trades
      .filter((t) => t.side === 'buy')
      .map((t) => t.trade_date)
    const sellDates = resp.trades
      .filter((t) => t.side === 'sell')
      .map((t) => t.trade_date)
    renderEquityChart(selectedEquity.value, buyDates, sellDates)
  } catch (e) {
    console.error(e)
    ElMessage.error(`加载失败：${(e as Error).message}`)
  }
}

onMounted(async () => {
  await loadStrategies()
  await loadRecent()
})

const submitRun = async () => {
  if (!form.value.ts_code.trim()) {
    ElMessage.warning('请输入股票代码（如 600519.SH）')
    return
  }
  cancelPoll()
  submitting.value = true
  const baseReq = {
    ts_code: form.value.ts_code.trim(),
    strategy: form.value.strategy,
    start_date: form.value.start_date,
    end_date: form.value.end_date,
    initial_cash: form.value.initial_cash,
    allow_fractional: form.value.allow_fractional,
    commission_rate: form.value.commission_rate,
  }
  try {
    if (mode.value === 'sync') {
      const resp = await runBacktest(baseReq)
      ElMessage.success(`回测完成：id=${resp.run.id}`)
      selectedRun.value = resp.run
      selectedMetrics.value = parseMetrics(resp.run.metrics)
      selectedEquity.value = parseEquityCurve(resp.run.equity_curve) || []
      selectedTrades.value = resp.trades || []
      await nextTick()
      const buyDates = (resp.trades || [])
        .filter((t) => t.side === 'buy')
        .map((t) => t.trade_date)
      const sellDates = (resp.trades || [])
        .filter((t) => t.side === 'sell')
        .map((t) => t.trade_date)
      renderEquityChart(selectedEquity.value, buyDates, sellDates)
      await loadRecent()
    } else {
      const resp = await runBacktestAsync(baseReq)
      // Reset WS-driven state for the new run. The poll
      // (startPoll below) and the WS subscribe run in parallel;
      // the first to see terminal wins and the other is
      // cancelled in finalizeRun.
      selectedRun.value = null
      selectedMetrics.value = null
      selectedEquity.value = []
      selectedTrades.value = []
      liveProgress.value = 0
      liveMessage.value = ''
      // Stop watching the previous run (if any) before
      // switching to the new one. We don't unsubscribe from
      // the server — the WS composable keeps the
      // subscription alive for the page lifetime so multiple
      // runs can coexist in the buffer.
      watchedJobId = resp.id
      jobWS.subscribe([resp.id])
      ElMessage.info(`异步回测已提交：id=${resp.id}，后台执行中…`)
      await startPoll(resp.id)
    }
  } catch (e) {
    ElMessage.error(`回测失败：${(e as Error).message}`)
    polling.value = false
  } finally {
    submitting.value = false
  }
}

const strategyLabel = (id: string) => {
  return strategies.value.find((s) => s.id === id)?.name || id
}

const selectedRunInFlight = (() => {
  return () => !!selectedRun.value && isInFlightStatus(selectedRun.value.status)
})()

const selectedRunFailed = (() => {
  return () => !!selectedRun.value && selectedRun.value.status === 'failed'
})()

const metricClass = (val: number, isPct = false): string => {
  if (isPct) {
    if (val > 0) return 'up'
    if (val < 0) return 'down'
    return 'flat'
  }
  if (val > 0) return 'up'
  if (val < 0) return 'down'
  return 'flat'
}

const metricsCards = (() => {
  return () => {
    if (!selectedMetrics.value) return []
    const m = selectedMetrics.value
    return [
      { label: '总收益', value: formatPct(m.total_return), kind: metricClass(m.total_return, true), hero: true },
      { label: '年化收益', value: formatPct(m.annual_return), kind: metricClass(m.annual_return, true) },
      { label: '夏普', value: m.sharpe.toFixed(2), kind: metricClass(m.sharpe) },
      { label: '最大回撤', value: formatPct(m.max_drawdown), kind: 'down' },
      { label: '胜率', value: formatPct(m.win_rate), kind: 'flat' },
      { label: '盈亏比', value: Number.isFinite(m.profit_factor) ? m.profit_factor.toFixed(2) : '∞', kind: 'flat' },
      { label: '交易次数', value: String(m.num_trades), kind: 'flat' },
      { label: '最终净值', value: formatMoney(m.final_equity), kind: metricClass(m.final_equity - m.num_trades * 0) },
    ]
  }
})()

const fmtTime = (ts?: string) => {
  if (!ts) return '—'
  return new Date(ts).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <div class="page page-shell">
    <!-- 顶 bar：标题 + 操作 -->
    <header class="topbar">
      <div>
        <div class="hero-eyebrow">PORTFOLIO DESK</div>
        <h1 class="page-title">
          回测
        </h1>
        <p class="muted">
          策略：ma_cross · kdj · ... · 同步 / 异步执行
        </p>
      </div>
    </header>

    <!-- 表单 -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          参数
        </h2>
      </div>
      <div class="form-body">
        <div class="form-row">
          <div class="form-cell">
            <label>股票代码</label>
            <el-input
              v-model="form.ts_code"
              placeholder="600519.SH"
            />
          </div>
          <div class="form-cell">
            <label>策略</label>
            <el-select
              v-model="form.strategy"
              style="width: 100%"
            >
              <el-option
                v-for="s in strategies"
                :key="s.id"
                :label="`${s.name} (${s.id})`"
                :value="s.id"
              />
            </el-select>
          </div>
          <div class="form-cell">
            <label>初始资金</label>
            <el-input-number
              v-model="form.initial_cash"
              :min="1000"
              :step="10000"
              style="width: 100%"
            />
          </div>
          <div class="form-cell">
            <label>运行模式</label>
            <el-radio-group v-model="mode">
              <el-radio-button value="sync">
                同步
              </el-radio-button>
              <el-radio-button value="async">
                异步
              </el-radio-button>
            </el-radio-group>
          </div>
        </div>
        <div class="form-row">
          <div class="form-cell">
            <label>起始日期</label>
            <el-input
              v-model="form.start_date"
              placeholder="YYYY-MM-DD"
            />
          </div>
          <div class="form-cell">
            <label>结束日期</label>
            <el-input
              v-model="form.end_date"
              placeholder="YYYY-MM-DD"
            />
          </div>
          <div class="form-cell">
            <label>佣金率</label>
            <el-input-number
              v-model="form.commission_rate"
              :min="0"
              :max="0.01"
              :step="0.0001"
              :precision="5"
              style="width: 100%"
            />
          </div>
          <div class="form-cell">
            <label>允许碎股</label>
            <el-switch v-model="form.allow_fractional" />
          </div>
        </div>
        <div class="form-actions">
          <el-button
            type="primary"
            :loading="submitting || polling"
            @click="submitRun"
          >
            {{ mode === 'sync' ? '运行回测' : '异步提交' }}
          </el-button>
          <span
            v-if="mode === 'async'"
            class="muted form-hint"
          >
            大数据量 / 多任务场景推荐；提交后立即返回，后台执行
          </span>
        </div>
      </div>
    </section>

    <!-- 当前结果 -->
    <template v-if="selectedRun">
      <section class="panel">
        <div class="panel-head">
          <h2 class="panel-title">
            结果 ·
            <span class="mono">{{ selectedRun.ts_code }}</span>
            · {{ strategyLabel(selectedRun.strategy) }}
            · {{ selectedRun.start_date }} → {{ selectedRun.end_date }}
          </h2>
          <div class="result-tags">
            <span
              class="status-pill"
              :class="statusTagType(selectedRun.status)"
            >
              <span
                v-if="isInFlightStatus(selectedRun.status)"
                class="pulse"
              />
              {{ statusLabel(selectedRun.status) }}
            </span>
            <span
              v-if="selectedMetrics"
              class="status-pill"
              :class="returnTagType(selectedMetrics.total_return)"
            >
              收益 {{ formatPct(selectedMetrics.total_return) }}
            </span>
          </div>
        </div>

        <div
          v-if="selectedRunInFlight()"
          class="in-flight"
        >
          <div class="in-flight-head">
            <span class="spin">⟳</span>
            <span>异步任务执行中（id={{ selectedRun.id }}）</span>
            <span
              v-if="jobWS.connected.value"
              class="muted ws-tag"
              title="实时进度由 /ws/job 提供"
            >WS 已连接</span>
            <span
              v-else
              class="muted ws-tag"
              title="WS 未连接，使用 HTTP 轮询兜底"
            >WS 离线（轮询中）</span>
          </div>
          <el-progress
            :percentage="Math.round(liveProgress * 100)"
            :status="progressBarStatus(jobWS.latestFor(selectedRun.id))"
            :stroke-width="10"
            class="in-flight-bar"
          />
          <div
            v-if="liveMessage"
            class="in-flight-msg muted"
          >
            {{ liveMessage }}
          </div>
          <div
            v-if="selectedRun.started_at"
            class="muted in-flight-meta"
          >
            已开始 {{ selectedRun.started_at }}
          </div>
        </div>

        <div
          v-else-if="selectedRunFailed()"
          class="failed-block"
        >
          <div class="err-title">
            回测失败（id={{ selectedRun.id }}）
          </div>
          <div class="err-msg">
            {{ selectedRun.error_message || '(no error message)' }}
          </div>
        </div>

        <div
          v-else-if="selectedMetrics"
          class="metrics-grid"
        >
          <div
            v-for="card in metricsCards()"
            :key="card.label"
            class="metric-card"
            :class="[card.kind, { hero: card.hero }]"
          >
            <div class="metric-label">
              {{ card.label }}
            </div>
            <div class="metric-value mono">
              {{ card.value }}
            </div>
          </div>
        </div>
      </section>

      <section
        v-if="!selectedRunInFlight() && !selectedRunFailed() && selectedEquity.length > 0"
        class="panel"
      >
        <div class="panel-head">
          <h2 class="panel-title">
            净值曲线
          </h2>
        </div>
        <div
          ref="equityEl"
          class="chart-canvas"
        />
      </section>

      <section
        v-if="!selectedRunInFlight() && !selectedRunFailed() && selectedTrades.length > 0"
        class="panel"
      >
        <div class="panel-head">
          <h2 class="panel-title">
            交易记录
          </h2>
          <span class="muted">{{ selectedTrades.length }} 笔</span>
        </div>
        <div class="trade-table">
          <div class="t-head">
            <div>日期</div>
            <div>方向</div>
            <div class="num">
              价格
            </div>
            <div class="num">
              数量
            </div>
            <div class="num">
              成交额
            </div>
            <div class="num">
              手续费
            </div>
            <div
              v-if="selectedTrades.some((t) => t.realized_pnl != null)"
              class="num"
            >
              实现盈亏
            </div>
            <div>备注</div>
          </div>
          <div
            v-for="(t, i) in selectedTrades"
            :key="i"
            class="t-row row-hover"
          >
            <div class="mono">
              {{ t.trade_date }}
            </div>
            <div>
              <span
                class="side-pill"
                :class="t.side === 'buy' ? 'down' : 'up'"
              >
                {{ t.side === 'buy' ? '买入' : '卖出' }}
              </span>
            </div>
            <div class="num mono">
              {{ formatMoney(t.price || 0) }}
            </div>
            <div class="num mono">
              {{ (t.qty || 0).toFixed(0) }}
            </div>
            <div class="num mono">
              {{ formatMoney(t.notional || 0) }}
            </div>
            <div class="num mono">
              {{ formatMoney(t.commission || 0) }}
            </div>
            <div
              v-if="selectedTrades.some((tr) => tr.realized_pnl != null)"
              class="num mono"
              :class="metricClass(t.realized_pnl || 0)"
            >
              {{ formatMoney(t.realized_pnl || 0) }}
            </div>
            <div class="muted">
              {{ t.note || '—' }}
            </div>
          </div>
        </div>
      </section>
    </template>

    <!-- 历史 -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          历史回测
        </h2>
        <span class="muted">{{ recentRuns.length }} 条</span>
      </div>
      <div
        v-if="!recentRuns.length"
        class="empty"
      >
        {{ loading ? '加载中…' : '暂无历史' }}
      </div>
      <div
        v-else
        class="run-table"
      >
        <div class="t-head">
          <div>ID</div>
          <div>股票</div>
          <div>策略</div>
          <div>区间</div>
          <div class="num">
            初始
          </div>
          <div class="num">
            最终
          </div>
          <div>时间</div>
        </div>
        <div
          v-for="r in recentRuns"
          :key="r.id"
          class="t-row row-hover"
          @click="loadRunDetail(r.id)"
        >
          <div class="mono">
            {{ r.id }}
          </div>
          <div class="mono">
            {{ r.ts_code }}
          </div>
          <div>{{ strategyLabel(r.strategy) }}</div>
          <div class="muted">
            {{ r.start_date }} → {{ r.end_date }}
          </div>
          <div class="num mono">
            {{ formatMoney(r.initial_cash || 0) }}
          </div>
          <div
            class="num mono"
            :class="metricClass((r.final_equity || 0) - (r.initial_cash || 0))"
          >
            {{ formatMoney(r.final_equity || 0) }}
          </div>
          <div class="muted">
            {{ fmtTime(r.created_at) }}
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.page {
  padding-top: var(--space-8);
  padding-bottom: var(--space-8);
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.topbar {
  padding: var(--space-4) var(--space-5);
}
.page-title {
  font-size: var(--font-2xl);
  font-weight: 600;
  margin: 0 0 4px;
}

.panel {
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  overflow: hidden;
}
.panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--space-3) var(--space-5);
  border-bottom: 1px solid var(--border-secondary);
}
.panel-title {
  font-size: var(--font-md);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0;
}

.form-body {
  padding: var(--space-4) var(--space-5);
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}
.form-row {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: var(--space-3);
}
.form-cell {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.form-cell label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.form-actions {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}
.form-hint {
  font-size: var(--font-sm);
}

.result-tags {
  display: flex;
  gap: var(--space-2);
  align-items: center;
}
.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 10px;
  border-radius: 12px;
  font-size: var(--font-xs);
  font-weight: 500;
}
.status-pill.success {
  background: var(--up-soft);
  color: var(--up);
}
.status-pill.danger {
  background: var(--down-soft);
  color: var(--down);
}
.status-pill.warning,
.status-pill.info {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
}
.pulse {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  animation: pulse 1.4s ease-in-out infinite;
}
@keyframes pulse {
  0%, 100% { opacity: 0.3; }
  50% { opacity: 1; }
}

.in-flight {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: var(--space-3);
  padding: var(--space-5);
  color: var(--warning);
  font-size: var(--font-md);
}
.in-flight-head {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}
.ws-tag {
  font-size: var(--font-xs);
  padding: 2px 8px;
  border-radius: 4px;
  background: var(--bg-elevated);
  border: 1px solid var(--border-secondary);
}
.in-flight-bar {
  width: 100%;
  /* Element Plus sets the bar height internally; we just
   * give the container some breathing room. */
  margin: var(--space-1) 0;
}
.in-flight-msg {
  font-size: var(--font-sm);
  color: var(--text-secondary);
  word-break: break-word;
}
.in-flight-meta {
  font-size: var(--font-xs);
}
.spin {
  display: inline-block;
  animation: spin 1s linear infinite;
}
@keyframes spin {
  to { transform: rotate(360deg); }
}
.failed-block {
  padding: var(--space-4) var(--space-5);
}
.err-title {
  color: var(--down);
  font-weight: 600;
  margin-bottom: var(--space-2);
}
.err-msg {
  color: var(--text-secondary);
  font-family: var(--font-mono);
  font-size: var(--font-sm);
}

.metrics-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
  gap: 1px;
  background: var(--border-secondary);
}
.metric-card {
  background: var(--bg-secondary);
  padding: var(--space-3) var(--space-4);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.metric-card.hero {
  background: var(--bg-tertiary);
}
.metric-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.metric-value {
  font-size: var(--font-lg);
  font-weight: 600;
  color: var(--text-primary);
}
.metric-card.hero .metric-value {
  font-size: var(--font-2xl);
}
.metric-card.up .metric-value {
  color: var(--up);
}
.metric-card.down .metric-value {
  color: var(--down);
}
.metric-card.flat .metric-value {
  color: var(--text-primary);
}

.chart-canvas {
  height: 360px;
}

.trade-table,
.run-table {
  display: flex;
  flex-direction: column;
}
.t-head,
.t-row {
  display: grid;
  grid-template-columns: 110px 60px 90px 80px 100px 90px 80px 1fr;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-2) var(--space-5);
  font-size: var(--font-sm);
}
.t-head {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  font-size: var(--font-xs);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.t-row {
  border-bottom: 1px solid var(--border-secondary);
  cursor: pointer;
}
.t-row:last-child {
  border-bottom: none;
}
.num {
  text-align: right;
}
.side-pill {
  display: inline-block;
  padding: 1px 8px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  font-weight: 500;
}
.side-pill.up {
  background: var(--up-soft);
  color: var(--up);
}
.side-pill.down {
  background: var(--down-soft);
  color: var(--down);
}
.up { color: var(--up); }
.down { color: var(--down); }
.flat { color: var(--text-primary); }

.run-table .t-head,
.run-table .t-row {
  grid-template-columns: 60px 110px 120px 200px 110px 110px 1fr;
}

.empty {
  padding: var(--space-8);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
}

@media (max-width: 900px) {
  .form-row {
    grid-template-columns: 1fr 1fr;
  }
}
</style>
