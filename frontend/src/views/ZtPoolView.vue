<script setup lang="ts">
/**
 * ZtPoolView — daily 涨停板 (limit-up pool) list page (Phase G17.5).
 *
 * Date-driven: user picks a trade_date, we fetch the full
 * snapshot of stocks that hit the limit on that date. Sorting
 * defaults to zt_days desc (连板 first) then amount desc so the
 * "interesting" rows — high 连板 + heavy volume — float to the
 * top. Each row is one stock, but consecutive days are shown in
 * the same row to make the 连板 streak visible at a glance.
 */
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import { fetchZtPoolByDate, toNum, type ZtPoolRow } from '@/api/zt_pool'
import PageHeader from '@/components/ui/PageHeader.vue'
import MetricCard from '@/components/ui/MetricCard.vue'

const route = useRoute()
const router = useRouter()

function todayISO(): string {
  const d = new Date()
  const yyyy = d.getFullYear()
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return `${yyyy}-${mm}-${dd}`
}

const tradeDate = ref<string>((route.query.date as string) || todayISO())
const rows = ref<ZtPoolRow[]>([])
const loading = ref(false)
const errorMsg = ref<string | null>(null)
const notFound = ref(false)

/** G24.7: 后端 sql.NullString 字段（name 等）的 wire 格式是
 * {"String","Valid"} 对象或 null，直接上屏会显示 [object Object]。 */
function nullStr(v: unknown): string {
  if (v == null) return ''
  if (typeof v === 'object') {
    const o = v as { String?: string; Valid?: boolean }
    return o.Valid ? (o.String ?? '') : ''
  }
  return String(v)
}

async function load() {
  if (!tradeDate.value) return
  loading.value = true
  errorMsg.value = null
  notFound.value = false
  try {
    const resp = await fetchZtPoolByDate(tradeDate.value)
    if (resp == null) {
      notFound.value = true
      rows.value = []
    } else {
      rows.value = resp.items
    }
    if (route.query.date !== tradeDate.value) {
      router.replace({ query: { ...route.query, date: tradeDate.value } })
    }
  } catch (e) {
    errorMsg.value = (e as Error).message
    rows.value = []
  } finally {
    loading.value = false
  }
}

watch(tradeDate, load)
onMounted(load)

/**
 * Sort by 连板 desc, then by amount desc. Stocks still on their
 * first 涨停 go after multi-day streaks because 连板 is the
 * rarer / more interesting signal.
 */
const sortedRows = computed(() => {
  const cp = rows.value.slice()
  cp.sort((a, b) => {
    const da = a.zt_days ?? 0
    const db = b.zt_days ?? 0
    if (db !== da) return db - da
    const aa = toNum(a.amount) ?? 0
    const ab = toNum(b.amount) ?? 0
    if (ab !== aa) return ab - aa
    return (a.ts_code || '').localeCompare(b.ts_code || '')
  })
  return cp
})

const limitUpCount = computed(() => rows.value.length)

/** 连板 2+ stocks on the list. */
const streakCount = computed(() => rows.value.filter((r) => (r.zt_days ?? 0) >= 2).length)

/** Average 封单金额 in 亿. */
const avgSealAmount = computed(() => {
  if (!rows.value.length) return null
  let s = 0
  let n = 0
  for (const r of rows.value) {
    const v = toNum(r.limit_amount)
    if (v != null) {
      s += v
      n++
    }
  }
  return n > 0 ? s / n / 1e8 : null
})

function fmtMoney(v: unknown, digits = 2): string {
  const n = toNum(v)
  if (n == null) return '—'
  if (Math.abs(n) >= 1e8) return `${(n / 1e8).toFixed(digits)}亿`
  if (Math.abs(n) >= 1e4) return `${(n / 1e4).toFixed(digits)}万`
  return n.toFixed(0)
}

function fmtPct(v: unknown, digits = 2): string {
  const n = toNum(v)
  if (n == null) return '—'
  return `${n >= 0 ? '+' : ''}${n.toFixed(digits)}%`
}

function dirClass(v: unknown): 'up' | 'down' | 'flat' {
  const n = toNum(v)
  if (n == null || n === 0) return 'flat'
  return n >= 0 ? 'up' : 'down'
}

/** 连板 badge color: 1=plain, 2-3=info, 4+=warning. */
function streakType(days: number): 'info' | 'warning' | 'danger' | undefined {
  if (days >= 7) return 'danger'
  if (days >= 4) return 'warning'
  if (days >= 2) return 'info'
  return undefined
}

function shortCode(code: string): string {
  return (code || '').split('.')[0] || code || ''
}
</script>

<template>
  <div class="page page-shell">
    <PageHeader
      eyebrow="MARKET INTELLIGENCE"
      title="涨停板"
      summary="每日涨停股池 · 封单 + 连板 · 东方财富"
    >
      <template #actions>
        <el-date-picker
          v-model="tradeDate"
          type="date"
          placeholder="选择日期"
          value-format="YYYY-MM-DD"
          size="default"
        />
        <el-button
          type="primary"
          :loading="loading"
          @click="load"
        >
          查询
        </el-button>
      </template>
    </PageHeader>

    <section class="summary summary-strip">
      <MetricCard
        label="涨停家数"
        :value="String(limitUpCount)"
        detail="当前日期"
        direction="up"
      />
      <MetricCard
        label="连板数"
        :value="String(streakCount)"
        detail="两板及以上"
      />
      <MetricCard
        label="平均封单"
        :value="avgSealAmount == null ? '—' : `${avgSealAmount.toFixed(2)}亿`"
        detail="封单金额均值"
      />
    </section>

    <div
      v-if="errorMsg"
      class="err-banner"
    >
      加载失败：{{ errorMsg }}
    </div>

    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          {{ tradeDate }} 涨停明细
        </h2>
        <span class="muted">{{ sortedRows.length }} 只</span>
      </div>

      <div
        v-if="loading"
        class="empty"
      >
        加载中…
      </div>
      <div
        v-else-if="notFound"
        class="empty"
      >
        该日期暂无涨停数据
      </div>
      <div
        v-else-if="!sortedRows.length"
        class="empty"
      >
        暂无数据
      </div>
      <div
        v-else
        class="table-host"
      >
        <el-table
          :data="sortedRows"
          stripe
          size="small"
        >
          <el-table-column
            prop="ts_code"
            label="代码"
            width="120"
          >
            <template #default="{ row }">
              <router-link
                :to="`/stocks/${row.ts_code}`"
                class="code-link"
              >
                {{ shortCode(row.ts_code) }}
                <span class="market-suffix">{{ (row.ts_code || '').split('.')[1] || '' }}</span>
              </router-link>
            </template>
          </el-table-column>

          <el-table-column
            label="名称"
            min-width="100"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              {{ nullStr(row.name) || '—' }}
            </template>
          </el-table-column>

          <el-table-column
            prop="zt_days"
            label="连板"
            width="80"
            align="center"
            sortable
          >
            <template #default="{ row }">
              <el-tag
                v-if="(row.zt_days ?? 0) >= 2"
                :type="streakType(row.zt_days)"
                size="small"
                effect="dark"
              >
                {{ row.zt_days }}板
              </el-tag>
              <span
                v-else
                class="muted"
              >首板</span>
            </template>
          </el-table-column>

          <el-table-column
            prop="price"
            label="收盘"
            width="88"
            align="right"
          >
            <template #default="{ row }">
              <span class="mono up">{{ fmtMoney(row.price, 2) }}</span>
            </template>
          </el-table-column>

          <el-table-column
            prop="pct_change"
            label="涨跌幅"
            width="92"
            align="right"
          >
            <template #default="{ row }">
              <span
                class="pct-chip"
                :class="dirClass(row.pct_change)"
              >{{ fmtPct(row.pct_change) }}</span>
            </template>
          </el-table-column>

          <el-table-column
            prop="amount"
            label="成交额"
            width="110"
            align="right"
            sortable
          >
            <template #default="{ row }">
              <span class="mono">{{ fmtMoney(row.amount) }}</span>
            </template>
          </el-table-column>

          <el-table-column
            prop="limit_amount"
            label="封单金额"
            width="120"
            align="right"
            sortable
          >
            <template #default="{ row }">
              <span class="mono up">{{ fmtMoney(row.limit_amount) }}</span>
            </template>
          </el-table-column>

          <el-table-column
            label="首封 / 末封"
            width="140"
            align="center"
          >
            <template #default="{ row }">
              <span class="mono">{{ row.first_zt_time || '—' }}</span>
              <span class="muted">/</span>
              <span class="mono">{{ row.last_zt_time || '—' }}</span>
            </template>
          </el-table-column>

          <el-table-column
            prop="zt_reason"
            label="涨停原因"
            min-width="180"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              <span v-if="row.zt_reason">{{ row.zt_reason }}</span>
              <span
                v-else
                class="muted"
              >—</span>
            </template>
          </el-table-column>
        </el-table>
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

.summary {
  display: flex;
  gap: var(--space-5);
}
.summary-strip {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--content-gap);
}
.summary-item {
  display: flex;
  flex-direction: column;
  gap: 2px;
  text-align: center;
}
.summary-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.summary-value {
  font-size: var(--font-lg);
  font-weight: 600;
  color: var(--text-primary);
}
.summary-value.up { color: var(--up); }
.summary-value.down { color: var(--down); }

.input-form {
  display: flex;
  gap: var(--space-2);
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

.table-host {
  padding: var(--space-3) var(--space-4);
}

.mono {
  font-variant-numeric: tabular-nums;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
}
.muted { color: var(--text-tertiary); }
.up { color: var(--up); }
.down { color: var(--down); }
.flat { color: var(--text-secondary); }

.code-link {
  color: var(--text-primary);
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
  text-decoration: none;
  font-weight: 500;
}
.code-link:hover {
  color: var(--brand);
}
.market-suffix {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
  margin-left: 1px;
}

.pct-chip {
  display: inline-block;
  padding: 1px 6px;
  border-radius: var(--radius-sm);
  font-size: var(--font-sm);
  font-weight: 500;
}
.pct-chip.up { background: var(--up-soft); color: var(--up); }
.pct-chip.down { background: var(--down-soft); color: var(--down); }
.pct-chip.flat { background: var(--bg-tertiary); color: var(--text-secondary); }
</style>
