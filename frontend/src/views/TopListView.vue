<script setup lang="ts">
/**
 * TopListView — daily 龙虎榜 (top-list) list page (Phase G17.5).
 *
 * Date-driven: user picks a trade_date, we fetch the full snapshot
 * for that date and render one row per (ts_code, net_buy_actor)
 * tuple — the same granularity the backend persists. Stocks that
 * hit the list under multiple seats (机构 / 营业部 / 沪股通) get
 * multiple rows so the buyer-side breakdown is visible.
 *
 * Sorting: rows are sorted by abs(net_amount) desc within a date
 * so the largest net buyers float to the top — that's the
 * everyday reading order analysts use.
 *
 * Empty state: backend returns 404 for "no rows for this date"
 * which our API client maps to null. We show a "no data" panel
 * instead of an error toast.
 */
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import { fetchTopListByDate, fetchTopListWeekly, toNum, type TopListRow, type TopListWeeklyItem } from '@/api/top_list'
import PageHeader from '@/components/ui/PageHeader.vue'
import MetricCard from '@/components/ui/MetricCard.vue'

const route = useRoute()
const router = useRouter()

/** Default to today in the local timezone, YYYY-MM-DD. */
function todayISO(): string {
  const d = new Date()
  const yyyy = d.getFullYear()
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return `${yyyy}-${mm}-${dd}`
}

const tradeDate = ref<string>((route.query.date as string) || todayISO())
const rows = ref<TopListRow[]>([])
const loading = ref(false)
const errorMsg = ref<string | null>(null)
const notFound = ref(false)
// G25.2: 请求日期无数据（周末/节假日）时后端回退到最近交易日，
// actualDate 是真正有数据的日期，面板标题以它为准。
const actualDate = ref<string>('')
const fallbackHit = ref(false)

// G25.2: 单日 / 周汇总 两个视图
const view = ref<'daily' | 'weekly'>('daily')

async function load() {
  if (!tradeDate.value) return
  loading.value = true
  errorMsg.value = null
  notFound.value = false
  fallbackHit.value = false
  try {
    const resp = await fetchTopListByDate(tradeDate.value, true)
    if (resp == null) {
      notFound.value = true
      rows.value = []
      actualDate.value = ''
    } else {
      rows.value = resp.items
      actualDate.value = resp.trade_date
      fallbackHit.value = resp.fallback === true
    }
    // Sync the URL so the back button + shareable links work.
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

// ---------------- G25.2: 周汇总视图 ----------------

const weekDate = ref<string>(todayISO())
const weeklyItems = ref<TopListWeeklyItem[]>([])
const weeklyLoading = ref(false)
const weeklyError = ref<string | null>(null)
const weeklyNotFound = ref(false)
const weekStart = ref<string>('')
const weekEnd = ref<string>('')
const weekTradeDays = ref(0)
const weekTotalNet = ref<number | null>(null)

async function loadWeekly() {
  if (!weekDate.value) return
  weeklyLoading.value = true
  weeklyError.value = null
  weeklyNotFound.value = false
  try {
    const resp = await fetchTopListWeekly(weekDate.value)
    if (resp == null) {
      weeklyNotFound.value = true
      weeklyItems.value = []
      weekStart.value = ''
      weekEnd.value = ''
      weekTotalNet.value = null
    } else {
      weeklyItems.value = resp.items ?? []
      weekStart.value = resp.week_start
      weekEnd.value = resp.week_end
      weekTradeDays.value = resp.trade_days
      weekTotalNet.value = toNum(resp.total_net)
    }
  } catch (e) {
    weeklyError.value = (e as Error).message
    weeklyItems.value = []
  } finally {
    weeklyLoading.value = false
  }
}

function shiftWeek(deltaDays: number) {
  const d = new Date(weekDate.value)
  if (Number.isNaN(d.getTime())) return
  d.setDate(d.getDate() + deltaDays)
  const yyyy = d.getFullYear()
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  weekDate.value = `${yyyy}-${mm}-${dd}`
}

function setView(v: 'daily' | 'weekly') {
  if (view.value === v) return
  view.value = v
  if (v === 'weekly') void loadWeekly()
}

watch(weekDate, () => {
  if (view.value === 'weekly') void loadWeekly()
})

/** G24.7 同款：sql.NullString wire 对象 → 字符串 */
function nullStr(v: unknown): string {
  if (v == null) return ''
  if (typeof v === 'object') {
    const o = v as { String?: string; Valid?: boolean }
    return o.Valid ? (o.String ?? '') : ''
  }
  return String(v)
}

const sortedWeekly = computed(() => weeklyItems.value.slice())

/**
 * Sort rows within a date by absolute net amount descending so
 * the largest net buyers float to the top. Stable secondary sort
 * on ts_code so ties break consistently.
 */
const sortedRows = computed(() => {
  const cp = rows.value.slice()
  cp.sort((a, b) => {
    const na = Math.abs(toNum(a.net_amount) ?? 0)
    const nb = Math.abs(toNum(b.net_amount) ?? 0)
    if (nb !== na) return nb - na
    return (a.ts_code || '').localeCompare(b.ts_code || '')
  })
  return cp
})

/** Sum of net_amount for the date, in 亿 (100M). */
const totalNet = computed(() => {
  let s = 0
  for (const r of rows.value) {
    const n = toNum(r.net_amount)
    if (n != null) s += n
  }
  return s / 1e8
})

/** Number of distinct stocks on the list. */
const distinctStocks = computed(() => {
  const set = new Set<string>()
  for (const r of rows.value) if (r.ts_code) set.add(r.ts_code)
  return set.size
})

function fmtMoney(v: unknown, digits = 2): string {
  const n = toNum(v)
  if (n == null) return '—'
  if (Math.abs(n) >= 1e8) return `${(n / 1e8).toFixed(digits)}亿`
  if (Math.abs(n) >= 1e4) return `${(n / 1e4).toFixed(digits)}万`
  return n.toFixed(0)
}

/**
 * G24.7: 后端 sql.NullString 字段（name / reason 等）的 wire 格式
 * 是 {"String","Valid"} 对象或 null，直接上屏会显示 [object Object]
 * / 原始 JSON。统一在此取字符串。
 */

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

function shortCode(code: string): string {
  // 600519.SH -> 600519
  return (code || '').split('.')[0] || code || ''
}
</script>

<template>
  <div class="page page-shell">
    <PageHeader
      eyebrow="MARKET INTELLIGENCE"
      title="龙虎榜"
      summary="每日上榜席位明细 · 东方财富数据中心"
    >
      <template #actions>
        <div class="view-toggle">
          <button
            type="button"
            class="view-btn"
            :class="{ active: view === 'daily' }"
            @click="setView('daily')"
          >
            单日
          </button>
          <button
            type="button"
            class="view-btn"
            :class="{ active: view === 'weekly' }"
            @click="setView('weekly')"
          >
            周汇总
          </button>
        </div>
        <el-date-picker
          v-if="view === 'daily'"
          v-model="tradeDate"
          type="date"
          placeholder="选择日期"
          value-format="YYYY-MM-DD"
          size="default"
        />
        <el-date-picker
          v-else
          v-model="weekDate"
          type="date"
          placeholder="选择周内任意日期"
          value-format="YYYY-MM-DD"
          size="default"
        />
        <el-button
          type="primary"
          :loading="loading"
          @click="view === 'daily' ? load() : loadWeekly()"
        >
          查询
        </el-button>
      </template>
    </PageHeader>

    <template v-if="view === 'daily'">
    <section
      v-if="fallbackHit"
      class="fallback-hint"
    >
      {{ tradeDate }} 无数据（周末/节假日），已显示最近交易日 {{ actualDate }} 的龙虎榜
    </section>

    <section class="summary summary-strip">
      <MetricCard
        label="上榜家数"
        :value="String(distinctStocks)"
        detail="当前日期"
      />
      <MetricCard
        label="净买入合计"
        :value="fmtMoney(totalNet * 1e8)"
        detail="席位净额"
        :direction="dirClass(totalNet * 1e8)"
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
          {{ actualDate || tradeDate }} 上榜明细
        </h2>
        <span class="muted">{{ sortedRows.length }} 行 · {{ distinctStocks }} 只股</span>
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
        该日期暂无龙虎榜数据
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
          :default-sort="{ prop: 'net_amount', order: 'descending' }"
          stripe
          size="small"
        >
          <el-table-column
            prop="ts_code"
            label="代码"
            width="120"
            sortable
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
            prop="close"
            label="收盘"
            width="88"
            align="right"
            sortable
          >
            <template #default="{ row }">
              <span class="mono">{{ fmtMoney(row.close, 2) }}</span>
            </template>
          </el-table-column>

          <el-table-column
            prop="pct_change"
            label="涨跌幅"
            width="92"
            align="right"
            sortable
          >
            <template #default="{ row }">
              <span
                class="pct-chip"
                :class="dirClass(row.pct_change)"
              >{{ fmtPct(row.pct_change) }}</span>
            </template>
          </el-table-column>

          <el-table-column
            prop="l_buy"
            label="买入额"
            width="110"
            align="right"
            sortable
          >
            <template #default="{ row }">
              <span class="mono up">{{ fmtMoney(row.l_buy) }}</span>
            </template>
          </el-table-column>

          <el-table-column
            prop="l_sell"
            label="卖出额"
            width="110"
            align="right"
            sortable
          >
            <template #default="{ row }">
              <span class="mono down">{{ fmtMoney(row.l_sell) }}</span>
            </template>
          </el-table-column>

          <el-table-column
            prop="net_amount"
            label="净额"
            width="120"
            align="right"
            sortable
          >
            <template #default="{ row }">
              <span
                class="mono"
                :class="dirClass(row.net_amount)"
              >{{ fmtMoney(row.net_amount) }}</span>
            </template>
          </el-table-column>

          <el-table-column
            prop="net_buy_actor"
            label="买方席位"
            min-width="160"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              <span v-if="row.net_buy_actor">{{ row.net_buy_actor }}</span>
              <span
                v-else
                class="muted"
              >—</span>
            </template>
          </el-table-column>

          <el-table-column
            label="上榜原因"
            min-width="160"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              <el-tag
                v-if="nullStr(row.reason)"
                size="small"
                effect="plain"
              >
                {{ nullStr(row.reason) }}
              </el-tag>
              <span
                v-else
                class="muted"
              >—</span>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </section>
    </template>

    <!-- G25.2: 周汇总视图 -->
    <template v-else>
      <section class="summary summary-strip">
        <MetricCard
          label="上榜家数"
          :value="String(weeklyItems.length)"
          :detail="weekStart ? `${weekStart} ~ ${weekEnd}` : '本周'"
        />
        <MetricCard
          label="上榜交易日"
          :value="String(weekTradeDays)"
          detail="天"
        />
        <MetricCard
          label="龙虎榜净额合计"
          :value="weekTotalNet == null ? '—' : fmtMoney(weekTotalNet * 1e8)"
          detail="席位净额"
          :direction="dirClass((weekTotalNet ?? 0) * 1e8)"
        />
      </section>

      <div
        v-if="weeklyError"
        class="err-banner"
      >
        加载失败：{{ weeklyError }}
      </div>

      <section class="panel">
        <div class="panel-head">
          <h2 class="panel-title">
            <el-button
              size="small"
              text
              @click="shiftWeek(-7)"
            >
              ‹ 上一周
            </el-button>
            {{ weekStart || weekDate }} ~ {{ weekEnd || '' }}
            <el-button
              size="small"
              text
              :disabled="weekDate >= todayISO()"
              @click="shiftWeek(7)"
            >
              下一周 ›
            </el-button>
          </h2>
          <span class="muted">{{ weeklyItems.length }} 只股 · 按龙虎榜净额排序</span>
        </div>

        <div
          v-if="weeklyLoading"
          class="empty"
        >
          加载中…
        </div>
        <div
          v-else-if="weeklyNotFound"
          class="empty"
        >
          该周暂无龙虎榜数据
        </div>
        <div
          v-else-if="!sortedWeekly.length"
          class="empty"
        >
          暂无数据
        </div>
        <div
          v-else
          class="table-host"
        >
          <el-table
            :data="sortedWeekly"
            stripe
            size="small"
          >
            <el-table-column
              label="代码"
              width="120"
            >
              <template #default="{ row }">
                <router-link
                  :to="`/stocks/${row.TSCode}`"
                  class="code-link"
                >
                  {{ shortCode(row.TSCode) }}
                  <span class="market-suffix">{{ (row.TSCode || '').split('.')[1] || '' }}</span>
                </router-link>
              </template>
            </el-table-column>

            <el-table-column
              label="名称"
              min-width="100"
              show-overflow-tooltip
            >
              <template #default="{ row }">
                {{ nullStr(row.Name) || '—' }}
              </template>
            </el-table-column>

            <el-table-column
              prop="BoardDays"
              label="上榜天数"
              width="96"
              align="right"
              sortable
            />

            <el-table-column
              label="龙虎榜净额"
              width="120"
              align="right"
            >
              <template #default="{ row }">
                <span
                  class="mono"
                  :class="dirClass(row.TotalNet)"
                >{{ fmtMoney(row.TotalNet) }}</span>
              </template>
            </el-table-column>

            <el-table-column
              label="买入合计"
              width="110"
              align="right"
            >
              <template #default="{ row }">
                <span class="mono up">{{ fmtMoney(row.TotalBuy) }}</span>
              </template>
            </el-table-column>

            <el-table-column
              label="卖出合计"
              width="110"
              align="right"
            >
              <template #default="{ row }">
                <span class="mono down">{{ fmtMoney(row.TotalSell) }}</span>
              </template>
            </el-table-column>

            <el-table-column
              label="最近收盘"
              width="96"
              align="right"
            >
              <template #default="{ row }">
                <span class="mono">{{ fmtMoney(row.LastClose, 2) }}</span>
              </template>
            </el-table-column>

            <el-table-column
              label="最近涨跌幅"
              width="104"
              align="right"
            >
              <template #default="{ row }">
                <span
                  class="pct-chip"
                  :class="dirClass(row.LastPctChange)"
                >{{ fmtPct(row.LastPctChange) }}</span>
              </template>
            </el-table-column>

            <el-table-column
              label="最近上榜日"
              width="112"
            >
              <template #default="{ row }">
                <span class="mono">{{ (row.LastTradeDate || '').slice(0, 10) }}</span>
              </template>
            </el-table-column>

            <el-table-column
              label="上榜原因"
              min-width="200"
              show-overflow-tooltip
            >
              <template #default="{ row }">
                <el-tag
                  v-for="r in row.Reasons"
                  :key="r"
                  size="small"
                  effect="plain"
                  class="reason-tag"
                >
                  {{ r }}
                </el-tag>
                <span
                  v-if="!row.Reasons?.length"
                  class="muted"
                >—</span>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </section>
    </template>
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

/* G25.2: 单日 / 周汇总 视图切换 */
.view-toggle {
  display: inline-flex;
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
  overflow: hidden;
}
.view-btn {
  padding: 4px 12px;
  background: var(--bg-primary);
  color: var(--text-secondary);
  border: none;
  cursor: pointer;
  font-size: var(--font-sm);
}
.view-btn + .view-btn {
  border-left: 1px solid var(--border-secondary);
}
.view-btn.active {
  background: var(--brand-teal-soft, var(--brand-soft));
  color: var(--brand-teal, var(--brand));
  font-weight: 600;
}
/* G25.2: 非交易日回退提示条 */
.fallback-hint {
  padding: var(--space-2) var(--space-3);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
  color: var(--text-secondary);
  font-size: var(--font-sm);
}
.reason-tag {
  margin-right: 4px;
  margin-bottom: 2px;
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
  grid-template-columns: repeat(2, minmax(0, 1fr));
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
