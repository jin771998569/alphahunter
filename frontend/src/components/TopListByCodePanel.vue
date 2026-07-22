<!--
  TopListByCodePanel — per-stock 龙虎榜 history strip (Phase G17.5).

  Used inside StockDetailView below the chip-distribution panel.
  Loads the most recent 30 daily snapshots for the active stock and
  shows a compact list grouped by trade_date. Each group shows the
  buy / sell / net totals aggregated across all seats for that
  date, plus the seat-level actor names below.

  Empty / 404: a single muted "暂无上榜记录" line. Loading: spinner
  placeholder. The panel never throws — a 404 is treated as
  "this stock just never hit the list" rather than a UX error.
-->
<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import { fetchTopListByCode, toNum, type TopListRow } from '@/api/top_list'

interface Props {
  tsCode: string
  days?: number
}

const props = withDefaults(defineProps<Props>(), { days: 30 })

const rows = ref<TopListRow[]>([])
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
    const resp = await fetchTopListByCode(props.tsCode, { days: props.days })
    rows.value = resp?.items ?? []
  } catch {
    // Network / 5xx — surface as a quiet "no data" rather than a toast
    // (the global interceptor already toasted). We don't want a noisy
    // chip failure to also blow up the top-list panel.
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

/** Group rows by trade_date, sorted newest first. */
const groups = computed(() => {
  const map = new Map<string, TopListRow[]>()
  for (const r of rows.value) {
    if (!r.trade_date) continue
    const k = r.trade_date
    if (!map.has(k)) map.set(k, [])
    map.get(k)!.push(r)
  }
  const out: { date: string; rows: TopListRow[]; buy: number; sell: number; net: number }[] = []
  for (const [date, items] of map.entries()) {
    let buy = 0
    let sell = 0
    let net = 0
    for (const r of items) {
      const b = toNum(r.l_buy) ?? 0
      const s = toNum(r.l_sell) ?? 0
      const n = toNum(r.net_amount) ?? 0
      buy += b
      sell += s
      net += n
    }
    out.push({ date, rows: items, buy, sell, net })
  }
  out.sort((a, b) => (a.date < b.date ? 1 : a.date > b.date ? -1 : 0))
  return out
})

function fmtMoney(v: number): string {
  if (!Number.isFinite(v)) return '—'
  const abs = Math.abs(v)
  if (abs >= 1e8) return `${(v / 1e8).toFixed(2)}亿`
  if (abs >= 1e4) return `${(v / 1e4).toFixed(2)}万`
  return v.toFixed(0)
}

function netDir(n: number): 'up' | 'down' | 'flat' {
  if (n > 0) return 'up'
  if (n < 0) return 'down'
  return 'flat'
}
</script>

<template>
  <div
    class="top-list-panel"
    data-testid="top-list-panel"
  >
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
      v-else-if="!groups.length"
      class="empty"
    >
      暂无上榜记录
    </div>

    <div
      v-else
      class="groups"
    >
      <div
        v-for="g in groups"
        :key="g.date"
        class="group"
      >
        <div class="group-head">
          <div class="group-date mono">
            {{ g.date }}
          </div>
          <div class="group-totals">
            <span class="total-label">净额</span>
            <span
              class="mono total-net"
              :class="netDir(g.net)"
            >{{ fmtMoney(g.net) }}</span>
          </div>
        </div>
        <div class="group-rows">
          <div
            v-for="(r, idx) in g.rows"
            :key="`${r.ts_code}-${r.net_buy_actor || 'na'}-${idx}`"
            class="seat-row"
          >
            <div class="seat-actor">
              <span v-if="r.net_buy_actor">{{ r.net_buy_actor }}</span>
              <span
                v-else
                class="muted"
              >未披露席位</span>
            </div>
            <div class="seat-amounts mono">
              <span class="up">{{ fmtMoney(toNum(r.l_buy) ?? 0) }}</span>
              <span class="muted"> / </span>
              <span class="down">{{ fmtMoney(toNum(r.l_sell) ?? 0) }}</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.top-list-panel {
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

.groups {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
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
.group-totals {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--font-sm);
}
.total-label {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
}
.total-net {
  font-weight: 600;
}
.total-net.up { color: var(--up); }
.total-net.down { color: var(--down); }
.total-net.flat { color: var(--text-secondary); }

.group-rows {
  display: flex;
  flex-direction: column;
}
.seat-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 12px;
  border-bottom: 1px solid var(--border-secondary);
  font-size: var(--font-sm);
}
.seat-row:last-child {
  border-bottom: none;
}
.seat-actor {
  color: var(--text-primary);
}
.seat-amounts {
  color: var(--text-secondary);
}
.mono {
  font-variant-numeric: tabular-nums;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
}
.muted { color: var(--text-tertiary); }
.up { color: var(--up); }
.down { color: var(--down); }
</style>
