<!--
  DepthLadderChart — ECharts visual for the G18 十档 depth snapshot
  (Phase G18.5).

  Renders the latest 20-row snapshot as a horizontal bar
  ladder: bid levels on the left (green-ish), ask levels on the
  right (red-ish). Volume is bar width; price labels on the
  inside / outside. Empty state: a muted "暂无盘口数据" line.

  Inputs:
    data: DepthByCodeResp | null  (null = no-data state)
    height: number                (default 320)
-->
<script setup lang="ts">
import { computed } from 'vue'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { BarChart } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
  MarkLineComponent,
} from 'echarts/components'
import VChart from 'vue-echarts'

import type { DepthByCodeResp } from '@/api/depth'
import { toNum } from '@/api/depth'

use([CanvasRenderer, BarChart, GridComponent, TooltipComponent, MarkLineComponent])

interface Props {
  data: DepthByCodeResp | null
  height?: number
}

const props = withDefaults(defineProps<Props>(), {
  height: 320,
})

function cssVar(name: string, fallback = ''): string {
  if (typeof document === 'undefined') return fallback
  const v = getComputedStyle(document.documentElement)
    .getPropertyValue(name)
    .trim()
  return v || fallback
}

interface LadderLevel {
  level: number
  price: number
  volume: number
  orderCount: number
}

const option = computed(() => {
  const up = cssVar('--up', '#f6465d')
  const down = cssVar('--down', '#2eb88a')
  const textColor = cssVar('--text-primary', '#e8eaed')
  const borderColor = cssVar('--border-primary', '#2a2f3a')
  const tooltipBg = cssVar('--bg-elevated', '#232a3d')

  const d = props.data
  const items = d?.items ?? []

  // Project into a unified ladder: bids on the left (negated
  // volume for the bar chart), asks on the right (positive).
  const bids: LadderLevel[] = items
    .filter((r) => r.side === 'buy')
    .map((r) => ({
      level: r.level,
      price: toNum(r.price) ?? 0,
      volume: toNum(r.volume) ?? 0,
      orderCount: r.order_count,
    }))
    .sort((a, b) => a.level - b.level)
  const asks: LadderLevel[] = items
    .filter((r) => r.side === 'sell')
    .map((r) => ({
      level: r.level,
      price: toNum(r.price) ?? 0,
      volume: toNum(r.volume) ?? 0,
      orderCount: r.order_count,
    }))
    .sort((a, b) => a.level - b.level)

  // Single combined series: bid levels shown as negative
  // volume (so the bars grow leftward), ask levels positive.
  const labels: string[] = []
  const bidBars: number[] = []
  const askBars: number[] = []
  const priceLabels: (string | undefined)[] = []
  for (let i = 0; i < 10; i++) {
    const b = bids[i]
    const a = asks[i]
    const slot = (b?.level ?? a?.level ?? i + 1)
    labels.push(`L${slot}`)
    bidBars.push(b ? -b.volume : 0)
    askBars.push(a ? a.volume : 0)
    priceLabels.push(a ? a.price.toFixed(2) : b ? b.price.toFixed(2) : '')
  }
  const hasData = bidBars.some((v) => v !== 0) || askBars.some((v) => v !== 0)

  return {
    grid: { top: 16, right: 12, bottom: 28, left: 48 },
    legend: {
      data: ['买盘', '卖盘'],
      textStyle: { color: textColor, fontSize: 11 },
      top: 0,
      right: 8,
    },
    tooltip: {
      trigger: 'axis',
      backgroundColor: tooltipBg,
      borderColor,
      textStyle: { color: textColor },
      axisPointer: { type: 'shadow' },
      formatter: (params: unknown) => {
        const arr = Array.isArray(params) ? params : [params]
        if (arr.length < 2) return ''
        const idx = (arr[0] as { dataIndex?: number }).dataIndex ?? 0
        const label = labels[idx]
        const price = priceLabels[idx] ?? ''
        const bid = bids[idx]
        const ask = asks[idx]
        let html = `<b>${label}</b> 价 ${price}<br/>`
        if (bid) {
          html += `买: ${bid.volume} 手 (${bid.orderCount} 笔)<br/>`
        }
        if (ask) {
          html += `卖: ${ask.volume} 手 (${ask.orderCount} 笔)<br/>`
        }
        return html
      },
    },
    xAxis: {
      type: 'value',
      axisLabel: {
        color: textColor,
        fontSize: 10,
        formatter: (v: number) => Math.abs(v).toString(),
      },
      axisLine: { lineStyle: { color: borderColor } },
      splitLine: { lineStyle: { color: borderColor, type: 'dashed' } },
    },
    yAxis: {
      type: 'category',
      data: labels,
      axisLine: { lineStyle: { color: borderColor } },
      axisLabel: { color: textColor, fontSize: 11 },
    },
    series: [
      {
        name: '买盘',
        type: 'bar',
        stack: 'ladder',
        data: bidBars,
        itemStyle: { color: down, opacity: 0.85 },
        barWidth: '70%',
      },
      {
        name: '卖盘',
        type: 'bar',
        stack: 'ladder',
        data: askBars,
        itemStyle: { color: up, opacity: 0.85 },
        barWidth: '70%',
      },
    ],
    _hasData: hasData,
  } as Record<string, unknown>
})

const hasData = computed(() => {
  const d = props.data
  return !!(d && d.items && d.items.length > 0)
})
</script>

<template>
  <div
    class="depth-chart"
    :style="{ height: `${props.height}px` }"
    data-testid="depth-chart"
  >
    <VChart
      v-if="hasData"
      :option="option"
      :update-options="{ notMerge: true }"
      autoresize
    />
    <div
      v-else
      class="empty"
      data-testid="depth-chart-empty"
    >
      暂无盘口数据
    </div>
  </div>
</template>

<style scoped>
.depth-chart {
  width: 100%;
  position: relative;
}
.empty {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
  color: var(--text-tertiary);
  font-size: 13px;
}
</style>
