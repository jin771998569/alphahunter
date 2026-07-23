<script setup lang="ts">
// AI 选股最新信号 badge (Phase G19.4).
//
// Compact verdict card for the StockDetail panel. Shows
// the latest LLM pick for the current ts_code — action /
// confidence / model / pick time / reason. Empty state
// when no pick yet ("no AI pick yet — trigger one below").
//
// Modeled on the G18.5 badge pattern (CancelSignalBadge
// etc): data prop carries the row (or null for 404 from
// the API), and a "生成" button calls postAIPickGenerate
// to trigger an LLM call on demand.

import { computed, ref } from 'vue'

import {
  postAIPickGenerate,
  toNum,
  type AIPickRow,
} from '@/api/ai_pick'

const props = defineProps<{
  tsCode?: string
  data?: AIPickRow | null
}>()

const emit = defineEmits<{
  (e: 'refresh'): void
}>()

const generating = ref(false)
const generateError = ref<string | null>(null)

const actionClass = computed(() => {
  if (!props.data) return 'action-unknown'
  return `action-${props.data.action}`
})

const actionLabel = computed(() => {
  if (!props.data) return '—'
  const a = props.data.action
  if (a === 'buy') return '买'
  if (a === 'sell') return '卖'
  if (a === 'hold') return '持'
  return a || '—'
})

const confidenceDisplay = computed(() => {
  const n = toNum(props.data?.confidence)
  if (n == null) return '—'
  return n.toFixed(4)
})

const hasPick = computed(() => props.data != null)

async function generate() {
  if (!props.tsCode || generating.value) return
  generating.value = true
  generateError.value = null
  try {
    await postAIPickGenerate({ ts_code: props.tsCode })
    emit('refresh')
  } catch (e) {
    generateError.value = (e as Error).message
  } finally {
    generating.value = false
  }
}
</script>

<template>
  <div class="ai-pick-badge" :class="actionClass">
    <div v-if="hasPick" class="badge-content">
      <div class="badge-row">
        <span class="action-badge" :class="actionClass">{{ actionLabel }}</span>
        <span class="confidence">
          置信度
          <span class="confidence-value">{{ confidenceDisplay }}</span>
        </span>
        <span v-if="data" class="meta">
          {{ data.model_name || '—' }} / {{ data.provider_name || '—' }}
        </span>
        <span v-if="data" class="meta pick-time">
          {{ data.pick_time }}
        </span>
      </div>
      <p v-if="data?.reason" class="reason">{{ data.reason }}</p>
      <p v-else class="reason muted">（无理由 — LLM 未返回有效 JSON）</p>
      <div class="actions">
        <button :disabled="generating" class="btn-sm" @click="generate">
          {{ generating ? '生成中…' : '再生成' }}
        </button>
      </div>
    </div>
    <div v-else class="badge-empty">
      <span class="muted">暂无 AI 选股信号</span>
      <button
        :disabled="!tsCode || generating"
        class="btn-sm"
        @click="generate"
      >
        {{ generating ? '生成中…' : '立即生成' }}
      </button>
    </div>
    <div v-if="generateError" class="error">
      {{ generateError }}
    </div>
  </div>
</template>

<style scoped>
.ai-pick-badge {
  padding: var(--space-3);
  background: var(--bg-secondary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}
.ai-pick-badge.action-buy { border-left: 4px solid var(--color-up, #f56c6c); }
.ai-pick-badge.action-sell { border-left: 4px solid var(--color-down, #67c23a); }
.ai-pick-badge.action-hold { border-left: 4px solid var(--color-info, #909399); }
.ai-pick-badge.action-unknown { border-left: 4px solid var(--border-secondary); }
.badge-content { display: flex; flex-direction: column; gap: var(--space-2); }
.badge-row {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  flex-wrap: wrap;
}
.action-badge {
  padding: 2px 10px;
  border-radius: var(--radius-sm);
  font-size: var(--font-sm);
  color: white;
  font-weight: 600;
}
.action-badge.action-buy { background: var(--color-up, #f56c6c); }
.action-badge.action-sell { background: var(--color-down, #67c23a); }
.action-badge.action-hold { background: var(--color-info, #909399); }
.action-badge.action-unknown { background: var(--text-secondary); }
.confidence {
  font-size: var(--font-sm);
  color: var(--text-secondary);
}
.confidence-value {
  margin-left: var(--space-1);
  color: var(--text-primary);
  font-weight: 600;
  font-family: var(--font-mono, monospace);
}
.meta {
  font-size: var(--font-xs);
  color: var(--text-secondary);
}
.pick-time { margin-left: auto; }
.reason {
  margin: 0;
  font-size: var(--font-sm);
  padding: var(--space-2);
  background: var(--bg-primary);
  border-radius: var(--radius-sm);
}
.reason.muted {
  color: var(--text-secondary);
  font-style: italic;
}
.actions { display: flex; justify-content: flex-end; }
.btn-sm {
  padding: 2px 10px;
  background: transparent;
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
  cursor: pointer;
  font-size: var(--font-xs);
  color: var(--text-primary);
}
.btn-sm:disabled { opacity: 0.5; cursor: not-allowed; }
.badge-empty {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
}
.muted { color: var(--text-secondary); font-size: var(--font-sm); }
.error {
  font-size: var(--font-xs);
  color: var(--color-danger, #f56c6c);
}
</style>
