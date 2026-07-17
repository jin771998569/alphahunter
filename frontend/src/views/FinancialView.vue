<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'

import {
  fetchFinancial,
  fetchFinancialHistory,
  type FinancialHistoryItem,
  type FinancialSnapshot,
} from '@/api/fundamental'

const tsCode = ref('600519.SH')
const snapshot = ref<FinancialSnapshot | null>(null)
const history = ref<FinancialHistoryItem[]>([])
const loading = ref(false)
const error = ref<string | null>(null)
const notFound = ref(false)

async function load() {
  loading.value = true
  error.value = null
  notFound.value = false
  try {
    const [snap, hist] = await Promise.all([
      fetchFinancial(tsCode.value),
      fetchFinancialHistory(tsCode.value, 12),
    ])
    snapshot.value = snap
    history.value = hist.items
  } catch (e) {
    const err = e as Error & { response?: { status?: number } }
    if (err?.response?.status === 404) {
      // financial_indicator 表是空的（financial_sync job 还没实现 / 未跑），
      // 不算"加载失败"——是"暂无数据"。静默展示，避免 ElMessage 噪音。
      notFound.value = true
    } else {
      error.value = err.message
    }
  } finally {
    loading.value = false
  }
}

onMounted(load)

const indicatorRows = computed(() => {
  if (!snapshot.value) return []
  const ind = snapshot.value.indicator
  return [
    { label: 'ROE', value: ind.roe, format: 'pct' },
    { label: 'ROA', value: ind.roa, format: 'pct' },
    { label: '毛利率', value: ind.gross_margin, format: 'pct' },
    { label: '净利率', value: ind.net_margin, format: 'pct' },
    { label: '资产负债率', value: ind.debt_ratio, format: 'pct' },
    { label: '流动比率', value: ind.current_ratio, format: 'num' },
    { label: 'PE (TTM)', value: ind.pe_ttm, format: 'num' },
    { label: 'PB', value: ind.pb, format: 'num' },
    { label: 'PS (TTM)', value: ind.ps_ttm, format: 'num' },
    { label: '股息率', value: ind.dividend_yield, format: 'pct' },
  ]
})

const historyYoYClass = (v: number | null | undefined) => {
  if (v == null) return ''
  if (v > 0) return 'up'
  if (v < 0) return 'down'
  return 'flat'
}

function fmtNum(v: number | null | undefined, digits = 2): string {
  if (v == null) return '—'
  if (Math.abs(v) >= 1e8) return `${(v / 1e8).toFixed(2)}亿`
  if (Math.abs(v) >= 1e4) return `${(v / 1e4).toFixed(2)}万`
  return v.toFixed(digits)
}
function fmtPct(v: number | null | undefined, digits = 2): string {
  if (v == null) return '—'
  return v.toFixed(digits)
}
function fmtIndicator(row: { value: number | null | undefined; format: string }): string {
  if (row.value == null) return '—'
  if (row.format === 'pct') return fmtPct(row.value) + '%'
  return fmtNum(row.value)
}
</script>

<template>
  <div class="page">
    <!-- 顶 bar -->
    <header class="topbar">
      <div>
        <h1 class="page-title">
          基本面分析
        </h1>
        <p class="muted">
          三表 + 关键指标历史 · 同比环比
        </p>
      </div>
      <div class="search">
        <el-input
          v-model="tsCode"
          placeholder="600519.SH"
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
    </header>

    <div
      v-if="error"
      class="err-banner"
    >
      加载失败：{{ error }}
    </div>

    <div
      v-else-if="notFound"
      class="empty-banner"
    >
      <strong>{{ tsCode }}</strong> 暂无基本面数据。
      <br>
      <span class="muted">财务同步 job（<code>financial_sync</code>）目前是 stub，
        还没接 tushare / akshare。启用后会按季度首日 01:00 自动拉取。</span>
    </div>

    <!-- 最新报告期 -->
    <section
      v-if="snapshot && snapshot.report_date"
      class="panel"
    >
      <div class="panel-head">
        <h2 class="panel-title">
          最新报告期
        </h2>
        <span class="report-badge">{{ snapshot.report_date }}</span>
      </div>

      <div class="grid-3">
        <!-- 利润表 -->
        <div class="section-col">
          <div class="col-title">
            利润表
          </div>
          <div class="data-list">
            <div class="data-row">
              <span>营业总收入</span>
              <strong class="mono">{{ fmtNum(snapshot.income.total_revenue) }}</strong>
            </div>
            <div class="data-row">
              <span>营业收入</span>
              <strong class="mono">{{ fmtNum(snapshot.income.revenue) }}</strong>
            </div>
            <div class="data-row">
              <span>营业利润</span>
              <strong class="mono">{{ fmtNum(snapshot.income.op_profit) }}</strong>
            </div>
            <div class="data-row">
              <span>净利润</span>
              <strong class="mono">{{ fmtNum(snapshot.income.net_profit) }}</strong>
            </div>
            <div class="data-row">
              <span>归母净利润</span>
              <strong class="mono">{{ fmtNum(snapshot.income.np_parent) }}</strong>
            </div>
            <div class="data-row">
              <span>EPS</span>
              <strong class="mono">{{ fmtPct(snapshot.income.eps, 4) }}</strong>
            </div>
          </div>
        </div>

        <!-- 资产负债表 -->
        <div class="section-col">
          <div class="col-title">
            资产负债表
          </div>
          <div class="data-list">
            <div class="data-row">
              <span>总资产</span>
              <strong class="mono">{{ fmtNum(snapshot.balance.total_assets) }}</strong>
            </div>
            <div class="data-row">
              <span>总负债</span>
              <strong class="mono">{{ fmtNum(snapshot.balance.total_liab) }}</strong>
            </div>
            <div class="data-row">
              <span>净资产</span>
              <strong class="mono">{{ fmtNum(snapshot.balance.total_equity) }}</strong>
            </div>
            <div class="data-row">
              <span>归母权益</span>
              <strong class="mono">{{ fmtNum(snapshot.balance.equity_parent) }}</strong>
            </div>
            <div class="data-row">
              <span>资产负债率</span>
              <strong class="mono">{{ fmtPct(snapshot.balance.debt_ratio) }}%</strong>
            </div>
          </div>
        </div>

        <!-- 现金流量 + 关键指标 -->
        <div class="section-col">
          <div class="col-title">
            现金流量表
          </div>
          <div class="data-list">
            <div class="data-row">
              <span>经营现金流</span>
              <strong class="mono">{{ fmtNum(snapshot.cashflow.cfo) }}</strong>
            </div>
            <div class="data-row">
              <span>投资现金流</span>
              <strong class="mono">{{ fmtNum(snapshot.cashflow.cfi) }}</strong>
            </div>
            <div class="data-row">
              <span>筹资现金流</span>
              <strong class="mono">{{ fmtNum(snapshot.cashflow.cff) }}</strong>
            </div>
          </div>
          <div class="col-title second">
            关键指标
          </div>
          <div class="data-list">
            <div
              v-for="row in indicatorRows"
              :key="row.label"
              class="data-row"
            >
              <span>{{ row.label }}</span>
              <strong class="mono">{{ fmtIndicator(row) }}</strong>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- 利润表历史 -->
    <section
      v-if="history.length > 0"
      class="panel"
    >
      <div class="panel-head">
        <h2 class="panel-title">
          利润表历史
        </h2>
        <span class="muted">最近 {{ history.length }} 期</span>
      </div>
      <div class="table">
        <div class="t-head">
          <div>报告期</div>
          <div class="num">
            营业总收入
          </div>
          <div class="num">
            净利润
          </div>
          <div class="num">
            归母净利润
          </div>
          <div class="num">
            归母同比%
          </div>
          <div class="num">
            EPS
          </div>
        </div>
        <div
          v-for="h in history"
          :key="h.report_date"
          class="t-row row-hover"
        >
          <div class="mono">
            {{ h.report_date }}
          </div>
          <div class="num mono">
            {{ fmtNum(h.total_revenue) }}
          </div>
          <div class="num mono">
            {{ fmtNum(h.net_profit) }}
          </div>
          <div class="num mono">
            {{ fmtNum(h.np_parent) }}
          </div>
          <div class="num">
            <span
              v-if="h.np_parent_yoy != null"
              class="pct-chip"
              :class="historyYoYClass(h.np_parent_yoy)"
            >
              {{ h.np_parent_yoy >= 0 ? '+' : '' }}{{ h.np_parent_yoy.toFixed(2) }}%
            </span>
            <span
              v-else
              class="muted"
            >—</span>
          </div>
          <div class="num mono">
            {{ h.eps != null ? h.eps.toFixed(4) : '—' }}
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.page {
  padding: var(--space-5) var(--space-6);
  max-width: var(--content-max-width);
  margin: 0 auto;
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
.search {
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

.empty-banner {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  border: 1px dashed var(--border-primary);
  border-radius: var(--radius-md);
  padding: var(--space-4) var(--space-5);
  font-size: var(--font-sm);
  line-height: 1.6;
}
.empty-banner code {
  font-family: var(--font-mono);
  font-size: var(--font-xs);
  padding: 1px 6px;
  background: var(--bg-secondary);
  border-radius: 3px;
  color: var(--text-primary);
}
.empty-banner .muted {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
}

.panel {
  background: var(--bg-secondary);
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
.report-badge {
  font-family: var(--font-mono);
  font-size: var(--font-sm);
  padding: 4px 12px;
  background: var(--bg-tertiary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-sm);
  color: var(--text-primary);
}

.grid-3 {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 1px;
  background: var(--border-secondary);
}
.section-col {
  background: var(--bg-secondary);
  padding: var(--space-4);
}
.col-title {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
  margin-bottom: var(--space-3);
  padding-bottom: var(--space-2);
  border-bottom: 1px solid var(--border-secondary);
}
.col-title.second {
  margin-top: var(--space-4);
}
.data-list {
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.data-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: var(--space-2) 0;
  font-size: var(--font-sm);
}
.data-row span {
  color: var(--text-secondary);
}
.data-row strong {
  color: var(--text-primary);
  font-weight: 500;
}

.table {
  display: flex;
  flex-direction: column;
}
.t-head,
.t-row {
  display: grid;
  grid-template-columns: 1fr 1.2fr 1.2fr 1.2fr 120px 100px;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-2) var(--space-5);
  font-size: var(--font-sm);
}
.t-head {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  font-size: var(--font-xs);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.t-row {
  border-bottom: 1px solid var(--border-secondary);
}
.t-row:last-child {
  border-bottom: none;
}
.num {
  text-align: right;
}
.pct-chip {
  display: inline-block;
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  font-weight: 500;
}
.pct-chip.up { background: var(--up-soft); color: var(--up); }
.pct-chip.down { background: var(--down-soft); color: var(--down); }
.pct-chip.flat { background: var(--bg-tertiary); color: var(--text-secondary); }

@media (max-width: 1024px) {
  .grid-3 {
    grid-template-columns: 1fr;
  }
}
</style>
