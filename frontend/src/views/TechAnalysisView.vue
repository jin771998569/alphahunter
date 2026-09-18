<script setup lang="ts">
// /tech 技术分析页（G25.1 重设计）。
//
// 无 ts_code 时不再是死空态：顶部常驻远端搜索框（按代码 / 名称，
// 走 /v1/stocks?keyword=），下方给「自选股速览」批量打分表
// （POST /analysis/batch，一次 ≤20 只），点行进入单股分析。
// 带 ts_code 时保留 K线 / MACD / KDJ / RSI / 形态 / 信号面板，
// 新增 days 窗口切换（60/120/250）和 K 线 BOLL 开关。
import { ref, onMounted, watch, onBeforeUnmount, computed, nextTick } from 'vue'
import { useRoute, useRouter } from 'vue-router'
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
  batchTechAnalysis,
  signalLabel,
  directionLabel,
  recommendationLabel,
  type TechAnalysisResult,
  type OhlcBar,
  type SignalSummary,
} from '@/api/tech'
import { fetchStocks, fetchStockDetail } from '@/api/market'
import { listWatchlist } from '@/api/watchlist'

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
const router = useRouter()
const tsCode = computed(() => (route.params.ts_code as string) || '')

// ---------- 股票搜索（远端） ----------
const TSCODE_RE = /^\d{6}\.(SH|SZ|BJ)$/i
interface StockOption {
  ts_code: string
  name: string
}
const searchCode = ref<string | null>(null)
const searchOptions = ref<StockOption[]>([])
const searching = ref(false)

async function remoteSearch(query: string) {
  const q = query.trim()
  if (!q) {
    searchOptions.value = []
    return
  }
  // 完整 ts_code 直接放行，不等 stocks 表查询
  if (TSCODE_RE.test(q)) {
    searchOptions.value = [{ ts_code: q.toUpperCase(), name: '直接分析' }]
    return
  }
  searching.value = true
  try {
    const resp = await fetchStocks({ keyword: q, is_active: 1, limit: 20 })
    searchOptions.value = resp.items.map((s) => ({ ts_code: s.ts_code, name: s.name }))
  } catch {
    // http 拦截器已 toast；下拉静默清空
    searchOptions.value = []
  } finally {
    searching.value = false
  }
}

function onSearchPick(code: string) {
  searchCode.value = null
  if (code) router.push(`/tech/${code}`)
}

// ---------- 单股分析 ----------
const days = ref(60)
const loading = ref(false)
const data = ref<TechAnalysisResult | null>(null)
const bollOn = ref(false)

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

// resize listener 泄漏修复：每个 chart 的清理函数收拢到一起，
// 切换路由 / 重载时统一释放（旧实现只加不减）。
const chartDisposers: Array<() => void> = []

function initChart(el: HTMLDivElement | undefined): echarts.ECharts | null {
  if (!el) return null
  const chart = echarts.init(el, 'dark')
  const onResize = () => chart.resize()
  window.addEventListener('resize', onResize)
  chartDisposers.push(() => {
    window.removeEventListener('resize', onResize)
    chart.dispose()
  })
  return chart
}

function resetCharts() {
  for (const d of chartDisposers) d()
  chartDisposers.length = 0
  klineChart = null
  macdChart = null
  kdjChart = null
  rsiChart = null
}

const load = async () => {
  resetCharts()
  if (!tsCode.value) {
    data.value = null
    return
  }
  loading.value = true
  data.value = null
  try {
    data.value = await getTechAnalysis(tsCode.value, days.value)
    await nextTick()
    renderAll()
  } catch {
    // http 拦截器已 toast，落空态即可
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void load()
  void loadWatchlist()
})
watch(tsCode, load)
watch(days, () => {
  if (tsCode.value) void load()
})
watch(bollOn, () => {
  if (data.value) renderKline()
})

function renderAll() {
  if (!data.value?.indicator_tail) return
  renderKline()
  renderMACD()
  renderKDJ()
  renderRSI()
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

  // BOLL：series 常驻（宽度不变免 merge 残留），开关只切数据
  const boll = tail.boll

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
      ...(boll
        ? [
            { name: 'BOLL中', type: 'line' as const, data: bollOn.value ? boll.mid : [], xAxisIndex: 0, yAxisIndex: 0, showSymbol: false, lineStyle: { color: brand, width: 1, type: 'dashed' as const } },
            { name: 'BOLL上', type: 'line' as const, data: bollOn.value ? boll.up : [], xAxisIndex: 0, yAxisIndex: 0, showSymbol: false, lineStyle: { color: textSecondary, width: 1, type: 'dashed' as const } },
            { name: 'BOLL下', type: 'line' as const, data: bollOn.value ? boll.dn : [], xAxisIndex: 0, yAxisIndex: 0, showSymbol: false, lineStyle: { color: textSecondary, width: 1, type: 'dashed' as const } },
          ]
        : []),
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
          color: (params: { value: number }) => (params.value >= 0 ? up : down),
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

// ---------- 自选股速览（无 ts_code 的落地页） ----------
interface WlRow {
  ts_code: string
  name: string
  score: number | null
  rec: string | null
  bull: number
  bear: number
  patterns: number
  close: number | null
  failed: boolean
}
const wlLoading = ref(false)
const wlRows = ref<WlRow[]>([])
const wlTotal = ref(0)

const wlNote = computed(() => {
  if (wlTotal.value > 20) return `共 ${wlTotal.value} 只，展示前 20`
  return wlTotal.value > 0 ? `共 ${wlTotal.value} 只` : ''
})

async function loadWatchlist() {
  wlLoading.value = true
  try {
    const items = await listWatchlist()
    const seen = new Set<string>()
    const codes: string[] = []
    for (const it of items) {
      if (!seen.has(it.ts_code)) {
        seen.add(it.ts_code)
        codes.push(it.ts_code)
      }
    }
    wlTotal.value = codes.length
    const batch = codes.slice(0, 20) // 后端 batch 上限 20
    if (batch.length === 0) {
      wlRows.value = []
      return
    }

    // 名称逐只补齐（best-effort，拿不到就显示 ts_code）
    const nameMap = new Map<string, string>()
    await Promise.allSettled(
      batch.map(async (c) => {
        const d = await fetchStockDetail(c)
        nameMap.set(c, d.name)
      }),
    )

    const byCode = new Map<string, TechAnalysisResult>()
    const resp = await batchTechAnalysis(batch, 60)
    for (const it of resp.items) byCode.set(it.ts_code, it)

    wlRows.value = batch
      .map((c) => {
        const r = byCode.get(c)
        return {
          ts_code: c,
          name: nameMap.get(c) || c,
          score: r ? r.composite_score : null,
          rec: r ? r.recommendation : null,
          bull: r?.signals?.filter((s) => s.direction === 'bullish').length ?? 0,
          bear: r?.signals?.filter((s) => s.direction === 'bearish').length ?? 0,
          patterns: r?.patterns?.length ?? 0,
          close: r?.last_close ?? null,
          failed: !r,
        }
      })
      .sort((a, b) => (b.score ?? -999) - (a.score ?? -999))
  } catch {
    // http 拦截器已 toast，空态兜底
  } finally {
    wlLoading.value = false
  }
}

function openRow(code: string) {
  router.push(`/tech/${code}`)
}

// ---------- 展示辅助 ----------
const scoreClass = computed(() => {
  const s = data.value?.composite_score || 0
  if (s > 30) return 'up'
  if (s < -30) return 'down'
  return 'flat'
})

function scoreCls(s: number | null): string {
  if (s == null) return 'flat'
  if (s > 30) return 'up'
  if (s < -30) return 'down'
  return 'flat'
}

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

function recText(rec: string | null): string {
  switch (rec) {
    case 'buy':
      return '买入'
    case 'sell':
      return '卖出'
    case 'hold':
      return '持有'
    default:
      return '—'
  }
}

const bullishSignals = computed(() => (data.value?.signals ?? []).filter((s) => s.direction === 'bullish'))
const bearishSignals = computed(() => (data.value?.signals ?? []).filter((s) => s.direction === 'bearish'))

const sortedPatterns = computed(() =>
  (data.value?.patterns ?? []).slice().sort((a, b) => b.strength - a.strength),
)

onBeforeUnmount(resetCharts)
</script>

<template>
  <div class="page page-shell">
    <!-- 顶 bar：标题 + 搜索 + 综合分 hero + 建议 -->
    <header
      class="topbar"
      :class="data ? `dir-${scoreClass}` : ''"
    >
      <div class="tb-id">
        <div class="hero-eyebrow">
          RESEARCH DESK
        </div>
        <h1 class="page-title">
          技术分析
        </h1>
        <p
          v-if="data"
          class="muted mono"
        >
          {{ data.ts_code }} · {{ data.trade_date.slice(0, 10) }}
        </p>
        <p
          v-else
          class="muted"
        >
          按代码或名称搜一只股票，或从下方自选股进入
        </p>
      </div>

      <div class="tb-search">
        <el-select
          v-model="searchCode"
          class="stock-select"
          filterable
          remote
          clearable
          :remote-method="remoteSearch"
          :loading="searching"
          :reserve-keyword="false"
          placeholder="搜索代码 / 名称（600519 / 茅台 / 600519.SH）"
          @change="onSearchPick"
        >
          <el-option
            v-for="o in searchOptions"
            :key="o.ts_code"
            :label="`${o.name} ${o.ts_code}`"
            :value="o.ts_code"
          >
            <span class="opt-name">{{ o.name }}</span>
            <span class="opt-code mono">{{ o.ts_code }}</span>
          </el-option>
        </el-select>
        <el-radio-group
          v-if="data"
          v-model="days"
          size="small"
        >
          <el-radio-button :value="60">
            60日
          </el-radio-button>
          <el-radio-button :value="120">
            120日
          </el-radio-button>
          <el-radio-button :value="250">
            250日
          </el-radio-button>
        </el-radio-group>
      </div>

      <template v-if="data">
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
              {{ data.patterns?.length ?? 0 }}
            </div>
            <div class="count-label">
              形态
            </div>
          </div>
        </div>
      </template>
    </header>

    <!-- 自选股速览：仅落地态展示 -->
    <section
      v-if="!tsCode"
      class="panel"
    >
      <div class="panel-head">
        <h2 class="panel-title">
          自选股速览
        </h2>
        <span class="muted">{{ wlNote || '按综合分排序，点击行进入单股分析' }}</span>
      </div>
      <div
        v-if="wlLoading"
        class="empty"
      >
        正在批量分析自选股…
      </div>
      <div
        v-else-if="wlRows.length === 0"
        class="empty"
      >
        自选股为空——先在上方搜索一只股票，或到「个股详情」页添加自选。
      </div>
      <div
        v-else
        class="wl-table"
      >
        <div class="t-head">
          <div>名称</div>
          <div>代码</div>
          <div>综合分</div>
          <div>建议</div>
          <div>看多</div>
          <div>看空</div>
          <div>形态</div>
          <div>收盘</div>
        </div>
        <div
          v-for="row in wlRows"
          :key="row.ts_code"
          class="t-row"
          @click="openRow(row.ts_code)"
        >
          <div class="wl-name">
            {{ row.name }}
          </div>
          <div class="mono muted">
            {{ row.ts_code }}
          </div>
          <div>
            <span
              class="mono score-num"
              :class="scoreCls(row.score)"
            >{{ row.score != null ? Math.round(row.score) : '—' }}</span>
          </div>
          <div>
            <span
              class="dir-badge"
              :class="scoreCls(row.score)"
            >{{ recText(row.rec) }}</span>
          </div>
          <div class="mono up">
            {{ row.failed ? '—' : row.bull }}
          </div>
          <div class="mono down">
            {{ row.failed ? '—' : row.bear }}
          </div>
          <div class="mono muted">
            {{ row.failed ? '—' : row.patterns }}
          </div>
          <div class="mono">
            {{ row.close != null ? `¥${row.close.toFixed(2)}` : '—' }}
          </div>
        </div>
      </div>
    </section>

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
        <div class="panel-actions">
          <el-switch
            v-if="data.indicator_tail?.boll"
            v-model="bollOn"
            size="small"
            active-text="BOLL"
          />
          <span class="muted">含信号标注</span>
        </div>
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
      v-if="data && (data.signals?.length ?? 0) > 0"
      class="panel"
    >
      <div class="panel-head">
        <h2 class="panel-title">
          近期信号
        </h2>
        <span class="muted">{{ data.signals?.length ?? 0 }} 条</span>
      </div>
      <div class="signal-table">
        <div class="t-head">
          <div>类型</div>
          <div>来源</div>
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
            <span class="dir-badge flat">{{ s.source === 'pattern' ? '形态' : '指标' }}</span>
          </div>
          <div>
            <span
              class="dir-badge"
              :class="s.direction === 'bullish' ? 'up' : s.direction === 'bearish' ? 'down' : 'flat'"
            >
              {{ directionLabel(s.direction) }}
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
      v-if="!loading && tsCode && !data"
      class="empty"
    >
      没有拿到 {{ tsCode }} 的分析结果——确认代码格式（如 000001.SZ）后重试。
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
  flex-wrap: wrap;
}
.topbar.dir-up {
  border-left-color: var(--up);
}
.topbar.dir-down {
  border-left-color: var(--down);
}
.tb-id {
  flex: 1;
  min-width: 220px;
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

.tb-search {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}
.stock-select {
  width: 320px;
}
.opt-name {
  margin-right: 8px;
}
.opt-code {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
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
.panel-actions {
  display: flex;
  align-items: center;
  gap: var(--space-3);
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

/* 自选股速览 */
.wl-table {
  display: flex;
  flex-direction: column;
}
.wl-table .t-head,
.wl-table .t-row {
  grid-template-columns: 1.6fr 1.2fr 90px 80px 60px 60px 60px 90px;
}
.wl-table .t-row {
  cursor: pointer;
}
.wl-table .t-row:hover {
  background: var(--bg-tertiary);
}
.wl-name {
  font-weight: 500;
}
.score-num {
  font-weight: 600;
}
.score-num.up { color: var(--up); }
.score-num.down { color: var(--down); }
.score-num.flat { color: var(--text-secondary); }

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
  grid-template-columns: 1.5fr 90px 80px 240px 1fr;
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
}
.dir-badge.up {
  background: var(--up-soft);
  color: var(--up);
}
.dir-badge.down {
  background: var(--down-soft);
  color: var(--down);
}
.dir-badge.flat {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
}
.up { color: var(--up); }
.down { color: var(--down); }

.empty {
  padding: var(--space-8);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
}

@media (max-width: 900px) {
  .hero-score {
    border: none;
  }
  .stock-select {
    width: 240px;
  }
  .wl-table .t-head,
  .wl-table .t-row {
    grid-template-columns: 1.4fr 1fr 70px 70px 50px 50px 70px;
  }
}
</style>
