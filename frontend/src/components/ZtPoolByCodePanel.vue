<!--
  ZtPoolByCodePanel — per-stock 涨停板 history strip (Phase G17.5).

  Used inside StockDetailView below the top-list panel. Loads the
  most recent 30 daily snapshots for the active stock and shows a
  compact list of dates with 连板 / 涨停原因 / 封单金额. Stocks that
  never hit the limit just show a "无涨停记录" empty state.

  Empty / 404: muted empty line. Loading: spinner. Errors: quiet
  "load failed" — never throws to the global interceptor in a way
  that interrupts other panels.
-->
<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import { fetchZtPoolByCode, toNum, type ZtPoolRow } from '@/api/zt_pool'

interface Props {
  tsCode: string
  days?: number
}

const props = withDefaults(defineProps<Props>(), { days: 30 })

const rows = ref<ZtPoolRow[]>([])
const loading = ref(false)
const error = ref(false)

async function load() {
  if (!props.tsCode) {
    rows.value = []
    error.value = false
    return
  }
  loading.value = true
  error.value = false
  try {
    const resp = await fetchZtPoolByCode(props.tsCode, { days: props.days })
    rows.value = resp?.items ?? []
  } catch {
    error.value = true
    rows.value = []
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.tsCode, props.days],
  () => {
    load()
  },
  { immediate: true },
)

/** Newest first. */
const sortedRows = computed(() => {
  const cp = rows.value.slice()
  cp.sort((a, b) => (a.trade_date < b.trade_date ? 1 : a.trade_date > b.trade_date ? -1 : 0))
  return cp
})

/** Highest 连板 on the list — used as the headline metric. */
const peakStreak = computed(() => {
  let m = 0
  for (const r of rows.value) {
    if ((r.zt_days ?? 0) > m) m = r.zt_days ?? 0
  }
  return m
})

function fmtMoney(v: unknown): string {
  const n = toNum(v)
  if (n == null) return '—'
  if (Math.abs(n) >= 1e8) return `${(n / 1e8).toFixed(2)}亿`
  if (Math.abs(n) >= 1e4) return `${(n / 1e4).toFixed(2)}万`
  return n.toFixed(0)
}

function streakType(days: number): 'info' | 'warning' | 'danger' | undefined {
  if (days >= 7) return 'danger'
  if (days >= 4) return 'warning'
  if (days >= 2) return 'info'
  return undefined
}
</script>

<template>
  <div
    class="zt-pool-panel"
    data-testid="zt-pool-panel"
  >
    <div
      v-if="sortedRows.length > 0"
      class="headline"
    >
      <div class="headline-item">
        <div class="headline-label">
          近 {{ days }} 日涨停
        </div>
        <div class="headline-value mono up">
          {{ sortedRows.length }} 次
        </div>
      </div>
      <div class="headline-item">
        <div class="headline-label">
          最高连板
        </div>
        <div class="headline-value mono">
          {{ peakStreak }} 板
        </div>
      </div>
    </div>

    <div
      v-if="loading"
      class="loading"
    >
      加载中…
    </div>

    <div
      v-else-if="error"
      class="empty"
    >
      加载失败
    </div>

    <div
      v-else-if="!sortedRows.length"
      class="empty"
    >
      无涨停记录
    </div>

    <div
      v-else
      class="rows"
    >
      <div
        v-for="r in sortedRows"
        :key="r.trade_date"
        class="row"
      >
        <div class="row-date mono">
          {{ r.trade_date }}
        </div>
        <div class="row-streak">
          <el-tag
            v-if="(r.zt_days ?? 0) >= 2"
            :type="streakType(r.zt_days ?? 0)"
            size="small"
            effect="dark"
          >
            {{ r.zt_days }}板
          </el-tag>
          <span
            v-else
            class="muted small"
          >首板</span>
        </div>
        <div class="row-seal mono">
          <span class="muted">封单</span>
          <span class="up">{{ fmtMoney(r.limit_amount) }}</span>
        </div>
        <div class="row-reason">
          <span v-if="r.zt_reason">{{ r.zt_reason }}</span>
          <span
            v-else
            class="muted small"
          >—</span>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.zt-pool-panel {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}
.loading,
.empty {
  padding: var(--space-5);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
}

.headline {
  display: flex;
  gap: var(--space-5);
  padding: 8px 12px;
  background: var(--bg-tertiary);
  border-radius: var(--radius-md);
  border: 1px solid var(--border-secondary);
}
.headline-item {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.headline-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.headline-value {
  font-size: var(--font-md);
  font-weight: 600;
  color: var(--text-primary);
}

.rows {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  overflow: hidden;
}
.row {
  display: grid;
  grid-template-columns: 100px 60px 1fr 1.5fr;
  align-items: center;
  gap: var(--space-3);
  padding: 8px 12px;
  border-bottom: 1px solid var(--border-secondary);
  font-size: var(--font-sm);
}
.row:last-child {
  border-bottom: none;
}
.row-date {
  color: var(--text-primary);
  font-weight: 500;
}
.row-streak {
  text-align: center;
}
.row-seal {
  display: flex;
  align-items: center;
  gap: 4px;
  color: var(--text-secondary);
  font-size: var(--font-xs);
}
.row-reason {
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mono {
  font-variant-numeric: tabular-nums;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
}
.muted { color: var(--text-tertiary); }
.small { font-size: var(--font-xs); }
.up { color: var(--up); }
</style>
