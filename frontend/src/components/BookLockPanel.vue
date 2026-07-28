<script setup lang="ts">
// BookLock panel (Phase G18.10 cleanup).
//
// Compact event list for the StockDetail page. Shows the
// most recent L1 crossed/locked book events for the
// current ts_code. G18.10a spread.Compute would silently
// return below_threshold when bid >= ask, with a note
// "crossed/locked book" — but the operator had no
// historical view. This panel makes those events
// first-class.
//
// Color-coded by lock_type:
//   - crossed  (bid > ask) → red border (active dislocation)
//   - locked   (bid == ask) → orange border (涨跌停 / 停牌
//     / pre-open — common, less alarming)
//
// Modeled on the G18.10c ImbalancePanel / SpreadSignalPanel
// pattern: data prop carries the rows (or null on 404),
// empty state built-in. Parent fetches via fetchBookLockByCode.

import { computed } from 'vue'
import dayjs from 'dayjs'

import type { BookLockRow } from '@/api/extra_signals'

const props = defineProps<{
  tsCode?: string
  data?: BookLockRow[] | null
}>()

const hasData = computed(() => (props.data?.length ?? 0) > 0)

function typeLabel(t: string): string {
  if (t === 'crossed') return 'L1 倒挂'
  if (t === 'locked') return 'L1 锁价'
  if (t === 'unknown') return '未知'
  return t
}

function typeClass(t: string): string {
  if (t === 'crossed') return 'lock-crossed'
  if (t === 'locked') return 'lock-locked'
  return 'lock-unknown'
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
  <div class="book-lock-panel">
    <div v-if="hasData" class="lock-list">
      <div
        v-for="row in data"
        :key="row.id"
        class="lock-row"
        :class="typeClass(row.lock_type)"
      >
        <span class="type-badge" :class="typeClass(row.lock_type)">
          {{ typeLabel(row.lock_type) }}
        </span>
        <span class="prices">
          bid {{ fmtPrice(row.bid1) }} / ask {{ fmtPrice(row.ask1) }}
        </span>
        <span class="time">{{ fmtTime(row.signal_time) }}</span>
      </div>
    </div>
    <div v-else class="empty">
      暂无 L1 倒挂 / 锁价事件 — G18.10 cron 每 10s 滚动检测
    </div>
  </div>
</template>

<style scoped>
.book-lock-panel {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.lock-list {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.lock-row {
  display: grid;
  grid-template-columns: auto 1fr auto;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-1) var(--space-2);
  border-radius: var(--radius-sm);
  font-size: var(--font-sm);
  border-left: 3px solid var(--border-secondary);
}
.lock-row.lock-crossed {
  border-left-color: var(--color-up, #f56c6c);
}
.lock-row.lock-locked {
  border-left-color: #e6a23c;
}
.type-badge {
  padding: 1px 6px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  color: white;
  font-family: var(--font-mono);
}
.type-badge.lock-crossed { background: var(--color-up, #f56c6c); }
.type-badge.lock-locked { background: #e6a23c; }
.type-badge.lock-unknown { background: var(--text-secondary); }
.prices {
  color: var(--text-secondary);
  font-size: var(--font-xs);
  font-family: var(--font-mono);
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
