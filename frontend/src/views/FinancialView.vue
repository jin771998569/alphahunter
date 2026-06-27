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

async function load() {
  loading.value = true
  error.value = null
  try {
    const [snap, hist] = await Promise.all([
      fetchFinancial(tsCode.value),
      fetchFinancialHistory(tsCode.value, 12),
    ])
    snapshot.value = snap
    history.value = hist.items
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

onMounted(load)

const indicatorRows = computed(() => {
  if (!snapshot.value) return []
  const ind = snapshot.value.indicator
  return [
    { label: 'ROE', value: ind.roe },
    { label: 'ROA', value: ind.roa },
    { label: '毛利率', value: ind.gross_margin },
    { label: '净利率', value: ind.net_margin },
    { label: '资产负债率', value: ind.debt_ratio },
    { label: '流动比率', value: ind.current_ratio },
    { label: 'PE (TTM)', value: ind.pe_ttm },
    { label: 'PB', value: ind.pb },
    { label: 'PS (TTM)', value: ind.ps_ttm },
    { label: '股息率', value: ind.dividend_yield },
  ]
})
</script>

<template>
  <div>
    <h2>基本面分析</h2>
    <p class="lead">财务三表 + 关键指标历史。数据源：financial_income / _balance / _cashflow / _indicator 表。</p>

    <div class="bar">
      <el-input v-model="tsCode" placeholder="ts_code e.g. 600519.SH" style="width: 240px" @keyup.enter="load" />
      <el-button type="primary" :loading="loading" @click="load">查询</el-button>
    </div>

    <el-alert v-if="error" type="error" :title="error" show-icon :closable="false" />

    <el-card v-if="snapshot && snapshot.report_date" class="section">
      <template #header>
        <span>报告期：{{ snapshot.report_date }}</span>
      </template>

      <el-row :gutter="16">
        <el-col :span="8">
          <h4>利润表</h4>
          <el-descriptions :column="1" size="small">
            <el-descriptions-item label="营业总收入">
              {{ snapshot.income.total_revenue ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="营业收入">
              {{ snapshot.income.revenue ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="营业利润">
              {{ snapshot.income.op_profit ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="净利润">
              {{ snapshot.income.net_profit ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="归母净利润">
              {{ snapshot.income.np_parent ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="EPS">
              {{ snapshot.income.eps ?? '—' }}
            </el-descriptions-item>
          </el-descriptions>
        </el-col>

        <el-col :span="8">
          <h4>资产负债表</h4>
          <el-descriptions :column="1" size="small">
            <el-descriptions-item label="总资产">
              {{ snapshot.balance.total_assets ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="总负债">
              {{ snapshot.balance.total_liab ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="净资产">
              {{ snapshot.balance.total_equity ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="归母权益">
              {{ snapshot.balance.equity_parent ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="资产负债率">
              {{ snapshot.balance.debt_ratio ?? '—' }}
            </el-descriptions-item>
          </el-descriptions>
        </el-col>

        <el-col :span="8">
          <h4>现金流量表</h4>
          <el-descriptions :column="1" size="small">
            <el-descriptions-item label="经营现金流">
              {{ snapshot.cashflow.cfo ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="投资现金流">
              {{ snapshot.cashflow.cfi ?? '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="筹资现金流">
              {{ snapshot.cashflow.cff ?? '—' }}
            </el-descriptions-item>
          </el-descriptions>

          <h4>关键指标</h4>
          <el-table :data="indicatorRows" size="small" :show-header="false">
            <el-table-column prop="label" width="120" />
            <el-table-column prop="value">
              <template #default="{ row }">
                {{ row.value ?? '—' }}
              </template>
            </el-table-column>
          </el-table>
        </el-col>
      </el-row>
    </el-card>

    <el-card v-if="history.length > 0" class="section">
      <template #header>利润表历史（最近 {{ history.length }} 期）</template>
      <el-table :data="history" size="small" stripe>
        <el-table-column prop="report_date" label="报告期" width="120" />
        <el-table-column label="营业总收入" width="130">
          <template #default="{ row }">{{ row.total_revenue ?? '—' }}</template>
        </el-table-column>
        <el-table-column label="净利润" width="130">
          <template #default="{ row }">{{ row.net_profit ?? '—' }}</template>
        </el-table-column>
        <el-table-column label="归母净利润" width="130">
          <template #default="{ row }">{{ row.np_parent ?? '—' }}</template>
        </el-table-column>
        <el-table-column label="归母同比%" width="120">
          <template #default="{ row }">
            <span v-if="row.np_parent_yoy != null" :style="{ color: (row.np_parent_yoy as number) >= 0 ? '#f56c6c' : '#67c23a' }">
              {{ (row.np_parent_yoy as number).toFixed(2) }}%
            </span>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column label="EPS" width="100">
          <template #default="{ row }">{{ row.eps ?? '—' }}</template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<style scoped>
.lead {
  color: var(--el-text-color-secondary);
}
.bar {
  display: flex;
  gap: 12px;
  align-items: center;
  margin: 16px 0;
}
.section {
  margin-top: 16px;
}
h4 {
  margin: 0 0 8px 0;
  font-size: 14px;
  color: var(--el-text-color-secondary);
}
</style>
