<script setup lang="ts">
// SpreadSignal panel (Phase G18.10c).
//
// Compact event list for the StockDetail page. Shows the
// most recent spread_widening events for the current
// ts_code. Color-coded by ratio (curr_spread / baseline):
//   - ratio >= 5x  → red border (extreme widening)
//   - ratio 1.5x-5x → orange (mild widening)
//   - ratio < 1.5x → should not appear (below threshold)
//
// Modeled on the G18.5 CancelSignalBadge / G19.4
// AIPickBadge pattern: data prop carries the rows
// (or null on 404), empty state built-in.

import { computed } from 'vue'
import dayjs from 'dayjs'

import type { SpreadSignalRow } from '@/api/extra_signals'

const props = defineProps<{
  tsCode?: string
  data?: SpreadSignalRow[] | null
}>()

const hasData = computed(() => (props.data?.length ?? 0) > 0)

function ratioClass(r: string): string {
  const n = Number(r)
  if (!Number.isFinite(n)) return 'ratio-neutral'
  if (n >= 5) return 'ratio-extreme'
  return 'ratio-mild'
}

function fmtPct(p: string): string {
  const n = Number(p)
  if (!Number.isFinite(n)) return p
  return `${(n * 100).toFixed(2)}%`
}

function fmtRatio(r: string): string {
  const n = Number(r)
  if (!Number.isFinite(n)) return r
  return `${n.toFixed(1)}x`
}

function fmtPrice(p: string): string {
  const n = Number(p)
  if (!Number.isFinite(n)) return p
  return n.toFixed(2)
}

function fmtTime(t: string): string {
  if (!t) return '—'
  const d = dayjs(t)
  if (!d.isValid()) return t
  return d.format('MM-DD HH:mm:ss')
}
</script>

<template>
  <div class="spread-panel">
    <div v-if="hasData" class="spread-list">
      <div
        v-for="row in data"
        :key="row.id"
        class="spread-row"
        :class="ratioClass(row.ratio)"
      >
        <span class="ratio-badge" :class="ratioClass(row.ratio)">
          {{ fmtRatio(row.ratio) }}
        </span>
        <span class="spread-pct">
          {{ fmtPct(row.curr_spread_pct) }}
        </span>
        <span class="prices">
          bid {{ fmtPrice(row.bid1) }} / ask {{ fmtPrice(row.ask1) }}
        </span>
        <span class="time">{{ fmtTime(row.signal_time) }}</span>
      </div>
    </div>
    <div v-else class="empty">
      暂无 L1 价差扩大信号 — G18.10 cron 每 10s 滚动计算
    </div>
  </div>
</template>

<style scoped>
.spread-panel {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.spread-list {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.spread-row {
  display: grid;
  grid-template-columns: auto auto 1fr auto;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-1) var(--space-2);
  border-radius: var(--radius-sm);
  font-size: var(--font-sm);
  border-left: 3px solid var(--border-secondary);
}
.spread-row.ratio-extreme {
  border-left-color: var(--color-up, #f56c6c);
}
.spread-row.ratio-mild {
  border-left-color: #e6a23c;
}
.ratio-badge {
  padding: 1px 6px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  color: white;
  font-family: var(--font-mono);
}
.ratio-badge.ratio-extreme { background: var(--color-up, #f56c6c); }
.ratio-badge.ratio-mild { background: #e6a23c; }
.ratio-badge.ratio-neutral { background: var(--text-secondary); }
.spread-pct {
  font-family: var(--font-mono);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.spread-row.ratio-extreme .spread-pct { color: var(--color-up, #f56c6c); }
.spread-row.ratio-mild .spread-pct { color: #e6a23c; }
.prices {
  color: var(--text-secondary);
  font-size: var(--font-xs);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
  font-family: var(--font-mono);
}
.time {
  font-size: var(--font-xs);
  color: var(--text-secondary);
  font-family: var(--font-mono);
  flex-shrink: 0;
}
.empty {
  padding: var(--space-3);
  color: var(--text-secondary);
  font-size: var(--font-sm);
  text-align: center;
}
</style>
