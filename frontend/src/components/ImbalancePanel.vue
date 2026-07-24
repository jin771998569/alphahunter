<script setup lang="ts">
// OrderBookImbalance panel (Phase G18.10c).
//
// Compact event list for the StockDetail page. Shows the
// most recent imbalance_buy_extreme / imbalance_sell_extreme
// events for the current ts_code. Color-coded:
//   - buy_extreme  → red border (strong buy pressure)
//   - sell_extreme → green border (strong sell pressure)
//   - same A 股 convention as the rest of the dashboard.
//
// Modeled on the G18.5 CancelSignalBadge / G19.4
// AIPickBadge pattern: data prop carries the rows
// (or null on 404), empty state built-in. Parent
// fetches and emits 'refresh' on demand.

import { computed } from 'vue'
import dayjs from 'dayjs'

import type { ImbalanceRow } from '@/api/extra_signals'

const props = defineProps<{
  tsCode?: string
  data?: ImbalanceRow[] | null
}>()

const hasData = computed(() => (props.data?.length ?? 0) > 0)

function typeLabel(t: string): string {
  if (t === 'imbalance_buy_extreme') return '买盘极端'
  if (t === 'imbalance_sell_extreme') return '卖盘极端'
  return t
}

function typeClass(t: string): string {
  if (t === 'imbalance_buy_extreme') return 'imbalance-buy'
  if (t === 'imbalance_sell_extreme') return 'imbalance-sell'
  return 'imbalance-neutral'
}

function fmtPct(p: string): string {
  const n = Number(p)
  if (!Number.isFinite(n)) return p
  return `${(n * 100).toFixed(1)}%`
}

function fmtTime(t: string): string {
  if (!t) return '—'
  const d = dayjs(t)
  if (!d.isValid()) return t
  return d.format('MM-DD HH:mm:ss')
}

function fmtVol(v: string): string {
  const n = Number(v)
  if (!Number.isFinite(n)) return v
  return n.toLocaleString('zh-CN', { maximumFractionDigits: 0 })
}
</script>

<template>
  <div class="imbalance-panel">
    <div v-if="hasData" class="imbalance-list">
      <div
        v-for="row in data"
        :key="row.id"
        class="imbalance-row"
        :class="typeClass(row.signal_type)"
      >
        <span class="type-badge" :class="typeClass(row.signal_type)">
          {{ typeLabel(row.signal_type) }}
        </span>
        <span class="imbalance-pct">
          {{ fmtPct(row.imbalance_pct) }}
        </span>
        <span class="volumes">
          bid {{ fmtVol(row.bid_total) }} / ask {{ fmtVol(row.ask_total) }}
        </span>
        <span class="time">{{ fmtTime(row.signal_time) }}</span>
      </div>
    </div>
    <div v-else class="empty">
      暂无订单簿不平衡信号 — G18.10 cron 每 10s 滚动计算
    </div>
  </div>
</template>

<style scoped>
.imbalance-panel {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.imbalance-list {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.imbalance-row {
  display: grid;
  grid-template-columns: auto auto 1fr auto;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-1) var(--space-2);
  border-radius: var(--radius-sm);
  font-size: var(--font-sm);
  border-left: 3px solid var(--border-secondary);
}
.imbalance-row.imbalance-buy {
  border-left-color: var(--color-up, #f56c6c);
}
.imbalance-row.imbalance-sell {
  border-left-color: var(--color-down, #67c23a);
}
.type-badge {
  padding: 1px 6px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  color: white;
}
.type-badge.imbalance-buy { background: var(--color-up, #f56c6c); }
.type-badge.imbalance-sell { background: var(--color-down, #67c23a); }
.type-badge.imbalance-neutral { background: var(--text-secondary); }
.imbalance-pct {
  font-family: var(--font-mono);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.imbalance-row.imbalance-buy .imbalance-pct { color: var(--color-up, #f56c6c); }
.imbalance-row.imbalance-sell .imbalance-pct { color: var(--color-down, #67c23a); }
.volumes {
  color: var(--text-secondary);
  font-size: var(--font-xs);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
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
