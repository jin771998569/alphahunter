<!--
  ChipDistributionChart - ECharts bar chart for the G16 chip histogram.

  Renders the price-binned chip volume (Ratio per price bucket) as a
  vertical bar chart, with a vertical marker line at the current
  price. Reads G15 design tokens via CSS variables, so dark/light
  themes follow the global theme store without any prop drilling.

  Inputs:
    - data: ChipDistribution | null  (null = no-data state, renders empty)
    - height: number                 (default 240)

  Theme tokens used (defined in src/assets/styles/{dark,light}.css):
    --bg-elevated     tooltip background
    --text-primary    bar / marker color
    --up / --down     profit/loss hue (unused for bars; reserved for a future variant)
    --brand           current-price marker line
    --border-primary  axis lines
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

import type { ChipDistribution } from '@/api/chip'

use([CanvasRenderer, BarChart, GridComponent, TooltipComponent, MarkLineComponent])

interface Props {
  data: ChipDistribution | null
  height?: number
}

const props = withDefaults(defineProps<Props>(), {
  height: 240,
})

/**
 * Resolve a CSS variable reference (`var(--xxx)`) to the actual
 * computed value. ECharts options are static at option-build time
 * and don't observe CSS custom property changes via getComputedStyle
 * on every render, so we resolve once per option rebuild and let
 * the theme store's reactive ref trigger a re-compute.
 */
function cssVar(name: string, fallback = ''): string {
  if (typeof document === 'undefined') return fallback
  const v = getComputedStyle(document.documentElement)
    .getPropertyValue(name)
    .trim()
  return v || fallback
}

const option = computed(() => {
  const barColor = cssVar('--brand', '#5b8def')
  const textColor = cssVar('--text-primary', '#e8eaed')
  const borderColor = cssVar('--border-primary', '#2a2f3a')
  const tooltipBg = cssVar('--bg-elevated', '#232a3d')
  const markerColor = cssVar('--up', '#f6465d')

  const d = props.data
  const hasData = !!(d && d.bins && d.bins.length > 0)
  const currentPrice = d?.current_price ?? null

  // ECharts markLine only fires if the value falls inside an axis
  // tick, so we use a data array of length 1 with xAxis/yAxis index
  // pointing at the value axis.
  const markLines = currentPrice != null
    ? {
        symbol: 'none',
        silent: true,
        lineStyle: { color: markerColor, width: 1.5, type: 'dashed' },
        label: {
          show: true,
          position: 'end',
          color: markerColor,
          formatter: () => `现价 ${currentPrice.toFixed(2)}`,
          fontSize: 10,
        },
        data: [{ xAxis: currentPrice }],
      }
    : undefined

  return {
    grid: { top: 16, right: 12, bottom: 28, left: 48 },
    xAxis: {
      type: 'value',
      scale: true,
      axisLine: { lineStyle: { color: borderColor } },
      axisLabel: { color: textColor, fontSize: 10 },
      splitLine: { show: false },
      name: '价位',
      nameLocation: 'middle',
      nameGap: 18,
      nameTextStyle: { color: textColor, fontSize: 10 },
    },
    yAxis: {
      type: 'value',
      scale: true,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: {
        color: textColor,
        fontSize: 10,
        formatter: (v: number) => `${(v * 100).toFixed(1)}%`,
      },
      splitLine: { lineStyle: { color: borderColor, type: 'dashed' } },
    },
    tooltip: {
      trigger: 'axis',
      backgroundColor: tooltipBg,
      borderColor,
      textStyle: { color: textColor },
      formatter: (params: unknown) => {
        // params is an array of axis-hover records; we only have one
        // series so take the first.
        const arr = Array.isArray(params) ? params : [params]
        const p = arr[0] as { axisValue?: number; data?: [number, number] } | undefined
        if (!p?.data) return ''
        const [price, ratio] = p.data
        return `价位: ${price.toFixed(2)}<br/>占比: ${(ratio * 100).toFixed(2)}%`
      },
    },
    series: [
      {
        type: 'bar',
        data: hasData ? d.bins.map((b) => [b.price, b.ratio]) : [],
        itemStyle: { color: barColor, opacity: 0.85 },
        barWidth: '90%',
        markLine: markLines,
      },
    ],
  }
})
</script>

<template>
  <div
    class="chip-chart"
    :style="{ height: `${props.height}px` }"
    data-testid="chip-chart"
  >
    <VChart
      v-if="props.data"
      :option="option"
      :update-options="{ notMerge: true }"
      autoresize
    />
    <div
      v-else
      class="empty"
      data-testid="chip-chart-empty"
    >
      暂无筹码数据
    </div>
  </div>
</template>

<style scoped>
.chip-chart {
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
