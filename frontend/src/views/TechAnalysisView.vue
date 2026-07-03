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
  TitleComponent,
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

// ECharts tree-shaken registration. Importing the whole `echarts`
// package would bloat the bundle; cherry-pick only what we use.
echarts.use([
  CandlestickChart,
  LineChart,
  BarChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  DataZoomComponent,
  MarkPointComponent,
  TitleComponent,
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

// -----------------------------------------------------------------------------
// Chart rendering
// -----------------------------------------------------------------------------

function renderAll() {
  if (!data.value?.indicator_tail) return
  renderKline()
  renderMACD()
  renderKDJ()
  renderRSI()
}

function initChart(el: HTMLDivElement | undefined): echarts.ECharts | null {
  if (!el) return null
  const chart = echarts.init(el)
  // Responsive resize on window resize.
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

  const dates = bars.map((b: OhlcBar) => b.date)
  const ohlc = bars.map((b: OhlcBar) => [b.open, b.close, b.low, b.high])

  // Signal markers — bullish (green up arrow) above bar, bearish
  // (red down arrow) below bar. ECharts markPoint uses data coords
  // for candlestick series; the Y value is the high/low of the bar.
  const sigMarkPoints = buildSignalMarkers(bars, data.value.signals)

  klineChart.setOption({
    title: { text: 'K 线 + MA + BOLL', left: 'center', textStyle: { fontSize: 13 } },
    tooltip: { trigger: 'axis', axisPointer: { type: 'cross' } },
    legend: { data: ['K线', 'MA5', 'MA10', 'MA20', 'BOLL上', 'BOLL中', 'BOLL下'], top: 24 },
    grid: { left: 50, right: 50, top: 60, bottom: 60 },
    xAxis: { type: 'category', data: dates, boundaryGap: false },
    yAxis: { scale: true },
    dataZoom: [
      { type: 'inside', start: 60, end: 100 },
      { type: 'slider', start: 60, end: 100, height: 20, bottom: 10 },
    ],
    series: [
      {
        name: 'K线',
        type: 'candlestick',
        data: ohlc,
        itemStyle: {
          color: '#ef232a',
          color0: '#14b143',
          borderColor: '#ef232a',
          borderColor0: '#14b143',
        },
        markPoint: sigMarkPoints,
      },
      {
        name: 'MA5',
        type: 'line',
        data: tail.ma5,
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#ff9800' },
      },
      {
        name: 'MA10',
        type: 'line',
        data: tail.ma10,
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#2196f3' },
      },
      {
        name: 'MA20',
        type: 'line',
        data: tail.ma20,
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#9c27b0' },
      },
      {
        name: 'BOLL上',
        type: 'line',
        data: tail.boll?.up || [],
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#607d8b', type: 'dashed' },
      },
      {
        name: 'BOLL中',
        type: 'line',
        data: tail.boll?.mid || [],
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#607d8b' },
      },
      {
        name: 'BOLL下',
        type: 'line',
        data: tail.boll?.dn || [],
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#607d8b', type: 'dashed' },
      },
    ],
  })
}

function renderMACD() {
  if (!data.value?.indicator_tail) return
  const tail = data.value.indicator_tail
  if (!macdChart) macdChart = initChart(macdEl.value)
  if (!macdChart) return

  const dates = (tail.bars || []).map((b) => b.date)
  macdChart.setOption({
    title: { text: 'MACD (12/26/9)', left: 'center', textStyle: { fontSize: 13 } },
    tooltip: { trigger: 'axis' },
    legend: { data: ['DIF', 'DEA', 'HIST'], top: 24 },
    grid: { left: 50, right: 30, top: 60, bottom: 30 },
    xAxis: { type: 'category', data: dates },
    yAxis: { scale: true },
    series: [
      {
        name: 'DIF',
        type: 'line',
        data: tail.macd?.dif || [],
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#ff5722' },
      },
      {
        name: 'DEA',
        type: 'line',
        data: tail.macd?.dea || [],
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#2196f3' },
      },
      {
        name: 'HIST',
        type: 'bar',
        data: tail.macd?.hist || [],
        itemStyle: {
          color: (params: any) => (params.value >= 0 ? '#ef5350' : '#26a69a'),
        },
      },
    ],
  })
}

function renderKDJ() {
  if (!data.value?.indicator_tail) return
  const tail = data.value.indicator_tail
  if (!kdjChart) kdjChart = initChart(kdjEl.value)
  if (!kdjChart) return

  const dates = (tail.bars || []).map((b) => b.date)
  kdjChart.setOption({
    title: { text: 'KDJ (9, 2, 2)', left: 'center', textStyle: { fontSize: 13 } },
    tooltip: { trigger: 'axis' },
    legend: { data: ['K', 'D', 'J'], top: 24 },
    grid: { left: 50, right: 30, top: 60, bottom: 30 },
    xAxis: { type: 'category', data: dates },
    yAxis: { min: 0, max: 100 },
    series: [
      {
        name: 'K',
        type: 'line',
        data: tail.kdj?.k || [],
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#ff9800' },
      },
      {
        name: 'D',
        type: 'line',
        data: tail.kdj?.d || [],
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#2196f3' },
      },
      {
        name: 'J',
        type: 'line',
        data: tail.kdj?.j || [],
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1, color: '#9c27b0' },
      },
    ],
  })
}

function renderRSI() {
  if (!data.value?.indicator_tail) return
  const tail = data.value.indicator_tail
  if (!rsiChart) rsiChart = initChart(rsiEl.value)
  if (!rsiChart) return

  const dates = (tail.bars || []).map((b) => b.date)
  // Build the 70 / 30 reference lines as constant-value series.
  const ref70 = dates.map(() => 70)
  const ref30 = dates.map(() => 30)
  rsiChart.setOption({
    title: { text: 'RSI 14', left: 'center', textStyle: { fontSize: 13 } },
    tooltip: { trigger: 'axis' },
    legend: { data: ['RSI', '超买线', '超卖线'], top: 24 },
    grid: { left: 50, right: 30, top: 60, bottom: 30 },
    xAxis: { type: 'category', data: dates },
    yAxis: { min: 0, max: 100 },
    series: [
      {
        name: 'RSI',
        type: 'line',
        data: tail.rsi14,
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 1.5, color: '#673ab7' },
      },
      {
        name: '超买线',
        type: 'line',
        data: ref70,
        showSymbol: false,
        lineStyle: { width: 1, color: '#ef5350', type: 'dashed' },
      },
      {
        name: '超卖线',
        type: 'line',
        data: ref30,
        showSymbol: false,
        lineStyle: { width: 1, color: '#26a69a', type: 'dashed' },
      },
    ],
  })
}

function buildSignalMarkers(
  bars: OhlcBar[],
  signals: SignalSummary[],
): { data: Array<{ coord: [string, number]; symbol: string; symbolSize: number; itemStyle: { color: string } }> } {
  const data: Array<{ coord: [string, number]; symbol: string; symbolSize: number; itemStyle: { color: string } }> = []
  for (const sig of signals) {
    if (sig.source !== 'indicator') continue // patterns go on a separate card
    if (sig.index < 0 || sig.index >= bars.length) continue
    const bar = bars[sig.index]
    const isBullish = sig.direction === 'bullish'
    data.push({
      coord: [bar.date, isBullish ? bar.high : bar.low],
      symbol: isBullish ? 'triangle' : 'triangle',
      symbolSize: 8,
      itemStyle: {
        color: isBullish ? '#26a69a' : '#ef5350',
      },
    })
  }
  return { data }
}

// -----------------------------------------------------------------------------
// Computed display helpers
// -----------------------------------------------------------------------------

const recPillType = computed<'success' | 'danger' | 'warning'>(() => {
  switch (data.value?.recommendation) {
    case 'buy':
      return 'success'
    case 'sell':
      return 'danger'
    case 'hold':
      return 'warning'
    default:
      return 'warning'
  }
})

const recLabel = computed(() => recommendationLabel(data.value?.recommendation || ''))

const scoreColor = computed(() => {
  const s = data.value?.composite_score || 0
  if (s > 30) return '#26a69a'
  if (s < -30) return '#ef5350'
  return '#ff9800'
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
  <div class="tech-analysis" v-loading="loading">
    <!-- Header / score card -->
    <el-card v-if="data" class="score-card" shadow="never">
      <div class="header-row">
        <div class="title-block">
          <div class="ts-code">{{ data.ts_code }}</div>
          <div class="trade-date">{{ data.trade_date }}</div>
        </div>
        <div class="score-block">
          <div class="score-num" :style="{ color: scoreColor }">
            {{ data.composite_score.toFixed(0) }}
          </div>
          <div class="score-label">综合分 (-100 ~ +100)</div>
        </div>
        <div class="rec-block">
          <el-tag :type="recPillType" size="large" effect="dark">{{ recLabel }}</el-tag>
          <div class="last-close" v-if="data.last_close != null">
            收盘 ¥{{ data.last_close.toFixed(2) }}
          </div>
        </div>
        <div class="count-block">
          <el-badge :value="bullishSignals.length" type="success">
            <span class="count-label">看多信号</span>
          </el-badge>
          <el-badge :value="bearishSignals.length" type="danger">
            <span class="count-label">看空信号</span>
          </el-badge>
          <el-badge :value="data.patterns.length" type="info">
            <span class="count-label">形态</span>
          </el-badge>
        </div>
      </div>
    </el-card>

    <!-- Charts -->
    <el-card v-if="data" shadow="never" class="chart-card">
      <div ref="klineEl" class="chart-canvas chart-kline"></div>
    </el-card>
    <el-card v-if="data" shadow="never" class="chart-card">
      <div ref="macdEl" class="chart-canvas chart-sub"></div>
    </el-card>
    <el-card v-if="data" shadow="never" class="chart-card">
      <div ref="kdjEl" class="chart-canvas chart-sub"></div>
    </el-card>
    <el-card v-if="data" shadow="never" class="chart-card">
      <div ref="rsiEl" class="chart-canvas chart-sub"></div>
    </el-card>

    <!-- Patterns -->
    <el-card v-if="data && sortedPatterns.length > 0" shadow="never" class="pattern-card">
      <template #header>
        <span>形态识别</span>
      </template>
      <div class="pattern-list">
        <div
          v-for="(p, idx) in sortedPatterns"
          :key="idx"
          class="pattern-item"
        >
          <el-tag :type="directionTagType(p.direction)" effect="plain">
            {{ signalLabel(p.type) }}
          </el-tag>
          <div class="pattern-meta">
            <span>置信度 {{ (p.strength * 100).toFixed(0) }}%</span>
            <span v-if="p.note">{{ p.note }}</span>
          </div>
        </div>
      </div>
    </el-card>

    <!-- Signals -->
    <el-card v-if="data && data.signals.length > 0" shadow="never" class="signal-card">
      <template #header>
        <span>近期信号</span>
      </template>
      <el-table :data="data.signals" stripe size="small" max-height="320">
        <el-table-column label="类型" min-width="160">
          <template #default="{ row }">
            {{ signalLabel(row.type) }}
          </template>
        </el-table-column>
        <el-table-column label="方向" width="80">
          <template #default="{ row }">
            <el-tag :type="directionTagType(row.direction)" size="small">
              {{ row.direction }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="强度" width="100">
          <template #default="{ row }">
            <el-progress
              :percentage="Math.round(row.strength * 100)"
              :stroke-width="8"
              :show-text="false"
              :color="row.direction === 'bullish' ? '#26a69a' : row.direction === 'bearish' ? '#ef5350' : '#909399'"
            />
            <span class="strength-text">{{ (row.strength * 100).toFixed(0) }}%</span>
          </template>
        </el-table-column>
        <el-table-column label="备注" min-width="200">
          <template #default="{ row }">
            <span class="note">{{ row.note || '-' }}</span>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-empty v-if="!loading && !data" description="输入股票代码开始分析" />
  </div>
</template>

<style scoped>
.tech-analysis {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 12px;
}
.score-card {
  width: 100%;
}
.header-row {
  display: flex;
  align-items: center;
  gap: 24px;
  flex-wrap: wrap;
}
.title-block {
  display: flex;
  flex-direction: column;
}
.ts-code {
  font-size: 20px;
  font-weight: 600;
  color: #303133;
}
.trade-date {
  font-size: 12px;
  color: #909399;
  margin-top: 2px;
}
.score-block {
  display: flex;
  flex-direction: column;
  align-items: center;
  min-width: 100px;
}
.score-num {
  font-size: 36px;
  font-weight: 700;
  line-height: 1;
}
.score-label {
  font-size: 11px;
  color: #909399;
  margin-top: 4px;
}
.rec-block {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
}
.last-close {
  font-size: 12px;
  color: #606266;
}
.count-block {
  display: flex;
  gap: 12px;
  margin-left: auto;
}
.count-label {
  font-size: 12px;
  color: #606266;
  margin-left: 4px;
}
.chart-card {
  width: 100%;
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
.pattern-card,
.signal-card {
  width: 100%;
}
.pattern-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.pattern-item {
  display: flex;
  align-items: center;
  gap: 12px;
}
.pattern-meta {
  display: flex;
  gap: 16px;
  font-size: 12px;
  color: #606266;
}
.strength-text {
  margin-left: 6px;
  font-size: 11px;
  color: #909399;
}
.note {
  font-size: 12px;
  color: #606266;
}
</style>