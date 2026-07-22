<!--
  CancelSignalBadge — compact "rapid_drop / sudden_clear"
  badge strip (Phase G18.5).

  Shows a small count badge for each signal type in the
  current window. Tapping a badge filters the panel to that
  type (handled in the parent StockDetailView). Empty state:
  muted "无撤单信号" line — i.e. the market is healthy.

  Inputs:
    data: CancelSignalByCodeResp | null
    minutes: number  (for the heading subtitle)
-->
<script setup lang="ts">
import { computed } from 'vue'

import type { CancelSignalByCodeResp, CancelSignalRow } from '@/api/cancel_signal'

interface Props {
  data: CancelSignalByCodeResp | null
  minutes?: number
}

const props = withDefaults(defineProps<Props>(), { minutes: 60 })

const counts = computed(() => {
  let rapid = 0
  let sudden = 0
  for (const r of props.data?.items ?? []) {
    if (r.signal_type === 'rapid_drop') rapid++
    else if (r.signal_type === 'sudden_clear') sudden++
  }
  return { rapid, sudden, total: rapid + sudden }
})

const recent = computed<CancelSignalRow[]>(() => {
  const items = props.data?.items ?? []
  // Newest 5 events for the inline detail list.
  return items.slice(-5).reverse()
})

const hasData = computed(() => counts.value.total > 0)
</script>

<template>
  <div
    class="cancel-badge"
    data-testid="cancel-badge"
  >
    <div
      v-if="!hasData"
      class="empty"
    >
      无撤单信号
    </div>
    <template v-else>
      <div class="counts">
        <el-tag
          v-if="counts.rapid > 0"
          type="warning"
          effect="dark"
          size="large"
          class="count-tag"
        >
          主力撤单 {{ counts.rapid }}
        </el-tag>
        <el-tag
          v-if="counts.sudden > 0"
          type="danger"
          effect="dark"
          size="large"
          class="count-tag"
        >
          封单清空 {{ counts.sudden }}
        </el-tag>
        <span class="hint muted">近 {{ minutes }} 分钟 · {{ counts.total }} 个信号</span>
      </div>
      <div class="recent">
        <div
          v-for="(r, idx) in recent"
          :key="`${r.signal_time}-${idx}`"
          class="recent-row"
        >
          <span
            class="type-pill"
            :class="r.signal_type"
          >{{ r.signal_type === 'rapid_drop' ? 'rapid' : 'sudden' }}</span>
          <span class="mono recent-time">{{ r.signal_time.slice(11, 19) }}</span>
          <span class="recent-side">
            <span :class="r.side === 'buy' ? 'up' : r.side === 'sell' ? 'down' : ''">
              {{ r.side === 'buy' ? '买' : r.side === 'sell' ? '卖' : '—' }}
            </span>
            <span class="muted small">L{{ r.level }}</span>
          </span>
          <span class="mono recent-amount">{{ r.volume_drop }} 手</span>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.cancel-badge {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}
.empty {
  padding: var(--space-3);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
}

.counts {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  flex-wrap: wrap;
}
.count-tag {
  font-size: var(--font-sm);
}
.hint {
  font-size: var(--font-xs);
}

.recent {
  display: flex;
  flex-direction: column;
  gap: 4px;
  background: var(--bg-tertiary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  padding: 6px 10px;
}
.recent-row {
  display: grid;
  grid-template-columns: 70px 80px 80px 1fr;
  align-items: center;
  gap: var(--space-3);
  font-size: var(--font-xs);
}
.type-pill {
  display: inline-block;
  padding: 1px 6px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  font-weight: 500;
  text-align: center;
  background: var(--bg-secondary);
  color: var(--text-secondary);
}
.type-pill.rapid_drop {
  background: var(--up-soft, rgba(246, 70, 93, 0.15));
  color: var(--up);
}
.type-pill.sudden_clear {
  background: var(--down-soft, rgba(46, 184, 138, 0.15));
  color: var(--down);
}
.recent-side {
  display: flex;
  align-items: center;
  gap: 4px;
}
.recent-side .up { color: var(--up); font-weight: 500; }
.recent-side .down { color: var(--down); font-weight: 500; }
.recent-amount {
  text-align: right;
  color: var(--text-primary);
}

.mono {
  font-variant-numeric: tabular-nums;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
}
.muted { color: var(--text-tertiary); }
.small { font-size: var(--font-xs); }
.up { color: var(--up); }
.down { color: var(--down); }
</style>
