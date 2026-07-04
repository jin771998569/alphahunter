<script setup lang="ts">
import { ref, onMounted, computed, nextTick, watch, onBeforeUnmount } from 'vue'
import { ElMessage } from 'element-plus'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
  LegendComponent,
  TitleComponent,
  MarkPointComponent,
} from 'echarts/components'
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
  nextPollDelayMs,
  type StrategyInfo,
  type BacktestRun,
  type Metrics,
  type EquityPoint,
} from '@/api/backtest'

echarts.use([
  LineChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  TitleComponent,
  MarkPointComponent,
  CanvasRenderer,
])

// -----------------------------------------------------------------------------
// Form state
// -----------------------------------------------------------------------------

const form = ref({
  ts_code: '',
  strategy: 'ma_cross',
  start_date: defaultStart(),
  end_date: defaultEnd(),
  initial_cash: 100000,
  allow_fractional: true,
  commission_rate: 0.00025,
})

// Phase G13.1: switch between sync (POST /run, blocks until done)
// and async (POST /async-run, returns job_id immediately + poll).
const mode = ref<'sync' | 'async'>('sync')

function defaultStart() {
  const d = new Date()
  d.setFullYear(d.getFullYear() - 1)
  return d.toISOString().slice(0, 10)
}
function defaultEnd() {
  return new Date().toISOString().slice(0, 10)
}

const strategies = ref<StrategyInfo[]>([])
const loading = ref(false)
const submitting = ref(false)

const recentRuns = ref<BacktestRun[]>([])
const selectedRun = ref<BacktestRun | null>(null)
const selectedMetrics = ref<Metrics | null>(null)
const selectedEquity = ref<EquityPoint[]>([])
const selectedTrades = ref<any[]>([])

// -----------------------------------------------------------------------------
// Async poll state (Phase G13.1)
// -----------------------------------------------------------------------------

const polling = ref(false)        // true while a setTimeout-driven poll loop is active
let pollTick = 0                   // backoff tick counter for nextPollDelayMs
let pollTimeoutId: ReturnType<typeof setTimeout> | null = null

function cancelPoll() {
  if (pollTimeoutId != null) {
    clearTimeout(pollTimeoutId)
    pollTimeoutId = null
  }
  polling.value = false
  pollTick = 0
}

// startPoll is called after a successful async submission. It walks
// the run row's status through pending → running → terminal, then
// either renders the metrics (success) or surfaces error_message
// (failed). On user navigation away, onBeforeUnmount clears the
// pending setTimeout so we don't update state on an unmounted view.
async function startPoll(jobId: number) {
  cancelPoll()
  polling.value = true
  pollTick = 0
  const tick = async () => {
    try {
      const resp = await getBacktestRun(jobId)
      selectedRun.value = resp.run
      selectedTrades.value = resp.trades || []
      // status: pending/running → keep polling with backoff
      // status: success → render metrics + chart
      // status: failed → show error_message, no chart
      if (isInFlightStatus(resp.run.status)) {
        const delay = nextPollDelayMs(pollTick)
        pollTick += 1
        pollTimeoutId = setTimeout(tick, delay)
        return
      }
      // Terminal
      if (resp.run.status === 'success') {
        selectedMetrics.value = parseMetrics(resp.run.metrics)
        selectedEquity.value = parseEquityCurve(resp.run.equity_curve) || []
        await nextTick()
        const buyDates = selectedTrades.value
          .filter((t) => t.side === 'buy')
          .map((t) => t.trade_date)
        const sellDates = selectedTrades.value
          .filter((t) => t.side === 'sell')
          .map((t) => t.trade_date)
        renderEquityChart(selectedEquity.value, buyDates, sellDates)
        ElMessage.success(`异步回测完成：id=${resp.run.id}`)
      } else if (resp.run.status === 'failed') {
        selectedMetrics.value = null
        selectedEquity.value = []
        ElMessage.error(`异步回测失败：${resp.run.error_message || '(no error message)'}`)
      }
      polling.value = false
      pollTimeoutId = null
      pollTick = 0
      await loadRecent()
    } catch (e) {
      // Network blip — keep polling; cancelPoll handles user-initiated stop
      const delay = nextPollDelayMs(pollTick)
      pollTick += 1
      pollTimeoutId = setTimeout(tick, delay)
    }
  }
  // Kick off first tick immediately
  pollTimeoutId = setTimeout(tick, 0)
}

// -----------------------------------------------------------------------------
// Chart
// -----------------------------------------------------------------------------

const equityEl = ref<HTMLDivElement>()
let equityChart: echarts.ECharts | null = null

function renderEquityChart(equity: EquityPoint[], buyDates: string[], sellDates: string[]) {
  if (!equityEl.value) return
  if (!equityChart) {
    equityChart = echarts.init(equityEl.value)
    window.addEventListener('resize', () => equityChart?.resize())
  }
  const dates = equity.map((e) => e.date)
  const values = equity.map((e) => e.equity)
  equityChart.setOption({
    title: { text: '净值曲线', left: 'center', textStyle: { fontSize: 13 } },
    tooltip: { trigger: 'axis' },
    grid: { left: 60, right: 30, top: 50, bottom: 30 },
    xAxis: { type: 'category', data: dates },
    yAxis: { type: 'value', scale: true },
    series: [
      {
        name: '净值',
        type: 'line',
        data: values,
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1.5, color: '#409eff' },
        areaStyle: { color: 'rgba(64,158,255,0.08)' },
        markPoint: {
          data: [
            ...buyDates.map((d) => ({
              name: '买',
              coord: [d, 0],
              symbol: 'triangle',
              symbolSize: 9,
              itemStyle: { color: '#26a69a' },
              label: { show: false },
            })),
            ...sellDates.map((d) => ({
              name: '卖',
              coord: [d, 0],
              symbol: 'triangle',
              symbolSize: 9,
              symbolRotate: 180,
              itemStyle: { color: '#ef5350' },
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

// -----------------------------------------------------------------------------
// Data loading
// -----------------------------------------------------------------------------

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
  try {
    const resp = await getBacktestRun(id)
    selectedRun.value = resp.run
    selectedMetrics.value = parseMetrics(resp.run.metrics)
    selectedEquity.value = parseEquityCurve(resp.run.equity_curve) || []
    selectedTrades.value = resp.trades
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

// -----------------------------------------------------------------------------
// Submit
// -----------------------------------------------------------------------------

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
      // Show an immediate placeholder row (status=pending) so the
      // user sees something while the first poll is in flight.
      selectedRun.value = {
        id: resp.id,
        ts_code: baseReq.ts_code,
        strategy: baseReq.strategy,
        start_date: baseReq.start_date,
        end_date: baseReq.end_date,
        allow_fractional: baseReq.allow_fractional ?? true,
        status: resp.status,
        created_at: new Date().toISOString(),
      }
      selectedMetrics.value = null
      selectedEquity.value = []
      selectedTrades.value = []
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

// -----------------------------------------------------------------------------
// Computed
// -----------------------------------------------------------------------------

const strategyLabel = (id: string) => {
  return strategies.value.find((s) => s.id === id)?.name || id
}

// True only when the selected run is async AND still in-flight.
// Drives the "执行中…" placeholder card vs. the metrics chart.
const selectedRunInFlight = computed(
  () => !!selectedRun.value && isInFlightStatus(selectedRun.value.status),
)

const selectedRunFailed = computed(
  () => !!selectedRun.value && selectedRun.value.status === 'failed',
)

const metricsCards = computed(() => {
  if (!selectedMetrics.value) return []
  const m = selectedMetrics.value
  return [
    { label: '总收益', value: formatPct(m.total_return), color: m.total_return > 0 ? '#26a69a' : m.total_return < 0 ? '#ef5350' : '#909399' },
    { label: '年化收益', value: formatPct(m.annual_return), color: m.annual_return > 0 ? '#26a69a' : m.annual_return < 0 ? '#ef5350' : '#909399' },
    { label: '夏普比率', value: m.sharpe.toFixed(2), color: '#909399' },
    { label: '最大回撤', value: formatPct(m.max_drawdown), color: '#ef5350' },
    { label: '胜率', value: formatPct(m.win_rate), color: '#909399' },
    { label: '盈亏比', value: Number.isFinite(m.profit_factor) ? m.profit_factor.toFixed(2) : '∞', color: '#909399' },
    { label: '交易次数', value: String(m.num_trades), color: '#909399' },
    { label: '最终净值', value: formatMoney(m.final_equity), color: '#909399' },
  ]
})

const totalReturnTag = computed(() => {
  if (!selectedMetrics.value) return 'info' as const
  return returnTagType(selectedMetrics.value.total_return)
})

watch(
  () => form.value.strategy,
  () => {
    // Strategies reset on change — no chart to redraw here.
  },
)
</script>

<template>
  <div class="backtest" v-loading="loading">
    <!-- Form -->
    <el-card shadow="never" class="form-card">
      <el-form :model="form" label-width="100px" :inline="false">
        <el-row :gutter="12">
          <el-col :span="6">
            <el-form-item label="股票代码">
              <el-input v-model="form.ts_code" placeholder="600519.SH" />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="策略">
              <el-select v-model="form.strategy" style="width: 100%">
                <el-option
                  v-for="s in strategies"
                  :key="s.id"
                  :label="`${s.name} (${s.id})`"
                  :value="s.id"
                />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="初始资金">
              <el-input-number v-model="form.initial_cash" :min="1000" :step="10000" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="允许碎股">
              <el-switch v-model="form.allow_fractional" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="12">
          <el-col :span="6">
            <el-form-item label="起始日期">
              <el-input v-model="form.start_date" placeholder="YYYY-MM-DD" />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="结束日期">
              <el-input v-model="form.end_date" placeholder="YYYY-MM-DD" />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="佣金率">
              <el-input-number v-model="form.commission_rate" :min="0" :max="0.01" :step="0.0001" :precision="5" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="运行模式">
              <el-radio-group v-model="mode">
                <el-radio-button value="sync">同步</el-radio-button>
                <el-radio-button value="async">异步</el-radio-button>
              </el-radio-group>
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="12">
          <el-col :span="24">
            <el-form-item>
              <el-button
                type="primary"
                :loading="submitting || polling"
                @click="submitRun"
              >
                {{ mode === 'sync' ? '运行回测' : '异步提交' }}
              </el-button>
              <span v-if="mode === 'async'" class="mode-hint">
                大数据量 / 多任务场景推荐；提交后立即返回，后台执行
              </span>
            </el-form-item>
          </el-col>
        </el-row>
      </el-form>
    </el-card>

    <!-- Result: metrics + chart + trades -->
    <template v-if="selectedRun">
      <el-card shadow="never" class="result-card">
        <template #header>
          <div class="result-header">
            <span>
              <strong>{{ selectedRun.ts_code }}</strong>
              · {{ strategyLabel(selectedRun.strategy) }}
              · {{ selectedRun.start_date }} → {{ selectedRun.end_date }}
            </span>
            <div class="result-tags">
              <el-tag
                v-if="selectedRun.status"
                :type="statusTagType(selectedRun.status)"
                size="large"
                effect="dark"
              >
                {{ statusLabel(selectedRun.status) }}
              </el-tag>
              <el-tag v-if="selectedMetrics" :type="totalReturnTag" size="large" effect="dark">
                收益 {{ formatPct(selectedMetrics.total_return) }}
              </el-tag>
            </div>
          </div>
        </template>

        <!-- In-flight placeholder: poll is still running, no metrics yet. -->
        <div v-if="selectedRunInFlight" class="in-flight">
          <span class="spin-dot">⟳</span>
          <span>
            异步任务执行中…（id={{ selectedRun.id }}）
            <span v-if="selectedRun.started_at">
              · 已开始 {{ selectedRun.started_at }}
            </span>
          </span>
        </div>

        <!-- Failed placeholder: surface error_message, no metrics/chart. -->
        <div v-else-if="selectedRunFailed" class="failed-block">
          <el-alert
            type="error"
            :title="`回测失败（id=${selectedRun.id}）`"
            :description="selectedRun.error_message || '(no error message)'"
            show-icon
            :closable="false"
          />
        </div>

        <!-- Success: render metrics cards. -->
        <div v-else-if="selectedMetrics" class="metrics-grid">
          <div v-for="card in metricsCards" :key="card.label" class="metric-card">
            <div class="metric-label">{{ card.label }}</div>
            <div class="metric-value" :style="{ color: card.color }">{{ card.value }}</div>
          </div>
        </div>
      </el-card>

      <el-card v-if="!selectedRunInFlight && !selectedRunFailed && selectedEquity.length > 0" shadow="never" class="chart-card">
        <div ref="equityEl" class="chart-canvas"></div>
      </el-card>

      <el-card v-if="!selectedRunInFlight && !selectedRunFailed && selectedTrades.length > 0" shadow="never" class="trade-card">
        <template #header><span>交易记录 ({{ selectedTrades.length }} 笔)</span></template>
        <el-table :data="selectedTrades" stripe size="small" max-height="380">
          <el-table-column label="日期" prop="trade_date" min-width="110" />
          <el-table-column label="方向" width="80">
            <template #default="{ row }">
              <el-tag :type="row.side === 'buy' ? 'success' : 'danger'" size="small">
                {{ row.side === 'buy' ? '买入' : '卖出' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="价格" min-width="100">
            <template #default="{ row }">{{ formatMoney(row.price || 0) }}</template>
          </el-table-column>
          <el-table-column label="数量" min-width="100">
            <template #default="{ row }">{{ (row.qty || 0).toFixed(0) }}</template>
          </el-table-column>
          <el-table-column label="成交额" min-width="120">
            <template #default="{ row }">{{ formatMoney(row.notional || 0) }}</template>
          </el-table-column>
          <el-table-column label="手续费" min-width="100">
            <template #default="{ row }">{{ formatMoney(row.commission || 0) }}</template>
          </el-table-column>
          <el-table-column v-if="selectedTrades.some((t) => t.realized_pnl != null)" label="实现盈亏" min-width="120">
            <template #default="{ row }">
              <span :style="{ color: (row.realized_pnl || 0) > 0 ? '#26a69a' : (row.realized_pnl || 0) < 0 ? '#ef5350' : '#909399' }">
                {{ formatMoney(row.realized_pnl || 0) }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="备注" min-width="120">
            <template #default="{ row }">{{ row.note || '-' }}</template>
          </el-table-column>
        </el-table>
      </el-card>
    </template>

    <!-- Recent runs -->
    <el-card shadow="never" class="recent-card">
      <template #header><span>历史回测</span></template>
      <el-table :data="recentRuns" stripe size="small" @row-click="(row) => loadRunDetail(row.id)">
        <el-table-column label="ID" prop="id" width="60" />
        <el-table-column label="股票" prop="ts_code" min-width="110" />
        <el-table-column label="策略" min-width="120">
          <template #default="{ row }">{{ strategyLabel(row.strategy) }}</template>
        </el-table-column>
        <el-table-column label="区间" min-width="180">
          <template #default="{ row }">{{ row.start_date }} → {{ row.end_date }}</template>
        </el-table-column>
        <el-table-column label="初始资金" min-width="120">
          <template #default="{ row }">{{ formatMoney(row.initial_cash || 0) }}</template>
        </el-table-column>
        <el-table-column label="最终净值" min-width="120">
          <template #default="{ row }">{{ formatMoney(row.final_equity || 0) }}</template>
        </el-table-column>
        <el-table-column label="时间" min-width="160">
          <template #default="{ row }">{{ row.created_at }}</template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<style scoped>
.backtest {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 12px;
}
.form-card,
.result-card,
.chart-card,
.trade-card,
.recent-card {
  width: 100%;
}
.result-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.result-tags {
  display: flex;
  gap: 8px;
  align-items: center;
}
.mode-hint {
  margin-left: 12px;
  color: #909399;
  font-size: 12px;
}
.in-flight {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 18px 12px;
  color: #e6a23c;
  font-size: 14px;
}
.in-flight .spin-dot {
  display: inline-block;
  font-size: 18px;
  animation: spin 1.2s linear infinite;
}
.failed-block {
  padding: 4px 0;
}
@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}
.metrics-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 12px;
}
.metric-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 12px;
  background: #fafafa;
  border-radius: 4px;
}
.metric-label {
  font-size: 12px;
  color: #909399;
}
.metric-value {
  font-size: 20px;
  font-weight: 600;
  margin-top: 4px;
}
.chart-canvas {
  width: 100%;
  height: 320px;
}
</style>