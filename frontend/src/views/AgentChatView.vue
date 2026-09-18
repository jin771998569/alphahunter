<script setup lang="ts">
import { onMounted, ref, nextTick, computed } from 'vue'
import { ElMessage } from 'element-plus'
import {
  listStrategies,
  chat,
  parseMessages,
  type Strategy,
  type AgentMessage,
} from '@/api/agent'

const strategies = ref<Strategy[]>([])
const selectedStrategy = ref<string>('ma_cross')
const tsCode = ref<string>('600519.SH')
const messages = ref<AgentMessage[]>([])
const currentConvId = ref<number>(0)
const inputText = ref<string>('')
const loading = ref(false)
const chatScrollRef = ref<HTMLDivElement | null>(null)

const STARTER_PROMPTS: Record<string, string> = {
  ma_cross: '请帮我看一下当前均线状态，有没有金叉或死叉信号？',
  chan: '帮我分析一下最近的笔和线段结构，有没有买卖点？',
  elliott_wave: '当前价格处于波浪的哪个阶段？后续空间怎么看？',
  trend_following: '当前是不是上升趋势？给个顺势入场点位和止损。',
  event_driven: '最近有哪些重要事件会影响走势？需要警惕什么？',
  growth_quality: '基本面质量评级如何？ROE / 增速 / 毛利率的趋势怎样？',
}

const loadStrategies = async () => {
  try {
    const r = await listStrategies()
    strategies.value = r.items
    if (r.items.length > 0 && !r.items.find(s => s.name === selectedStrategy.value)) {
      selectedStrategy.value = r.items[0].name
    }
  } catch (e) {
    console.error(e)
  }
}

onMounted(loadStrategies)

const selectedStrategyDesc = computed(() => {
  return strategies.value.find(s => s.name === selectedStrategy.value)?.description ?? ''
})

const scrollToBottom = async () => {
  await nextTick()
  if (chatScrollRef.value) {
    chatScrollRef.value.scrollTop = chatScrollRef.value.scrollHeight
  }
}

const send = async () => {
  const text = inputText.value.trim()
  if (!text) return
  if (!tsCode.value.trim()) {
    ElMessage.warning('请输入股票代码')
    return
  }
  if (!selectedStrategy.value) {
    ElMessage.warning('请选择策略')
    return
  }
  messages.value.push({ role: 'user', content: text })
  inputText.value = ''
  await scrollToBottom()
  loading.value = true
  try {
    const resp = await chat({
      strategy: selectedStrategy.value,
      ts_code: tsCode.value.trim(),
      message: text,
      conversation_id: currentConvId.value || undefined,
    })
    currentConvId.value = resp.conversation_id
    messages.value = parseMessages(
      JSON.stringify(resp.messages.length ? resp.messages : [
        ...messages.value,
        { role: 'assistant', content: resp.reply },
      ])
    )
    const hasAssistant = messages.value.some(m => m.role === 'assistant' && m.content === resp.reply)
    if (!hasAssistant) {
      messages.value.push({ role: 'assistant', content: resp.reply })
    }
  } catch (e: any) {
    messages.value.push({
      role: 'assistant',
      content: '（请求失败：' + (e?.message || '未知错误') + '）',
    })
  } finally {
    loading.value = false
    await scrollToBottom()
  }
}

const reset = () => {
  currentConvId.value = 0
  messages.value = []
}

const fillStarter = () => {
  const s = STARTER_PROMPTS[selectedStrategy.value]
  if (s) inputText.value = s
}

const onStrategyChange = () => {
  reset()
}
</script>

<template>
  <div class="page page-shell">
    <!-- 顶 bar：标题 + 股票 + 策略 -->
    <header class="topbar">
      <div>
        <div class="hero-eyebrow">AI RESEARCH</div>
        <h1 class="page-title">
          Agent 策略问股
        </h1>
        <p class="muted">
          多轮投研对话 · LLM 驱动 · 6 策略模板
        </p>
      </div>
      <div class="config-form">
        <el-input
          v-model="tsCode"
          placeholder="600519.SH"
          size="default"
          class="ts-input"
        />
        <el-select
          v-model="selectedStrategy"
          class="strategy-select"
          @change="onStrategyChange"
        >
          <el-option
            v-for="s in strategies"
            :key="s.name"
            :label="s.name"
            :value="s.name"
          />
        </el-select>
      </div>
      <el-button @click="reset">
        新建会话
      </el-button>
    </header>

    <p
      v-if="selectedStrategyDesc"
      class="strategy-hint muted"
    >
      {{ selectedStrategyDesc }}
    </p>

    <!-- 对话区 -->
    <section class="chat-panel">
      <div
        ref="chatScrollRef"
        v-loading="loading"
        class="chat-scroll"
      >
        <div
          v-if="messages.length === 0"
          class="empty-hint"
        >
          <div class="empty-icon">
            💬
          </div>
          <div class="empty-text">
            开始提问，或点下方填示例问题
          </div>
        </div>
        <div
          v-for="(m, i) in messages"
          :key="i"
          class="bubble"
          :class="m.role === 'user' ? 'bubble-user' : 'bubble-assistant'"
        >
          <div class="bubble-avatar">
            {{ m.role === 'user' ? '我' : 'AI' }}
          </div>
          <div class="bubble-body">
            <div class="bubble-content">
              {{ m.content }}
            </div>
          </div>
        </div>
      </div>

      <div class="composer">
        <el-input
          v-model="inputText"
          type="textarea"
          :rows="3"
          placeholder="输入你的问题，回车发送（Shift+回车 换行）"
          :disabled="loading"
          @keydown.enter.exact.prevent="send"
        />
        <div class="composer-actions">
          <span class="muted hint">
            会话 #{{ currentConvId || '新' }} · 策略 {{ selectedStrategy }}
          </span>
          <div class="composer-buttons">
            <el-button
              :disabled="loading"
              @click="fillStarter"
            >
              示例问题
            </el-button>
            <el-button
              type="primary"
              :loading="loading"
              @click="send"
            >
              发送
            </el-button>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.page {
  padding-top: var(--space-8);
  padding-bottom: var(--space-8);
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  height: calc(100vh - var(--header-height) - var(--space-6));
}

.topbar {
  display: flex;
  align-items: center;
  gap: var(--space-4);
  padding: var(--space-3) var(--space-5);
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
}
.topbar > div:first-child {
  flex: 1;
}
.hero-eyebrow {
  margin-bottom: var(--space-2);
  color: var(--brand-teal, var(--brand));
  font-size: var(--font-xs);
  font-weight: 700;
  letter-spacing: 0.12em;
}
.page-title {
  font-size: var(--font-xl);
  font-weight: 600;
  margin: 0 0 2px;
}
.config-form {
  display: flex;
  gap: var(--space-2);
}
.ts-input {
  width: 140px;
}
.strategy-select {
  width: 180px;
}

.strategy-hint {
  margin: 0;
  padding: 0 var(--space-2);
  font-size: var(--font-sm);
}

.chat-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  overflow: hidden;
  min-height: 0;
}
.chat-scroll {
  flex: 1;
  overflow-y: auto;
  padding: var(--space-4) var(--space-5);
  min-height: 0;
}
.empty-hint {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 100%;
  color: var(--text-tertiary);
  gap: var(--space-3);
}
.empty-icon {
  font-size: 48px;
  opacity: 0.5;
}
.empty-text {
  font-size: var(--font-sm);
}

.bubble {
  display: flex;
  gap: var(--space-2);
  margin-bottom: var(--space-3);
  max-width: 80%;
}
.bubble-user {
  margin-left: auto;
  flex-direction: row-reverse;
}
.bubble-assistant {
  margin-right: auto;
}
.bubble-avatar {
  flex-shrink: 0;
  width: 32px;
  height: 32px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: var(--font-xs);
  font-weight: 600;
  color: var(--text-primary);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-primary);
}
.bubble-user .bubble-avatar {
  background: var(--brand-soft);
  border-color: var(--brand);
  color: var(--brand);
}
.bubble-assistant .bubble-avatar {
  background: var(--up-soft);
  border-color: var(--up);
  color: var(--up);
}
.bubble-body {
  flex: 1;
  min-width: 0;
}
.bubble-content {
  background: var(--bg-tertiary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  padding: var(--space-3) var(--space-4);
  line-height: 1.7;
  font-size: var(--font-sm);
  color: var(--text-primary);
  white-space: pre-wrap;
  word-break: break-word;
}
.bubble-user .bubble-content {
  background: var(--brand-soft);
  border-color: var(--brand);
  color: var(--text-primary);
}

.composer {
  border-top: 1px solid var(--border-secondary);
  padding: var(--space-3) var(--space-5);
  background: var(--bg-secondary);
}
.composer-actions {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: var(--space-2);
  gap: var(--space-3);
}
.composer-buttons {
  display: flex;
  gap: var(--space-2);
}
.hint {
  font-size: var(--font-xs);
}
</style>
