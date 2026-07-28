<!--
  DepthProfilePanel — ECharts stacked bar histogram for the
  G18.x.a "volume profile over time" series (Phase G18.x.b).

  Renders the per-bucket buy/sell volume from the G18.x.a
  backend endpoint as a stacked bar chart over fixed-width
  time buckets. X-axis = bucket start (local time HH:MM),
  Y-axis = volume in 手 (lots), stacked by side
  (bid_volume_total + ask_volume_total).

  Pairs with the G18.10/11c ExtraSignalsAggregateChart —
  both sit at the top of the 派生信号 · 订单簿 panel and
  share the G18.11c pankouPeriod radio (1m / 5m / 15m).

  Color convention (A 股 — red = up, green = down):
    - bid_volume: red (--color-up, A 股 买盘 = up side)
    - ask_volume: green (--color-down, A 股 卖盘 = down side)
    The two colors are maximally distinct so the bar
    shape is readable at-a-glance; matches the
    G18.11b large-order side-flow bar convention.

  Inputs:
    - data: DepthAggregateByCodeResp | null (404 = no data)
    - height: number (default 160, matches the
              ExtraSignalsAggregateChart height so the
              two charts align visually)

  Empty state: shows a "G18.x.a cron 10s 滚动检测" hint
  when the response is null OR all buckets are zero-volume.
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

import type { DepthAggregateByCodeResp } from '@/api/depth'
import { toNum } from '@/api/depth'

use([CanvasRenderer, BarChart, GridComponent, TooltipComponent, LegendComponent])

interface Props {
  data: DepthAggregateByCodeResp | null
  height?: number
}

const props = withDefaults(defineProps<Props>(), {
  height: 160,
})

/**
 * Resolve a CSS variable reference to its computed value, with
 * a fallback. Same pattern as the sibling ECharts components
 * (CancelSignalBarChart, ExtraSignalsAggregateChart,
 * ChipDistributionChart, Sparkline) so all our ECharts
 * components use the same theme-resolution path.
 */
function cssVar(name: string, fallback: string): string {
  if (typeof document === 'undefined') return fallback
  const v = getComputedStyle(document.documentElement)
    .getPropertyValue(name)
    .trim()
  return v || fallback
}

const hasData = computed(() => {
  const items = props.data?.items ?? []
  return items.some((b) =>
    toNum(b.bid_volume_total) || toNum(b.ask_volume_total),
  )
})

const option = computed(() => {
  // A 股 convention: red = up (bid 买盘), green = down (ask 卖盘).
  const bidColor = cssVar('--color-up', '#f56c6c')
  const askColor = cssVar('--color-down', '#67c23a')
  const textColor = cssVar('--text-primary', '#e8eaed')
  const mutedColor = cssVar('--text-tertiary', '#7a8290')
  const borderColor = cssVar('--border-primary', '#2a2f3a')
  const tooltipBg = cssVar('--bg-elevated', '#232a3d')

  const data = props.data?.items ?? []
  const xLabels = data.map((b) => {
    // bucket_start is ISO UTC; convert to local HH:MM.
    const d = new Date(b.bucket_start)
    if (!Number.isFinite(d.getTime())) return b.bucket_start
    return d.toLocaleTimeString('zh-CN', {
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
    })
  })
  const bidData = data.map((b) => toNum(b.bid_volume_total) ?? 0)
  const askData = data.map((b) => toNum(b.ask_volume_total) ?? 0)

  return {
    grid: { top: 24, right: 8, bottom: 24, left: 32 },
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'shadow' },
      backgroundColor: tooltipBg,
      borderColor,
      textStyle: { color: textColor, fontSize: 12 },
      formatter: (params: { seriesName: string; value: number; dataIndex: number; color: string }[]) => {
        const idx = params[0]?.dataIndex ?? 0
        const b = data[idx]
        if (!b) return ''
        const time = new Date(b.bucket_start).toLocaleString('zh-CN', {
          month: '2-digit',
          day: '2-digit',
          hour: '2-digit',
          minute: '2-digit',
          hour12: false,
        })
        const bidVol = toNum(b.bid_volume_total) ?? 0
        const askVol = toNum(b.ask_volume_total) ?? 0
        const net = bidVol - askVol
        const netColor = net >= 0 ? bidColor : askColor
        const netSign = net >= 0 ? '+' : ''
        const netText = `<div style="color:${netColor};font-size:11px;margin-top:2px">净额 ${netSign}${net.toLocaleString('zh-CN')} 手</div>`
        const snapText = b.snapshot_count > 0
          ? `<div style="color:${mutedColor};font-size:11px;margin-top:2px">${b.snapshot_count} 个 tick</div>`
          : ''
        return `<div style="font-weight:500">${time}</div>`
          + `<div>合计 ${(bidVol + askVol).toLocaleString('zh-CN')} 手</div>`
          + `<div style="color:${bidColor}">买盘 ${bidVol.toLocaleString('zh-CN')} 手</div>`
          + `<div style="color:${askColor}">卖盘 ${askVol.toLocaleString('zh-CN')} 手</div>`
          + netText
          + snapText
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
      minInterval: 1,
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: borderColor, type: 'dashed', opacity: 0.4 } },
      axisLabel: { color: mutedColor, fontSize: 10 },
    },
    series: [
      {
        name: '买盘',
        type: 'bar',
        stack: 'depth',
        data: bidData,
        itemStyle: { color: bidColor, borderRadius: [0, 0, 0, 0] },
        barMaxWidth: 18,
        emphasis: { focus: 'series' },
      },
      {
        name: '卖盘',
        type: 'bar',
        stack: 'depth',
        data: askData,
        itemStyle: { color: askColor, borderRadius: [3, 3, 0, 0] },
        barMaxWidth: 18,
        emphasis: { focus: 'series' },
      },
    ],
  }
})
</script>

<template>
  <div
    class="depth-profile-panel"
    data-testid="depth-profile-panel"
  >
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
      无盘口 volume profile — G18.x.a cron 10s 滚动计算
    </div>
  </div>
</template>

<style scoped>
.depth-profile-panel {
  display: flex;
  flex-direction: column;
  width: 100%;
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
</style>
