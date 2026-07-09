<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import dayjs from 'dayjs'
import {
  fetchForecast,
  fetchForecastRank,
  directionLabel,
  directionTagType,
  type ForecastRankItem,
  type ForecastResp,
} from '@/api/forecast'

const route = useRoute()

// /forecast/:code?  → use the route param when present so the page
// also serves as the per-stock forecast card (the rank view is still
// the default at /forecast).
const tsCode = ref(typeof route.params.code === 'string' ? route.params.code : '600519.SH')

const loading = ref(false)
const error = ref<string | null>(null)
const result = ref<ForecastResp | null>(null)

const rankLoading = ref(false)
const rankError = ref<string | null>(null)
const rankItems = ref<ForecastRankItem[]>([])
const rankMeta = ref<{ model_name: string; version: string; horizon: number } | null>(null)

async function load() {
  loading.value = true
  error.value = null
  try {
    result.value = await fetchForecast(tsCode.value, { horizon: 1 })
  } catch (e) {
    error.value = (e as Error).message
    result.value = null
  } finally {
    loading.value = false
  }
}

async function loadRank() {
  rankLoading.value = true
  rankError.value = null
  try {
    const r = await fetchForecastRank({ horizon: 1, limit: 20 })
    rankItems.value = r.items
    rankMeta.value = { model_name: r.model_name, version: r.version, horizon: r.horizon }
  } catch (e) {
    rankError.value = (e as Error).message
    rankItems.value = []
  } finally {
    rankLoading.value = false
  }
}

function featuresSorted() {
  if (!result.value) return [] as [string, number][]
  return Object.entries(result.value.features).slice(0, 12)
}

function pct(v: number): string {
  return `${(v * 100).toFixed(1)}%`
}

function fmtTime(iso: string): string {
  return dayjs(iso).format('YYYY-MM-DD HH:mm:ss')
}

onMounted(() => {
  loadRank()
  if (tsCode.value) {
    load()
  }
})
</script>

<template>
  <div>
    <h2>AI 预测</h2>
    <p class="lead">
      当前模型: <code>{{ rankMeta?.model_name ?? result?.model_name ?? 'onnx_forecast' }}</code>
      · runtime: <code>{{ result?.runtime ?? '-' }}</code>
      。G13.3 接通 ONNX runtime 边界,G13.4 跑批量 cron 写库,<code>/forecast/rank</code> 现在能看到真实预测。
    </p>

    <el-alert
      v-if="error"
      type="error"
      :title="`单股预测失败: ${error}`"
      show-icon
      :closable="false"
      class="section"
    />

    <el-card class="section">
      <template #header>
        <div class="bar">
          <span>单股预测</span>
          <el-input
            v-model="tsCode"
            placeholder="ts_code e.g. 600519.SH"
            style="width: 240px"
            @keyup.enter="load"
          />
          <el-button type="primary" :loading="loading" @click="load">预测</el-button>
        </div>
      </template>

      <div v-if="result">
        <el-row :gutter="16">
          <el-col :span="6">
            <div class="stat-card">
              <div class="stat-title">方向</div>
              <div class="direction-text">{{ directionLabel(result.prediction.direction) }}</div>
            </div>
          </el-col>
          <el-col :span="6">
            <el-statistic
              title="上涨概率"
              :value="result.prediction.prob_up * 100"
              :precision="1"
              suffix="%"
            />
          </el-col>
          <el-col :span="6">
            <el-statistic
              title="下跌概率"
              :value="result.prediction.prob_down * 100"
              :precision="1"
              suffix="%"
            />
          </el-col>
          <el-col :span="6">
            <el-statistic
              title="置信度"
              :value="result.prediction.confidence * 100"
              :precision="1"
              suffix="%"
            />
          </el-col>
        </el-row>

        <el-row :gutter="16" class="meta-row">
          <el-col :span="6">
            <div class="meta"><span class="meta-key">horizon</span>{{ result.horizon }} d</div>
          </el-col>
          <el-col :span="6">
            <div class="meta"><span class="meta-key">model</span>{{ result.model_name }}@{{ result.version }}</div>
          </el-col>
          <el-col :span="6">
            <div class="meta"><span class="meta-key">runtime</span>{{ result.runtime }}</div>
          </el-col>
          <el-col :span="6">
            <div class="meta"><span class="meta-key">predicted_at</span>{{ fmtTime(result.predicted_at) }}</div>
          </el-col>
        </el-row>

        <h4 class="mt">输入特征 (前 {{ Math.min(12, result.feature_count) }} 个)</h4>
        <el-table :data="featuresSorted()" size="small" :show-header="false">
          <el-table-column label="特征" width="200">
            <template #default="{ row }">
              <code>{{ row[0] }}</code>
            </template>
          </el-table-column>
          <el-table-column>
            <template #default="{ row }">
              {{ (row[1] as number).toFixed(4) }}
            </template>
          </el-table-column>
        </el-table>
      </div>
      <el-empty v-else description="未运行预测，输入 ts_code 试试" />
    </el-card>

    <el-card class="section">
      <template #header>
        <div class="bar">
          <span>预测排行（Top 20 · 按当日预测快照 + 置信度）</span>
          <el-button size="small" :loading="rankLoading" @click="loadRank">刷新</el-button>
        </div>
      </template>

      <el-alert
        v-if="rankError"
        type="error"
        :title="`排行加载失败: ${rankError}`"
        show-icon
        :closable="false"
        class="section"
      />

      <el-table
        v-else-if="rankItems.length > 0"
        :data="rankItems"
        stripe
        size="small"
      >
        <el-table-column prop="ts_code" label="代码" width="120">
          <template #default="{ row }">
            <router-link :to="`/forecast/${row.ts_code}`" class="code-link">{{ row.ts_code }}</router-link>
          </template>
        </el-table-column>
        <el-table-column prop="name" label="名称" />
        <el-table-column label="方向" width="90">
          <template #default="{ row }">
            <el-tag :type="directionTagType(row.direction)">
              {{ directionLabel(row.direction) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="上涨%" width="100">
          <template #default="{ row }">
            {{ pct(row.prob_up) }}
          </template>
        </el-table-column>
        <el-table-column label="下跌%" width="100">
          <template #default="{ row }">
            {{ pct(row.prob_down) }}
          </template>
        </el-table-column>
        <el-table-column label="置信%" width="100">
          <template #default="{ row }">
            {{ pct(row.confidence) }}
          </template>
        </el-table-column>
      </el-table>

      <el-empty
        v-else
        :description="
          rankLoading
            ? '加载中…'
            : '暂无排行: 默认 config.yaml 已关掉 forecast_batch 任务，开启后会有 hourly/daily 调度；或者先把跑模型训练 (G13.5+ 路径)'
        "
      />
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
.meta-row {
  margin-top: 16px;
}
.meta {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.meta-key {
  display: inline-block;
  min-width: 76px;
  color: var(--el-text-color-tertiary);
  margin-right: 6px;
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
.code-link {
  color: var(--el-color-primary);
  text-decoration: none;
}
.code-link:hover {
  text-decoration: underline;
}
code {
  background: var(--el-fill-color-light);
  padding: 2px 6px;
  border-radius: 4px;
  font-family: var(--el-font-family-monospace);
  font-size: 12px;
}
</style>
