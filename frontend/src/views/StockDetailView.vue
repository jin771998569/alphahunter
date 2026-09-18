<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import {
  fetchKLine,
  fetchRealtime,
  fetchStockDetail,
  fetchStocks,
  type KLinePoint,
  type Quote,
  type StockDetail,
} from '@/api/market'
import { fetchChipDistribution, type ChipDistribution } from '@/api/chip'
import { fetchDepthByCode, fetchDepthAggregateByCode, type DepthByCodeResp, type DepthAggregateByCodeResp } from '@/api/depth'
import { fetchLargeOrderByCode, type LargeOrderByCodeResp } from '@/api/large_order'
import { fetchCancelSignalByCode, type CancelSignalByCodeResp } from '@/api/cancel_signal'
import { fetchAIPickLatestByCode, type AIPickRow } from '@/api/ai_pick'
import { fetchNewsLatestByCode, type NewsRow } from '@/api/news'
import { fetchImbalanceByCode, fetchSpreadSignalByCode, fetchBookLockByCode, type ImbalanceRow, type SpreadSignalRow, type BookLockRow } from '@/api/extra_signals'
import { useWebSocket } from '@/composables/useWebSocket'
import KLineChart from '@/components/KLineChart.vue'
import ChipDistributionChart from '@/components/ChipDistributionChart.vue'
import ChipMetricsPanel from '@/components/ChipMetricsPanel.vue'
import TopListByCodePanel from '@/components/TopListByCodePanel.vue'
import ZtPoolByCodePanel from '@/components/ZtPoolByCodePanel.vue'
import DepthLadderChart from '@/components/DepthLadderChart.vue'
import LargeOrderStream from '@/components/LargeOrderStream.vue'
import LargeOrderSideFlow from '@/components/LargeOrderSideFlow.vue'
import CancelSignalBadge from '@/components/CancelSignalBadge.vue'
import CancelSignalBarChart from '@/components/CancelSignalBarChart.vue'
import AIPickBadge from '@/components/AIPickBadge.vue'
import NewsPanel from '@/components/NewsPanel.vue'
import ImbalancePanel from '@/components/ImbalancePanel.vue'
import SpreadSignalPanel from '@/components/SpreadSignalPanel.vue'
import BookLockPanel from '@/components/BookLockPanel.vue'
import ExtraSignalsAggregateChart from '@/components/ExtraSignalsAggregateChart.vue'
import DepthProfilePanel from '@/components/DepthProfilePanel.vue'

interface MarketWSMessage {
  type: 'quote' | 'subscribed' | 'unsubscribed' | 'error' | 'pong' | string
  code?: string
  data?: Quote | string[]
  message?: string
}

const route = useRoute()
const router = useRouter()
const code = computed(() => (route.params.code as string) || '')

const detail = ref<StockDetail | null>(null)
const quote = ref<Quote | null>(null)
const klines = ref<KLinePoint[]>([])
const loading = ref(false)
const wsError = ref('')
const loadWarnings = ref<string[]>([])
const flashState = ref<'up' | 'down' | ''>('')

// G16.4: chip distribution panel state. Loaded in parallel with
// the rest of the snapshot so a slow / failing chip call doesn't
// block the page from rendering. If null, the chart shows its
// built-in "暂无筹码数据" empty state.
const chipData = ref<ChipDistribution | null>(null)

// G18.5: 盘口 panels. Same parallel-load pattern as chipData —
// failure on any of these is silent (the panel shows its empty
// state) so a slow upstream doesn't block the rest of the page.
const depthData = ref<DepthByCodeResp | null>(null)
const depthAggregateData = ref<DepthAggregateByCodeResp | null>(null)
const largeOrderData = ref<LargeOrderByCodeResp | null>(null)
const cancelSignalData = ref<CancelSignalByCodeResp | null>(null)
// G19.4: latest AI 选股 verdict for the current code. null
// when the API returned 404 (no pick yet) or before the
// first load. Cleared on code change in the watch handler.
const aiPickData = ref<AIPickRow | null>(null)
// G21.3: latest N news / 公告 articles for the current code.
// null when the API returned 404 (no news yet) or before the
// first load. Cleared on code change in the watch handler.
const newsData = ref<NewsRow[] | null>(null)
// G18.10: order-book imbalance + spread-widening signals for
// the current code. null when the API returned 404 (no
// signals yet) or before the first load. Cleared on code
// change in the watch handler.
const imbalanceData = ref<ImbalanceRow[] | null>(null)
const spreadData = ref<SpreadSignalRow[] | null>(null)
const bookLockData = ref<BookLockRow[] | null>(null)

// G18.11c: 盘口 panel period selector (1m / 5m / 15m).
// Controls the cancel-signal fetch window and the bar
// chart's bucket size. Default '5m' matches the prior
// hard-coded behavior (60min window, 5min buckets) so
// existing users see no change on first load.
const pankouPeriod = ref<'1m' | '5m' | '15m'>('5m')

/** Cancel-signal fetch window (minutes) by period. Wider
 *  windows for longer periods so the bar count stays
 *  consistent (≈12 bars for the common cases). */
const cancelSignalMinutes = computed(() => {
  if (pankouPeriod.value === '1m') return 30
  if (pankouPeriod.value === '5m') return 60
  return 120 // '15m'
})

/** Cancel-signal bar chart bucket size (minutes) by
 *  period. Smaller buckets = more bars = finer temporal
 *  resolution. */
const cancelBarBucketMinutes = computed(() => {
  if (pankouPeriod.value === '1m') return 1
  if (pankouPeriod.value === '5m') return 5
  return 15 // '15m'
})

/** G18.10/11c: extra-signals (imbalance / spread /
 *  book_lock) share the period selector with the cancel
 * signal. Same window semantics (so the bucket count
 * stays in the 8-30 range) and same bucket size (so the
 * extra-signals aggregate chart and the cancel-signal
 * bar chart align on the x-axis when viewed together).
 * 单一 period state, 4 fetches + 2 charts. */
const extraSignalsMinutes = computed(() => cancelSignalMinutes.value)
const extraSignalsBucketMinutes = computed(() => cancelBarBucketMinutes.value)

/** Human-readable window label for the badge / cell head. */
const cancelSignalWindowLabel = computed(() => {
  const m = cancelSignalMinutes.value
  if (m < 60) return `近 ${m} 分钟`
  if (m < 1440) return `近 ${m / 60} 小时`
  return `近 ${m / 1440} 天`
})

/** Radio options for the 盘口 period selector. The label
 *  is the visible button text; the value is the period
 *  token. Adding a 30m tier is a future option (would
 *  pair with a 30min bucket and 4h window). */
const pankouPeriodOptions: ReadonlyArray<{ value: '1m' | '5m' | '15m'; label: string }> = [
  { value: '1m', label: '1m' },
  { value: '5m', label: '5m' },
  { value: '15m', label: '15m' },
]

const ws = useWebSocket(() => {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${protocol}//${window.location.host}/ws/market`
})

const price = computed(() => toNumber(quote.value?.price))
const preClose = computed(() => toNumber(quote.value?.pre_close))
const open = computed(() => toNumber(quote.value?.open))
const high = computed(() => toNumber(quote.value?.high))
const low = computed(() => toNumber(quote.value?.low))
const change = computed(() => {
  if (price.value == null || preClose.value == null) return null
  return price.value - preClose.value
})
const changePct = computed(() => {
  if (change.value == null || preClose.value == null || preClose.value === 0) return null
  return (change.value / preClose.value) * 100
})
const snapshotTime = computed(() => {
  if (!quote.value?.snapshot_time) return '—'
  return new Date(quote.value.snapshot_time).toLocaleString('zh-CN', { hour12: false })
})

const direction = computed<'up' | 'down' | 'flat'>(() => {
  if (changePct.value == null || changePct.value === 0) return 'flat'
  return changePct.value >= 0 ? 'up' : 'down'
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
  klines.value = []
  chipData.value = null
  depthData.value = null
  depthAggregateData.value = null
  largeOrderData.value = null
  cancelSignalData.value = null
  aiPickData.value = null
  newsData.value = null
  imbalanceData.value = null
  spreadData.value = null
  bookLockData.value = null
  wsError.value = ''
  loadWarnings.value = []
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
      const newPrice = toNumber((msg.data as Quote).price)
      const oldPrice = price.value
      quote.value = { ...quote.value, ...msg.data }
      if (newPrice != null && oldPrice != null && newPrice !== oldPrice) {
        flashState.value = newPrice > oldPrice ? 'up' : 'down'
        setTimeout(() => (flashState.value = ''), 600)
      }
    }
  },
)

async function loadSnapshot() {
  loading.value = true
  loadWarnings.value = []
  try {
    if (!code.value) {
      try {
        const first = await fetchStocks({ is_active: 1, limit: 1, offset: 0 })
        if (first.items[0]) {
          await router.replace(`/stocks/${first.items[0].ts_code}`)
        } else {
          loadWarnings.value.push('暂无可用股票')
        }
      } catch {
        loadWarnings.value.push('股票列表加载失败')
      }
      return
    }

    const [
      stockResult,
      quoteResult,
      klineResult,
      chipResult,
      depthResult,
      depthAggregateResult,
      largeOrderResult,
      aiPickResult,
      newsResult,
      imbalanceResult,
      spreadResult,
      bookLockResult,
    ] = await Promise.allSettled([
      fetchStockDetail(code.value),
      fetchRealtime([code.value]),
      fetchKLine(code.value, { freq: 'daily', limit: 120 }),
      fetchChipDistribution(code.value),
      fetchDepthByCode(code.value),
      fetchDepthAggregateByCode(code.value, { period: pankouPeriod.value }),
      fetchLargeOrderByCode(code.value, { minutes: 1440 * 14 }),
      fetchAIPickLatestByCode(code.value),
      fetchNewsLatestByCode(code.value, { limit: 10 }),
      fetchImbalanceByCode(code.value, { minutes: 60 }),
      fetchSpreadSignalByCode(code.value, { minutes: 60 }),
      fetchBookLockByCode(code.value, { minutes: 60 }),
    ])

    // G18.11c: cancel signal is fetched separately (via
    // reloadCancelSignal) so the period watch can re-fire
    // just this fetch without reloading the whole snapshot.
    // Initial load calls reloadCancelSignal too — single
    // code path keeps the data flow symmetric.
    await reloadCancelSignal()

    if (stockResult.status === 'fulfilled') {
      detail.value = stockResult.value
    } else {
      loadWarnings.value.push('基础信息加载失败')
    }
    if (quoteResult.status === 'fulfilled') {
      quote.value = quoteResult.value.quotes[0] ?? null
    } else {
      loadWarnings.value.push('实时行情加载失败')
    }
    if (klineResult.status === 'fulfilled') {
      klines.value = klineResult.value.points
    } else {
      loadWarnings.value.push('K 线加载失败')
    }
    // G16.4: chip failure is non-fatal — a 404 (no kline data) or
    // 5xx just leaves chipData null so the chart shows its empty
    // state. We don't push to loadWarnings because "no chip data"
    // is a normal state for a just-listed code, not a UX problem.
    if (chipResult.status === 'fulfilled') {
      chipData.value = chipResult.value
    } else {
      chipData.value = null
    }
    // G18.5: same pattern for depth / large_order / cancel_signal.
    // Each panel has its own built-in empty state, so a missing
    // or errored response just renders the muted fallback line.
    if (depthResult.status === 'fulfilled') {
      depthData.value = depthResult.value
    } else {
      depthData.value = null
    }
    // G18.x.b: depth volume profile (bucketed bid/ask
    // volume). Same silent-fail-on-error pattern as
    // the sibling panels — a missing or errored response
    // renders the empty state in DepthProfilePanel.
    if (depthAggregateResult.status === 'fulfilled') {
      depthAggregateData.value = depthAggregateResult.value
    } else {
      depthAggregateData.value = null
    }
    if (largeOrderResult.status === 'fulfilled') {
      largeOrderData.value = largeOrderResult.value
    } else {
      largeOrderData.value = null
    }
    // G19.4: latest AI verdict. fetchAIPickLatestByCode
    // returns null on 404 (no pick yet for this code) which
    // is the "no signal yet" case the badge handles via its
    // empty-state branch. silent-fail on error per the G18.5
    // pattern (each panel degrades independently).
    if (aiPickResult.status === 'fulfilled') {
      aiPickData.value = aiPickResult.value
    } else {
      aiPickData.value = null
    }
    // G21.3: news / 公告 articles. fetchNewsLatestByCode
    // returns null on 404 (no news yet) which the panel
    // handles via its empty-state branch. silent-fail on
    // error per the G18.5 / G19.4 pattern (each panel
    // degrades independently).
    if (newsResult.status === 'fulfilled') {
      newsData.value = newsResult.value?.items ?? null
    } else {
      newsData.value = null
    }
    // G18.10: imbalance + spread signals. Same
    // silent-fail-on-error pattern as the other panels.
    if (imbalanceResult.status === 'fulfilled') {
      imbalanceData.value = imbalanceResult.value?.items ?? null
    } else {
      imbalanceData.value = null
    }
    if (spreadResult.status === 'fulfilled') {
      spreadData.value = spreadResult.value?.items ?? null
    } else {
      spreadData.value = null
    }
    // G18.10 cleanup: book-lock (L1 crossed/locked) events.
    // Same silent-fail-on-error pattern as the sibling
    // panels — a missing or errored response just renders
    // the empty state in BookLockPanel.
    if (bookLockResult.status === 'fulfilled') {
      bookLockData.value = bookLockResult.value?.items ?? null
    } else {
      bookLockData.value = null
    }
  } finally {
    loading.value = false
  }
}

/**
 * Re-fetch cancel-signal data using the current period's
 * window. G18.11c split this out of loadSnapshot so the
 * period watch can re-fire just this fetch without
 * reloading the whole snapshot (depth, kline, large_order,
 * etc. don't depend on the period selector).
 */
async function reloadCancelSignal() {
  if (!code.value) {
    cancelSignalData.value = null
    return
  }
  try {
    const result = await fetchCancelSignalByCode(code.value, {
      minutes: cancelSignalMinutes.value,
    })
    cancelSignalData.value = result
  } catch {
    // silent-fail per the G18.5 / G19.4 pattern: a
    // panel-level error just leaves the data null and
    // the component shows its own empty state.
    cancelSignalData.value = null
  }
}

/**
 * G18.10/11c: re-fetch the 3 extra-signal data sets
 * (imbalance + spread + book_lock) using the current
 * period's window. Period watch re-fires just this
 * fetch (depth + kline + large_order don't depend on
 * the period). silent-fail on error per the
 * G18.5 / G19.4 pattern — each panel degrades
 * independently.
 */
async function reloadExtraSignals() {
  if (!code.value) {
    imbalanceData.value = null
    spreadData.value = null
    bookLockData.value = null
    return
  }
  const minutes = extraSignalsMinutes.value
  const [imbResult, spResult, blResult] = await Promise.allSettled([
    fetchImbalanceByCode(code.value, { minutes }),
    fetchSpreadSignalByCode(code.value, { minutes }),
    fetchBookLockByCode(code.value, { minutes }),
  ])
  if (imbResult.status === 'fulfilled') {
    imbalanceData.value = imbResult.value?.items ?? null
  } else {
    imbalanceData.value = null
  }
  if (spResult.status === 'fulfilled') {
    spreadData.value = spResult.value?.items ?? null
  } else {
    spreadData.value = null
  }
  if (blResult.status === 'fulfilled') {
    bookLockData.value = blResult.value?.items ?? null
  } else {
    bookLockData.value = null
  }
}

/**
 * G18.x.b: re-fetch the depth volume profile using the
 * current period. Period watch re-fires just this fetch
 * (kline / chip / large_order / news / ai_pick don't
 * depend on the period). silent-fail on error per the
 * G18.5 / G19.4 pattern — DepthProfilePanel renders
 * its own empty state.
 */
async function reloadDepthAggregate() {
  if (!code.value) {
    depthAggregateData.value = null
    return
  }
  try {
    const result = await fetchDepthAggregateByCode(code.value, {
      period: pankouPeriod.value,
    })
    depthAggregateData.value = result
  } catch {
    depthAggregateData.value = null
  }
}

/**
 * G18.10/11c + G18.x.b: 派生信号 + 盘口 撤单 + 盘口
 * volume profile 共享同一 period 状态. Period switch
 * refetches 5 anomaly / profile data sets (cancel +
 * imbalance + spread + book_lock + depth_aggregate)
 * and updates 3 bar charts' bucket sizes via the
 * bind on `extraSignalsBucketMinutes` /
 * `cancelBarBucketMinutes` (depth chart is server-side
 * aggregated, no bucket param). kline / chip / large_order
 * / news / ai_pick don't depend on the period.
 */
watch(pankouPeriod, () => {
  void reloadCancelSignal()
  void reloadExtraSignals()
  void reloadDepthAggregate()
})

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

function formatVol(value: unknown) {
  const n = toNumber(value)
  if (n == null) return '—'
  if (n >= 1e8) return `${(n / 1e8).toFixed(2)}亿`
  if (n >= 1e4) return `${(n / 1e4).toFixed(2)}万`
  return n.toFixed(0)
}

/**
 * Format a 0..1 profit ratio as a percentage string with sign. Used
 * by the chip distribution summary row.
 */
function formatProfitRatio(value: unknown): string {
  const n = toNumber(value)
  if (n == null) return '—'
  return `${(n * 100).toFixed(1)}%`
}
</script>

<template>
  <div class="page page-shell">
    <!-- 顶 bar：代码 + 价格 hero（雪球式大字） -->
    <header
      class="topbar"
      :class="`dir-${direction}`"
    >
      <div class="topbar-left">
        <div class="symbol">
          <div class="hero-eyebrow">
            STOCK INTELLIGENCE
          </div>
          <h1 class="symbol-code">
            {{ code || '—' }}
          </h1>
          <div class="symbol-name">
            {{ detail?.name ?? '加载中' }} <span
              v-if="detail?.market"
              class="market-badge"
            >{{ detail.market }}</span>
          </div>
        </div>
        <div class="actions">
          <el-tag
            :type="ws.connected.value ? 'success' : 'info'"
            effect="plain"
            size="small"
          >
            WS {{ ws.connected.value ? '已连接' : '未连接' }}
          </el-tag>
          <el-tag
            type="info"
            effect="plain"
            size="small"
          >
            {{ snapshotTime }}
          </el-tag>
          <el-button
            size="small"
            :loading="loading"
            @click="loadSnapshot"
          >
            刷新
          </el-button>
        </div>
      </div>

      <div class="hero">
        <div
          class="hero-price"
          :class="[direction, { 'flash-up': flashState === 'up', 'flash-down': flashState === 'down' }]"
        >
          {{ formatNumber(price) }}
        </div>
        <div
          class="hero-change"
          :class="direction"
        >
          <span class="change-val">{{ formatNumber(change) }}</span>
          <span
            class="pct-chip"
            :class="direction"
          >
            {{ changePct == null ? '—' : `${changePct >= 0 ? '+' : ''}${changePct.toFixed(2)}%` }}
          </span>
        </div>
      </div>
    </header>

    <el-alert
      v-if="wsError"
      class="alert"
      type="warning"
      :closable="false"
      :title="wsError"
      show-icon
    />

    <el-alert
      v-for="warning in loadWarnings"
      :key="warning"
      class="alert"
      type="warning"
      :closable="false"
      :title="warning"
      show-icon
    />

    <!-- K 线主图 + sparkline indicator -->
    <section class="panel kline-panel">
      <div class="panel-head">
        <h2 class="panel-title">
          日 K · 近 120 个交易日
        </h2>
        <span class="muted">{{ klines.length }} 根</span>
      </div>
      <div class="kline-host">
        <KLineChart
          :data="klines"
          :height="360"
        />
      </div>
    </section>

    <!-- 筹码分布 (G16.4) — 头部两张小卡片 + 直方图 -->
    <section class="panel chip-panel">
      <div class="panel-head">
        <h2 class="panel-title">
          筹码分布 · 近 {{ chipData?.days ?? 120 }} 日
        </h2>
        <span
          v-if="chipData?.cached"
          class="muted"
          data-testid="chip-cached"
        >缓存</span>
        <span
          v-else-if="chipData"
          class="muted"
          data-testid="chip-fresh"
        >实时</span>
      </div>
      <div
        v-if="chipData"
        class="chip-summary"
      >
        <div class="chip-metric">
          <div class="chip-metric-label">
            平均成本
          </div>
          <div class="chip-metric-value mono">
            {{ formatNumber(chipData.avg_cost) }}
          </div>
        </div>
        <div class="chip-metric">
          <div class="chip-metric-label">
            获利比例
          </div>
          <div class="chip-metric-value mono">
            {{ formatProfitRatio(chipData.profit_ratio) }}
          </div>
        </div>
      </div>
      <ChipDistributionChart
        :data="chipData"
        :height="240"
      />
      <ChipMetricsPanel
        v-if="chipData"
        :data="chipData"
      />
    </section>

    <!-- 龙虎榜 (G17.5) — by-code history panel -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          龙虎榜 · 近 30 日
        </h2>
        <router-link
          :to="{ path: '/top-list', query: {} }"
          class="muted link"
        >
          日榜 →
        </router-link>
      </div>
      <div class="panel-body">
        <TopListByCodePanel
          v-if="code"
          :ts-code="code"
          :days="30"
        />
      </div>
    </section>

    <!-- 涨停板 (G17.5) — by-code history panel -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          涨停板 · 近 30 日
        </h2>
        <router-link
          :to="{ path: '/zt-pool', query: {} }"
          class="muted link"
        >
          日榜 →
        </router-link>
      </div>
      <div class="panel-body">
        <ZtPoolByCodePanel
          v-if="code"
          :ts-code="code"
          :days="30"
        />
      </div>
    </section>

    <!-- 盘口 (G18.5) — depth ladder + large order stream + cancel signal -->
    <section class="panel depth-panel">
      <div class="panel-head">
        <h2 class="panel-title">
          盘口 · 实时
        </h2>
        <!-- G18.10/11c: 跨周期 radio 移到 派生信号 panel
             (because the period now drives the 3 extra-signal
             fetches AND the cancel-signal fetch + the 2 bar
             charts; one radio controls all four). 盘口 panel
             only consumes the cancel_signal window indirectly
             via pankouPeriod state. Subtitle stays here for
             context. -->
        <span class="muted">十档 / 大单 / 撤单代理</span>
      </div>
      <div class="panel-body pankou-grid">
        <div class="pankou-cell">
          <div class="cell-head">
            十档深度
          </div>
          <DepthLadderChart
            v-if="code"
            :data="depthData"
            :height="280"
          />
        </div>
        <div class="pankou-cell">
          <div class="cell-head">
            大单流 · 今日
          </div>
          <LargeOrderStream
            v-if="code"
            :data="largeOrderData"
            :days="1"
          />
          <!-- G18.11b: side-flow stacked bar (buy vs sell
               per day) over a 14-day window. Complements
               the stream (per-day-per-tier detail) by
               aggregating the same data by side. Net
               flow row at the top of the bar component
               shows the actionable signal. -->
          <LargeOrderSideFlow
            v-if="code"
            :data="largeOrderData"
            :days-ago="14"
            :height="180"
          />
        </div>
        <div class="pankou-cell">
          <div class="cell-head">
            撤单代理 · {{ cancelSignalWindowLabel }}
          </div>
          <CancelSignalBadge
            v-if="code"
            :data="cancelSignalData"
            :minutes="cancelSignalMinutes"
          />
          <!-- G18.11a: bucket histogram below the badge.
               G18.11c: bucket size is now bound to the
               period selector (1m/5m/15m → 1/5/15 min
               bucket). The badge gives the count
               summary; the chart gives the temporal
               pattern. Both share the same data prop
               so no extra fetch. -->
          <CancelSignalBarChart
            v-if="code"
            :data="cancelSignalData"
            :bucket-minutes="cancelBarBucketMinutes"
            :height="160"
          />
        </div>
      </div>
    </section>

    <!-- G19.4: AI 选股 latest verdict. Compact single-row
         section below the 盘口 3-cell grid (which already
         maxes out at 1024px breakpoint). -->
    <section class="panel ai-pick-panel">
      <div class="panel-head">
        <h2 class="panel-title">
          AI 选股 · 最新
        </h2>
        <span class="muted">LLM buy / sell / hold 判定</span>
      </div>
      <div class="panel-body">
        <AIPickBadge
          v-if="code"
          :ts-code="code"
          :data="aiPickData"
          @refresh="loadSnapshot"
        />
      </div>
    </section>

    <!-- G18.10 + G18.10 cleanup + G18.10/11c: order-book
         imbalance + spread-widening + book-lock signals.
         The aggregate chart at the top of the panel shows
         the temporal pattern across all three kinds (stacked
         bar per bucket); the three cells below give the raw
         per-event detail. -->
    <section class="panel extra-signals-panel">
      <div class="panel-head">
        <h2 class="panel-title">
          派生信号 · 订单簿
        </h2>
        <!-- G18.10/11c: 跨周期 radio lives here (moved from
             盘口 panel). Controls all 4 anomaly fetches
             (imbalance + spread + book_lock + cancel) and
             both bar charts' bucket sizes. Default '5m'
             matches the prior hard-coded behavior so 存量
             users see no change on first load. -->
        <div class="panel-head-right">
          <el-radio-group
            v-model="pankouPeriod"
            size="small"
            class="period-group"
            data-testid="pankou-period-group"
          >
            <el-radio-button
              v-for="p in pankouPeriodOptions"
              :key="p.value"
              :value="p.value"
              :label="p.label"
            />
          </el-radio-group>
          <span class="muted">不平衡 / 价差扩大 / L1 倒挂</span>
        </div>
      </div>
      <div class="panel-body">
        <!-- G18.x.b: 2 charts side-by-side at the top of
             the panel — both consume the same
             pankouPeriod state via reloadDepthAggregate
             + reloadExtraSignals. depth profile shows
             the per-bucket buy/sell volume; extra-signals
             shows the per-bucket count of the 3 anomaly
             kinds. Together they answer "what was the
             book doing in each 5-min window" + "what
             anomalies fired in each 5-min window". -->
        <div class="extra-charts-grid">
          <div class="extra-chart-cell">
            <div class="cell-head">
              盘口 volume profile
            </div>
            <DepthProfilePanel
              v-if="code"
              :data="depthAggregateData"
              :height="160"
            />
          </div>
          <div class="extra-chart-cell">
            <div class="cell-head">
              订单簿异常事件
            </div>
            <ExtraSignalsAggregateChart
              v-if="code"
              :imbalance="imbalanceData"
              :spread="spreadData"
              :book-lock="bookLockData"
              :window-minutes="extraSignalsMinutes"
              :bucket-minutes="extraSignalsBucketMinutes"
              :height="160"
            />
          </div>
        </div>
        <div class="extra-signals-grid extra-signals-grid--below-chart">
        <div class="extra-signal-cell">
          <div class="cell-head">
            订单簿不平衡
          </div>
          <ImbalancePanel
            v-if="code"
            :ts-code="code"
            :data="imbalanceData"
          />
        </div>
        <div class="extra-signal-cell">
          <div class="cell-head">
            L1 价差扩大
          </div>
          <SpreadSignalPanel
            v-if="code"
            :ts-code="code"
            :data="spreadData"
          />
        </div>
        <!-- G18.10 cleanup: book_lock (L1 crossed/locked)
             is the deepest order-book anomaly — when bid
             >= ask, the L1 should be matching, not showing
             a crossed/locked state. Companion to imbalance
             + spread; rides the same 10s hot-tier tick. -->
        <div class="extra-signal-cell">
          <div class="cell-head">
            L1 倒挂 / 锁价
          </div>
          <BookLockPanel
            v-if="code"
            :ts-code="code"
            :data="bookLockData"
          />
        </div>
        </div>
      </div>
    </section>

    <!-- G21.3: 资讯 / 公告流 panel. Most recent 10 articles
         for the current code; links to source in a new tab.
         Sits between AI 选股 and L1 grid — the news is the
         "external context" layer the AI signal consumes. -->
    <section class="panel news-panel">
      <div class="panel-head">
        <h2 class="panel-title">
          资讯 / 公告 · 最新
        </h2>
        <router-link
          :to="{ path: '/news', query: {} }"
          class="muted link"
        >
          日榜 →
        </router-link>
      </div>
      <div class="panel-body">
        <NewsPanel
          v-if="code"
          :ts-code="code"
          :data="newsData"
        />
      </div>
    </section>

    <!-- Level-1 数据网格 -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          Level-1 行情
        </h2>
      </div>
      <div class="l1-grid">
        <div class="l1-item">
          <div class="l1-label">
            今开
          </div>
          <div
            class="l1-value mono"
            :class="directionClass(open, preClose)"
          >
            {{ formatNumber(open) }}
          </div>
        </div>
        <div class="l1-item">
          <div class="l1-label">
            昨收
          </div>
          <div class="l1-value mono">
            {{ formatNumber(preClose) }}
          </div>
        </div>
        <div class="l1-item">
          <div class="l1-label">
            最高
          </div>
          <div class="l1-value mono up">
            {{ formatNumber(high) }}
          </div>
        </div>
        <div class="l1-item">
          <div class="l1-label">
            最低
          </div>
          <div class="l1-value mono down">
            {{ formatNumber(low) }}
          </div>
        </div>
        <div class="l1-item">
          <div class="l1-label">
            成交量
          </div>
          <div class="l1-value mono">
            {{ formatVol(quote?.vol) }}
          </div>
        </div>
        <div class="l1-item">
          <div class="l1-label">
            成交额
          </div>
          <div class="l1-value mono">
            {{ formatVol(quote?.amount) }}
          </div>
        </div>
        <div class="l1-item">
          <div class="l1-label">
            买一
          </div>
          <div class="l1-value mono up">
            {{ formatNumber(quote?.bid1) }}
          </div>
        </div>
        <div class="l1-item">
          <div class="l1-label">
            买一量
          </div>
          <div class="l1-value mono">
            {{ formatNumber(quote?.bid1_vol, 0) }}
          </div>
        </div>
        <div class="l1-item">
          <div class="l1-label">
            卖一
          </div>
          <div class="l1-value mono down">
            {{ formatNumber(quote?.ask1) }}
          </div>
        </div>
        <div class="l1-item">
          <div class="l1-label">
            卖一量
          </div>
          <div class="l1-value mono">
            {{ formatNumber(quote?.ask1_vol, 0) }}
          </div>
        </div>
      </div>
    </section>

    <!-- 基础信息 -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          基础信息
        </h2>
      </div>
      <div class="info-grid">
        <div class="info-item">
          <div class="info-label">
            名称
          </div>
          <div class="info-value">
            {{ detail?.name ?? '—' }}
          </div>
        </div>
        <div class="info-item">
          <div class="info-label">
            市场
          </div>
          <div class="info-value">
            {{ detail?.market ?? '—' }}
          </div>
        </div>
        <div class="info-item">
          <div class="info-label">
            行业
          </div>
          <div class="info-value">
            {{ detail?.industry_code ?? '—' }}
          </div>
        </div>
        <div class="info-item">
          <div class="info-label">
            行业
          </div>
          <div class="info-value">
            {{ detail?.industry ?? detail?.industry_code ?? '—' }}
          </div>
        </div>
        <div class="info-item">
          <div class="info-label">
            上市日期
          </div>
          <div class="info-value">
            {{ detail?.list_date ?? '—' }}
          </div>
        </div>
        <div class="info-item">
          <div class="info-label">
            数据源
          </div>
          <div class="info-value">
            {{ quote?.source ?? '—' }}
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script lang="ts">
function directionClass(cur: number | null, base: number | null): 'up' | 'down' | 'flat' {
  if (cur == null || base == null) return 'flat'
  if (cur > base) return 'up'
  if (cur < base) return 'down'
  return 'flat'
}
</script>

<style scoped>
.page {
  padding-top: var(--space-8);
  padding-bottom: var(--space-8);
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-6);
  padding: var(--space-5) var(--space-6);
  background: radial-gradient(circle at 88% 0%, rgba(53, 208, 177, 0.14), transparent 38%), var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  border-left: 4px solid var(--border-primary);
  transition: border-left-color var(--transition-base);
}
.topbar.dir-up {
  border-left-color: var(--up);
}
.topbar.dir-down {
  border-left-color: var(--down);
}

.topbar-left {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}
.symbol-code {
  font-size: var(--font-2xl);
  font-weight: 600;
  margin: 0;
  font-family: var(--font-mono);
  letter-spacing: 0.5px;
}
.hero-eyebrow {
  margin-bottom: var(--space-2);
  color: var(--brand-teal, var(--brand));
  font-size: var(--font-xs);
  font-weight: 700;
  letter-spacing: 0.12em;
}
.symbol-name {
  font-size: var(--font-md);
  color: var(--text-secondary);
  display: flex;
  align-items: center;
  gap: var(--space-2);
}
.market-badge {
  font-size: var(--font-xs);
  padding: 1px 6px;
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-primary);
}
.actions {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.hero {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: var(--space-2);
}
.hero-price {
  font-size: var(--font-5xl);
  font-weight: 700;
  line-height: 1;
  letter-spacing: -1.5px;
  font-family: var(--font-mono);
  font-variant-numeric: tabular-nums;
  padding: 0 var(--space-1);
  border-radius: var(--radius-sm);
  transition: background var(--transition-fast);
}
.hero-price.up {
  color: var(--up);
}
.hero-price.down {
  color: var(--down);
}
.hero-price.flat {
  color: var(--text-primary);
}
.hero-change {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}
.change-val {
  font-size: var(--font-lg);
  font-family: var(--font-mono);
  font-weight: 500;
}
.change-val.up {
  color: var(--up);
}
.change-val.down {
  color: var(--down);
}
.change-val.flat {
  color: var(--text-secondary);
}

.alert {
  margin: 0;
}

.panel {
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  overflow: hidden;
}
.panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--space-4) var(--space-5);
  border-bottom: 1px solid var(--border-secondary);
  gap: var(--space-3);
  flex-wrap: wrap;
}

/* G18.11c: 盘口 period radio group sits between the title
   and the subtitle. Uses el-radio-button's compact
   segmented-control look so it doesn't compete with the
   panel title. panel-head-right groups the period +
   subtitle so the radio doesn't end up centered. */
.panel-head-right {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  flex-wrap: wrap;
}
.period-group :deep(.el-radio-button__inner) {
  padding: 4px 12px;
  font-size: var(--font-xs);
}
.panel-title {
  font-size: var(--font-md);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0;
}
.panel-body {
  padding: var(--space-3) var(--space-4) var(--space-4);
}

/* G18.5: 盘口 panel — 3 cells side-by-side, stack on mobile */
.pankou-grid {
  display: grid;
  grid-template-columns: 1.4fr 1fr 1fr;
  gap: var(--space-4);
}
.pankou-cell {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  background: var(--surface-subtle, var(--bg-tertiary));
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  padding: var(--space-3);
}
.cell-head {
  font-size: var(--font-sm);
  color: var(--text-secondary);
  font-weight: 500;
}
@media (max-width: 1024px) {
  .pankou-grid {
    grid-template-columns: 1fr;
  }
}

/* G18.10 + G18.10 cleanup: 派生信号 grid (imbalance +
   spread + book_lock) — 3 columns at wide widths, stacks
   to 1 column on narrow screens. Same chrome as the
   G18.5 盘口 3-cell grid (sister layout). */
.extra-signals-grid {
  display: grid;
  grid-template-columns: 1fr 1fr 1fr;
  gap: var(--space-4);
}
/* G18.10/11c: the grid sits BELOW the aggregate chart;
   add top margin so the chart and the 3 cells don't
   visually collide. The grid itself inherits its column
   layout from .extra-signals-grid. */
.extra-signals-grid--below-chart {
  margin-top: var(--space-4);
}
/* G18.x.b: 2 charts side-by-side at the top of the
   派生信号 panel — depth volume profile + extra-signals
   anomaly count. 2 cols at wide widths, stack to 1 at
   1024px (same breakpoint as the sibling grid below). */
.extra-charts-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--space-4);
}
.extra-chart-cell {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  background: var(--surface-subtle, var(--bg-tertiary));
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  padding: var(--space-3);
}
.extra-signal-cell {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  background: var(--surface-subtle, var(--bg-tertiary));
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  padding: var(--space-3);
}
.cell-head {
  font-size: var(--font-sm);
  color: var(--text-secondary);
  font-weight: 500;
}
@media (max-width: 1024px) {
  .extra-signals-grid {
    grid-template-columns: 1fr;
  }
  .extra-charts-grid {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 1400px) {
  /* 3 columns of dense event lists get cramped below
     1400px. Drop to 2 cols here; the 1024px breakpoint
     then collapses to 1. */
  .extra-signals-grid {
    grid-template-columns: 1fr 1fr;
  }
}
.link {
  font-size: var(--font-sm);
  color: var(--brand);
  text-decoration: none;
}
.link:hover {
  text-decoration: underline;
}

.kline-host {
  padding: var(--space-3);
}

.l1-grid,
.info-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
  gap: 1px;
  background: var(--border-secondary);
}
.l1-item,
.info-item {
  padding: var(--space-3) var(--space-4);
  background: var(--bg-secondary);
}
.l1-label,
.info-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
  margin-bottom: var(--space-1);
}
.l1-value,
.info-value {
  font-size: var(--font-md);
  color: var(--text-primary);
}
</style>
