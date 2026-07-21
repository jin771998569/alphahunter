<!--
  ChipMetricsPanel - G16.5 supplementary metrics for the chip section.

  Renders two blocks below the histogram:
    1. A 2x2 grid of metric cards: 90% concentration band, peak price,
       peak ratio, current-vs-avg-cost deviation.
    2. A Top-10 peak list (bin price + ratio), with the row's
       direction relative to the current price (above / at / below).

  Pure presentation: takes the same ChipDistribution payload as
  ChipDistributionChart and pulls the derived fields from
  utils/chip.ts. Re-renders when the data prop changes; no internal
  state of its own.
-->
<script setup lang="ts">
import { computed } from 'vue'

import type { ChipDistribution } from '@/api/chip'
import {
  concentrationBand,
  deviationFromAvgCost,
  peakBin,
  topNBins,
} from '@/utils/chip'

interface Props {
  data: ChipDistribution
}

const props = defineProps<Props>()

const peak = computed(() => peakBin(props.data.bins))
const band = computed(() => concentrationBand(props.data.bins, 0.9))
const deviation = computed(() =>
  deviationFromAvgCost(props.data.current_price, props.data.avg_cost),
)
const top10 = computed(() => topNBins(props.data.bins, 10))

const currentPrice = computed(() => props.data.current_price ?? null)

/** Display a 0..1 ratio as "X.XX%" with a fallback for null. */
function pct(value: number | null | undefined, digits = 2): string {
  if (value == null || !Number.isFinite(value)) return '—'
  return `${(value * 100).toFixed(digits)}%`
}

/** Display a price with a fallback for null. */
function price(value: number | null | undefined, digits = 2): string {
  if (value == null || !Number.isFinite(value)) return '—'
  return value.toFixed(digits)
}

/** Display a signed percentage (+1.23% / -0.45%) for the deviation card. */
function signedPct(value: number | null | undefined, digits = 2): string {
  if (value == null || !Number.isFinite(value)) return '—'
  const sign = value > 0 ? '+' : ''
  return `${sign}${value.toFixed(digits)}%`
}

/** Direction class for the deviation card: up / down / flat. */
const deviationDir = computed<'up' | 'down' | 'flat'>(() => {
  const d = deviation.value
  if (d == null) return 'flat'
  if (d > 0.5) return 'up'
  if (d < -0.5) return 'down'
  return 'flat'
})

/** Class for each top-10 row: 'above' / 'at' / 'below' current price. */
function peakRowDir(peakPrice: number): 'above' | 'at' | 'below' {
  const cur = currentPrice.value
  if (cur == null) return 'at'
  if (Math.abs(peakPrice - cur) / Math.max(cur, 1) < 0.005) return 'at'
  return peakPrice > cur ? 'above' : 'below'
}
</script>

<template>
  <div
    class="chip-metrics"
    data-testid="chip-metrics"
  >
    <!-- 2x2 cards grid -->
    <div class="metrics-grid">
      <div class="metric-card">
        <div class="metric-label">
          90% 集中度
        </div>
        <div class="metric-value mono">
          <template v-if="band">
            {{ price(band.lo) }} – {{ price(band.hi) }}
          </template>
          <template v-else>
            —
          </template>
        </div>
        <div class="metric-sub muted">
          <template v-if="band">
            覆盖 {{ pct(band.mass, 1) }} 筹码
          </template>
          <template v-else>
            暂无数据
          </template>
        </div>
      </div>

      <div class="metric-card">
        <div class="metric-label">
          峰值价位
        </div>
        <div class="metric-value mono">
          {{ price(peak?.price) }}
        </div>
        <div class="metric-sub muted">
          占比 {{ pct(peak?.ratio, 2) }}
        </div>
      </div>

      <div
        class="metric-card"
        :class="`dir-${deviationDir}`"
        data-testid="deviation-card"
      >
        <div class="metric-label">
          现价 vs 均价
        </div>
        <div class="metric-value mono">
          {{ signedPct(deviation) }}
        </div>
        <div class="metric-sub muted">
          偏离平均成本
        </div>
      </div>

      <div class="metric-card">
        <div class="metric-label">
          区间宽度
        </div>
        <div class="metric-value mono">
          <template v-if="band">
            {{ price((band.hi - band.lo), 2) }}
          </template>
          <template v-else>
            —
          </template>
        </div>
        <div class="metric-sub muted">
          <template v-if="band">
            90% 集中度价差
          </template>
          <template v-else>
            暂无数据
          </template>
        </div>
      </div>
    </div>

    <!-- Top-10 peak list -->
    <div
      v-if="top10.length > 0"
      class="peak-list"
      data-testid="peak-list"
    >
      <div class="peak-list-head">
        <span class="peak-list-title">筹码峰 Top10</span>
        <span class="muted">按占比降序</span>
      </div>
      <div
        v-for="(b, idx) in top10"
        :key="`${b.price}-${idx}`"
        class="peak-row"
        :class="`dir-${peakRowDir(b.price)}`"
      >
        <span class="peak-rank">{{ idx + 1 }}</span>
        <span class="peak-price mono">{{ price(b.price) }}</span>
        <span class="peak-ratio mono">{{ pct(b.ratio, 2) }}</span>
        <span class="peak-direction muted">
          <template v-if="peakRowDir(b.price) === 'above'">
            高于现价
          </template>
          <template v-else-if="peakRowDir(b.price) === 'below'">
            低于现价
          </template>
          <template v-else>
            接近现价
          </template>
        </span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.chip-metrics {
  display: flex;
  flex-direction: column;
  gap: 16px;
  margin-top: 12px;
}
.metrics-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 12px;
}
@media (max-width: 768px) {
  .metrics-grid {
    grid-template-columns: repeat(2, 1fr);
  }
}
.metric-card {
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: 6px;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.metric-label {
  font-size: 11px;
  color: var(--text-tertiary);
  letter-spacing: 0.02em;
}
.metric-value {
  font-size: 16px;
  color: var(--text-primary);
  font-weight: 600;
}
.metric-sub {
  font-size: 11px;
}
.metric-card.dir-up .metric-value {
  color: var(--up);
}
.metric-card.dir-down .metric-value {
  color: var(--down);
}

.peak-list {
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: 6px;
  padding: 12px 14px;
}
.peak-list-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
}
.peak-list-title {
  font-size: 12px;
  color: var(--text-secondary);
  letter-spacing: 0.02em;
}
.muted {
  color: var(--text-tertiary);
  font-size: 11px;
}
.peak-row {
  display: grid;
  grid-template-columns: 32px 1fr 80px 80px;
  align-items: center;
  font-size: 12px;
  padding: 4px 0;
  border-bottom: 1px solid var(--border-secondary);
}
.peak-row:last-child {
  border-bottom: none;
}
.peak-rank {
  color: var(--text-tertiary);
  text-align: center;
}
.peak-price {
  color: var(--text-primary);
}
.peak-ratio {
  color: var(--text-secondary);
  text-align: right;
}
.peak-direction {
  text-align: right;
}
.peak-row.dir-above .peak-price {
  color: var(--up);
}
.peak-row.dir-below .peak-price {
  color: var(--down);
}
.peak-row.dir-at .peak-price {
  color: var(--text-primary);
}
.mono {
  font-variant-numeric: tabular-nums;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
}
</style>
