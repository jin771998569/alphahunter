<!--
  ExtraSignalsAggregateChart — stacked ECharts bar histogram for
  the G18.10 order-book anomaly panel (Phase G18.10/11c).

  Renders imbalance + spread + book_lock events as a stacked
  bar chart over fixed-width time buckets. X-axis = bucket
  start (local time HH:MM), Y-axis = event count, stacked by
  signal kind.

  This complements the three G18.10 lists (which give the raw
  per-event detail) by showing the **temporal pattern** across
  all three kinds at once — e.g. "this code had 3 imbalance +
  1 book_lock event in the same 5-min window, suggesting a
  sharp dislocation" — which three separate lists can't
  easily show.

  Inputs:
    - imbalance: ImbalanceRow[] | null  (from G18.10c panel data prop)
    - spread:    SpreadSignalRow[] | null
    - bookLock:  BookLockRow[] | null
    - windowMinutes: number       (parent fetch window, default 60)
    - bucketMinutes: number       (default 5, clamp 1-60)
    - height: number              (default 160)

  Color convention (A 股 — red = up, green = down):
    - imbalance: red (--color-up, A 股 买盘极端 = red)
    - spread:    orange (--warning, e6a23c — matches SpreadSignalPanel)
    - book_lock: purple (#b882ed — distinct from the above two
                 since book_lock crossed uses --color-up, which
                 would collide with imbalance)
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

import type { ImbalanceRow, SpreadSignalRow, BookLockRow } from '@/api/extra_signals'
import {
  bucketExtraSignals,
  mergeExtraSignalRows,
  type ExtraSignalItem,
} from '@/utils/extra_signals_buckets'

use([CanvasRenderer, BarChart, GridComponent, TooltipComponent, LegendComponent])

interface Props {
  imbalance?: ImbalanceRow[] | null
  spread?: SpreadSignalRow[] | null
  bookLock?: BookLockRow[] | null
  windowMinutes?: number
  bucketMinutes?: number
  height?: number
}

const props = withDefaults(defineProps<Props>(), {
  windowMinutes: 60,
  bucketMinutes: 5,
  height: 160,
})

/**
 * Resolve a CSS variable reference to its computed value, with
 * a fallback. Same pattern as CancelSignalBarChart /
 * ChipDistributionChart / Sparkline so all our ECharts
 * components use the same theme-resolution path.
 */
function cssVar(name: string, fallback: string): string {
  if (typeof document === 'undefined') return fallback
  const v = getComputedStyle(document.documentElement)
    .getPropertyValue(name)
    .trim()
  return v || fallback
}

const buckets = computed<{ bucket_start: string; imbalance: number; spread: number; book_lock: number; total: number }[]>(() => {
  // Merge the three source lists into a single typed array
  // before bucketing — the bucket function counts by kind.
  const merged: ExtraSignalItem[] = mergeExtraSignalRows(
    props.imbalance,
    props.spread,
    props.bookLock,
  )
  return bucketExtraSignals(merged, {
    bucket_minutes: props.bucketMinutes,
    window_minutes: props.windowMinutes,
  })
})

const hasData = computed(() => buckets.value.some((b) => b.total > 0))

const option = computed(() => {
  // A 股 color convention: red = up, green = down.
  // - imbalance: red (买盘极端 = up side event)
  // - spread:    orange (warning, matches SpreadSignalPanel)
  // - book_lock: purple (distinct from both above — the panel
  //   itself uses red for crossed, but at the chart level we
  //   don't split crossed/locked, so use a single distinct
  //   color for the kind).
  const imbalanceColor = cssVar('--color-up', '#f56c6c')
  const spreadColor = cssVar('--warning', '#e6a23c')
  const bookLockColor = '#b882ed' // distinct from the two above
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
  const imbalanceData = data.map((b) => b.imbalance)
  const spreadData = data.map((b) => b.spread)
  const bookLockData = data.map((b) => b.book_lock)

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
        return `<div style="font-weight:500">${time}</div>`
          + `<div>合计 ${b.total} 个异常</div>`
          + `<div style="color:${imbalanceColor}">订单簿不平衡 ${b.imbalance}</div>`
          + `<div style="color:${spreadColor}">L1 价差扩大 ${b.spread}</div>`
          + `<div style="color:${bookLockColor}">L1 倒挂 / 锁价 ${b.book_lock}</div>`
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
        name: '订单簿不平衡',
        type: 'bar',
        stack: 'extra',
        data: imbalanceData,
        itemStyle: { color: imbalanceColor, borderRadius: [0, 0, 0, 0] },
        barMaxWidth: 18,
        emphasis: { focus: 'series' },
      },
      {
        name: 'L1 价差扩大',
        type: 'bar',
        stack: 'extra',
        data: spreadData,
        itemStyle: { color: spreadColor, borderRadius: [0, 0, 0, 0] },
        barMaxWidth: 18,
        emphasis: { focus: 'series' },
      },
      {
        name: 'L1 倒挂 / 锁价',
        type: 'bar',
        stack: 'extra',
        data: bookLockData,
        itemStyle: { color: bookLockColor, borderRadius: [3, 3, 0, 0] },
        barMaxWidth: 18,
        emphasis: { focus: 'series' },
      },
    ],
  }
})
</script>

<template>
  <div
    class="extra-agg-chart"
    data-testid="extra-agg-chart"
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
      无订单簿异常 — G18.10 cron 每 10s 滚动检测
    </div>
  </div>
</template>

<style scoped>
.extra-agg-chart {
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
