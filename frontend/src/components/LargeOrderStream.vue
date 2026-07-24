<!--
  LargeOrderStream — per-stock 大单流 timeline (Phase G18.5).

  Renders a compact table of recent large orders for the
  active stock: trade_date | tier badge | side | amount.
  Grouped by date (newest first). Empty state: muted
  "无大单记录".

  Pure Vue (no ECharts) — the per-row count is small and a
  table is more readable than a chart here.

  Inputs:
    data: LargeOrderByCodeResp | null  (null = no-data state)
    days: number                       (for the heading subtitle)
-->
<script setup lang="ts">
import { computed } from 'vue'

import type { LargeOrderByCodeResp, LargeOrderRow } from '@/api/large_order'
import { toNum, fmtMoney } from '@/api/large_order'

interface Props {
  data: LargeOrderByCodeResp | null
  days?: number
}

const props = withDefaults(defineProps<Props>(), { days: 1 })

interface GroupedDate {
  date: string
  rows: LargeOrderRow[]
  net: number
}

const groups = computed<GroupedDate[]>(() => {
  const map = new Map<string, LargeOrderRow[]>()
  for (const r of props.data?.items ?? []) {
    const k = (r.trade_time || '').slice(0, 10) // YYYY-MM-DD
    if (!k) continue
    if (!map.has(k)) map.set(k, [])
    map.get(k)!.push(r)
  }
  const out: GroupedDate[] = []
  for (const [date, rows] of map.entries()) {
    let net = 0
    for (const r of rows) {
      const a = toNum(r.amount) ?? 0
      const s = r.side === 'buy' ? 1 : r.side === 'sell' ? -1 : 0
      net += a * s
    }
    // Order: 主力 / 大单 / 中单 / 小单 within each date.
    const tierOrder: Record<string, number> = { 主力: 0, 大单: 1, 中单: 2, 小单: 3, unknown: 4 }
    rows.sort((a, b) => (tierOrder[a.order_type] ?? 4) - (tierOrder[b.order_type] ?? 4))
    out.push({ date, rows, net })
  }
  out.sort((a, b) => (a.date < b.date ? 1 : a.date > b.date ? -1 : 0))
  // G18.11b: `days` prop now actually filters to the latest
  // N distinct dates. Previously the prop was cosmetic (only
  // used in the heading). With the parent now fetching 14
  // days of data, the stream needs to filter to keep the
  // cell compact — the new G18.11b bar chart uses the full
  // 14-day window for the side-flow aggregate.
  return out.slice(0, Math.max(1, props.days))
})

const hasData = computed(() => groups.value.length > 0)

function dirClass(n: number): 'up' | 'down' | 'flat' {
  if (n > 0) return 'up'
  if (n < 0) return 'down'
  return 'flat'
}

function tierType(tier: string): 'info' | 'warning' | 'danger' | undefined {
  switch (tier) {
    case '5m':
      return 'danger'
    case '1m':
      return 'warning'
    case '500k':
      return 'info'
    case '200k':
      return undefined
    default:
      return undefined
  }
}
</script>

<template>
  <div
    class="lo-stream"
    data-testid="lo-stream"
  >
    <div
      v-if="!hasData"
      class="empty"
    >
      无大单记录
    </div>
    <div
      v-for="g in groups"
      v-else
      :key="g.date"
      class="group"
    >
      <div class="group-head">
        <div class="group-date mono">
          {{ g.date }}
        </div>
        <div class="group-net-wrap">
          <span class="group-net-label">净额</span>
          <span
            class="mono group-net"
            :class="dirClass(g.net)"
          >{{ fmtMoney(g.net) }}</span>
        </div>
      </div>
      <div class="group-rows">
        <div
          v-for="(r, idx) in g.rows"
          :key="`${r.tier}-${idx}`"
          class="row"
        >
          <el-tag
            :type="tierType(r.tier)"
            size="small"
            effect="dark"
            class="tier-tag"
          >
            {{ r.order_type || r.tier }}
          </el-tag>
          <div
            class="row-side"
            :class="r.side === 'buy' ? 'up' : r.side === 'sell' ? 'down' : ''"
          >
            {{ r.side === 'buy' ? '买' : r.side === 'sell' ? '卖' : '—' }}
          </div>
          <div class="row-amount mono">
            {{ fmtMoney(r.amount) }}
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.lo-stream {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}
.empty {
  padding: var(--space-5);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
}
.group {
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  overflow: hidden;
}
.group-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  background: var(--bg-tertiary);
  border-bottom: 1px solid var(--border-secondary);
}
.group-date {
  font-size: var(--font-sm);
  color: var(--text-primary);
  font-weight: 500;
}
.group-net-wrap {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--font-sm);
}
.group-net-label {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
}
.group-net {
  font-weight: 600;
}
.group-net.up { color: var(--up); }
.group-net.down { color: var(--down); }
.group-net.flat { color: var(--text-secondary); }

.group-rows {
  display: flex;
  flex-direction: column;
}
.row {
  display: grid;
  grid-template-columns: 80px 40px 1fr;
  align-items: center;
  gap: var(--space-3);
  padding: 6px 12px;
  border-bottom: 1px solid var(--border-secondary);
  font-size: var(--font-sm);
}
.row:last-child {
  border-bottom: none;
}
.tier-tag {
  text-align: center;
}
.row-side {
  text-align: center;
  font-weight: 500;
}
.row-side.up { color: var(--up); }
.row-side.down { color: var(--down); }
.row-amount {
  text-align: right;
  color: var(--text-primary);
}

.mono {
  font-variant-numeric: tabular-nums;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
}
</style>
