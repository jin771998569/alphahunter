<script setup lang="ts">
import { ref, onMounted, watch, onBeforeUnmount, computed, nextTick } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as echarts from 'echarts/core'
import { CandlestickChart, LineChart, BarChart } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
  LegendComponent,
  DataZoomComponent,
  MarkPointComponent,
} from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import {
  getTechAnalysis,
  signalLabel,
  directionTagType,
  recommendationLabel,
  type TechAnalysisResult,
  type OhlcBar,
  type SignalSummary,
} from '@/api/tech'

echarts.use([
  CandlestickChart,
  LineChart,
  BarChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  DataZoomComponent,
  MarkPointComponent,
  CanvasRenderer,
])

const route = useRoute()
const tsCode = computed(() => (route.params.ts_code as string) || '')

const loading = ref(false)
const data = ref<TechAnalysisResult | null>(null)

const klineEl = ref<HTMLDivElement>()
const macdEl = ref<HTMLDivElement>()
const kdjEl = ref<HTMLDivElement>()
const rsiEl = ref<HTMLDivElement>()

let klineChart: echarts.ECharts | null = null
let macdChart: echarts.ECharts | null = null
let kdjChart: echarts.ECharts | null = null
let rsiChart: echarts.ECharts | null = null

// 解析 CSS 变量（dark theme）
const cssVar = (name: string) => {
  if (typeof window === 'undefined') return ''
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
}

const load = async () => {
  if (!tsCode.value) return
  loading.value = true
  try {
    data.value = await getTechAnalysis(tsCode.value, 60)
    await nextTick()
    renderAll()
  } catch (e) {
    console.error(e)
    ElMessage.error(`分析失败：${(e as Error).message || 'unknown'}`)
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(tsCode, load)

function renderAll() {
  if (!data.value?.indicator_tail) return
  renderKline()
  renderMACD()
  renderKDJ()
  renderRSI()
}

function initChart(el: HTMLDivElement | undefined): echarts.ECharts | null {
  if (!el) return null
  const chart = echarts.init(el, 'dark')
  const onResize = () => chart.resize()
  window.addEventListener('resize', onResize)
  return chart
}

function renderKline() {
  if (!data.value?.indicator_tail) return
  const tail = data.value.indicator_tail
  const bars = tail.bars || []
  if (!klineChart) klineChart = initChart(klineEl.value)
  if (!klineChart) return

  const dates = bars.map((b) => b.date)
  const candles = bars.map((b) => [b.open, b.close, b.low, b.high])
  const volumes = bars.map((b) => ({
    value: b.vol,
    itemStyle: { color: b.close >= b.open ? cssVar('--up') : cssVar('--down') },
  }))
  const ma = (n: number) => {
    const out: Array<number | string> = []
    for (let i = 0; i < bars.length; i++) {
      if (i < n - 1) {
        out.push('-')
      } else {
        let s = 0
        for (let j = i - n + 1; j <= i; j++) s += bars[j].close
        out.push(+(s / n).toFixed(2))
      }
    }
    return out
  }
  const signalMarkers = buildSignalMarkers(bars, data.value.signals || [])

  const upColor = cssVar('--up')
  const downColor = cssVar('--down')
  const brand = cssVar('--brand')
  const warning = cssVar('--warning')
  const textSecondary = cssVar('--text-secondary')

  klineChart.setOption({
    backgroundColor: 'transparent',
    legend: {
      data: ['KLine', 'MA5', 'MA10', 'MA20', 'Volume'],
      textStyle: { color: textSecondary, fontSize: 11 },
      top: 6,
    },
    tooltip: {
      trigger: 'axis',
      backgroundColor: cssVar('--bg-elevated'),
      borderColor: cssVar('--border-primary'),
      textStyle: { color: cssVar('--text-primary') },
      axisPointer: { type: 'cross', label: { backgroundColor: brand } },
    },
    grid: [
      { left: 50, right: 20, top: 36, height: '60%' },
      { left: 50, right: 20, top: '74%', height: '18%' },
    ],
    xAxis: [
      { type: 'category', data: dates, gridIndex: 0, axisLine: { lineStyle: { color: cssVar('--border-primary') } }, axisLabel: { show: false } },
      { type: 'category', data: dates, gridIndex: 1, axisLine: { lineStyle: { color: cssVar('--border-primary') } }, axisLabel: { color: cssVar('--text-tertiary'), fontSize: 10 } },
    ],
    yAxis: [
      { scale: true, gridIndex: 0, splitLine: { lineStyle: { color: cssVar('--border-secondary'), type: 'dashed' } }, axisLine: { show: false }, axisLabel: { color: cssVar('--text-tertiary'), fontSize: 10 } },
      { gridIndex: 1, splitNumber: 2, splitLine: { show: false }, axisLine: { show: false }, axisLabel: { color: cssVar('--text-tertiary'), fontSize: 10 } },
    ],
    dataZoom: [
      { type: 'inside', xAxisIndex: [0, 1], start: 70, end: 100 },
      { show: true, xAxisIndex: [0, 1], type: 'slider', bottom: 4, height: 18, start: 70, end: 100, backgroundColor: cssVar('--bg-tertiary'), fillerColor: cssVar('--brand-soft'), borderColor: cssVar('--border-primary'), handleStyle: { color: brand } },
    ],
    series: [
      {
        name: 'KLine', type: 'candlestick', data: candles, xAxisIndex: 0, yAxisIndex: 0,
        itemStyle: { color: upColor, color0: downColor, borderColor: upColor, borderColor0: downColor },
        markPoint: signalMarkers,
      },
      { name: 'MA5', type: 'line', data: ma(5), xAxisIndex: 0, yAxisIndex: 0, smooth: true, showSymbol: false, lineStyle: { color: brand, width: 1 } },
      { name: 'MA10', type: 'line', data: ma(10), xAxisIndex: 0, yAxisIndex: 0, smooth: true, showSymbol: false, lineStyle: { color: warning, width: 1 } },
      { name: 'MA20', type: 'line', data: ma(20), xAxisIndex: 0, yAxisIndex: 0, smooth: true, showSymbol: false, lineStyle: { color: textSecondary, width: 1 } },
      { name: 'Volume', type: 'bar', data: volumes, xAxisIndex: 1, yAxisIndex: 1 },
    ],
  })
}

function renderMACD() {
  if (!data.value?.indicator_tail?.macd) return
  const macd = data.value.indicator_tail.macd
  const bars = data.value.indicator_tail.bars || []
  const dates = bars.map((b) => b.date)
  if (!macdChart) macdChart = initChart(macdEl.value)
  if (!macdChart) return

  const brand = cssVar('--brand')
  const warning = cssVar('--warning')
  const up = cssVar('--up')
  const down = cssVar('--down')

  macdChart.setOption({
    backgroundColor: 'transparent',
    legend: { data: ['DIF', 'DEA', 'HIST'], textStyle: { color: cssVar('--text-secondary'), fontSize: 11 }, top: 4 },
    tooltip: { trigger: 'axis', backgroundColor: cssVar('--bg-elevated'), borderColor: cssVar('--border-primary'), textStyle: { color: cssVar('--text-primary') } },
    grid: { left: 50, right: 16, top: 30, bottom: 30 },
    xAxis: { type: 'category', data: dates, axisLine: { lineStyle: { color: cssVar('--border-primary') } }, axisLabel: { color: cssVar('--text-tertiary'), fontSize: 10 } },
    yAxis: { scale: true, axisLine: { show: false }, splitLine: { lineStyle: { color: cssVar('--border-secondary'), type: 'dashed' } }, axisLabel: { color: cssVar('--text-tertiary'), fontSize: 10 } },
    series: [
      { name: 'DIF', type: 'line', data: macd.dif, smooth: true, showSymbol: false, lineStyle: { color: brand, width: 1 } },
      { name: 'DEA', type: 'line', data: macd.dea, smooth: true, showSymbol: false, lineStyle: { color: warning, width: 1 } },
      {
        name: 'HIST', type: 'bar', data: macd.hist,
        itemStyle: {
          color: (params: any) => (params.value >= 0 ? up : down),
        },
      },
    ],
  })
}

function renderKDJ() {
  if (!data.value?.indicator_tail?.kdj) return
  const kdj = data.value.indicator_tail.kdj
  const bars = data.value.indicator_tail.bars || []
  const dates = bars.map((b) => b.date)
  if (!kdjChart) kdjChart = initChart(kdjEl.value)
  if (!kdjChart) return

  const brand = cssVar('--brand')
  const warning = cssVar('--warning')
  const textSecondary = cssVar('--text-secondary')

  kdjChart.setOption({
    backgroundColor: 'transparent',
    legend: { data: ['K', 'D', 'J'], textStyle: { color: cssVar('--text-secondary'), fontSize: 11 }, top: 4 },
    tooltip: { trigger: 'axis', backgroundColor: cssVar('--bg-elevated'), borderColor: cssVar('--border-primary'), textStyle: { color: cssVar('--text-primary') } },
    grid: { left: 50, right: 16, top: 30, bottom: 30 },
    xAxis: { type: 'category', data: dates, axisLine: { lineStyle: { color: cssVar('--border-primary') } }, axisLabel: { color: cssVar('--text-tertiary'), fontSize: 10 } },
    yAxis: { scale: true, axisLine: { show: false }, splitLine: { lineStyle: { color: cssVar('--border-secondary'), type: 'dashed' } }, axisLabel: { color: cssVar('--text-tertiary'), fontSize: 10 } },
    series: [
      { name: 'K', type: 'line', data: kdj.k, smooth: true, showSymbol: false, lineStyle: { color: brand, width: 1 } },
      { name: 'D', type: 'line', data: kdj.d, smooth: true, showSymbol: false, lineStyle: { color: warning, width: 1 } },
      { name: 'J', type: 'line', data: kdj.j, smooth: true, showSymbol: false, lineStyle: { color: textSecondary, width: 1 } },
    ],
  })
}

function renderRSI() {
  if (!data.value?.indicator_tail?.rsi14) return
  const rsi = data.value.indicator_tail.rsi14
  const bars = data.value.indicator_tail.bars || []
  const dates = bars.map((b) => b.date)
  if (!rsiChart) rsiChart = initChart(rsiEl.value)
  if (!rsiChart) return

  const ref70 = dates.map(() => 70)
  const ref30 = dates.map(() => 30)
  const brand = cssVar('--brand')
  const up = cssVar('--up')
  const down = cssVar('--down')

  rsiChart.setOption({
    backgroundColor: 'transparent',
    legend: { data: ['RSI', '超买线', '超卖线'], textStyle: { color: cssVar('--text-secondary'), fontSize: 11 }, top: 4 },
    tooltip: { trigger: 'axis', backgroundColor: cssVar('--bg-elevated'), borderColor: cssVar('--border-primary'), textStyle: { color: cssVar('--text-primary') } },
    grid: { left: 50, right: 16, top: 30, bottom: 30 },
    xAxis: { type: 'category', data: dates, axisLine: { lineStyle: { color: cssVar('--border-primary') } }, axisLabel: { color: cssVar('--text-tertiary'), fontSize: 10 } },
    yAxis: { min: 0, max: 100, axisLine: { show: false }, splitLine: { lineStyle: { color: cssVar('--border-secondary'), type: 'dashed' } }, axisLabel: { color: cssVar('--text-tertiary'), fontSize: 10 } },
    series: [
      { name: 'RSI', type: 'line', data: rsi, smooth: true, showSymbol: false, lineStyle: { color: brand, width: 1 } },
      { name: '超买线', type: 'line', data: ref70, showSymbol: false, lineStyle: { color: up, width: 1, type: 'dashed' } },
      { name: '超卖线', type: 'line', data: ref30, showSymbol: false, lineStyle: { color: down, width: 1, type: 'dashed' } },
    ],
  })
}

function buildSignalMarkers(
  bars: OhlcBar[],
  signals: SignalSummary[],
): { data: Array<{ coord: [string, number]; symbol: string; symbolSize: number; itemStyle: { color: string } }> } {
  const data: Array<{ coord: [string, number]; symbol: string; symbolSize: number; itemStyle: { color: string } }> = []
  for (const sig of signals) {
    if (sig.source !== 'indicator') continue
    if (sig.index < 0 || sig.index >= bars.length) continue
    const bar = bars[sig.index]
    const isBullish = sig.direction === 'bullish'
    data.push({
      coord: [bar.date, isBullish ? bar.high : bar.low],
      symbol: 'triangle',
      symbolSize: 8,
      itemStyle: { color: isBullish ? cssVar('--down') : cssVar('--up') }, // A 股红绿反转
    })
  }
  return { data }
}

const scoreClass = computed(() => {
  const s = data.value?.composite_score || 0
  if (s > 30) return 'up'
  if (s < -30) return 'down'
  return 'flat'
})

const recMeta = computed(() => {
  const r = data.value?.recommendation
  switch (r) {
    case 'buy':
      return { label: recommendationLabel('buy'), cls: 'up' }
    case 'sell':
      return { label: recommendationLabel('sell'), cls: 'down' }
    case 'hold':
      return { label: recommendationLabel('hold'), cls: 'flat' }
    default:
      return { label: '—', cls: 'flat' }
  }
})

const bullishSignals = computed(() => data.value?.signals.filter((s) => s.direction === 'bullish') || [])
const bearishSignals = computed(() => data.value?.signals.filter((s) => s.direction === 'bearish') || [])

const sortedPatterns = computed(() =>
  (data.value?.patterns || []).slice().sort((a, b) => b.strength - a.strength),
)

onBeforeUnmount(() => {
  klineChart?.dispose()
  macdChart?.dispose()
  kdjChart?.dispose()
  rsiChart?.dispose()
})
</script>

<template>
  <div class="page page-shell">
    <!-- 顶 bar：标题 + 综合分 hero + 建议 -->
    <header
      v-if="data"
      class="topbar"
      :class="`dir-${scoreClass}`"
    >
      <div>
        <div class="hero-eyebrow">RESEARCH DESK</div>
        <h1 class="page-title">
          技术分析
        </h1>
        <p class="muted mono">
          {{ data.ts_code }} · {{ data.trade_date }}
        </p>
      </div>
      <div
        class="hero-score"
        :class="scoreClass"
      >
        <div class="hero-num mono">
          {{ data.composite_score.toFixed(0) }}
        </div>
        <div class="hero-label">
          综合分
        </div>
      </div>
      <div class="hero-rec">
        <span
          class="rec-pill"
          :class="recMeta.cls"
        >{{ recMeta.label }}</span>
        <div
          v-if="data.last_close != null"
          class="hero-close muted"
        >
          收盘 ¥{{ data.last_close.toFixed(2) }}
        </div>
      </div>
      <div class="counts">
        <div class="count-item up">
          <div class="count-num mono">
            {{ bullishSignals.length }}
          </div>
          <div class="count-label">
            看多
          </div>
        </div>
        <div class="count-item down">
          <div class="count-num mono">
            {{ bearishSignals.length }}
          </div>
          <div class="count-label">
            看空
          </div>
        </div>
        <div class="count-item flat">
          <div class="count-num mono">
            {{ data.patterns.length }}
          </div>
          <div class="count-label">
            形态
          </div>
        </div>
      </div>
    </header>

    <div
      v-if="loading"
      class="empty"
    >
      加载中…
    </div>

    <!-- K 线主图 -->
    <section
      v-if="data"
      class="panel"
    >
      <div class="panel-head">
        <h2 class="panel-title">
          日 K · 含 MA5/10/20
        </h2>
        <span class="muted">含信号 marker</span>
      </div>
      <div
        ref="klineEl"
        class="chart-canvas chart-kline"
      />
    </section>

    <section
      v-if="data"
      class="panel"
    >
      <div class="panel-head">
        <h2 class="panel-title">
          MACD
        </h2>
      </div>
      <div
        ref="macdEl"
        class="chart-canvas chart-sub"
      />
    </section>

    <section
      v-if="data"
      class="panel"
    >
      <div class="panel-head">
        <h2 class="panel-title">
          KDJ
        </h2>
      </div>
      <div
        ref="kdjEl"
        class="chart-canvas chart-sub"
      />
    </section>

    <section
      v-if="data"
      class="panel"
    >
      <div class="panel-head">
        <h2 class="panel-title">
          RSI 14
        </h2>
      </div>
      <div
        ref="rsiEl"
        class="chart-canvas chart-sub"
      />
    </section>

    <!-- 形态识别 -->
    <section
      v-if="data && sortedPatterns.length > 0"
      class="panel"
    >
      <div class="panel-head">
        <h2 class="panel-title">
          形态识别
        </h2>
        <span class="muted">{{ sortedPatterns.length }} 项</span>
      </div>
      <div class="pattern-list">
        <div
          v-for="(p, idx) in sortedPatterns"
          :key="idx"
          class="pattern-row"
        >
          <span
            class="dir-badge"
            :class="p.direction === 'bullish' ? 'up' : p.direction === 'bearish' ? 'down' : 'flat'"
          >
            {{ signalLabel(p.type) }}
          </span>
          <div class="pattern-strength">
            <div class="bar-track">
              <div
                class="bar-fill"
                :class="p.direction === 'bullish' ? 'up' : p.direction === 'bearish' ? 'down' : 'flat'"
                :style="{ width: `${(p.strength * 100).toFixed(0)}%` }"
              />
            </div>
            <span class="strength-num mono">{{ (p.strength * 100).toFixed(0) }}%</span>
          </div>
          <div
            v-if="p.note"
            class="pattern-note muted"
          >
            {{ p.note }}
          </div>
        </div>
      </div>
    </section>

    <!-- 近期信号 -->
    <section
      v-if="data && data.signals.length > 0"
      class="panel"
    >
      <div class="panel-head">
        <h2 class="panel-title">
          近期信号
        </h2>
        <span class="muted">{{ data.signals.length }} 条</span>
      </div>
      <div class="signal-table">
        <div class="t-head">
          <div>类型</div>
          <div>方向</div>
          <div>强度</div>
          <div>备注</div>
        </div>
        <div
          v-for="(s, i) in data.signals"
          :key="i"
          class="t-row"
        >
          <div>{{ signalLabel(s.type) }}</div>
          <div>
            <span
              class="dir-badge"
              :class="directionTagType(s.direction)"
            >
              {{ s.direction }}
            </span>
          </div>
          <div class="strength-cell">
            <div class="bar-track">
              <div
                class="bar-fill"
                :class="s.direction === 'bullish' ? 'up' : s.direction === 'bearish' ? 'down' : 'flat'"
                :style="{ width: `${(s.strength * 100).toFixed(0)}%` }"
              />
            </div>
            <span class="strength-num mono">{{ (s.strength * 100).toFixed(0) }}%</span>
          </div>
          <div class="muted">
            {{ s.note || '—' }}
          </div>
        </div>
      </div>
    </section>

    <div
      v-if="!loading && !data"
      class="empty"
    >
      输入股票代码开始分析
    </div>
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
  display: flex;
  align-items: center;
  gap: var(--space-5);
  padding: var(--space-4) var(--space-5);
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  border-left: 4px solid var(--border-primary);
  transition: border-left-color var(--transition-base);
}
.topbar.dir-up {
  border-left-color: var(--up);
}
.topbar.dir-down {
  border-left-color: var(--down);
}
.topbar > div:first-child {
  flex: 1;
}
.hero-eyebrow {
  margin-bottom: var(--space-2);
  color: var(--brand-teal, var(--brand));
  font-size: var(--font-xs);
  font-weight: 700;
  letter-spacing: 0.12em;
}
.page-title {
  font-size: var(--font-xl);
  font-weight: 600;
  margin: 0 0 2px;
}

.hero-score {
  text-align: center;
  padding: var(--space-2) var(--space-4);
  border-left: 1px solid var(--border-primary);
  border-right: 1px solid var(--border-primary);
}
.hero-num {
  font-size: 48px;
  font-weight: 700;
  line-height: 1;
  font-variant-numeric: tabular-nums;
}
.hero-num.up { color: var(--up); }
.hero-num.down { color: var(--down); }
.hero-num.flat { color: var(--text-primary); }
.hero-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
  margin-top: 4px;
}

.hero-rec {
  text-align: center;
  display: flex;
  flex-direction: column;
  gap: 4px;
  align-items: center;
}
.rec-pill {
  display: inline-block;
  padding: 4px 12px;
  border-radius: var(--radius-sm);
  font-size: var(--font-md);
  font-weight: 500;
}
.rec-pill.up {
  background: var(--up-soft);
  color: var(--up);
}
.rec-pill.down {
  background: var(--down-soft);
  color: var(--down);
}
.rec-pill.flat {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
}
.hero-close {
  font-size: var(--font-sm);
  font-family: var(--font-mono);
}

.counts {
  display: flex;
  gap: var(--space-4);
  margin-left: auto;
}
.count-item {
  text-align: center;
  padding: 0 var(--space-3);
}
.count-num {
  font-size: var(--font-xl);
  font-weight: 700;
  line-height: 1;
}
.count-item.up .count-num { color: var(--up); }
.count-item.down .count-num { color: var(--down); }
.count-item.flat .count-num { color: var(--text-secondary); }
.count-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
  margin-top: 2px;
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

.chart-canvas {
  width: 100%;
}
.chart-kline {
  height: 420px;
}
.chart-sub {
  height: 200px;
}

.pattern-list {
  padding: var(--space-3) var(--space-5);
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}
.pattern-row {
  display: grid;
  grid-template-columns: 200px 240px 1fr;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-2) 0;
  border-bottom: 1px solid var(--border-secondary);
}
.pattern-row:last-child {
  border-bottom: none;
}
.pattern-strength {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}
.pattern-note {
  font-size: var(--font-sm);
}

.bar-track {
  flex: 1;
  height: 6px;
  background: var(--bg-tertiary);
  border-radius: 3px;
  overflow: hidden;
}
.bar-fill {
  height: 100%;
  border-radius: 3px;
}
.bar-fill.up { background: var(--up); }
.bar-fill.down { background: var(--down); }
.bar-fill.flat { background: var(--text-tertiary); }
.strength-num {
  font-size: var(--font-xs);
  color: var(--text-secondary);
  min-width: 36px;
  text-align: right;
}

.signal-table {
  display: flex;
  flex-direction: column;
}
.t-head,
.t-row {
  display: grid;
  grid-template-columns: 1.5fr 80px 240px 1fr;
  align-items: center;
  gap: var(--space-3);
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
}
.t-row:last-child {
  border-bottom: none;
}
.strength-cell {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}
.dir-badge {
  display: inline-block;
  padding: 1px 8px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  font-weight: 500;
  text-transform: lowercase;
}
.dir-badge.up,
.dir-badge.success {
  background: var(--up-soft);
  color: var(--up);
}
.dir-badge.down,
.dir-badge.danger {
  background: var(--down-soft);
  color: var(--down);
}
.dir-badge.flat,
.dir-badge.info,
.dir-badge.warning {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
}

.empty {
  padding: var(--space-8);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
}

@media (max-width: 900px) {
  .topbar {
    flex-wrap: wrap;
  }
  .hero-score {
    border: none;
  }
  .counts {
    margin-left: 0;
  }
}
</style>
