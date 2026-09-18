<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'

import { useMarketStore } from '@/stores/market'
import { useWatchlistStore } from '@/stores/watchlist'
import { ElMessage } from 'element-plus'
import Sparkline from '@/components/Sparkline.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
import MetricCard from '@/components/ui/MetricCard.vue'
import SignalTag from '@/components/ui/SignalTag.vue'

const store = useMarketStore()
const watchlist = useWatchlistStore()
const newCode = ref('')

onMounted(async () => {
  // G24.4: /industries 的 ?level= 真正生效后，level=2 只会拿到空列表
  // （库内行业数据全是 level=1），看板"热点板块"直接清零——拉全量。
  await Promise.all([store.loadIndices(), store.loadSectors(), watchlist.load()])
  // 把自选股 codes 同步到 market store 的 watchCodes 字段（refreshRealtime 用）
  store.setWatchCodes(watchlist.items.map((i) => i.ts_code))
  await Promise.all([store.refreshRealtime(), loadAllSparklines()])
})

interface Row {
  code: string
  name: string
  price: number | null
  changePct: number | null
  spark: number[]
}

/** 收集 hero / watch / sectors 全部 tsCode，一次性批量拉 sparkline
 *  store.loadSparklines 内部 dedup + cache，避免重复 fetch
 *
 * 过滤掉 sector code（BK 前缀）：stock kline endpoint 不支持 BK，强行
 * 请求会被 validateTsCode 拒成 400，sparkline 静默空着即可。
 */
async function loadAllSparklines() {
  const codes = new Set<string>()
  for (const it of watchlist.items) codes.add(it.ts_code)
  for (const idx of store.indices.slice(0, 8)) codes.add(idx.ts_code)
  for (const sec of store.sectors.slice(0, 8)) {
    // BK-prefix 板块代码不调 stock kline；后端没有对应表
    if (!sec.code.startsWith('BK')) codes.add(sec.code)
  }
  await store.loadSparklines([...codes])
}

const quoteRows = computed<Row[]>(() => {
  return watchlist.items.map((it) => {
    const code = it.ts_code
    const q = store.quotes[code]
    const idx = store.indices.find((i) => i.ts_code === code)
    const sec = store.sectors.find((s) => s.code === code)
    return {
      code,
      name: idx?.name ?? sec?.name ?? code,
      price: q?.price ?? null,
      changePct: q?.change_pct ?? null,
      spark: store.sparklines[code] ?? [],
    }
  })
})

const heroIndex = computed(() => {
  // 默认 hero 拿 000300.SH 沪深 300，没有就第一个 index
  return (
    store.indices.find((i) => i.ts_code === '000300.SH') ??
    store.indices[0] ??
    null
  )
})

// IndexInfo 只存 metadata（name/code），价格从 store.quotes 拿
const heroQuote = computed(() => (heroIndex.value ? store.quotes[heroIndex.value.ts_code] : null))
const heroPrice = computed(() => toNumber(heroQuote.value?.price))
const heroPct = computed(() => toNumber(heroQuote.value?.change_pct))

async function addCode() {
  const code = newCode.value.trim()
  if (!code) return
  if (watchlist.items.some((i) => i.ts_code === code)) {
    ElMessage.warning(`${code} 已在自选`)
    return
  }
  try {
    await watchlist.add({ ts_code: code })
    newCode.value = ''
    store.setWatchCodes(watchlist.items.map((i) => i.ts_code))
    void Promise.all([store.refreshRealtime(), store.loadSparklines([code])])
  } catch (e) {
    // 错误已由 http.ts interceptor 弹 ElMessage
    void e
  }
}

async function removeCode(code: string) {
  const it = watchlist.items.find((i) => i.ts_code === code)
  if (!it) return
  try {
    await watchlist.remove(it.id)
    store.setWatchCodes(watchlist.items.map((i) => i.ts_code))
  } catch (e) {
    void e
  }
}

async function refresh() {
  await Promise.all([store.refreshRealtime(), loadAllSparklines()])
}

function toNumber(v: unknown): number | null {
  if (v == null) return null
  if (typeof v === 'number') return Number.isFinite(v) ? v : null
  if (typeof v === 'string') {
    const n = Number(v)
    return Number.isFinite(n) ? n : null
  }
  return null
}

// G24.4: fmt 入参放宽到 unknown 并先过 toNumber——store 里残留的
// 字符串数值一旦漏进来，.toFixed 直接抛 TypeError，整个看板渲染
// 冻结（表现为报价永远 "—"、状态停在"等待同步"）。
function fmtPrice(v: unknown, digits = 2) {
  const n = toNumber(v)
  return n == null ? '—' : n.toFixed(digits)
}
function fmtPct(v: unknown) {
  const n = toNumber(v)
  return n == null ? '—' : `${n >= 0 ? '+' : ''}${n.toFixed(2)}%`
}
function fmtTime(ts?: string | number) {
  if (ts == null) return '—'
  const d = new Date(ts)
  return d.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}

function directionClass(v: number | null): 'up' | 'down' | 'flat' {
  if (v == null || v === 0) return 'flat'
  return v >= 0 ? 'up' : 'down'
}
</script>

<template>
  <div class="dashboard page-shell">
    <PageHeader
      eyebrow="MARKET INTELLIGENCE"
      title="行情看板"
      summary="自选股实时报价 · 指数快照 · 板块行情 · 3s tick"
    >
      <template #actions>
        <SignalTag
          :label="store.quotesUpdatedAt ? `更新 ${fmtTime(store.quotesUpdatedAt)}` : '等待同步'"
          :tone="store.quotesUpdatedAt ? 'brand' : 'neutral'"
        />
        <el-button
          size="small"
          :loading="store.loading"
          @click="refresh"
        >
          刷新行情
        </el-button>
      </template>
    </PageHeader>

    <section class="market-summary">
      <div
        v-if="heroIndex"
        class="hero summary-hero"
      >
        <div class="hero-left">
          <div class="hero-label">
            {{ heroIndex.name }} · {{ heroIndex.ts_code }}
          </div>
          <div
            class="hero-price"
            :class="directionClass(heroPct)"
          >
            {{ fmtPrice(heroPrice) }}
          </div>
          <div
            class="pct-big"
            :class="directionClass(heroPct)"
          >
            {{ fmtPct(heroPct) }}
          </div>
        </div>
        <div class="hero-spark">
          <Sparkline
            :data="store.sparklines[heroIndex.ts_code] ?? []"
            :height="56"
          />
        </div>
      </div>
      <MetricCard
        label="自选股"
        :value="String(watchlist.items.length)"
        detail="重点跟踪标的"
      />
      <MetricCard
        label="热点板块"
        :value="String(store.sectors.length)"
        detail="已加载板块"
      />
    </section>

    <!-- 自选股 panel（紧凑表格 + sparkline） -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          自选股
        </h2>
        <div class="add-form">
          <el-input
            v-model="newCode"
            placeholder="添加代码（600519.SH / 00700.HK）"
            size="small"
            @keyup.enter="addCode"
          />
          <el-button
            size="small"
            type="primary"
            @click="addCode"
          >
            添加
          </el-button>
        </div>
      </div>

      <div class="watchlist">
        <div
          v-if="!quoteRows.length"
          class="empty"
        >
          暂无自选股，从上方添加
        </div>
        <div
          v-for="row in quoteRows"
          :key="row.code"
          class="watch-row row-hover"
        >
          <div class="watch-code">
            <div class="code-text">
              {{ row.code }}
            </div>
            <div class="name-text">
              {{ row.name }}
            </div>
          </div>
          <div class="watch-spark">
            <Sparkline
              :data="row.spark"
              :height="36"
            />
          </div>
          <div
            class="watch-price mono"
            :class="directionClass(row.changePct)"
          >
            {{ fmtPrice(row.price) }}
          </div>
          <div class="watch-pct">
            <span
              class="pct-chip"
              :class="directionClass(row.changePct)"
            >
              {{ fmtPct(row.changePct) }}
            </span>
          </div>
          <div class="watch-remove">
            <el-button
              link
              size="small"
              @click="removeCode(row.code)"
            >
              ×
            </el-button>
          </div>
        </div>
      </div>
    </section>

    <!-- 指数 / 板块 双列 -->
    <section class="grid-2">
      <div class="panel">
        <div class="panel-head">
          <h2 class="panel-title">
            主要指数
          </h2>
          <span class="muted">{{ store.indices.length }} 项</span>
        </div>
        <div class="index-list">
          <div
            v-for="idx in store.indices.slice(0, 8)"
            :key="idx.ts_code"
            class="index-row row-hover"
          >
            <div class="idx-name">
              <div class="idx-text">
                {{ idx.name }}
              </div>
              <div class="idx-code">
                {{ idx.ts_code }}
              </div>
            </div>
            <div
              class="idx-price mono"
              :class="directionClass(toNumber(store.quotes[idx.ts_code]?.price))"
            >
              {{ fmtPrice(toNumber(store.quotes[idx.ts_code]?.price)) }}
            </div>
            <div class="idx-pct">
              <span
                class="pct-chip"
                :class="directionClass(toNumber(store.quotes[idx.ts_code]?.change_pct))"
              >
                {{ fmtPct(toNumber(store.quotes[idx.ts_code]?.change_pct)) }}
              </span>
            </div>
          </div>
        </div>
      </div>

      <div class="panel">
        <div class="panel-head">
          <h2 class="panel-title">
            热门板块
          </h2>
          <span class="muted">{{ store.sectors.length }} 项</span>
        </div>
        <div class="index-list">
          <div
            v-for="sec in store.sectors.slice(0, 8)"
            :key="sec.code"
            class="index-row row-hover"
          >
            <div class="idx-name">
              <div class="idx-text">
                {{ sec.name }}
              </div>
              <div class="idx-code">
                {{ sec.code }}
              </div>
            </div>
            <div class="idx-spark">
              <Sparkline
                :data="store.sparklines[sec.code] ?? []"
                :height="32"
              />
            </div>
            <div class="idx-pct">
              <span
                class="pct-chip"
                :class="directionClass(toNumber(store.quotes[sec.code]?.change_pct))"
              >
                {{ fmtPct(toNumber(store.quotes[sec.code]?.change_pct)) }}
              </span>
            </div>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.dashboard {
  padding-top: var(--space-8);
  padding-bottom: var(--space-8);
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.market-summary {
  display: grid;
  grid-template-columns: minmax(280px, 1.35fr) repeat(2, minmax(150px, 0.7fr));
  gap: var(--content-gap);
}

.summary-hero {
  min-height: 112px;
  padding: var(--space-5);
  background: radial-gradient(circle at 90% 0%, rgba(53, 208, 177, 0.18), transparent 48%), var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
}

.topbar {
  display: grid;
  grid-template-columns: auto 1fr auto;
  gap: var(--space-6);
  align-items: center;
  padding: var(--space-5) var(--space-6);
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
}

.page-title {
  font-size: var(--font-2xl);
  font-weight: 600;
  margin: 0 0 4px;
  color: var(--text-primary);
}

.hero {
  display: flex;
  align-items: center;
  gap: var(--space-5);
  min-width: 320px;
}
.hero-left {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.hero-label {
  font-size: var(--font-xs);
  color: var(--text-secondary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.hero-spark {
  width: 200px;
  flex-shrink: 0;
}

.actions {
  display: flex;
  align-items: center;
  gap: var(--space-3);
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
}
.panel-title {
  font-size: var(--font-md);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0;
}
.add-form {
  display: flex;
  gap: var(--space-2);
  width: 320px;
}

.watchlist {
  display: flex;
  flex-direction: column;
}
.watch-row {
  display: grid;
  grid-template-columns: 1.5fr 1.5fr 1fr 1fr 40px;
  align-items: center;
  gap: var(--space-4);
  padding: var(--space-3) var(--space-5);
  border-bottom: 1px solid var(--border-secondary);
}
.watch-row:last-child {
  border-bottom: none;
}
.watch-code {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.code-text {
  font-family: var(--font-mono);
  font-size: var(--font-md);
  color: var(--text-primary);
  font-weight: 500;
}
.name-text {
  font-size: var(--font-sm);
  color: var(--text-secondary);
}
.watch-price {
  font-size: var(--font-lg);
  font-weight: 600;
  text-align: right;
}
.watch-remove {
  text-align: center;
}

.grid-2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--space-5);
}
@media (max-width: 1024px) {
  .grid-2 {
    grid-template-columns: 1fr;
  }
  .topbar {
    grid-template-columns: 1fr;
  }
}

.index-list {
  display: flex;
  flex-direction: column;
}
.index-row {
  display: grid;
  grid-template-columns: 1.5fr 1fr 80px;
  align-items: center;
  gap: var(--space-4);
  padding: var(--space-3) var(--space-5);
  border-bottom: 1px solid var(--border-secondary);
}
.index-row:last-child {
  border-bottom: none;
}
.idx-name {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.idx-text {
  font-size: var(--font-md);
  color: var(--text-primary);
}
.idx-code {
  font-family: var(--font-mono);
  font-size: var(--font-xs);
  color: var(--text-tertiary);
}
.idx-price {
  font-size: var(--font-md);
  text-align: right;
}

.empty {
  padding: var(--space-6);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
}

@media (max-width: 960px) {
  .market-summary {
    grid-template-columns: 1fr 1fr;
  }

  .summary-hero {
    grid-column: 1 / -1;
  }
}

@media (max-width: 680px) {
  .market-summary {
    grid-template-columns: 1fr;
  }
}
</style>
