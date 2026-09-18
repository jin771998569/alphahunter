<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'

import { fetchIndustryStocks, type IndustryStock } from '@/api/fundamental'
import { useMarketStore } from '@/stores/market'
import Sparkline from '@/components/Sparkline.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
import SignalTag from '@/components/ui/SignalTag.vue'

const route = useRoute()
const store = useMarketStore()

const industryCode = ref<string>((route.params.code as string) || 'BK0446')

const peerStocks = ref<IndustryStock[]>([])
const loading = ref(false)
const error = ref<string | null>(null)

async function load() {
  loading.value = true
  error.value = null
  try {
    const resp = await fetchIndustryStocks(industryCode.value, 50)
    peerStocks.value = resp.items
    // G15.2：成分股列表变了，触发 sparkline 真实数据加载
    await store.loadSparklines(resp.items.map((s) => s.ts_code))
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

watch(industryCode, load)
onMounted(async () => {
  // G24.4: 后端 /industries 现在真正生效 ?level=（此前被忽略恒返回全量）。
  // 库里行业数据目前只有 level=1，若仍传 level=2 导航会直接清空，
  // 所以拉全量、按行真实 level 展示。
  await store.loadSectors()
  await load()
  // G15.2：拉完行业成分股后，批量拉 sparkline 真实数据
  await store.loadSparklines(peerStocks.value.map((s) => s.ts_code))
})

const sectorName = computed(() => {
  const s = store.sectors.find((s) => s.code === industryCode.value)
  return s?.name ?? industryCode.value
})

const sectorChange = computed(() => {
  const q = store.quotes[industryCode.value]
  return q?.change_pct ?? null
})

function dirClass(v: number | null): string {
  if (v == null || v === 0) return 'flat'
  return v >= 0 ? 'up' : 'down'
}

function fmtPct(v: number | null): string {
  return v == null ? '—' : `${v >= 0 ? '+' : ''}${v.toFixed(2)}%`
}
</script>

<template>
  <div class="page page-shell">
    <PageHeader
      eyebrow="MARKET INTELLIGENCE"
      title="行业分析"
      summary="板块成分股、相对强弱与热门行业导航"
    >
      <template #actions>
        <SignalTag
          v-if="sectorChange != null"
          :label="`${sectorName} ${fmtPct(sectorChange)}`"
          :tone="sectorChange >= 0 ? 'up' : 'down'"
        />
        <div class="input-form">
          <el-input
            v-model="industryCode"
            placeholder="BK0446"
            size="default"
            @keyup.enter="load"
          />
          <el-button
            type="primary"
            :loading="loading"
            @click="load"
          >
            查询
          </el-button>
        </div>
      </template>
    </PageHeader>

    <div
      v-if="error"
      class="err-banner"
    >
      加载失败：{{ error }}
    </div>

    <!-- 成分股 -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          {{ sectorName }} 成分股
        </h2>
        <span class="muted">{{ peerStocks.length }} 只</span>
      </div>
      <div
        v-if="loading"
        class="empty"
      >
        加载中…
      </div>
      <div
        v-else-if="!peerStocks.length"
        class="empty"
      >
        暂无成分股
      </div>
      <div
        v-else
        class="stock-list"
      >
        <div
          v-for="(s, i) in peerStocks"
          :key="s.ts_code"
          class="stock-row row-hover"
        >
          <div class="rank mono">
            {{ i + 1 }}
          </div>
          <div class="code-cell">
            <div class="code-text">
              {{ s.ts_code }}
            </div>
            <div class="name-text muted">
              {{ s.name }}
            </div>
          </div>
          <div class="market-badge">
            {{ s.market }}
          </div>
          <div class="spark-cell">
            <Sparkline
              :data="store.sparklines[s.ts_code] ?? []"
              :height="28"
            />
          </div>
          <div
            class="price-cell mono"
            :class="dirClass(store.quotes[s.ts_code]?.change_pct ?? null)"
          >
            <span
              class="pct-chip"
              :class="dirClass(store.quotes[s.ts_code]?.change_pct ?? null)"
            >
              {{ fmtPct(store.quotes[s.ts_code]?.change_pct ?? null) }}
            </span>
          </div>
        </div>
      </div>
    </section>

    <!-- 板块导航 -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          板块导航
        </h2>
        <span
          v-if="store.sectors.length"
          class="muted"
        >{{ store.sectors.length }} 个板块</span>
      </div>
      <div
        v-if="!store.sectors.length"
        class="empty"
      >
        板块数据加载中…
      </div>
      <div
        v-else
        class="sector-grid"
      >
        <div
          v-for="s in store.sectors"
          :key="s.code"
          class="sector-chip row-hover"
          :class="{ active: s.code === industryCode }"
          @click="industryCode = s.code"
        >
          <span class="chip-code mono">{{ s.code }}</span>
          <span class="chip-name">{{ s.name }}</span>
          <span
            v-if="s.level"
            class="chip-level"
          >L{{ s.level }}</span>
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
  gap: var(--space-4);
}

.topbar {
  display: flex;
  align-items: center;
  gap: var(--space-5);
  padding: var(--space-4) var(--space-5);
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
}
.topbar > div:first-child {
  flex: 1;
}
.page-title {
  font-size: var(--font-2xl);
  font-weight: 600;
  margin: 0 0 4px;
}
.hero {
  text-align: center;
  padding: 0 var(--space-5);
  border-left: 1px solid var(--border-primary);
  border-right: 1px solid var(--border-primary);
}
.hero-name {
  font-size: var(--font-md);
  font-weight: 500;
  color: var(--text-primary);
  margin-bottom: 4px;
}
.hero-pct {
  font-size: var(--font-2xl);
  font-weight: 700;
}
.hero-pct.up { color: var(--up); }
.hero-pct.down { color: var(--down); }
.hero-pct.flat { color: var(--text-secondary); }

.input-form {
  display: flex;
  gap: var(--space-2);
  width: 320px;
}

.err-banner {
  background: var(--up-soft);
  color: var(--up);
  border: 1px solid var(--up);
  border-radius: var(--radius-md);
  padding: var(--space-3) var(--space-4);
  font-size: var(--font-sm);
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
  padding: var(--space-3) var(--space-5);
  border-bottom: 1px solid var(--border-secondary);
}
.panel-title {
  font-size: var(--font-md);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0;
}

.empty {
  padding: var(--space-8);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
}

.stock-list {
  display: flex;
  flex-direction: column;
}
.stock-row {
  display: grid;
  grid-template-columns: 40px 1.5fr 60px 1.2fr 100px;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-5);
  border-bottom: 1px solid var(--border-secondary);
}
.stock-row:last-child {
  border-bottom: none;
}
.rank {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
  text-align: right;
}
.code-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.code-text {
  font-size: var(--font-md);
  color: var(--text-primary);
  font-weight: 500;
}
.name-text {
  font-size: var(--font-xs);
}
.market-badge {
  font-size: var(--font-xs);
  padding: 2px 6px;
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-primary);
  text-align: center;
}
.price-cell {
  text-align: right;
}
.pct-chip {
  display: inline-block;
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-size: var(--font-sm);
  font-weight: 500;
}
.pct-chip.up { background: var(--up-soft); color: var(--up); }
.pct-chip.down { background: var(--down-soft); color: var(--down); }
.pct-chip.flat { background: var(--bg-tertiary); color: var(--text-secondary); }

.sector-grid {
  padding: var(--space-3) var(--space-5);
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2);
}
.sector-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  background: var(--bg-tertiary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-sm);
  font-size: var(--font-sm);
  cursor: pointer;
  transition: all var(--transition-fast);
}
.sector-chip:hover {
  border-color: var(--brand);
  color: var(--text-primary);
}
.sector-chip.active {
  background: var(--brand-soft);
  border-color: var(--brand);
  color: var(--brand);
}
.chip-code {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
}
.chip-name {
  color: inherit;
}
.chip-level {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  padding: 0 4px;
  background: var(--bg-secondary);
  border-radius: 2px;
}
</style>
