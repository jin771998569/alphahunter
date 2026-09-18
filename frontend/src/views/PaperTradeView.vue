<script setup lang="ts">
// Paper-trade dashboard (Phase G20.3b).
//
// Mirrors the G17.5 / G18.5 / G19.2 / G21.3 view shape: a
// control row (days-window switcher + refresh) at the top,
// stat cards below, then the equity-curve line chart, then
// the win-rate breakdown table at the bottom.
//
// Data flow:
//  - on mount + on days change: load all three endpoints
//    in parallel via Promise.allSettled (one failing doesn't
//    break the others — same pattern as StockDetail's
//    loadSnapshot, G18.5)
//  - 404 on win-rate = no auto-trades yet (UI shows "no
//    signal history" empty state)
//  - 404 / 503 on summary = service unavailable (UI shows
//    "服务不可用")
//
// Color convention follows the G19.2 / G20.1 wins / losses
// counts: positive P&L → red (A 股 up), negative P&L → green
// (A 股 down). Win rate > 50% → red, < 50% → green.

import { computed, onMounted, ref, watch } from 'vue'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { LineChart } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
  LegendComponent,
} from 'echarts/components'
import VChart from 'vue-echarts'

import {
  fetchPaperTradeSummary,
  fetchPaperTradeWinRate,
  fetchPaperTradeEquityCurve,
  toNum,
  type PaperTradeSummary,
  type WinRateReport,
  type EquityPoint,
} from '@/api/paper_trade'

use([CanvasRenderer, LineChart, GridComponent, TooltipComponent, LegendComponent])

// Days window options. 30 / 90 / 180 match the G7.7a snapshot
// daily chart range. EquityCurve is server-clamped to [1, 180].
const dayOptions = [
  { label: '30 天', value: 30 },
  { label: '90 天', value: 90 },
  { label: '180 天', value: 180 },
]
const days = ref<number>(30)

// G20.3 ext: min confidence filter. 0 = no filter (default).
// The analyst uses this to ask "do high-confidence picks
// actually win more?" — picking 0.7 from the dropdown
// re-fetches win-rate and equity-curve with the filter.
const confidenceOptions = [
  { label: '全部', value: 0 },
  { label: '≥ 0.5', value: 0.5 },
  { label: '≥ 0.6', value: 0.6 },
  { label: '≥ 0.7', value: 0.7 },
  { label: '≥ 0.8', value: 0.8 },
]
const minConfidence = ref<number>(0)

const summary = ref<PaperTradeSummary | null>(null)
const winRate = ref<WinRateReport | null>(null)
const equity = ref<EquityPoint[]>([])

const loading = ref(false)
const error = ref<string | null>(null)

const hasTrades = computed(() => {
  return (summary.value?.transaction_count ?? 0) > 0
})

const totalValueDisplay = computed(() => {
  const v = toNum(summary.value?.total_market_value)
  return v == null ? '—' : v.toLocaleString('zh-CN', { maximumFractionDigits: 0 })
})

const initialCashDisplay = computed(() => {
  const v = toNum(summary.value?.initial_cash)
  return v == null ? '—' : v.toLocaleString('zh-CN', { maximumFractionDigits: 0 })
})

const unrealizedPLDisplay = computed(() => {
  const v = toNum(summary.value?.total_unrealized_pl)
  if (v == null) return '—'
  const sign = v > 0 ? '+' : ''
  return `${sign}${v.toLocaleString('zh-CN', { maximumFractionDigits: 0 })}`
})

const plPctDisplay = computed(() => {
  const v = toNum(summary.value?.pl_pct)
  if (v == null) return '—'
  const sign = v > 0 ? '+' : ''
  return `${sign}${v.toFixed(2)}%`
})

const plPctClass = computed(() => {
  const v = toNum(summary.value?.pl_pct)
  if (v == null) return ''
  if (v > 0) return 'pl-up'
  if (v < 0) return 'pl-down'
  return 'pl-flat'
})

const winRateDisplay = computed(() => {
  if (winRate.value == null) return '—'
  const v = toNum(winRate.value.win_rate)
  if (v == null) return '—'
  return `${(v * 100).toFixed(1)}%`
})

const winRateClass = computed(() => {
  if (winRate.value == null) return ''
  const v = toNum(winRate.value.win_rate)
  if (v == null) return ''
  if (v >= 0.5) return 'pl-up'
  return 'pl-down'
})

const winRateSubDisplay = computed(() => {
  if (winRate.value == null) return '—'
  const r = winRate.value
  return `${r.wins} 赢 / ${r.losses} 输 / ${r.total_signals} 总`
})

const avgPnLDisplay = computed(() => {
  if (winRate.value == null) return '—'
  const v = toNum(winRate.value.avg_pnl_pct)
  if (v == null) return '—'
  const sign = v > 0 ? '+' : ''
  return `${sign}${v.toFixed(2)}%`
})

const avgPnLClass = computed(() => {
  if (winRate.value == null) return ''
  const v = toNum(winRate.value?.avg_pnl_pct)
  if (v == null) return ''
  if (v > 0) return 'pl-up'
  if (v < 0) return 'pl-down'
  return 'pl-flat'
})

// Equity-curve chart option. Two series: paper portfolio
// (red line, A 股 up convention) + 沪深 300 benchmark
// (gray dashed).
const chartOption = computed(() => {
  const dates = equity.value.map((p) => p.date.slice(0, 10))
  const paper = equity.value.map((p) => toNum(p.total_value) ?? 0)
  const bench = equity.value.map((p) => toNum(p.bench_value) ?? 0)
  return {
    grid: { top: 30, right: 16, bottom: 30, left: 60 },
    xAxis: {
      type: 'category',
      data: dates,
      axisLine: { lineStyle: { color: 'var(--border-secondary)' } },
      axisLabel: { color: 'var(--text-secondary)', fontSize: 11 },
    },
    yAxis: {
      type: 'value',
      axisLine: { show: false },
      splitLine: { lineStyle: { color: 'var(--border-secondary)' } },
      axisLabel: {
        color: 'var(--text-secondary)',
        fontSize: 11,
        formatter: (v: number) => v.toLocaleString('zh-CN', { maximumFractionDigits: 0 }),
      },
    },
    tooltip: {
      trigger: 'axis',
      backgroundColor: 'var(--bg-elevated)',
      borderColor: 'var(--border-primary)',
      textStyle: { color: 'var(--text-primary)' },
      valueFormatter: (v: number) => v.toLocaleString('zh-CN', { maximumFractionDigits: 0 }),
    },
    legend: {
      data: ['AI 模拟盘', '沪深 300'],
      textStyle: { color: 'var(--text-secondary)' },
      top: 0,
      left: 0,
    },
    series: [
      {
        name: 'AI 模拟盘',
        type: 'line',
        data: paper,
        symbol: 'none',
        smooth: true,
        lineStyle: { color: 'var(--color-up, #f56c6c)', width: 2 },
        areaStyle: {
          color: {
            type: 'linear',
            x: 0, y: 0, x2: 0, y2: 1,
            colorStops: [
              { offset: 0, color: 'rgba(245, 108, 108, 0.25)' },
              { offset: 1, color: 'rgba(245, 108, 108, 0)' },
            ],
          },
        },
      },
      {
        name: '沪深 300',
        type: 'line',
        data: bench,
        symbol: 'none',
        smooth: true,
        lineStyle: { color: 'var(--text-tertiary, #909399)', width: 1.5, type: 'dashed' },
      },
    ],
  }
})

async function load() {
  loading.value = true
  error.value = null
  try {
    const [s, w, e] = await Promise.allSettled([
      fetchPaperTradeSummary(),
      fetchPaperTradeWinRate(days.value, minConfidence.value),
      fetchPaperTradeEquityCurve(days.value, minConfidence.value),
    ])
    if (s.status === 'fulfilled') {
      summary.value = s.value
    } else {
      summary.value = null
    }
    if (w.status === 'fulfilled') {
      winRate.value = w.value
    } else {
      winRate.value = null
    }
    if (e.status === 'fulfilled') {
      equity.value = e.value?.points ?? []
    } else {
      equity.value = []
    }
  } catch (err) {
    error.value = (err as Error).message
  } finally {
    loading.value = false
  }
}

watch(days, () => {
  load()
})

// G20.3 ext: confidence filter change refetches win-rate
// and equity-curve (summary is not affected — current
// portfolio state is independent of historical signal
// confidence). Same fire-and-forget pattern as the days
// watcher.
watch(minConfidence, () => {
  load()
})

onMounted(load)
</script>

<template>
  <div class="paper-trade-view page-shell">
    <header class="view-head">
      <div class="hero-eyebrow">PORTFOLIO DESK</div>
      <h1>AI 模拟盘</h1>
      <p class="subtitle">
        跟踪 G20.2 auto-trade 把 ai_pick 信号转 paper transaction 的表现
      </p>
    </header>

    <section class="controls">
      <div class="day-switcher">
        <button
          v-for="opt in dayOptions"
          :key="opt.value"
          :class="['day-btn', { active: days === opt.value }]"
          @click="days = opt.value"
        >
          {{ opt.label }}
        </button>
      </div>
      <!-- G20.3 ext: 信心阈值过滤. 0 = 不过滤; ≥ 0.5 / 0.6 / 0.7 / 0.8
           过滤掉低信心 auto-trade signals. 改变会触发 win-rate
           和 equity-curve 重新 fetch. -->
      <div class="confidence-filter">
        <span class="filter-label">信心阈值</span>
        <div class="confidence-switcher">
          <button
            v-for="opt in confidenceOptions"
            :key="opt.value"
            :class="['conf-btn', { active: minConfidence === opt.value }]"
            data-testid="confidence-btn"
            :data-value="opt.value"
            @click="minConfidence = opt.value"
          >
            {{ opt.label }}
          </button>
        </div>
      </div>
      <button :disabled="loading" class="refresh-btn" @click="load">
        {{ loading ? '加载中…' : '刷新' }}
      </button>
    </section>

    <section v-if="error" class="error-banner">
      加载失败：{{ error }}
    </section>

    <section v-if="!summary && !loading && !error" class="empty-state">
      <p>服务暂不可用 — PaperTradeService 未启动</p>
      <p class="hint">检查 server 启动日志确认 AH_PAPER_TRADE_SVC 已 wire</p>
    </section>

    <template v-if="summary">
      <!-- 4 个 stat card -->
      <section class="stat-row">
        <div class="stat-card">
          <div class="stat-label">总市值</div>
          <div class="stat-value">¥{{ totalValueDisplay }}</div>
          <div class="stat-sub">初始 ¥{{ initialCashDisplay }}</div>
        </div>
        <div class="stat-card">
          <div class="stat-label">浮动盈亏</div>
          <div class="stat-value" :class="plPctClass">
            ¥{{ unrealizedPLDisplay }}
          </div>
          <div class="stat-sub" :class="plPctClass">
            {{ plPctDisplay }}
          </div>
        </div>
        <div class="stat-card">
          <div class="stat-label">胜率（{{ days }} 天）</div>
          <div class="stat-value" :class="winRateClass">
            {{ winRateDisplay }}
          </div>
          <div class="stat-sub">{{ winRateSubDisplay }}</div>
        </div>
        <div class="stat-card">
          <div class="stat-label">平均 P&L</div>
          <div class="stat-value" :class="avgPnLClass">
            {{ avgPnLDisplay }}
          </div>
          <div class="stat-sub">
            持仓 {{ summary.position_count }} / 交易 {{ summary.transaction_count }}
          </div>
        </div>
      </section>

      <!-- Equity curve chart -->
      <section class="panel">
        <div class="panel-head">
          <h2 class="panel-title">总收益曲线 · 近 {{ days }} 天</h2>
          <span class="muted">vs 沪深 300 同期（归一化到初始资金）</span>
        </div>
        <div class="chart-host">
          <VChart
            v-if="equity.length > 0"
            class="equity-chart"
            :option="chartOption"
            :autoresize="true"
            :style="{ height: '320px' }"
          />
          <div v-else class="chart-empty">暂无曲线数据</div>
        </div>
      </section>

      <!-- Win-rate breakdown -->
      <section v-if="winRate" class="panel">
        <div class="panel-head">
          <h2 class="panel-title">胜率明细</h2>
          <span class="muted">按信号类型分组的 N 日后方向胜率</span>
        </div>
        <div class="breakdown-grid">
          <div
            v-for="(stats, action) in winRate.by_action"
            :key="action"
            class="breakdown-card"
          >
            <div class="breakdown-head">
              <span class="action-name">{{ action === 'buy' ? '买入信号' : action === 'sell' ? '卖出信号' : action }}</span>
              <span class="action-total">{{ stats.total }} 个</span>
            </div>
            <div class="breakdown-row">
              <span class="row-label">胜</span>
              <span class="row-value pl-up">{{ stats.wins }}</span>
            </div>
            <div class="breakdown-row">
              <span class="row-label">负</span>
              <span class="row-value pl-down">{{ stats.losses }}</span>
            </div>
            <div class="breakdown-row">
              <span class="row-label">胜率</span>
              <span class="row-value">
                {{ stats.wins + stats.losses > 0
                  ? `${((stats.wins / (stats.wins + stats.losses)) * 100).toFixed(1)}%`
                  : '—' }}
              </span>
            </div>
            <div class="breakdown-row">
              <span class="row-label">平均 P&L</span>
              <span
                class="row-value"
                :class="toNum(stats.avg_pnl_pct) == null ? '' : toNum(stats.avg_pnl_pct)! > 0 ? 'pl-up' : 'pl-down'"
              >
                {{ toNum(stats.avg_pnl_pct) == null ? '—' :
                  `${toNum(stats.avg_pnl_pct)! > 0 ? '+' : ''}${toNum(stats.avg_pnl_pct)!.toFixed(2)}%` }}
              </span>
            </div>
          </div>
        </div>
      </section>

      <section v-else-if="hasTrades" class="empty-state">
        <p>暂无 AI 自动交易胜率数据</p>
        <p class="hint">开启 G20.2 auto_trade_sync cron 后，每交易日 18:30 自动写入</p>
      </section>
    </template>
  </div>
</template>

<style scoped>
.paper-trade-view {
  padding-top: var(--space-8);
  padding-bottom: var(--space-8);
}
.view-head h1 {
  margin: 0 0 var(--space-1) 0;
  font-size: var(--font-xl);
}
.subtitle {
  color: var(--text-secondary);
  margin: 0 0 var(--space-4) 0;
  font-size: var(--font-sm);
}
.controls {
  display: flex;
  gap: var(--space-3);
  align-items: center;
  margin-bottom: var(--space-4);
}
.day-switcher {
  display: inline-flex;
  background: var(--bg-secondary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
  overflow: hidden;
}
.day-btn {
  padding: var(--space-1) var(--space-3);
  background: transparent;
  border: none;
  cursor: pointer;
  font-size: var(--font-sm);
  color: var(--text-secondary);
  transition: all 0.15s;
}
.day-btn:hover {
  background: var(--bg-tertiary, var(--bg-primary));
  color: var(--text-primary);
}
.day-btn.active {
  background: var(--brand);
  color: white;
}
.refresh-btn {
  padding: var(--space-1) var(--space-3);
  background: var(--bg-secondary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
  cursor: pointer;
  font-size: var(--font-sm);
  color: var(--text-primary);
}
.refresh-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

/* G20.3 ext: confidence filter (信心阈值). Same visual
   shape as the days switcher so the control row reads as
   "time × confidence" filters. */
.confidence-filter {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}
.filter-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
}
.confidence-switcher {
  display: inline-flex;
  background: var(--bg-secondary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
  overflow: hidden;
}
.conf-btn {
  padding: var(--space-1) var(--space-2);
  background: transparent;
  border: none;
  cursor: pointer;
  font-size: var(--font-xs);
  color: var(--text-secondary);
  transition: all 0.15s;
}
.conf-btn:hover {
  background: var(--bg-tertiary, var(--bg-primary));
  color: var(--text-primary);
}
.conf-btn.active {
  background: var(--brand);
  color: white;
}
.error-banner {
  padding: var(--space-3);
  background: var(--color-danger-bg);
  color: var(--color-danger);
  border-radius: var(--radius-sm);
  margin-bottom: var(--space-3);
}
.empty-state {
  text-align: center;
  padding: var(--space-8) var(--space-4);
  color: var(--text-secondary);
}
.empty-state .hint {
  font-size: var(--font-sm);
  margin-top: var(--space-2);
}
.stat-row {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: var(--space-3);
  margin-bottom: var(--space-4);
}
.stat-card {
  background: var(--bg-secondary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  padding: var(--space-3) var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.stat-label {
  font-size: var(--font-xs);
  color: var(--text-secondary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.stat-value {
  font-size: var(--font-2xl);
  font-weight: 700;
  font-family: var(--font-mono);
  font-variant-numeric: tabular-nums;
}
.stat-value.pl-up { color: var(--color-up, #f56c6c); }
.stat-value.pl-down { color: var(--color-down, #67c23a); }
.stat-value.pl-flat { color: var(--text-primary); }
.stat-sub {
  font-size: var(--font-xs);
  color: var(--text-secondary);
}
.stat-sub.pl-up { color: var(--color-up, #f56c6c); }
.stat-sub.pl-down { color: var(--color-down, #67c23a); }
.panel {
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  overflow: hidden;
  margin-bottom: var(--space-4);
}
.panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--space-3) var(--space-4);
  border-bottom: 1px solid var(--border-secondary);
}
.panel-title {
  font-size: var(--font-md);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0;
}
.muted {
  font-size: var(--font-xs);
  color: var(--text-secondary);
}
.chart-host {
  padding: var(--space-3) var(--space-2);
}
.equity-chart {
  display: block;
  width: 100%;
}
.chart-empty {
  text-align: center;
  padding: var(--space-8) 0;
  color: var(--text-secondary);
  font-size: var(--font-sm);
}
.breakdown-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: var(--space-3);
  padding: var(--space-3) var(--space-4) var(--space-4);
}
.breakdown-card {
  background: var(--bg-primary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  padding: var(--space-3);
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.breakdown-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: var(--space-1);
  padding-bottom: var(--space-1);
  border-bottom: 1px solid var(--border-secondary);
}
.action-name {
  font-weight: 600;
  font-size: var(--font-sm);
  color: var(--text-primary);
}
.action-total {
  font-size: var(--font-xs);
  color: var(--text-secondary);
}
.breakdown-row {
  display: flex;
  justify-content: space-between;
  font-size: var(--font-sm);
}
.row-label { color: var(--text-secondary); }
.row-value {
  color: var(--text-primary);
  font-family: var(--font-mono);
}
.row-value.pl-up { color: var(--color-up, #f56c6c); }
.row-value.pl-down { color: var(--color-down, #67c23a); }
</style>
