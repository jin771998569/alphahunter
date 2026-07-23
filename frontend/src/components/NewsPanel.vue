<script setup lang="ts">
// News / 公告流 panel (Phase G21.3).
//
// Compact per-stock news card for the StockDetail view.
// Shows the most recent N (default 10) news / 公告
// articles for the current ts_code. Sentiment color
// convention is the same as NewsView: positive = up
// (red, A 股 up = red), negative = down (green),
// neutral = gray.
//
// Modeled on the G18.5 badge / G19.4 AI pick panel
// pattern: parent fetches the data and passes it in,
// this component just renders. The parent emits refresh
// after a manual "trigger sync" call (out of scope for
// G21.3 — news sync is cron-driven; manual trigger is
// a follow-up via a future /v1/news/sync endpoint).
//
// Links open in a new tab. Mock source returns empty
// url → no link (just plain text).

import { computed } from 'vue'
import dayjs from 'dayjs'

import type { NewsRow } from '@/api/news'

const props = defineProps<{
  tsCode?: string
  data?: NewsRow[] | null
}>()

const hasData = computed(() => (props.data?.length ?? 0) > 0)

function sentimentClass(sentiment: string): string {
  if (sentiment === 'positive') return 'sentiment-positive'
  if (sentiment === 'negative') return 'sentiment-negative'
  return 'sentiment-neutral'
}

function sentimentLabel(sentiment: string): string {
  if (sentiment === 'positive') return '利好'
  if (sentiment === 'negative') return '利空'
  return '中性'
}

function formatTime(pubTime: string): string {
  if (!pubTime) return '—'
  const d = dayjs(pubTime)
  if (!d.isValid()) return pubTime
  return d.format('MM-DD HH:mm')
}
</script>

<template>
  <div class="news-panel">
    <div v-if="hasData" class="news-list">
      <a
        v-for="row in data"
        :key="row.id"
        :href="row.url || undefined"
        :target="row.url ? '_blank' : undefined"
        :rel="row.url ? 'noopener noreferrer' : undefined"
        class="news-row"
        :class="['news-row-link', sentimentClass(row.sentiment)]"
      >
        <span
          class="sentiment-dot"
          :class="sentimentClass(row.sentiment)"
          :title="sentimentLabel(row.sentiment)"
        ></span>
        <span class="news-title">{{ row.title }}</span>
        <span class="news-meta">
          <span v-if="row.source" class="source">{{ row.source }}</span>
          <span class="pub-time">{{ formatTime(row.pub_time) }}</span>
        </span>
      </a>
    </div>
    <div v-else class="empty">
      暂无资讯 / 公告 — G21.2 cron 每交易日 18:00 自动同步
    </div>
  </div>
</template>

<style scoped>
.news-panel {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.news-list {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.news-row {
  display: grid;
  grid-template-columns: auto 1fr auto;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-2) var(--space-2);
  border-radius: var(--radius-sm);
  font-size: var(--font-sm);
  text-decoration: none;
  color: var(--text-primary);
  transition: background var(--transition-base, 0.2s);
}
.news-row:hover {
  background: var(--bg-secondary);
}
.sentiment-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
}
.sentiment-dot.sentiment-positive { background: var(--color-up, #f56c6c); }
.sentiment-dot.sentiment-negative { background: var(--color-down, #67c23a); }
.sentiment-dot.sentiment-neutral { background: var(--color-info, #909399); }
.news-title {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}
.news-row-link { cursor: pointer; }
.news-row-link:hover .news-title {
  color: var(--brand);
}
.news-meta {
  display: flex;
  gap: var(--space-2);
  align-items: center;
  font-size: var(--font-xs);
  color: var(--text-secondary);
  flex-shrink: 0;
}
.source {
  padding: 1px 4px;
  background: var(--bg-secondary);
  border-radius: var(--radius-sm);
}
.empty {
  padding: var(--space-3);
  color: var(--text-secondary);
  font-size: var(--font-sm);
  text-align: center;
}
</style>
