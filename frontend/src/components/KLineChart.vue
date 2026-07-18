<!--
  KLineChart - TradingView lightweight-charts 包装组件 (Phase G15.6)

  重写自 G15 ECharts 实现（600 行）→ lightweight-charts v5（~200 行）。
  - 渲染：HTML5 canvas（TV 同款渲染管线），性能优于 ECharts SVG
  - 交互：滚轮缩放 / 拖拽平移 / crosshair tooltip 都是 native
  - 主题：CSS variables 读 G15 tokens，dark/light 自动跟随
  - 自带：MA5/10/20 line + Volume histogram 在主图下方

  数据契约（继承自 frontend/src/api/market.ts KLinePoint）：
  - trade_date  YYYY-MM-DD（daily）
  - trade_time  ISO 8601（30m 周期）
  - open / high / low / close / vol  数字或 null
-->
<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  createChart,
  CandlestickSeries,
  HistogramSeries,
  LineSeries,
  CrosshairMode,
  type IChartApi,
  type ISeriesApi,
  type Time,
  type UTCTimestamp,
} from 'lightweight-charts'

interface KLinePoint {
  trade_date?: string
  trade_time?: string
  open: number | null
  high: number | null
  low: number | null
  close: number | null
  pre_close: number | null
  vol: number | null
}

interface Props {
  data: KLinePoint[]
  height?: number
}

const props = withDefaults(defineProps<Props>(), {
  height: 360,
})

const container = ref<HTMLDivElement | null>(null)
let chart: IChartApi | null = null
let candleSeries: ISeriesApi<'Candlestick'> | null = null
let ma5Series: ISeriesApi<'Line'> | null = null
let ma10Series: ISeriesApi<'Line'> | null = null
let ma20Series: ISeriesApi<'Line'> | null = null
let volSeries: ISeriesApi<'Histogram'> | null = null
let resizeObserver: ResizeObserver | null = null

// ---------------------------------------------------------------------------
// theme helpers — 读 G15 design tokens（dark/light 自动跟随）
// ---------------------------------------------------------------------------

function cssVar(name: string, fallback = ''): string {
  if (typeof window === 'undefined') return fallback
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback
}

interface ThemeSnapshot {
  text: string
  textSub: string
  textMuted: string
  border: string
  borderSub: string
  up: string
  down: string
  brand: string
  warning: string
  bg: string
}

function snapshotTheme(): ThemeSnapshot {
  return {
    text: cssVar('--text-primary', '#e8eaed'),
    textSub: cssVar('--text-secondary', '#9aa0a6'),
    textMuted: cssVar('--text-tertiary', '#5f6368'),
    border: cssVar('--border-primary', '#2a2f3a'),
    borderSub: cssVar('--border-secondary', '#1f242e'),
    up: cssVar('--up', '#f6465d'),
    down: cssVar('--down', '#2cbd7c'),
    brand: cssVar('--brand', '#5b8def'),
    warning: cssVar('--warning', '#f5a623'),
    bg: 'transparent',
  }
}

// ---------------------------------------------------------------------------
// data normalization
// ---------------------------------------------------------------------------

function toTime(p: KLinePoint): Time | null {
  if (p.trade_time) {
    // 30m: trade_time 形如 "2024-01-02 09:30:00" → unix seconds
    const ts = Date.parse(p.trade_time.replace(' ', 'T') + 'Z')
    if (!Number.isNaN(ts)) return Math.floor(ts / 1000) as UTCTimestamp
  }
  if (p.trade_date) {
    // daily: "2024-01-02" → BusinessDay 时间对象
    const m = p.trade_date.match(/^(\d{4})-(\d{2})-(\d{2})$/)
    if (m) {
      return {
        year: Number(m[1]),
        month: Number(m[2]),
        day: Number(m[3]),
      } as Time
    }
  }
  return null
}

interface CandleData {
  time: Time
  open: number
  high: number
  low: number
  close: number
}

type CandlePoint = CandleData

function buildCandleData(data: KLinePoint[]): CandleData[] {
  const out: CandleData[] = []
  for (const p of data) {
    const t = toTime(p)
    if (!t || p.open == null || p.high == null || p.low == null || p.close == null) continue
    out.push({ time: t, open: p.open, high: p.high, low: p.low, close: p.close })
  }
  // lightweight-charts 要求严格升序 + 唯一 time
  out.sort((a, b) => (timeToSortable(a.time) < timeToSortable(b.time) ? -1 : 1))
  return dedupByTime(out)
}

function timeToSortable(t: Time): number {
  if (typeof t === 'number') return t
  if (typeof t === 'string') return Date.parse(t) / 1000
  // BusinessDay
  return Date.UTC(t.year, t.month - 1, t.day) / 1000
}

function dedupByTime<T extends { time: Time }>(arr: T[]): T[] {
  const seen = new Set<string>()
  const out: T[] = []
  for (const item of arr) {
    const key = typeof item.time === 'object' ? JSON.stringify(item.time) : String(item.time)
    if (seen.has(key)) continue
    seen.add(key)
    out.push(item)
  }
  return out
}

function ma(values: number[], n: number): Array<number | null> {
  const out: Array<number | null> = []
  for (let i = 0; i < values.length; i++) {
    if (i < n - 1) {
      out.push(null)
      continue
    }
    let sum = 0
    for (let j = i - n + 1; j <= i; j++) sum += values[j]
    out.push(sum / n)
  }
  return out
}

function buildMaData(candles: CandleData[], n: number, series: ISeriesApi<'Line'> | null) {
  if (!series) return
  const closes = candles.map((c) => c.close)
  const maArr = ma(closes, n)
  const data: Array<{ time: Time; value: number }> = []
  for (let i = 0; i < candles.length; i++) {
    if (maArr[i] != null) data.push({ time: candles[i].time, value: maArr[i] as number })
  }
  series.setData(data)
}

function buildVolData(candles: CandlePoint[], volumes: Array<number | null>) {
  if (!volSeries) return
  const data: Array<{ time: Time; value: number; color: string }> = []
  for (let i = 0; i < candles.length; i++) {
    const v = volumes[i]
    if (v == null) continue
    const c = candles[i]
    const up = c.close >= c.open
    data.push({ time: c.time, value: v, color: up ? cssVar('--up-soft', 'rgba(246,70,93,0.5)') : cssVar('--down-soft', 'rgba(44,189,124,0.5)') })
  }
  volSeries.setData(data)
}

// ---------------------------------------------------------------------------
// chart lifecycle
// ---------------------------------------------------------------------------

function applyTheme(theme: ThemeSnapshot) {
  if (!chart) return
  chart.applyOptions({
    layout: {
      background: { color: theme.bg },
      textColor: theme.textSub,
    },
    grid: {
      vertLines: { color: theme.borderSub },
      horzLines: { color: theme.borderSub },
    },
    rightPriceScale: { borderColor: theme.border },
    timeScale: { borderColor: theme.border },
    crosshair: {
      mode: CrosshairMode.Normal,
      vertLine: { color: theme.brand, width: 1, style: 3, labelBackgroundColor: theme.brand },
      horzLine: { color: theme.brand, width: 1, style: 3, labelBackgroundColor: theme.brand },
    },
  })
  candleSeries?.applyOptions({
    upColor: theme.up,
    downColor: theme.down,
    borderUpColor: theme.up,
    borderDownColor: theme.down,
    wickUpColor: theme.up,
    wickDownColor: theme.down,
  })
  ma5Series?.applyOptions({ color: theme.brand, lineWidth: 1 })
  ma10Series?.applyOptions({ color: theme.warning, lineWidth: 1 })
  ma20Series?.applyOptions({ color: theme.textSub, lineWidth: 1 })
}

function initChart() {
  if (!container.value) return
  const theme = snapshotTheme()
  chart = createChart(container.value, {
    autoSize: true,
    layout: {
      background: { color: theme.bg },
      textColor: theme.textSub,
      fontFamily: 'var(--font-mono, ui-monospace, monospace)',
      fontSize: 11,
    },
    grid: {
      vertLines: { color: theme.borderSub },
      horzLines: { color: theme.borderSub },
    },
    rightPriceScale: { borderColor: theme.border, scaleMargins: { top: 0.1, bottom: 0.25 } },
    timeScale: {
      borderColor: theme.border,
      timeVisible: true,
      secondsVisible: false,
      rightOffset: 4,
      barSpacing: 6,
    },
    crosshair: { mode: CrosshairMode.Normal },
    handleScroll: { mouseWheel: true, pressedMouseMove: true, horzTouchDrag: true, vertTouchDrag: false },
    handleScale: { axisPressedMouseMove: true, mouseWheel: true, pinch: true },
  })

  candleSeries = chart.addSeries(CandlestickSeries, {
    upColor: theme.up,
    downColor: theme.down,
    borderUpColor: theme.up,
    borderDownColor: theme.down,
    wickUpColor: theme.up,
    wickDownColor: theme.down,
    priceFormat: { type: 'price', precision: 2, minMove: 0.01 },
  })

  ma5Series = chart.addSeries(LineSeries, {
    color: theme.brand,
    lineWidth: 1,
    priceLineVisible: false,
    lastValueVisible: false,
    title: 'MA5',
  })
  ma10Series = chart.addSeries(LineSeries, {
    color: theme.warning,
    lineWidth: 1,
    priceLineVisible: false,
    lastValueVisible: false,
    title: 'MA10',
  })
  ma20Series = chart.addSeries(LineSeries, {
    color: theme.textSub,
    lineWidth: 1,
    priceLineVisible: false,
    lastValueVisible: false,
    title: 'MA20',
  })

  volSeries = chart.addSeries(HistogramSeries, {
    priceFormat: { type: 'volume' },
    priceScaleId: 'volume',
    color: theme.up,
  })
  // 把 volume pane 压到主图下方 20% 高度
  volSeries.priceScale().applyOptions({
    scaleMargins: { top: 0.82, bottom: 0 },
  })

  // 图例（MA labels）— lightweight-charts v5 的 series title 会自动渲染在 last value
  // 这里再做一次 setData 触发重绘
  setAllData()
}

function setAllData() {
  if (!chart || !candleSeries) return
  const candles = buildCandleData(props.data)
  candleSeries.setData(candles)
  buildMaData(candles, 5, ma5Series)
  buildMaData(candles, 10, ma10Series)
  buildMaData(candles, 20, ma20Series)
  buildVolData(
    candles,
    props.data.map((p) => p.vol),
  )
  chart.timeScale().fitContent()
}

onMounted(() => {
  initChart()
  // 主题切换时（dark/light toggle）— 监听 <html data-theme> 属性
  const observer = new MutationObserver(() => applyTheme(snapshotTheme()))
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
  resizeObserver = new ResizeObserver(() => chart?.applyOptions({}))
  if (container.value) resizeObserver.observe(container.value)
  // cleanup
  onBeforeUnmount(() => observer.disconnect())
})

watch(
  () => props.data,
  () => setAllData(),
  { deep: true },
)

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
  chart?.remove()
  chart = null
  candleSeries = null
  ma5Series = ma10Series = ma20Series = null
  volSeries = null
})
</script>

<template>
  <div
    ref="container"
    class="kline-host"
    :style="{ height: `${height}px` }"
  />
</template>

<style scoped>
.kline-host {
  width: 100%;
  display: block;
}
</style>
