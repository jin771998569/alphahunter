<script setup lang="ts">
import { onMounted, ref } from 'vue'

import { fetchForecast, fetchForecastRank, type ForecastRankItem } from '@/api/forecast'

const tsCode = ref('600519.SH')
const loading = ref(false)
const error = ref<string | null>(null)
const result = ref<Awaited<ReturnType<typeof fetchForecast>> | null>(null)
const rankItems = ref<ForecastRankItem[]>([])

async function load() {
  loading.value = true
  error.value = null
  try {
    result.value = await fetchForecast(tsCode.value, { horizon: 1 })
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

async function loadRank() {
  loading.value = true
  error.value = null
  try {
    const r = await fetchForecastRank({ horizon: 1, limit: 20 })
    rankItems.value = r.items
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

onMounted(loadRank)
</script>

<template>
  <div>
    <h2>AI 预测</h2>
    <p class="lead">
      基线模型：Random Forest（rf_v1）。预测 1/5/20 日后涨跌概率 + 置信度。
      Phase 6 后段补 XGBoost + LSTM/Transformer。
    </p>

    <el-alert
      v-if="error"
      type="error"
      :title="error"
      show-icon
      :closable="false"
      class="section"
    />

    <el-card class="section">
      <template #header>
        <div class="bar">
          <span>单股预测</span>
          <el-input v-model="tsCode" placeholder="ts_code e.g. 600519.SH" style="width: 240px" @keyup.enter="load" />
          <el-button type="primary" :loading="loading" @click="load">预测</el-button>
        </div>
      </template>

      <div v-if="result">
        <el-row :gutter="16">
          <el-col :span="6">
            <div class="stat-card">
              <div class="stat-title">方向</div>
              <div
                class="direction-text"
                :style="{ color: result.prediction.direction === 1 ? '#f56c6c' : '#67c23a' }"
              >
                {{ result.prediction.direction === 1 ? '看涨 ▲' : '看跌 ▼' }}
              </div>
            </div>
          </el-col>
          <el-col :span="6">
            <el-statistic title="上涨概率" :value="result.prediction.prob_up * 100" :precision="1" suffix="%" />
          </el-col>
          <el-col :span="6">
            <el-statistic title="下跌概率" :value="result.prediction.prob_down * 100" :precision="1" suffix="%" />
          </el-col>
          <el-col :span="6">
            <el-statistic title="置信度" :value="result.prediction.confidence * 100" :precision="1" suffix="%" />
          </el-col>
        </el-row>

        <h4 class="mt">特征 (前 12 个)</h4>
        <el-table :data="Object.entries(result.features).slice(0, 12)" size="small" :show-header="false">
          <el-table-column label="特征" width="200">
            <template #default="{ row }">
              <code>{{ row[0] }}</code>
            </template>
          </el-table-column>
          <el-table-column>
            <template #default="{ row }">
              {{ row[1].toFixed(4) }}
            </template>
          </el-table-column>
        </el-table>
      </div>
      <el-empty v-else description="未运行预测，输入 ts_code 试试" />
    </el-card>

    <el-card class="section">
      <template #header>
        <div class="bar">
          <span>预测排行（Top 20 · 按置信度）</span>
          <el-button size="small" :loading="loading" @click="loadRank">刷新</el-button>
        </div>
      </template>

      <el-table v-if="rankItems.length > 0" :data="rankItems" stripe size="small">
        <el-table-column prop="ts_code" label="代码" width="120" />
        <el-table-column prop="name" label="名称" />
        <el-table-column label="方向" width="80">
          <template #default="{ row }">
            <el-tag :type="row.direction === 1 ? 'danger' : 'success'">
              {{ row.direction === 1 ? '看涨' : '看跌' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="上涨%" width="100">
          <template #default="{ row }">
            {{ (row.prob_up * 100).toFixed(1) }}%
          </template>
        </el-table-column>
        <el-table-column label="置信%" width="100">
          <template #default="{ row }">
            {{ (row.confidence * 100).toFixed(1) }}%
          </template>
        </el-table-column>
      </el-table>
      <el-empty v-else description="无数据：先跑模型训练 (Phase 6 后段)" />
    </el-card>
  </div>
</template>

<style scoped>
.lead {
  color: var(--el-text-color-secondary);
}
.section {
  margin-top: 16px;
}
.bar {
  display: flex;
  gap: 12px;
  align-items: center;
}
.mt {
  margin-top: 24px;
}
.stat-card {
  padding: 4px 0;
}
.stat-title {
  color: var(--el-text-color-secondary);
  font-size: 13px;
  margin-bottom: 8px;
}
.direction-text {
  font-size: 24px;
  font-weight: 600;
}
code {
  background: var(--el-fill-color-light);
  padding: 2px 6px;
  border-radius: 4px;
  font-family: var(--el-font-family-monospace);
  font-size: 12px;
}
</style>
