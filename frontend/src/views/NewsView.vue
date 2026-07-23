<script setup lang="ts">
// News / 公告流 dashboard (Phase G21.3).
//
// Mirrors the G17.5 / G18.5 / G19.2 view shape: a date input
// + refresh button, a per-article card list with ts_code / title
// / source / sentiment / pub_time, and an empty state for "no
// news yet". Per-card click on the title opens the article URL
// in a new tab (eastmoney exposes a per-article page; mock
// source returns empty url → no link).
//
// Sentiment color convention: positive = up (red, A 股 up = red),
// negative = down (green), neutral = gray. Same palette as the
// G19.2 AI 选股 action badges, so the dashboard reads as one
// coherent system.

import { computed, onMounted, ref } from 'vue'
import dayjs from 'dayjs'

import { fetchNewsByDate, type NewsRow } from '@/api/news'

const today = dayjs().format('YYYY-MM-DD')
const date = ref<string>(today)

const loading = ref(false)
const error = ref<string | null>(null)
const items = ref<NewsRow[]>([])

const hasData = computed(() => items.value.length > 0)

async function load() {
  if (!date.value) return
  loading.value = true
  error.value = null
  try {
    const resp = await fetchNewsByDate(date.value)
    items.value = resp?.items ?? []
  } catch (e) {
    error.value = (e as Error).message
    items.value = []
  } finally {
    loading.value = false
  }
}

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
  return d.format('YYYY-MM-DD HH:mm')
}

onMounted(load)
</script>

<template>
  <div class="news-view">
    <header class="view-head">
      <h1>资讯 / 公告流</h1>
      <p class="subtitle">每日新闻 + 公告，按发布时间倒序</p>
    </header>

    <section class="controls">
      <label class="date-label">
        <span>日期</span>
        <input
          v-model="date"
          type="date"
          :max="today"
          class="date-input"
          @change="load"
        />
      </label>
      <button :disabled="loading" class="btn" @click="load">
        {{ loading ? '加载中…' : '刷新' }}
      </button>
    </section>

    <section v-if="error" class="error-banner">
      加载失败：{{ error }}
    </section>

    <section v-if="!loading && !error && !hasData" class="empty-state">
      <p>该日期暂无资讯 / 公告</p>
      <p class="hint">配置 watchlist + 打开 G21.2 news_sync cron 后，每交易日 18:00 自动同步</p>
    </section>

    <section v-if="hasData" class="news-list">
      <article
        v-for="row in items"
        :key="row.id"
        class="news-card"
        :class="sentimentClass(row.sentiment)"
      >
        <header class="news-head">
          <span class="ts-code">{{ row.ts_code }}</span>
          <span class="sentiment-badge" :class="sentimentClass(row.sentiment)">
            {{ sentimentLabel(row.sentiment) }}
          </span>
        </header>
        <h3 class="news-title">
          <a
            v-if="row.url"
            :href="row.url"
            target="_blank"
            rel="noopener noreferrer"
            class="title-link"
          >
            {{ row.title }}
          </a>
          <span v-else>{{ row.title }}</span>
        </h3>
        <p v-if="row.summary" class="summary">{{ row.summary }}</p>
        <footer class="news-foot">
          <span class="source">{{ row.source || '—' }}</span>
          <span v-if="row.category" class="category">{{ row.category }}</span>
          <span class="pub-time">{{ formatTime(row.pub_time) }}</span>
        </footer>
      </article>
    </section>
  </div>
</template>

<style scoped>
.news-view {
  padding: var(--space-4) var(--space-6);
  max-width: 1200px;
  margin: 0 auto;
}
.view-head h1 {
  margin: 0 0 var(--space-1) 0;
  font-size: var(--font-xl);
}
.subtitle {
  color: var(--text-secondary);
  margin: 0 0 var(--space-4) 0;
  font-size: var(--font-sm);
}
.controls {
  display: flex;
  gap: var(--space-3);
  align-items: center;
  margin-bottom: var(--space-4);
}
.date-label {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  font-size: var(--font-sm);
}
.date-input {
  padding: var(--space-1) var(--space-2);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
  background: var(--bg-primary);
  color: var(--text-primary);
  font-size: var(--font-sm);
}
.btn {
  padding: var(--space-1) var(--space-3);
  background: var(--brand);
  color: white;
  border: none;
  border-radius: var(--radius-sm);
  cursor: pointer;
  font-size: var(--font-sm);
}
.btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.error-banner {
  padding: var(--space-3);
  background: var(--color-danger-bg);
  color: var(--color-danger);
  border-radius: var(--radius-sm);
  margin-bottom: var(--space-3);
}
.empty-state {
  text-align: center;
  padding: var(--space-8) var(--space-4);
  color: var(--text-secondary);
}
.empty-state .hint {
  font-size: var(--font-sm);
  margin-top: var(--space-2);
}
.news-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(360px, 1fr));
  gap: var(--space-3);
}
.news-card {
  background: var(--bg-secondary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  padding: var(--space-3);
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}
.news-card.sentiment-positive { border-left: 4px solid var(--color-up, #f56c6c); }
.news-card.sentiment-negative { border-left: 4px solid var(--color-down, #67c23a); }
.news-card.sentiment-neutral { border-left: 4px solid var(--color-info, #909399); }
.news-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.ts-code {
  font-weight: 600;
  font-size: var(--font-md);
}
.sentiment-badge {
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  color: white;
}
.sentiment-badge.sentiment-positive { background: var(--color-up, #f56c6c); }
.sentiment-badge.sentiment-negative { background: var(--color-down, #67c23a); }
.sentiment-badge.sentiment-neutral { background: var(--color-info, #909399); }
.news-title {
  margin: 0;
  font-size: var(--font-md);
  font-weight: 600;
  line-height: 1.4;
}
.title-link {
  color: var(--text-primary);
  text-decoration: none;
}
.title-link:hover {
  color: var(--brand);
  text-decoration: underline;
}
.summary {
  margin: 0;
  font-size: var(--font-sm);
  color: var(--text-secondary);
  line-height: 1.5;
}
.news-foot {
  display: flex;
  gap: var(--space-2);
  align-items: center;
  font-size: var(--font-xs);
  color: var(--text-secondary);
}
.source, .category {
  padding: 1px 6px;
  background: var(--bg-primary);
  border-radius: var(--radius-sm);
}
.pub-time {
  margin-left: auto;
}
</style>
