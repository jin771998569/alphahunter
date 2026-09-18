<script setup lang="ts">
// AI 选股 dashboard (Phase G19.2).
//
// Mirrors the G17.5 / G18.5 view shape: a date input + refresh
// button, a per-pick card list with ts_code / action /
// confidence / reason, and an empty state for "no picks
// yet". Each card has a "再生成" button that POSTs /generate
// for that code so the user can manually re-trigger the LLM.

import { computed, onMounted, ref } from 'vue'
import dayjs from 'dayjs'

import {
  fetchAIPickByDate,
  postAIPickGenerate,
  toNum,
  type AIPickRow,
} from '@/api/ai_pick'
import PageHeader from '@/components/ui/PageHeader.vue'
import SignalTag from '@/components/ui/SignalTag.vue'

const today = dayjs().format('YYYY-MM-DD')
const date = ref<string>(today)

const loading = ref(false)
const error = ref<string | null>(null)
const items = ref<AIPickRow[]>([])

const generating = ref<Record<string, boolean>>({})
const generateError = ref<string | null>(null)

const hasData = computed(() => items.value.length > 0)

async function load() {
  if (!date.value) return
  loading.value = true
  error.value = null
  try {
    const resp = await fetchAIPickByDate(date.value)
    items.value = resp?.items ?? []
  } catch (e) {
    error.value = (e as Error).message
    items.value = []
  } finally {
    loading.value = false
  }
}

async function regenerate(code: string) {
  generating.value[code] = true
  generateError.value = null
  try {
    await postAIPickGenerate({ ts_code: code, as_of: date.value })
    await load()
  } catch (e) {
    generateError.value = `Failed to regenerate ${code}: ${(e as Error).message}`
  } finally {
    generating.value[code] = false
  }
}

function actionClass(action: string): string {
  if (action === 'buy') return 'action-buy'
  if (action === 'sell') return 'action-sell'
  if (action === 'hold') return 'action-hold'
  return 'action-unknown'
}

function actionLabel(action: string): string {
  if (action === 'buy') return '买'
  if (action === 'sell') return '卖'
  if (action === 'hold') return '持'
  return action || '—'
}

onMounted(load)
</script>

<template>
  <div class="ai-pick-view page-shell">
    <PageHeader
      eyebrow="AI RESEARCH"
      title="AI 选股"
      summary="LLM 生成的每日 buy / sell / hold 信号"
    >
      <template #actions>
        <SignalTag
          :label="hasData ? `${items.length} 个信号` : '等待生成'"
          :tone="hasData ? 'brand' : 'neutral'"
        />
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
      </template>
    </PageHeader>

    <section v-if="error" class="error-banner">
      加载失败：{{ error }}
    </section>

    <section v-if="generateError" class="error-banner">
      {{ generateError }}
    </section>

    <section v-if="!loading && !error && !hasData" class="empty-state">
      <p>该日期暂无 AI 选股记录</p>
      <p class="hint">配置 watchlist 后，G19.3 cron 会在每个交易日 17:30 自动跑批</p>
    </section>

    <section v-if="hasData" class="pick-list">
      <article
        v-for="row in items"
        :key="row.id"
        class="pick-card"
        :class="actionClass(row.action)"
      >
        <header class="pick-head">
          <span class="ts-code">{{ row.ts_code }}</span>
          <span class="action-badge" :class="actionClass(row.action)">
            {{ actionLabel(row.action) }}
          </span>
        </header>
        <div class="pick-body">
          <div class="meta-row">
            <span class="meta-label">置信度</span>
            <span class="meta-value">
              {{
                toNum(row.confidence) == null
                  ? '—'
                  : (toNum(row.confidence) ?? 0).toFixed(4)
              }}
            </span>
          </div>
          <div class="meta-row">
            <span class="meta-label">模型</span>
            <span class="meta-value">{{ row.model_name || '—' }} / {{ row.provider_name || '—' }}</span>
          </div>
          <div class="meta-row">
            <span class="meta-label">生成时间</span>
            <span class="meta-value">{{ row.pick_time }}</span>
          </div>
          <p v-if="row.reason" class="reason">{{ row.reason }}</p>
          <p v-else class="reason muted">（无理由 — LLM 可能未返回有效 JSON）</p>
        </div>
        <footer class="pick-foot">
          <button
            :disabled="generating[row.ts_code]"
            class="btn-sm"
            @click="regenerate(row.ts_code)"
          >
            {{ generating[row.ts_code] ? '生成中…' : '再生成' }}
          </button>
        </footer>
      </article>
    </section>
  </div>
</template>

<style scoped>
.ai-pick-view {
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
.pick-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: var(--space-3);
}
.pick-card {
  background: var(--bg-secondary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  padding: var(--space-3);
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}
.pick-card.action-buy { border-left: 4px solid var(--color-up, #f56c6c); }
.pick-card.action-sell { border-left: 4px solid var(--color-down, #67c23a); }
.pick-card.action-hold { border-left: 4px solid var(--color-info, #909399); }
.pick-card.action-unknown { border-left: 4px solid var(--border-secondary); }
.pick-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.ts-code {
  font-weight: 600;
  font-size: var(--font-md);
}
.action-badge {
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  color: white;
}
.action-badge.action-buy { background: var(--color-up, #f56c6c); }
.action-badge.action-sell { background: var(--color-down, #67c23a); }
.action-badge.action-hold { background: var(--color-info, #909399); }
.action-badge.action-unknown { background: var(--text-secondary); }
.meta-row {
  display: flex;
  justify-content: space-between;
  font-size: var(--font-sm);
}
.meta-label { color: var(--text-secondary); }
.meta-value { color: var(--text-primary); }
.reason {
  font-size: var(--font-sm);
  color: var(--text-primary);
  margin: var(--space-1) 0 0 0;
  padding: var(--space-2);
  background: var(--bg-primary);
  border-radius: var(--radius-sm);
}
.reason.muted { color: var(--text-secondary); font-style: italic; }
.pick-foot {
  display: flex;
  justify-content: flex-end;
  margin-top: var(--space-1);
}
.btn-sm {
  padding: 2px 8px;
  background: transparent;
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
  cursor: pointer;
  font-size: var(--font-xs);
  color: var(--text-primary);
}
.btn-sm:disabled { opacity: 0.5; cursor: not-allowed; }
</style>
