<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { ElMessage, ElMessageBox } from 'element-plus'

// 注册用到的 chart / component（避免把整个 echarts 拉进 bundle）。
echarts.use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer])

import { usePortfolioStore } from '@/stores/portfolio'
import { usePositionStore } from '@/stores/position'
import { useTransactionStore } from '@/stores/transaction'
import { useSnapshotStore } from '@/stores/snapshot'
import type { Portfolio } from '@/api/portfolio'

const pfStore = usePortfolioStore()
const posStore = usePositionStore()
const transStore = useTransactionStore()
const snapStore = useSnapshotStore()
const showCreate = ref(false)
const createForm = ref({ name: '', initial_cash: '100000' })
const editingId = ref<number | null>(null)
const editForm = ref({ name: '', initial_cash: '' })

// 持仓表单（每个 portfolio 独立一个）
const posForms = ref<Record<number, { ts_code: string; shares: string; avg_cost: string }>>({})

// 交易表单（每个 portfolio 独立一个）
const txForms = ref<Record<number, {
  action: 'buy' | 'sell'
  ts_code: string
  shares: string
  price: string
  fee: string
}>>({})

// 哪些 portfolio 行被展开
const expandedRows = ref<Portfolio[]>([])

onMounted(() => {
  void pfStore.load()
})

const items = computed<Portfolio[]>(() => pfStore.items)

function fmtCash(cash: string): string {
  const n = Number(cash)
  if (!Number.isFinite(n)) return cash
  return `¥ ${n.toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}

function fmtSigned(n: string, digits = 2): string {
  const v = Number(n)
  if (!Number.isFinite(v)) return n
  const sign = v >= 0 ? '+' : ''
  return `${sign}${v.toLocaleString('zh-CN', { minimumFractionDigits: digits, maximumFractionDigits: digits })}`
}

function fmtPct(n: string, digits = 2): string {
  const v = Number(n)
  if (!Number.isFinite(v)) return '—'
  const sign = v >= 0 ? '+' : ''
  return `${sign}${v.toFixed(digits)}%`
}

function dirClass(n: string): 'up' | 'down' | 'flat' {
  const v = Number(n)
  if (!Number.isFinite(v) || v === 0) return 'flat'
  return v >= 0 ? 'up' : 'down'
}

async function submitCreate() {
  const name = createForm.value.name.trim()
  if (!name) {
    ElMessage.warning('请输入组合名')
    return
  }
  if (!/^\d+(\.\d{1,4})?$/.test(createForm.value.initial_cash)) {
    ElMessage.warning('初始资金格式不对（最多 4 位小数）')
    return
  }
  try {
    await pfStore.create({ name, initial_cash: createForm.value.initial_cash })
    showCreate.value = false
    createForm.value = { name: '', initial_cash: '100000' }
    ElMessage.success('组合已创建')
  } catch (e) {
    void e
  }
}
// template @click consumer — referenced from <el-button @click="submitCreate"> below
void submitCreate

function startEdit(p: Portfolio) {
  editingId.value = p.id
  editForm.value = { name: p.name, initial_cash: p.initial_cash }
}
void startEdit

async function submitEdit() {
  if (editingId.value == null) return
  const name = editForm.value.name.trim()
  if (!name) {
    ElMessage.warning('请输入组合名')
    return
  }
  if (!/^\d+(\.\d{1,4})?$/.test(editForm.value.initial_cash)) {
    ElMessage.warning('初始资金格式不对')
    return
  }
  try {
    await pfStore.update(editingId.value, { name, initial_cash: editForm.value.initial_cash })
    editingId.value = null
    ElMessage.success('已更新')
  } catch (e) {
    void e
  }
}
void submitEdit

function cancelEdit() {
  editingId.value = null
}
void cancelEdit

async function removePortfolio(p: Portfolio) {
  try {
    await ElMessageBox.confirm(
      `确认删除组合「${p.name}」？持仓不会自动删，请先清空。`,
      '删除组合',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  try {
    await pfStore.remove(p.id)
    posStore.reset(p.id)
    ElMessage.success('已删除')
  } catch (e) {
    void e
  }
}
void removePortfolio

// 展开行变化时拉持仓
// el-table expand-change 事件签名是 union of (row, expandedRows[]) | (row, expanded: boolean)。
// 我们想拿 expandedRows，但 TS strict 要求 handler 同时满足两个签名 — 用 any 弱化。
// eslint-disable-next-line @typescript-eslint/no-explicit-any
function onExpandChange(_row: any, _expanded: any) {
  // 用 el-table 暴露的内部 expandedRows 数组（getCurrentExpandedRows）
  // 这里走迂回：每次展开都从 el-table 实例拿
  const tbl = document.querySelector('.el-table') as any
  const rows = tbl?.__vueParentComponent?.ctx?.store?.states?.expandRows?.value ?? []
  expandedRows.value = rows as Portfolio[]
  for (const p of expandedRows.value) {
    if (!posForms.value[p.id]) {
      posForms.value[p.id] = { ts_code: '', shares: '', avg_cost: '' }
    }
    if (!txForms.value[p.id]) {
      txForms.value[p.id] = { action: 'buy', ts_code: '', shares: '', price: '', fee: '0' }
    }
    void posStore.load(p.id)
    void transStore.load(p.id)
    void snapStore.load(p.id)
  }
}

// ---- 收益率曲线 (G7.7) ----
// 每个展开的 portfolio 独立一个 ECharts 实例；portfolio 关闭时 dispose。
const snapCharts = new Map<number, echarts.ECharts>()
const snapElMap = new Map<number, HTMLDivElement>()

function setSnapEl(portfolioId: number, el: Element | null) {
  if (el instanceof HTMLDivElement) {
    snapElMap.set(portfolioId, el)
  } else {
    snapElMap.delete(portfolioId)
  }
}

function getCssVar(name: string): string {
  if (typeof window === 'undefined') return ''
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
}

function renderSnapChart(portfolioId: number) {
  const el = snapElMap.get(portfolioId)
  if (!el) return
  const rows = snapStore.getSnapshots(portfolioId)
  let chart = snapCharts.get(portfolioId)
  if (!chart) {
    chart = echarts.init(el, 'dark')
    snapCharts.set(portfolioId, chart)
  }
  const dates = rows.map((r) => r.snapshot_date)
  const marketValues = rows.map((r) => Number(r.total_market_value))
  const costValues = rows.map((r) => Number(r.total_cost_basis))
  const upColor = getCssVar('--up') || '#f6465d'
  const downColor = getCssVar('--down') || '#2cbd7c'
  const brandColor = getCssVar('--brand') || '#5b8def'
  const mutedColor = getCssVar('--text-tertiary') || '#9aa0a6'
  const borderColor = getCssVar('--border-primary') || '#2a2e39'
  chart.setOption({
    backgroundColor: 'transparent',
    tooltip: { trigger: 'axis' },
    legend: {
      data: ['总市值', '总成本'],
      textStyle: { color: mutedColor, fontSize: 11 },
      right: 12,
      top: 4,
    },
    grid: { left: 60, right: 24, top: 36, bottom: 32 },
    xAxis: {
      type: 'category',
      data: dates,
      axisLine: { lineStyle: { color: borderColor } },
      axisLabel: { color: mutedColor, fontSize: 10 },
    },
    yAxis: {
      type: 'value',
      scale: true,
      splitLine: { lineStyle: { color: borderColor, type: 'dashed' } },
      axisLabel: {
        color: mutedColor,
        fontSize: 10,
        formatter: (v: number) => v.toLocaleString('zh-CN'),
      },
    },
    series: [
      {
        name: '总市值',
        type: 'line',
        data: marketValues,
        smooth: true,
        showSymbol: marketValues.length <= 2,
        lineStyle: { color: brandColor, width: 2 },
        itemStyle: { color: brandColor },
        areaStyle: { color: `${brandColor}22` },
      },
      {
        name: '总成本',
        type: 'line',
        data: costValues,
        smooth: true,
        showSymbol: false,
        lineStyle: { color: mutedColor, width: 1, type: 'dashed' },
        itemStyle: { color: mutedColor },
      },
    ],
  })
  // 涨绿跌红辅助：最后一个市值 vs 最后一个成本 的盈亏着色（无 perf metric，依赖 legend）
  void upColor
  void downColor
}

function disposeSnapChart(portfolioId: number) {
  const chart = snapCharts.get(portfolioId)
  if (chart) {
    chart.dispose()
    snapCharts.delete(portfolioId)
  }
  snapElMap.delete(portfolioId)
}

// 每次该 portfolio 的 snapshots 更新（load 完成 / 手动 take 完成）→ 重画
watch(
  () => {
    const all: Record<number, unknown> = {}
    for (const [pid] of snapElMap) {
      all[pid] = snapStore.getSnapshots(pid)
    }
    return all
  },
  () => {
    for (const [pid] of snapElMap) {
      void nextTick(() => renderSnapChart(pid))
    }
  },
  { deep: true }
)

async function takeSnapshotNow(p: Portfolio) {
  const view = await snapStore.take(p.id)
  if (view) {
    ElMessage.success(`已落 snapshot（${view.snapshot_date}）`)
    // store.take 内部已 force load，watch 触发会重画
  } else {
    ElMessage.error(snapStore.error ?? '落 snapshot 失败')
  }
}

// 离开页面时 dispose 所有 chart
onUnmounted(() => {
  for (const pid of [...snapCharts.keys()]) {
    disposeSnapChart(pid)
  }
})

async function submitPosition(p: Portfolio) {
  const form = posForms.value[p.id]
  if (!form) return
  const tsCode = form.ts_code.trim()
  const shares = Number(form.shares)
  const avgCost = form.avg_cost.trim()
  if (!tsCode) {
    ElMessage.warning('请输入股票代码')
    return
  }
  if (!Number.isInteger(shares) || shares <= 0) {
    ElMessage.warning('股数必须为正整数')
    return
  }
  if (!/^\d+(\.\d{1,4})?$/.test(avgCost)) {
    ElMessage.warning('成本格式不对（最多 4 位小数）')
    return
  }
  try {
    await posStore.add(p.id, { ts_code: tsCode, shares, avg_cost: avgCost })
    form.ts_code = ''
    form.shares = ''
    form.avg_cost = ''
    ElMessage.success('持仓已更新')
  } catch (e) {
    void e
  }
}

async function removePosition(portfolioId: number, posId: number) {
  try {
    await ElMessageBox.confirm('确认删除该持仓？', '删除持仓', {
      type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await posStore.remove(portfolioId, posId)
    ElMessage.success('已删除')
  } catch (e) {
    void e
  }
}

async function submitTransaction(p: Portfolio) {
  const form = txForms.value[p.id]
  if (!form) return
  const tsCode = form.ts_code.trim()
  const shares = Number(form.shares)
  const price = form.price.trim()
  if (!tsCode) {
    ElMessage.warning('请输入股票代码')
    return
  }
  if (!Number.isInteger(shares) || shares <= 0) {
    ElMessage.warning('股数必须为正整数')
    return
  }
  if (!/^\d+(\.\d{1,4})?$/.test(price)) {
    ElMessage.warning('成交价格式不对（最多 4 位小数）')
    return
  }
  const fee = form.fee.trim() || '0'
  if (!/^\d+(\.\d{1,4})?$/.test(fee)) {
    ElMessage.warning('手续费格式不对')
    return
  }
  try {
    const res = await transStore.record(p.id, {
      ts_code: tsCode,
      action: form.action,
      shares,
      price,
      fee,
    })
    // 持仓数据变了（shares / avg_cost 改动），刷一下
    void posStore.load(p.id, true)
    form.ts_code = ''
    form.shares = ''
    form.price = ''
    form.fee = '0'
    const actionLabel = form.action === 'buy' ? '买入' : '卖出'
    const realized = res.realized_pl !== '0' && res.realized_pl !== '0.0000'
      ? `，已实现 ${fmtSigned(res.realized_pl)}`
      : ''
    ElMessage.success(`${actionLabel}已记录（new_shares=${res.new_shares}）${realized}`)
  } catch (e) {
    void e
  }
}

// 监听 expandedRows 确保新展开的行也加载
watch(expandedRows, (rows) => {
  for (const p of rows) {
    if (posStore.getPositions(p.id).length === 0 && !posStore.loading) {
      void posStore.load(p.id)
    }
  }
})
</script>

<template>
  <div class="page page-shell">
    <header class="topbar">
      <div>
        <div class="hero-eyebrow">PORTFOLIO DESK</div>
        <h1 class="page-title">投资组合</h1>
        <p class="muted">多组合管理 · 初始资金 · 持仓 P&L（点行展开管理）</p>
      </div>
      <el-button type="primary" data-test="portfolio-create" @click="showCreate = true">
        + 新建组合
      </el-button>
    </header>

    <div v-if="pfStore.error" class="err-banner">
      加载失败：{{ pfStore.error }}
    </div>

    <div v-if="!items.length && !pfStore.loading" class="panel empty-panel">
      <div class="empty-icon">📊</div>
      <div class="empty-title">还没有组合</div>
      <p class="empty-desc">点右上「新建组合」开始。展开行可加 / 删持仓 + 看 P&L。</p>
    </div>

    <section v-else class="panel">
      <el-table
        :data="items"
        stripe
        row-key="id"
        @expand-change="onExpandChange"
      >
        <el-table-column type="expand">
          <template #default="{ row: rawRow }">
            <!-- TS narrows rawRow to DefaultRow; cast to Portfolio (data: items = Portfolio[]).
                 Use `row` alias throughout the expand slot. -->
            <div v-for="row in [rawRow as Portfolio]" :key="row.id" class="position-area">
              <!-- Summary header -->
              <div v-if="posStore.getSummary(row.id)" class="position-summary">
                <div class="sum-cell">
                  <div class="sum-label">持仓数</div>
                  <div class="sum-value">{{ posStore.getSummary(row.id)?.position_count ?? 0 }}</div>
                </div>
                <div class="sum-cell">
                  <div class="sum-label">总成本</div>
                  <div class="sum-value mono">{{ fmtCash(posStore.getSummary(row.id)?.total_cost_basis ?? '0') }}</div>
                </div>
                <div class="sum-cell">
                  <div class="sum-label">当前市值</div>
                  <div class="sum-value mono">{{ fmtCash(posStore.getSummary(row.id)?.total_market_value ?? '0') }}</div>
                </div>
                <div class="sum-cell">
                  <div class="sum-label">浮动盈亏</div>
                  <div
                    class="sum-value mono"
                    :class="dirClass(posStore.getSummary(row.id)?.total_unrealized_pl ?? '0')"
                  >
                    {{ fmtSigned(posStore.getSummary(row.id)?.total_unrealized_pl ?? '0') }}
                  </div>
                </div>
                <div class="sum-cell">
                  <div class="sum-label">收益率</div>
                  <div
                    class="sum-value mono"
                    :class="dirClass(posStore.getSummary(row.id)?.pl_pct ?? '0')"
                  >
                    {{ fmtPct(posStore.getSummary(row.id)?.pl_pct ?? '0') }}
                  </div>
                </div>
                <div class="sum-cell sum-action">
                  <el-button
                    size="small"
                    type="primary"
                    plain
                    :loading="snapStore.loading"
                    data-test="snapshot-take"
                    @click="takeSnapshotNow(row)"
                  >
                    立即落点
                  </el-button>
                </div>
              </div>

              <!-- 收益率曲线 (G7.7)：每个 portfolio 独立 chart instance -->
              <div
                :ref="(el) => setSnapEl(row.id, el as Element | null)"
                class="snapshot-chart"
                data-test="snapshot-chart"
              ></div>

              <!-- Add position form -->
              <div class="position-add">
                <el-input
                  v-model="posForms[row.id].ts_code"
                  placeholder="ts_code (e.g. 600519.SH)"
                  size="small"
                  style="width: 180px"
                  data-test="pos-ts-code"
                />
                <el-input
                  v-model="posForms[row.id].shares"
                  placeholder="股数 (整数)"
                  size="small"
                  style="width: 140px"
                />
                <el-input
                  v-model="posForms[row.id].avg_cost"
                  placeholder="avg_cost (元)"
                  size="small"
                  style="width: 140px"
                  data-test="pos-avg-cost"
                />
                <el-button
                  type="primary"
                  size="small"
                  :loading="posStore.loading"
                  data-test="pos-submit"
                  @click="submitPosition(row)"
                >
                  加仓 / 调仓
                </el-button>
                <span class="hint-text">同 (portfolio, ts_code) 会覆盖</span>
              </div>

              <!-- Position list -->
              <el-table :data="posStore.getPositions(row.id)" size="small" class="pos-table">
                <el-table-column prop="ts_code" label="代码" width="120" />
                <el-table-column prop="shares" label="股数" width="100" align="right" />
                <el-table-column label="成本" width="120" align="right">
                  <template #default="{ row: p }">
                    <span class="mono">{{ fmtCash(p.avg_cost) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="现价" width="120" align="right">
                  <template #default="{ row: p }">
                    <span class="mono">{{ p.current_price === '0' || p.current_price === '0.0000' ? '—' : fmtCash(p.current_price) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="市值" width="140" align="right">
                  <template #default="{ row: p }">
                    <span class="mono">{{ fmtCash(p.market_value) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="浮动盈亏" width="140" align="right">
                  <template #default="{ row: p }">
                    <span class="mono" :class="dirClass(p.unrealized_pl)">
                      {{ fmtSigned(p.unrealized_pl) }}
                    </span>
                  </template>
                </el-table-column>
                <el-table-column label="收益率" width="120" align="right">
                  <template #default="{ row: p }">
                    <span class="mono" :class="dirClass(p.pl_pct)">
                      {{ fmtPct(p.pl_pct) }}
                    </span>
                  </template>
                </el-table-column>
                <el-table-column label="操作" width="100" align="right">
                  <template #default="{ row: p }">
                    <el-button size="small" type="danger" link @click="removePosition(row.id, p.id)">
                      删除
                    </el-button>
                  </template>
                </el-table-column>
              </el-table>
              <div v-if="!posStore.getPositions(row.id).length" class="empty-pos">
                暂无持仓。用上方表单加一笔。
              </div>

              <!-- 交易记录（G7.6）：buy / sell 流水 + realized P&L -->
              <div class="tx-section">
                <div class="tx-head">
                  <span class="tx-title">交易记录</span>
                  <div class="tx-toggle">
                    <el-radio-group v-model="txForms[row.id].action" size="small">
                      <el-radio-button value="buy">买入</el-radio-button>
                      <el-radio-button value="sell">卖出</el-radio-button>
                    </el-radio-group>
                  </div>
                  <el-input
                    v-model="txForms[row.id].ts_code"
                    placeholder="ts_code"
                    size="small"
                    style="width: 160px"
                  />
                  <el-input
                    v-model="txForms[row.id].shares"
                    placeholder="股数 (整数)"
                    size="small"
                    style="width: 120px"
                  />
                  <el-input
                    v-model="txForms[row.id].price"
                    placeholder="成交价"
                    size="small"
                    style="width: 120px"
                  />
                  <el-input
                    v-model="txForms[row.id].fee"
                    placeholder="手续费 (可选)"
                    size="small"
                    style="width: 130px"
                  />
                  <el-button
                    type="primary"
                    size="small"
                    :loading="transStore.loading"
                    @click="submitTransaction(row)"
                  >
                    记录
                  </el-button>
                  <span class="tx-hint">avg_cost / realized 自动计算</span>
                </div>

                <el-table
                  v-if="transStore.getTransactions(row.id).length"
                  :data="transStore.getTransactions(row.id)"
                  size="small"
                  class="tx-table"
                >
                  <el-table-column label="时间" min-width="150">
                    <template #default="{ row: t }">
                      <span class="mono">{{ t.trans_date?.replace('T', ' ').slice(0, 19) }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column label="动作" width="70">
                    <template #default="{ row: t }">
                      <el-tag
                        :type="t.action === 'buy' ? 'danger' : 'success'"
                        size="small"
                      >
                        {{ t.action === 'buy' ? '买' : '卖' }}
                      </el-tag>
                    </template>
                  </el-table-column>
                  <el-table-column prop="ts_code" label="代码" width="120" />
                  <el-table-column label="股数" width="80" align="right">
                    <template #default="{ row: t }">
                      <span class="mono">{{ t.shares }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column label="成交价" width="100" align="right">
                    <template #default="{ row: t }">
                      <span class="mono">{{ fmtCash(t.price) }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column label="手续费" width="100" align="right">
                    <template #default="{ row: t }">
                      <span class="mono">{{ t.fee === '0' || !t.fee ? '—' : fmtCash(t.fee) }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column label="已实现盈亏" min-width="140" align="right">
                    <template #default="{ row: t }">
                      <span
                        v-if="t.action === 'sell'"
                        class="mono"
                        :class="dirClass(t.realized_pl)"
                      >
                        {{ fmtSigned(t.realized_pl) }}
                      </span>
                      <span v-else class="muted">—</span>
                    </template>
                  </el-table-column>
                </el-table>
                <div
                  v-else
                  class="empty-pos"
                >
                  暂无交易记录。先用上方表单买第一笔。
                </div>
              </div>
            </div>
          </template>
        </el-table-column>

        <el-table-column prop="id" label="ID" width="80" />
        <el-table-column label="组合名" min-width="160">
          <template #default="{ row: r }">
            <template v-if="editingId === r.id">
              <el-input v-model="editForm.name" size="small" />
            </template>
            <template v-else>
              <span class="portfolio-name">{{ (r as Portfolio).name }}</span>
            </template>
          </template>
        </el-table-column>
        <el-table-column label="初始资金" min-width="160">
          <template #default="{ row: r }">
            <template v-if="editingId === r.id">
              <el-input v-model="editForm.initial_cash" size="small" />
            </template>
            <template v-else>
              <span class="mono">{{ fmtCash((r as Portfolio).initial_cash) }}</span>
            </template>
          </template>
        </el-table-column>
        <el-table-column label="创建时间" min-width="180">
          <template #default="{ row: r }">
            <span class="muted">{{ (r as Portfolio).created_at?.replace('T', ' ').slice(0, 19) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="200" align="right">
          <template #default="{ row: r }">
            <template v-if="editingId === r.id">
              <el-button size="small" type="primary" @click="submitEdit">保存</el-button>
              <el-button size="small" @click="cancelEdit">取消</el-button>
            </template>
            <template v-else>
              <el-button size="small" @click="startEdit(r as Portfolio)">编辑</el-button>
              <el-button size="small" type="danger" @click="removePortfolio(r as Portfolio)">删除</el-button>
            </template>
          </template>
        </el-table-column>
      </el-table>
    </section>

    <!-- 新建组合 dialog -->
    <el-dialog v-model="showCreate" title="新建组合" width="420px" :close-on-click-modal="false">
      <el-form label-position="top">
        <el-form-item label="组合名（1-64 字符）" required>
          <el-input v-model="createForm.name" placeholder="e.g. 模拟盘" maxlength="64" />
        </el-form-item>
        <el-form-item label="初始资金（元，最多 4 位小数）" required>
          <el-input v-model="createForm.initial_cash" placeholder="100000" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showCreate = false">取消</el-button>
        <el-button type="primary" :loading="pfStore.loading" @click="submitCreate">创建</el-button>
      </template>
    </el-dialog>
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
  justify-content: space-between;
  padding: var(--space-4) var(--space-5);
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
}
.page-title {
  font-size: var(--font-2xl);
  font-weight: 600;
  margin: 0 0 4px;
}
.muted {
  color: var(--text-secondary);
  font-size: var(--font-sm);
  margin: 0;
}
.mono {
  font-family: var(--font-mono);
  font-variant-numeric: tabular-nums;
}
.portfolio-name {
  font-weight: 500;
  color: var(--text-primary);
}

.err-banner {
  padding: var(--space-3) var(--space-4);
  background: rgba(246, 70, 93, 0.1);
  border: 1px solid rgba(246, 70, 93, 0.3);
  border-radius: var(--radius-sm);
  color: var(--up);
  font-size: var(--font-sm);
}

.panel {
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  padding: var(--space-4) var(--space-2);
}
.empty-panel {
  text-align: center;
  padding: var(--space-10) var(--space-5);
}
.empty-icon {
  font-size: 64px;
  margin-bottom: var(--space-4);
  opacity: 0.6;
}
.empty-title {
  font-size: var(--font-xl);
  font-weight: 600;
  color: var(--text-primary);
  margin-bottom: var(--space-3);
}
.empty-desc {
  font-size: var(--font-sm);
  color: var(--text-secondary);
  line-height: 1.8;
  max-width: 480px;
  margin: 0 auto;
}

.position-area {
  padding: var(--space-3) var(--space-5);
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.position-summary {
  display: grid;
  grid-template-columns: repeat(5, 1fr) auto;
  gap: var(--space-3);
  padding: var(--space-3);
  background: var(--bg-tertiary);
  border-radius: var(--radius-sm);
}
.sum-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.sum-action {
  justify-content: center;
}
.snapshot-chart {
  width: 100%;
  height: 220px;
  margin: var(--space-3) 0;
  border-radius: var(--radius-sm);
  background: var(--bg-secondary);
}
.sum-label {
  font-size: var(--font-xs);
  color: var(--text-secondary);
}
.sum-value {
  font-size: var(--font-md);
  font-weight: 600;
  color: var(--text-primary);
}
.sum-value.up {
  color: var(--up);
}
.sum-value.down {
  color: var(--down);
}

.position-add {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  flex-wrap: wrap;
}
.hint-text {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
}

.pos-table {
  background: var(--bg-primary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
}

.empty-pos {
  padding: var(--space-4);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
  background: var(--bg-tertiary);
  border-radius: var(--radius-sm);
}

.tx-section {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  margin-top: var(--space-2);
  padding-top: var(--space-3);
  border-top: 1px dashed var(--border-secondary);
}
.tx-head {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  flex-wrap: wrap;
}
.tx-title {
  font-weight: 600;
  font-size: var(--font-md);
  color: var(--text-primary);
  margin-right: var(--space-2);
}
.tx-toggle {
  margin-right: var(--space-2);
}
.tx-hint {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
}
.tx-table {
  background: var(--bg-primary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
}
</style>
