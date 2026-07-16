<script setup lang="ts">
import { computed } from 'vue'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { CandlestickChart, BarChart, LineChart } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
  AxisPointerComponent,
  LegendComponent,
  DataZoomComponent,
  MarkLineComponent,
} from 'echarts/components'
import VChart, { THEME_KEY } from 'vue-echarts'
import { provide } from 'vue'

use([
  CanvasRenderer,
  CandlestickChart,
  BarChart,
  LineChart,
  GridComponent,
  TooltipComponent,
  AxisPointerComponent,
  LegendComponent,
  DataZoomComponent,
  MarkLineComponent,
])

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

// 解析 CSS 变量（dark theme）
const cssVar = (name: string) => {
  if (typeof window === 'undefined') return ''
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
}

const option = computed(() => {
  const dates = props.data.map((p) => p.trade_date ?? p.trade_time ?? '')
  // candlestick data: [open, close, low, high]
  const candles = props.data.map((p) => [p.open, p.close, p.low, p.high])
  const volumes = props.data.map((p) => {
    const direction = (p.close ?? 0) >= (p.open ?? 0)
    return {
      value: p.vol ?? 0,
      itemStyle: {
        color: direction ? cssVar('--up') : cssVar('--down'),
      },
    }
  })

  // 计算 MA5 / MA10 / MA20
  const ma = (n: number) =>
    props.data.map((_p, i) => {
      if (i < n - 1) return '-'
      let sum = 0
      for (let j = i - n + 1; j <= i; j++) {
        sum += props.data[j].close ?? 0
      }
      return (sum / n).toFixed(2)
    })

  return {
    backgroundColor: 'transparent',
    animation: false,
    legend: {
      data: ['MA5', 'MA10', 'MA20'],
      textStyle: { color: cssVar('--text-secondary'), fontSize: 11 },
      top: 4,
      left: 'center',
      itemWidth: 12,
      itemHeight: 4,
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'cross' },
      backgroundColor: cssVar('--bg-elevated'),
      borderColor: cssVar('--border-primary'),
      borderWidth: 1,
      textStyle: { color: cssVar('--text-primary'), fontSize: 12 },
      formatter: (params: any) => {
        if (!Array.isArray(params) || !params.length) return ''
        const date = params[0].axisValueLabel
        const candle = params.find((p: any) => p.seriesType === 'candlestick')
        const vol = params.find((p: any) => p.seriesType === 'bar' && p.seriesName === 'Volume')
        const c = candle?.data
        if (!c) return date
        const [open, close, low, high] = c
        const change = close - open
        const pct = open ? ((change / open) * 100).toFixed(2) : '0.00'
        const dir = change >= 0 ? 'up' : 'down'
        const color = dir === 'up' ? cssVar('--up') : cssVar('--down')
        return `
          <div style="font-family: var(--font-mono); font-size: 12px;">
            <div style="color: ${cssVar('--text-secondary')}; margin-bottom: 4px;">${date}</div>
            <div>开 <span style="color: ${cssVar('--text-primary')}">${(+open).toFixed(2)}</span></div>
            <div>收 <span style="color: ${color}">${(+close).toFixed(2)}</span></div>
            <div>高 <span style="color: ${cssVar('--up')}">${(+high).toFixed(2)}</span></div>
            <div>低 <span style="color: ${cssVar('--down')}">${(+low).toFixed(2)}</span></div>
            <div>${change >= 0 ? '+' : ''}${change.toFixed(2)} <span style="color: ${color}">(${change >= 0 ? '+' : ''}${pct}%)</span></div>
            ${vol ? `<div style="color: ${cssVar('--text-tertiary')}; margin-top: 4px;">量 ${formatVol(vol.data.value)}</div>` : ''}
          </div>
        `
      },
    },
    axisPointer: {
      link: [{ xAxisIndex: 'all' }],
      label: { backgroundColor: cssVar('--brand') },
    },
    grid: [
      { left: 50, right: 16, top: 30, height: '60%' },
      { left: 50, right: 16, top: '74%', height: '18%' },
    ],
    xAxis: [
      {
        type: 'category',
        data: dates,
        gridIndex: 0,
        boundaryGap: true,
        axisLine: { lineStyle: { color: cssVar('--border-primary') } },
        axisTick: { show: false },
        axisLabel: { show: false },
        splitLine: { show: false },
      },
      {
        type: 'category',
        data: dates,
        gridIndex: 1,
        boundaryGap: true,
        axisLine: { lineStyle: { color: cssVar('--border-primary') } },
        axisTick: { show: false },
        axisLabel: {
          color: cssVar('--text-tertiary'),
          fontSize: 10,
          formatter: (v: string) => (v.length >= 10 ? v.slice(5) : v),
        },
        splitLine: { show: false },
      },
    ],
    yAxis: [
      {
        scale: true,
        gridIndex: 0,
        splitLine: { lineStyle: { color: cssVar('--border-secondary'), type: 'dashed' } },
        axisLine: { show: false },
        axisTick: { show: false },
        axisLabel: {
          color: cssVar('--text-tertiary'),
          fontSize: 10,
          fontFamily: 'var(--font-mono)',
        },
        position: 'right',
      },
      {
        scale: true,
        gridIndex: 1,
        splitNumber: 2,
        splitLine: { show: false },
        axisLine: { show: false },
        axisTick: { show: false },
        axisLabel: {
          color: cssVar('--text-tertiary'),
          fontSize: 10,
          fontFamily: 'var(--font-mono)',
        },
        position: 'right',
      },
    ],
    dataZoom: [
      {
        type: 'inside',
        xAxisIndex: [0, 1],
        start: 70,
        end: 100,
      },
      {
        show: true,
        xAxisIndex: [0, 1],
        type: 'slider',
        bottom: 4,
        height: 18,
        start: 70,
        end: 100,
        borderColor: cssVar('--border-primary'),
        backgroundColor: cssVar('--bg-tertiary'),
        fillerColor: cssVar('--brand-soft'),
        handleStyle: { color: cssVar('--brand') },
        textStyle: { color: cssVar('--text-tertiary'), fontSize: 10 },
      },
    ],
    series: [
      {
        name: 'KLine',
        type: 'candlestick',
        data: candles,
        xAxisIndex: 0,
        yAxisIndex: 0,
        itemStyle: {
          color: cssVar('--up'),
          color0: cssVar('--down'),
          borderColor: cssVar('--up'),
          borderColor0: cssVar('--down'),
        },
        markLine: {
          symbol: 'none',
          silent: true,
          lineStyle: { color: cssVar('--text-tertiary'), type: 'dashed', width: 1 },
          data: [],
        },
      },
      {
        name: 'MA5',
        type: 'line',
        data: ma(5),
        xAxisIndex: 0,
        yAxisIndex: 0,
        smooth: true,
        showSymbol: false,
        lineStyle: { color: cssVar('--brand'), width: 1 },
      },
      {
        name: 'MA10',
        type: 'line',
        data: ma(10),
        xAxisIndex: 0,
        yAxisIndex: 0,
        smooth: true,
        showSymbol: false,
        lineStyle: { color: cssVar('--warning'), width: 1 },
      },
      {
        name: 'MA20',
        type: 'line',
        data: ma(20),
        xAxisIndex: 0,
        yAxisIndex: 0,
        smooth: true,
        showSymbol: false,
        lineStyle: { color: cssVar('--text-secondary'), width: 1 },
      },
      {
        name: 'Volume',
        type: 'bar',
        data: volumes,
        xAxisIndex: 1,
        yAxisIndex: 1,
      },
    ],
  }
})

provide(THEME_KEY, 'dark')

function formatVol(v: number): string {
  if (v >= 1e8) return `${(v / 1e8).toFixed(2)}亿`
  if (v >= 1e4) return `${(v / 1e4).toFixed(2)}万`
  return v.toFixed(0)
}
</script>

<template>
  <VChart
    class="kline-chart"
    :option="option"
    :autoresize="true"
    :style="{ height: `${height}px` }"
  />
</template>

<style scoped>
.kline-chart {
  display: block;
  width: 100%;
}
</style>
