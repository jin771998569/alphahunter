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
import { useRoute } from 'vue-router'
import dayjs from 'dayjs'

import { fetchNewsByDate, type NewsRow } from '@/api/news'
import PageHeader from '@/components/ui/PageHeader.vue'
import SignalTag from '@/components/ui/SignalTag.vue'

const today = dayjs().format('YYYY-MM-DD')
// G24.7: 支持 /news?date= 深链（此前被忽略，页面永远查今天）
const route = useRoute()
const date = ref<string>((route.query.date as string) || today)

// G24.9: 默认展示近 7 天窗口（date 为窗口末日）；可切回仅当天。
const days = ref<number>(7)
const windowOptions = [
  { label: '近 7 天', value: 7 },
  { label: '仅当天', value: 1 },
]

const loading = ref(false)
const error = ref<string | null>(null)
const items = ref<NewsRow[]>([])

const hasData = computed(() => items.value.length > 0)
const windowLabel = computed(() => {
  if (days.value <= 1) return date.value
  return `${dayjs(date.value).subtract(days.value - 1, 'day').format('YYYY-MM-DD')} ~ ${date.value}`
})

async function load() {
  if (!date.value) return
  loading.value = true
  error.value = null
  try {
    const resp = await fetchNewsByDate(date.value, days.value)
    items.value = resp?.items ?? []
  } catch (e) {
    error.value = (e as Error).message
    items.value = []
  } finally {
    loading.value = false
  }
}

function setDays(v: number) {
  if (days.value === v) return
  days.value = v
  void load()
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
  <div class="news-view page-shell">
    <PageHeader
      eyebrow="MARKET INTELLIGENCE"
      title="资讯 / 公告流"
      summary="每日新闻与公告，按发布时间倒序聚合"
    >
      <template #actions>
        <SignalTag
          :label="hasData ? `${windowLabel} · ${items.length} 条` : '等待同步'"
          :tone="hasData ? 'brand' : 'neutral'"
        />
        <div class="window-toggle">
          <button
            v-for="opt in windowOptions"
            :key="opt.value"
            type="button"
            class="window-btn"
            :class="{ active: days === opt.value }"
            @click="setDays(opt.value)"
          >
            {{ opt.label }}
          </button>
        </div>
        <label class="date-label">
          <span>{{ days > 1 ? '截至' : '日期' }}</span>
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
      </template>
    </PageHeader>

    <section v-if="error" class="error-banner">
      加载失败：{{ error }}
    </section>

    <section v-if="!loading && !error && !hasData" class="empty-state">
      <p>{{ windowLabel }} 暂无资讯 / 公告</p>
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
  padding-top: var(--space-8);
  padding-bottom: var(--space-8);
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
/* G24.9: 近 7 天 / 仅当天 窗口切换 */
.window-toggle {
  display: inline-flex;
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
  overflow: hidden;
}
.window-btn {
  padding: var(--space-1) var(--space-3);
  background: var(--bg-primary);
  color: var(--text-secondary);
  border: none;
  cursor: pointer;
  font-size: var(--font-sm);
}
.window-btn + .window-btn {
  border-left: 1px solid var(--border-secondary);
}
.window-btn.active {
  background: var(--brand-teal-soft, var(--brand-soft));
  color: var(--brand-teal, var(--brand));
  font-weight: 600;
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
  background: var(--brand-teal, var(--brand));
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
  background: var(--up-soft);
  color: var(--up);
  border: 1px solid var(--up);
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
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  padding: var(--space-3);
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}
.news-card.sentiment-positive { border-left: 4px solid var(--up); }
.news-card.sentiment-negative { border-left: 4px solid var(--down); }
.news-card.sentiment-neutral { border-left: 4px solid var(--text-tertiary); }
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
.sentiment-badge.sentiment-positive { background: var(--up); }
.sentiment-badge.sentiment-negative { background: var(--down); }
.sentiment-badge.sentiment-neutral { background: var(--text-tertiary); }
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

@media (max-width: 680px) {
  .news-list {
    grid-template-columns: 1fr;
  }

  .controls {
    align-items: stretch;
    flex-direction: column;
  }
}
</style>
