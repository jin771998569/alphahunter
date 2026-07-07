<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'

import { fetchRealtime, fetchStockDetail, type Quote, type StockDetail } from '@/api/market'
import { useWebSocket } from '@/composables/useWebSocket'

interface MarketWSMessage {
  type: 'quote' | 'subscribed' | 'unsubscribed' | 'error' | 'pong' | string
  code?: string
  data?: Quote | string[]
  message?: string
}

const route = useRoute()
const code = computed(() => (route.params.code as string) || '')

const detail = ref<StockDetail | null>(null)
const quote = ref<Quote | null>(null)
const loading = ref(false)
const wsError = ref('')

const ws = useWebSocket(() => {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${protocol}//${window.location.host}/ws/market`
})

const price = computed(() => toNumber(quote.value?.price))
const preClose = computed(() => toNumber(quote.value?.pre_close))
const changePct = computed(() => {
  if (price.value == null || preClose.value == null || preClose.value === 0) return null
  return ((price.value - preClose.value) / preClose.value) * 100
})
const snapshotTime = computed(() => {
  if (!quote.value?.snapshot_time) return '—'
  return new Date(quote.value.snapshot_time).toLocaleString()
})

onMounted(async () => {
  await loadSnapshot()
  ws.connect()
})

watch(
  () => ws.connected.value,
  (connected) => {
    if (connected) subscribe(code.value)
  },
)

watch(code, async (next, prev) => {
  if (prev && ws.connected.value) {
    ws.send({ action: 'unsubscribe', codes: [prev] })
  }
  detail.value = null
  quote.value = null
  wsError.value = ''
  await loadSnapshot()
  if (next && ws.connected.value) subscribe(next)
})

watch(
  () => ws.lastMessage.value,
  (raw) => {
    const msg = asMarketWSMessage(raw)
    if (!msg) return
    if (msg.type === 'error') {
      wsError.value = msg.message || 'WebSocket error'
      return
    }
    if (msg.type === 'quote' && msg.code === code.value && msg.data && !Array.isArray(msg.data)) {
      quote.value = { ...quote.value, ...msg.data }
    }
  },
)

async function loadSnapshot() {
  if (!code.value) return
  loading.value = true
  try {
    const [stockDetail, quoteResp] = await Promise.all([
      fetchStockDetail(code.value),
      fetchRealtime([code.value]),
    ])
    detail.value = stockDetail
    quote.value = quoteResp.quotes[0] ?? null
  } finally {
    loading.value = false
  }
}

function subscribe(tsCode: string) {
  if (!tsCode) return
  ws.send({ action: 'subscribe', codes: [tsCode] })
}

function asMarketWSMessage(raw: unknown): MarketWSMessage | null {
  if (!raw || typeof raw !== 'object') return null
  return raw as MarketWSMessage
}

function toNumber(value: unknown): number | null {
  if (value == null) return null
  if (typeof value === 'number') return Number.isFinite(value) ? value : null
  if (typeof value === 'string') {
    const n = Number(value)
    return Number.isFinite(n) ? n : null
  }
  return null
}

function formatNumber(value: unknown, digits = 2) {
  const n = toNumber(value)
  return n == null ? '—' : n.toFixed(digits)
}
</script>

<template>
  <div>
    <div class="page-header">
      <div>
        <h2>个股详情 {{ code ? `· ${code}` : '' }}</h2>
        <p class="lead">G13.2：HTTP 首屏快照 + WebSocket 实时行情推送。</p>
      </div>
      <div class="actions">
        <el-tag :type="ws.connected.value ? 'success' : 'info'" effect="light">
          WS {{ ws.connected.value ? '已连接' : '未连接' }}
        </el-tag>
        <el-button size="small" :loading="loading" @click="loadSnapshot">刷新快照</el-button>
      </div>
    </div>

    <el-alert
      v-if="wsError"
      class="section"
      type="warning"
      :closable="false"
      :title="wsError"
      show-icon
    />

    <el-row :gutter="16" class="section">
      <el-col :span="8">
        <el-card shadow="hover">
          <template #header>实时价格</template>
          <div class="price" :class="{ up: (changePct ?? 0) >= 0, down: (changePct ?? 0) < 0 }">
            {{ formatNumber(price) }}
          </div>
          <div class="muted">更新：{{ snapshotTime }}</div>
        </el-card>
      </el-col>
      <el-col :span="8">
        <el-card shadow="hover">
          <template #header>涨跌幅</template>
          <div class="price" :class="{ up: (changePct ?? 0) >= 0, down: (changePct ?? 0) < 0 }">
            {{ changePct == null ? '—' : `${changePct.toFixed(2)}%` }}
          </div>
          <div class="muted">昨收：{{ formatNumber(preClose) }}</div>
        </el-card>
      </el-col>
      <el-col :span="8">
        <el-card shadow="hover">
          <template #header>基础信息</template>
          <div class="info-line"><span>名称</span><strong>{{ detail?.name ?? '—' }}</strong></div>
          <div class="info-line"><span>市场</span><strong>{{ detail?.market ?? '—' }}</strong></div>
          <div class="info-line"><span>行业</span><strong>{{ detail?.industry_code ?? '—' }}</strong></div>
        </el-card>
      </el-col>
    </el-row>

    <el-card class="section">
      <template #header>Level-1 行情</template>
      <el-descriptions :column="4" border>
        <el-descriptions-item label="今开">{{ formatNumber(quote?.open) }}</el-descriptions-item>
        <el-descriptions-item label="最高">{{ formatNumber(quote?.high) }}</el-descriptions-item>
        <el-descriptions-item label="最低">{{ formatNumber(quote?.low) }}</el-descriptions-item>
        <el-descriptions-item label="成交量">{{ formatNumber(quote?.vol, 0) }}</el-descriptions-item>
        <el-descriptions-item label="成交额">{{ formatNumber(quote?.amount, 0) }}</el-descriptions-item>
        <el-descriptions-item label="买一">{{ formatNumber(quote?.bid1) }}</el-descriptions-item>
        <el-descriptions-item label="买一量">{{ formatNumber(quote?.bid1_vol, 0) }}</el-descriptions-item>
        <el-descriptions-item label="卖一">{{ formatNumber(quote?.ask1) }}</el-descriptions-item>
        <el-descriptions-item label="卖一量">{{ formatNumber(quote?.ask1_vol, 0) }}</el-descriptions-item>
      </el-descriptions>
    </el-card>
  </div>
</template>

<style scoped>
.page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}
.actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.lead,
.muted {
  color: var(--el-text-color-secondary);
}
.section {
  margin-top: 16px;
}
.price {
  font-size: 32px;
  font-weight: 700;
  line-height: 1.2;
}
.up {
  color: #f56c6c;
}
.down {
  color: #67c23a;
}
.info-line {
  display: flex;
  justify-content: space-between;
  margin-bottom: 8px;
}
.info-line span {
  color: var(--el-text-color-secondary);
}
</style>
