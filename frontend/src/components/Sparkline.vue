<script setup lang="ts">
import { computed } from 'vue'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { LineChart } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
} from 'echarts/components'
import VChart, { THEME_KEY } from 'vue-echarts'
import { provide } from 'vue'

use([CanvasRenderer, LineChart, GridComponent, TooltipComponent])

interface Props {
  data: number[]
  color?: string
  height?: number
  showAxis?: boolean
  showArea?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  color: '',
  height: 40,
  showAxis: false,
  showArea: true,
})

// 计算 trend：data[0] vs data[last]
const trend = computed<'up' | 'down' | 'flat'>(() => {
  if (props.data.length < 2) return 'flat'
  const first = props.data[0]
  const last = props.data[props.data.length - 1]
  if (last > first) return 'up'
  if (last < first) return 'down'
  return 'flat'
})

const lineColor = computed(() => {
  if (props.color) return props.color
  return trend.value === 'up'
    ? 'var(--up)'
    : trend.value === 'down'
      ? 'var(--down)'
      : 'var(--flat)'
})

const option = computed(() => {
  const colorResolved =
    lineColor.value.startsWith('var(') ? getComputedStyle(document.documentElement).getPropertyValue(lineColor.value.slice(4, -1).trim()).trim() : lineColor.value
  const areaColor = `${colorResolved}33` // 20% alpha
  return {
    grid: { top: 2, right: 0, bottom: props.showAxis ? 18 : 0, left: 0 },
    xAxis: {
      type: 'category',
      show: props.showAxis,
      boundaryGap: false,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: 'var(--text-tertiary)', fontSize: 10 },
    },
    yAxis: {
      type: 'value',
      show: false,
      scale: true,
    },
    tooltip: {
      trigger: 'axis',
      backgroundColor: 'var(--bg-elevated)',
      borderColor: 'var(--border-primary)',
      textStyle: { color: 'var(--text-primary)' },
    },
    series: [
      {
        type: 'line',
        data: props.data,
        symbol: 'none',
        smooth: true,
        lineStyle: { color: colorResolved, width: 1.5 },
        areaStyle: props.showArea
          ? {
              color: {
                type: 'linear',
                x: 0,
                y: 0,
                x2: 0,
                y2: 1,
                colorStops: [
                  { offset: 0, color: areaColor },
                  { offset: 1, color: 'transparent' },
                ],
              },
            }
          : undefined,
      },
    ],
  }
})

provide(THEME_KEY, 'dark')
</script>

<template>
  <VChart
    class="sparkline-chart"
    :option="option"
    :autoresize="true"
    :style="{ height: `${height}px` }"
  />
</template>

<style scoped>
.sparkline-chart {
  display: block;
  width: 100%;
}
</style>
