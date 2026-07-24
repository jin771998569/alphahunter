<!--
  LargeOrderSideFlow — 大单 side-flow (按买卖方向汇总) bar chart
  (Phase G18.11b).

  Complements the G18.5 LargeOrderStream (per-day-per-tier
  detail) by aggregating the same data by SIDE: for each day
  in the window, sum the 大单 amount by buy vs sell, render as
  a stacked bar. Above the bar: a small 净额 row showing
  末日 净额 (most recent data day) and 窗口 净额 (full window
  total) — these are the actionable signals.

  Data source: re-uses the parent's largeOrderData (no extra
  fetch). The component is pure Vue + ECharts.

  Inputs:
    - data: LargeOrderByCodeResp | null  (null = no-data state)
    - daysAgo: number                    (default 14, clamp 1-60)
    - height: number                     (default 180)

  Color convention (A 股 — red = up = buy, green = down = sell):
    - buy_amount stack = red (--up token, El-tag style "buy
      day = bullish" semantics)
    - sell_amount stack = green (--down token)
    - 净额 positive = red (net buy = bullish)
    - 净额 negative = green (net sell = bearish)
-->
<script setup lang="ts">
import { computed } from 'vue'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { BarChart } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
  LegendComponent,
} from 'echarts/components'
import VChart from 'vue-echarts'

import type { LargeOrderByCodeResp } from '@/api/large_order'
import { fmtMoney } from '@/api/large_order'
import {
  aggregateLargeOrderByDate,
  totalNetFlow,
  lastDataDay,
  type LargeOrderDayAgg,
} from '@/utils/large_order_aggregates'

use([CanvasRenderer, BarChart, GridComponent, TooltipComponent, LegendComponent])

interface Props {
  data: LargeOrderByCodeResp | null
  daysAgo?: number
  height?: number
}

const props = withDefaults(defineProps<Props>(), {
  daysAgo: 14,
  height: 180,
})

/**
 * Resolve a CSS variable reference to its computed value, with
 * a fallback. Same pattern as CancelSignalBarChart / Sparkline.
 */
function cssVar(name: string, fallback: string): string {
  if (typeof document === 'undefined') return fallback
  const v = getComputedStyle(document.documentElement)
    .getPropertyValue(name)
    .trim()
  return v || fallback
}

const days = computed<LargeOrderDayAgg[]>(() => {
  const items = props.data?.items ?? []
  return aggregateLargeOrderByDate(items, { daysAgo: props.daysAgo })
})

const hasData = computed(() => days.value.some((d) => d.has_data))

const windowNet = computed(() => totalNetFlow(days.value))
const lastDay = computed(() => lastDataDay(days.value))
const lastDayNet = computed(() => lastDay.value?.net_amount ?? 0)

function netDir(n: number): 'up' | 'down' | 'flat' {
  if (n > 0) return 'up' // net buy = bullish = A 股 red
  if (n < 0) return 'down' // net sell = bearish = A 股 green
  return 'flat'
}

const option = computed(() => {
  const buyColor = cssVar('--up', '#f6465d')
  const sellColor = cssVar('--down', '#2eb88a')
  const textColor = cssVar('--text-primary', '#e8eaed')
  const mutedColor = cssVar('--text-tertiary', '#7a8290')
  const borderColor = cssVar('--border-primary', '#2a2f3a')
  const tooltipBg = cssVar('--bg-elevated', '#232a3d')

  const data = days.value
  const xLabels = data.map((d) => {
    // YYYY-MM-DD → MM-DD for the x-axis
    return d.date.slice(5) // "07-22"
  })
  const buyData = data.map((d) => Math.round(d.buy_amount / 10000)) // 元 → 万元
  const sellData = data.map((d) => -Math.round(d.sell_amount / 10000)) // negative for stacking

  return {
    grid: { top: 24, right: 8, bottom: 24, left: 40 },
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'shadow' },
      backgroundColor: tooltipBg,
      borderColor,
      textStyle: { color: textColor, fontSize: 12 },
      formatter: (params: { seriesName: string; value: number; dataIndex: number; color: string }[]) => {
        const idx = params[0]?.dataIndex ?? 0
        const d = data[idx]
        if (!d) return ''
        const buyWan = Math.round(d.buy_amount / 10000)
        const sellWan = Math.round(d.sell_amount / 10000)
        const netWan = buyWan - sellWan
        const netDirText = netWan > 0 ? '净买入' : netWan < 0 ? '净卖出' : '平衡'
        return `<div style="font-weight:500">${d.date}</div>`
          + `<div style="color:${buyColor}">买入 ${fmtMoney(buyWan * 10000)}</div>`
          + `<div style="color:${sellColor}">卖出 ${fmtMoney(sellWan * 10000)}</div>`
          + `<div style="margin-top:4px;font-weight:500">${netDirText} ${fmtMoney(Math.abs(netWan) * 10000)}</div>`
      },
    },
    legend: {
      show: true,
      top: 0,
      right: 0,
      textStyle: { color: mutedColor, fontSize: 11 },
      itemWidth: 10,
      itemHeight: 10,
      itemGap: 10,
    },
    xAxis: {
      type: 'category',
      data: xLabels,
      axisLine: { lineStyle: { color: borderColor } },
      axisTick: { show: false },
      axisLabel: { color: mutedColor, fontSize: 10, interval: 'auto' },
    },
    yAxis: {
      type: 'value',
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: borderColor, type: 'dashed', opacity: 0.4 } },
      axisLabel: {
        color: mutedColor,
        fontSize: 10,
        formatter: (v: number) => `${v}万`,
      },
    },
    series: [
      {
        name: '买入',
        type: 'bar',
        stack: 'side',
        data: buyData,
        itemStyle: { color: buyColor },
        barMaxWidth: 14,
        emphasis: { focus: 'series' },
      },
      {
        name: '卖出',
        type: 'bar',
        stack: 'side',
        data: sellData,
        itemStyle: { color: sellColor },
        barMaxWidth: 14,
        emphasis: { focus: 'series' },
      },
    ],
  }
})
</script>

<template>
  <div
    class="lo-side-flow"
    data-testid="lo-side-flow"
  >
    <!-- 净额 row — the actionable signal -->
    <div
      v-if="hasData"
      class="net-row"
    >
      <div class="net-cell">
        <span class="net-label">末日净额</span>
        <span
          class="mono net-value"
          :class="netDir(lastDayNet)"
        >{{ fmtMoney(lastDayNet) }}</span>
        <span
          v-if="lastDay"
          class="net-date"
        >{{ lastDay.date.slice(5) }}</span>
      </div>
      <div class="net-cell">
        <span class="net-label">窗口净额</span>
        <span
          class="mono net-value"
          :class="netDir(windowNet)"
        >{{ fmtMoney(windowNet) }}</span>
        <span class="net-date">{{ daysAgo }} 日</span>
      </div>
    </div>
    <VChart
      v-if="hasData"
      class="chart"
      :option="option"
      :autoresize="true"
      :style="{ height: `${height}px` }"
    />
    <div
      v-else
      class="empty"
    >
      无大单数据 — G18.3 poller 每个交易日滚动同步
    </div>
  </div>
</template>

<style scoped>
.lo-side-flow {
  display: flex;
  flex-direction: column;
  width: 100%;
  gap: var(--space-2);
}
.net-row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--space-3);
  padding: 6px 8px;
  background: var(--bg-tertiary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
}
.net-cell {
  display: flex;
  align-items: baseline;
  gap: 6px;
  font-size: var(--font-xs);
}
.net-label {
  color: var(--text-tertiary);
}
.net-value {
  font-weight: 600;
  font-size: var(--font-sm);
}
.net-value.up { color: var(--up); }
.net-value.down { color: var(--down); }
.net-value.flat { color: var(--text-secondary); }
.net-date {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
  margin-left: auto;
}
.chart {
  display: block;
  width: 100%;
}
.empty {
  padding: var(--space-3);
  color: var(--text-tertiary);
  font-size: var(--font-sm);
  text-align: center;
}
.mono {
  font-variant-numeric: tabular-nums;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
}
</style>
