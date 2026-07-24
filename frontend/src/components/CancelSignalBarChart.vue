<!--
  CancelSignalBarChart — stacked ECharts bar histogram for the
  cancel_signal (撤单代理) time-bucket view (Phase G18.11a).

  Renders the cancel_signal items in `data` as a stacked bar
  chart over fixed-width time buckets. X-axis = bucket start
  (local time HH:MM), Y-axis = signal count, stacked by
  signal_type (rapid_drop + sudden_clear).

  This complements the G18.5 CancelSignalBadge (which gives a
  count summary) by showing the **temporal pattern** — e.g. "all
  5 rapid_drop events happened in a single 5-min window,
  signaling a flash cancel event" — which a count badge can't
  show.

  Inputs:
    - data: CancelSignalByCodeResp | null  (null = no-data state)
    - bucketMinutes: number                (default 5, clamp 1-60)
    - height: number                       (default 160)

  Theme tokens used (defined in src/assets/styles/{dark,light}.css):
    --bg-elevated, --text-primary, --text-secondary, --text-tertiary,
    --border-primary, --up (rapid_drop), --down (sudden_clear),
    --warning (rapid_drop softer color)

  Color convention (A 股 — red = up, green = down):
    - rapid_drop (主力撤单, warning): orange — visible "alert" but
      not the same hue as "stock going up". Uses --warning token
      (El-tag default warning orange #e6a23c).
    - sudden_clear (封单清空, danger): red — the most serious
      signal (queue went to 0). Uses --down (which is actually
      green in A 股 = "stock went down" hue family... no wait,
      we want red here because the cancel itself is bad news).
      Falls back to #f56c6c (El-tag danger).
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

import type { CancelSignalByCodeResp } from '@/api/cancel_signal'
import { bucketCancelSignals } from '@/utils/cancel_signal_buckets'

use([CanvasRenderer, BarChart, GridComponent, TooltipComponent, LegendComponent])

interface Props {
  data: CancelSignalByCodeResp | null
  bucketMinutes?: number
  height?: number
}

const props = withDefaults(defineProps<Props>(), {
  bucketMinutes: 5,
  height: 160,
})

/**
 * Resolve a CSS variable reference to its computed value, with
 * a fallback. Same pattern as ChipDistributionChart / Sparkline
 * so all our ECharts components use the same theme-resolution
 * path.
 */
function cssVar(name: string, fallback: string): string {
  if (typeof document === 'undefined') return fallback
  const v = getComputedStyle(document.documentElement)
    .getPropertyValue(name)
    .trim()
  return v || fallback
}

const buckets = computed(() => {
  const items = props.data?.items ?? []
  // window_minutes: same as what the parent fetched (60 min by
  // default; mirrored in StockDetailView). Could be passed as
  // a prop later if a different cadence is needed.
  const windowMin = 60
  return bucketCancelSignals(items, {
    bucket_minutes: props.bucketMinutes,
    window_minutes: windowMin,
  })
})

const hasData = computed(() => buckets.value.some((b) => b.total > 0))

const option = computed(() => {
  const rapidColor = cssVar('--warning', '#e6a23c')
  const suddenColor = cssVar('--color-danger', '#f56c6c')
  const textColor = cssVar('--text-primary', '#e8eaed')
  const mutedColor = cssVar('--text-tertiary', '#7a8290')
  const borderColor = cssVar('--border-primary', '#2a2f3a')
  const tooltipBg = cssVar('--bg-elevated', '#232a3d')

  const data = buckets.value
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
  const rapidData = data.map((b) => b.rapid_drop)
  const suddenData = data.map((b) => b.sudden_clear)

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
        const volText = b.total_volume_drop > 0
          ? `<div style="color:${mutedColor};font-size:11px;margin-top:2px">合计 ${b.total_volume_drop.toLocaleString('zh-CN')} 手</div>`
          : ''
        return `<div style="font-weight:500">${time}</div>`
          + `<div>合计 ${b.total} 个信号</div>`
          + `<div style="color:${rapidColor}">主力撤单 ${b.rapid_drop}</div>`
          + `<div style="color:${suddenColor}">封单清空 ${b.sudden_clear}</div>`
          + volText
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
        name: '主力撤单',
        type: 'bar',
        stack: 'cancel',
        data: rapidData,
        itemStyle: { color: rapidColor, borderRadius: [0, 0, 0, 0] },
        barMaxWidth: 18,
        emphasis: { focus: 'series' },
      },
      {
        name: '封单清空',
        type: 'bar',
        stack: 'cancel',
        data: suddenData,
        itemStyle: { color: suddenColor, borderRadius: [3, 3, 0, 0] },
        barMaxWidth: 18,
        emphasis: { focus: 'series' },
      },
    ],
  }
})
</script>

<template>
  <div
    class="cancel-bar-chart"
    data-testid="cancel-bar-chart"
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
      无撤单信号 — G18.3 poller 10s 滚动计算
    </div>
  </div>
</template>

<style scoped>
.cancel-bar-chart {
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
