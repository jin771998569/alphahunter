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

// Default starter message to help users kick off.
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
  // Push the user message optimistically so the UI feels responsive.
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
    // Parse messages back from server to keep our local view in sync.
    messages.value = parseMessages(
      JSON.stringify(resp.messages.length ? resp.messages : [
        ...messages.value,
        { role: 'assistant', content: resp.reply },
      ])
    )
    // If server didn't echo a clean history, append the reply directly.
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
  // Switching strategy starts a new conversation so the system-prompt
  // context (which is per-conversation) matches.
  reset()
}
</script>

<template>
  <div class="agent-chat-view">
    <header class="page-header">
      <div>
        <h2>💬 Agent 策略问股</h2>
        <p class="lead">基于 LLM 的多轮投研对话；选策略 → 提问题 → 持续追问。</p>
      </div>
      <el-button @click="reset">新建会话</el-button>
    </header>

    <el-card class="config-card">
      <el-form :inline="true">
        <el-form-item label="股票代码">
          <el-input
            v-model="tsCode"
            placeholder="600519.SH"
            style="width: 140px"
          />
        </el-form-item>
        <el-form-item label="策略">
          <el-select
            v-model="selectedStrategy"
            @change="onStrategyChange"
            style="width: 200px"
          >
            <el-option
              v-for="s in strategies"
              :key="s.name"
              :label="s.name"
              :value="s.name"
            />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button size="small" @click="fillStarter">填充示例问题</el-button>
        </el-form-item>
      </el-form>
      <p class="strategy-desc">{{ selectedStrategyDesc }}</p>
    </el-card>

    <el-card class="chat-card">
      <div ref="chatScrollRef" class="chat-scroll" v-loading="loading">
        <div v-if="messages.length === 0" class="empty-hint">
          <el-empty description="开始提问，或点上方「填充示例问题」" />
        </div>
        <div
          v-for="(m, i) in messages"
          :key="i"
          class="bubble"
          :class="m.role === 'user' ? 'bubble-user' : 'bubble-assistant'"
        >
          <div class="bubble-role">
            {{ m.role === 'user' ? '你' : 'Agent' }}
          </div>
          <div class="bubble-content">{{ m.content }}</div>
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
          <span class="hint">
            会话 ID: {{ currentConvId || '（新）' }} · 策略: {{ selectedStrategy }}
          </span>
          <el-button type="primary" :loading="loading" @click="send">发送</el-button>
        </div>
      </div>
    </el-card>
  </div>
</template>

<style scoped>
.agent-chat-view {
  display: flex;
  flex-direction: column;
  gap: 16px;
  height: calc(100vh - 120px);
}
.page-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
}
.lead {
  color: var(--el-text-color-secondary);
  margin-top: 4px;
}
.config-card .el-form-item {
  margin-bottom: 0;
}
.strategy-desc {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  margin-top: 4px;
  padding-left: 4px;
}
.chat-card {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.chat-scroll {
  flex: 1;
  overflow-y: auto;
  padding: 16px;
  min-height: 320px;
  max-height: calc(100vh - 480px);
  background: var(--el-fill-color-blank);
}
.empty-hint {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
}
.bubble {
  margin-bottom: 12px;
  max-width: 80%;
  padding: 10px 14px;
  border-radius: 8px;
  line-height: 1.6;
  word-break: break-word;
  white-space: pre-wrap;
}
.bubble-user {
  background: var(--el-color-primary-light-9);
  margin-left: auto;
  border: 1px solid var(--el-color-primary-light-7);
}
.bubble-assistant {
  background: var(--el-fill-color-light);
  margin-right: auto;
  border: 1px solid var(--el-border-color-lighter);
}
.bubble-role {
  font-size: 11px;
  color: var(--el-text-color-secondary);
  margin-bottom: 4px;
}
.bubble-content {
  font-size: 14px;
}
.composer {
  border-top: 1px solid var(--el-border-color-lighter);
  padding: 12px;
  background: var(--el-bg-color);
}
.composer-actions {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: 8px;
}
.hint {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
</style>