<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import dayjs from 'dayjs'

import {
  fetchForecast,
  fetchForecastRank,
  directionLabel,
  type ForecastRankItem,
  type ForecastResp,
} from '@/api/forecast'
import PageHeader from '@/components/ui/PageHeader.vue'

const route = useRoute()

// G25.3: 裸 6 位代码（"688432"）自动补市场后缀；规则与后端
// NormalizeTsCodeInput 一致（首位 6/9→SH、0/3→SZ、4/8→BJ、92→BJ）。
function normalizeTsCodeInput(v: string): string {
  const s = v.trim().toUpperCase().replace(/\s+/g, '')
  if (!/^\d{6}$/.test(s)) return s
  const prefix2 = s.slice(0, 2)
  if (prefix2 === '92') return `${s}.BJ`
  const c = s[0]
  if (c === '0' || c === '3') return `${s}.SZ`
  if (c === '4' || c === '8') return `${s}.BJ`
  return `${s}.SH`
}

const tsCode = ref(normalizeTsCodeInput(typeof route.params.code === 'string' ? route.params.code : '600519.SH'))

const loading = ref(false)
const error = ref<string | null>(null)
const result = ref<ForecastResp | null>(null)

const rankLoading = ref(false)
const rankError = ref<string | null>(null)
const rankItems = ref<ForecastRankItem[]>([])
const rankMeta = ref<{ model_name: string; version: string; horizon: number; runtime?: string } | null>(null)

// G24.4: 默认构建没有 ONNX 模型，static 兜底对任何输入都输出 50/50，
// 排行看起来像真实结论会误导——runtime=static 时明确提示。
const rankIsStatic = computed(() => rankMeta.value?.runtime === 'static')

// 单股预测 - 紧凑仪表盘
const dirLabel = computed(() =>
  result.value ? directionLabel(result.value.prediction.direction) : '—',
)
const dirClass = computed(() => {
  if (!result.value) return 'flat'
  const d = result.value.prediction.direction
  if (d === 1) return 'up'
  if (d === -1) return 'down'
  return 'flat'
})

async function load() {
  loading.value = true
  error.value = null
  // G25.3: 输入框里敲裸 6 位代码也能预测，归一后回写输入框让用户
  // 看到实际预测的 ts_code。
  tsCode.value = normalizeTsCodeInput(tsCode.value)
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
    rankMeta.value = { model_name: r.model_name, version: r.version, horizon: r.horizon, runtime: r.runtime }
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

// 排行按 direction + confidence 排序（涨的排前）
const sortedRank = computed(() => {
  return [...rankItems.value].sort((a, b) => {
    if (a.direction !== b.direction) return b.direction - a.direction
    return (b.confidence ?? 0) - (a.confidence ?? 0)
  })
})

// 置信度分布统计
const confDist = computed(() => {
  const buckets = { '高 (≥70%)': 0, '中 (40-70%)': 0, '低 (<40%)': 0 }
  for (const r of rankItems.value) {
    const c = r.confidence ?? 0
    if (c >= 0.7) buckets['高 (≥70%)']++
    else if (c >= 0.4) buckets['中 (40-70%)']++
    else buckets['低 (<40%)']++
  }
  return buckets
})

onMounted(() => {
  loadRank()
  if (tsCode.value) load()
})
</script>

<template>
  <div class="page page-shell">
    <PageHeader
      eyebrow="RESEARCH DESK"
      title="AI 预测"
      summary="单股预测、Top 20 排行与置信度分布"
    >
      <template #actions>
        <span
          v-if="rankMeta"
          class="model-meta mono"
        >{{ rankMeta.model_name }}@{{ rankMeta.version }} · horizon={{ rankMeta.horizon }}d</span>
        <span
          v-if="rankIsStatic"
          class="static-badge"
          title="默认构建无 ONNX 模型文件，static 兜底对任何输入都输出 50/50，不构成方向判断"
        >静态兜底模型 · 非真实推理</span>
      </template>
    </PageHeader>

    <div
      v-if="error"
      class="alert-error"
    >
      单股预测失败：{{ error }}
    </div>

    <!-- 单股预测 panel -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          单股预测
        </h2>
        <div class="single-form">
          <el-input
            v-model="tsCode"
            placeholder="688432 或 600519.SH"
            size="small"
            class="ts-input"
            @keyup.enter="load"
          />
          <el-button
            size="small"
            type="primary"
            :loading="loading"
            @click="load"
          >
            预测
          </el-button>
        </div>
      </div>

      <div
        v-if="result"
        class="single-body"
      >
        <!-- 仪表盘 hero：方向大图标 + 三概率 -->
        <div class="gauge-grid">
          <div
            class="gauge-main"
            :class="dirClass"
          >
            <div class="gauge-direction">
              {{ dirLabel }}
            </div>
            <div class="gauge-conf mono">
              {{ pct(result.prediction.confidence) }}
              <span class="gauge-conf-label">置信度</span>
            </div>
          </div>

          <div class="gauge-prob">
            <div class="prob-row up">
              <div class="prob-label">
                上涨
              </div>
              <div class="prob-bar-track">
                <div
                  class="prob-bar-fill up"
                  :style="{ width: `${(result.prediction.prob_up * 100).toFixed(1)}%` }"
                />
              </div>
              <div class="prob-value mono up">
                {{ pct(result.prediction.prob_up) }}
              </div>
            </div>
            <div class="prob-row down">
              <div class="prob-label">
                下跌
              </div>
              <div class="prob-bar-track">
                <div
                  class="prob-bar-fill down"
                  :style="{ width: `${(result.prediction.prob_down * 100).toFixed(1)}%` }"
                />
              </div>
              <div class="prob-value mono down">
                {{ pct(result.prediction.prob_down) }}
              </div>
            </div>
          </div>
        </div>

        <!-- 元数据小条 -->
        <div class="meta-strip">
          <div class="meta-cell">
            <span>horizon</span><strong>{{ result.horizon }} d</strong>
          </div>
          <div class="meta-cell">
            <span>model</span><strong class="mono">{{ result.model_name }}@{{ result.version }}</strong>
          </div>
          <div class="meta-cell">
            <span>runtime</span><strong class="mono">{{ result.runtime }}</strong>
          </div>
          <div class="meta-cell">
            <span>predicted_at</span><strong class="mono">{{ fmtTime(result.predicted_at) }}</strong>
          </div>
          <div class="meta-cell">
            <span>features</span><strong class="mono">{{ result.feature_count }}</strong>
          </div>
        </div>

        <!-- 特征表 -->
        <div class="feature-section">
          <div class="feature-head">
            输入特征
          </div>
          <div class="feature-grid">
            <div
              v-for="[k, v] in featuresSorted()"
              :key="k"
              class="feature-item"
            >
              <div class="feat-key mono">
                {{ k }}
              </div>
              <div class="feat-val mono">
                {{ v.toFixed(4) }}
              </div>
            </div>
          </div>
        </div>
      </div>

      <div
        v-else
        class="empty"
      >
        未运行预测 · 输入 ts_code 试试
      </div>
    </section>

    <!-- 预测排行 -->
    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          预测排行 · Top {{ sortedRank.length }}
        </h2>
        <div class="rank-stats">
          <span class="rank-stat up">高 {{ confDist['高 (≥70%)'] }}</span>
          <span class="rank-stat flat">中 {{ confDist['中 (40-70%)'] }}</span>
          <span class="rank-stat down">低 {{ confDist['低 (<40%)'] }}</span>
          <el-button
            size="small"
            :loading="rankLoading"
            @click="loadRank"
          >
            刷新
          </el-button>
        </div>
      </div>

      <div
        v-if="rankError"
        class="alert-error"
      >
        排行加载失败：{{ rankError }}
      </div>

      <div
        v-else-if="sortedRank.length > 0"
        class="rank-table"
      >
        <div class="rank-head">
          <div class="rank-col col-code">
            代码
          </div>
          <div class="rank-col col-name">
            名称
          </div>
          <div class="rank-col col-dir">
            方向
          </div>
          <div class="rank-col col-prob">
            置信度
          </div>
          <div class="rank-col col-num">
            上涨
          </div>
          <div class="rank-col col-num">
            下跌
          </div>
        </div>
        <router-link
          v-for="(row, i) in sortedRank"
          :key="row.ts_code"
          :to="`/forecast/${row.ts_code}`"
          class="rank-row row-hover"
        >
          <div class="rank-col col-code">
            <span class="rank-num">{{ i + 1 }}</span>
            <span class="rank-code mono">{{ row.ts_code }}</span>
          </div>
          <div class="rank-col col-name">
            {{ row.name }}
          </div>
          <div class="rank-col col-dir">
            <span
              class="dir-badge"
              :class="row.direction === 1 ? 'up' : row.direction === -1 ? 'down' : 'flat'"
            >
              {{ directionLabel(row.direction) }}
            </span>
          </div>
          <div class="rank-col col-prob">
            <div class="conf-bar-track">
              <div
                class="conf-bar-fill"
                :class="row.direction === 1 ? 'up' : 'down'"
                :style="{ width: `${((row.confidence ?? 0) * 100).toFixed(0)}%` }"
              />
            </div>
            <span class="conf-num mono">{{ pct(row.confidence) }}</span>
          </div>
          <div class="rank-col col-num mono up">
            {{ pct(row.prob_up) }}
          </div>
          <div class="rank-col col-num mono down">
            {{ pct(row.prob_down) }}
          </div>
        </router-link>
      </div>

      <div
        v-else
        class="empty"
      >
        暂无排行：默认 config.yaml 已关掉 forecast_batch 任务，开启后会有 hourly/daily 调度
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
  padding: var(--space-4) var(--space-5);
}
.page-title {
  font-size: var(--font-2xl);
  font-weight: 600;
  margin: 0 0 4px;
}
.meta-sep {
  color: var(--text-tertiary);
  margin: 0 6px;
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
  gap: var(--space-4);
}
.panel-title {
  font-size: var(--font-md);
  font-weight: 600;
  margin: 0;
}
.single-form {
  display: flex;
  gap: var(--space-2);
}
.ts-input {
  width: 240px;
}

.alert-error {
  background: var(--up-soft);
  color: var(--up);
  border: 1px solid var(--up);
  border-radius: var(--radius-md);
  padding: var(--space-3) var(--space-4);
  font-size: var(--font-sm);
}

.single-body {
  padding: var(--space-5);
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.gauge-grid {
  display: grid;
  grid-template-columns: 1.2fr 1fr;
  gap: var(--space-5);
  align-items: stretch;
}
.gauge-main {
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: center;
  padding: var(--space-5);
  border-radius: var(--radius-lg);
  border: 1px solid var(--border-primary);
  background: var(--bg-tertiary);
  text-align: center;
  position: relative;
  overflow: hidden;
}
.gauge-main.up {
  border-color: var(--up);
  background: linear-gradient(180deg, var(--up-soft) 0%, var(--bg-tertiary) 60%);
}
.gauge-main.down {
  border-color: var(--down);
  background: linear-gradient(180deg, var(--down-soft) 0%, var(--bg-tertiary) 60%);
}
.gauge-direction {
  font-size: 56px;
  font-weight: 700;
  line-height: 1;
  margin-bottom: var(--space-3);
}
.gauge-main.up .gauge-direction {
  color: var(--up);
  text-shadow: 0 0 24px rgba(246, 70, 93, 0.4);
}
.gauge-main.down .gauge-direction {
  color: var(--down);
  text-shadow: 0 0 24px rgba(44, 189, 124, 0.4);
}
.gauge-conf {
  font-size: var(--font-2xl);
  font-weight: 600;
  display: flex;
  align-items: baseline;
  gap: var(--space-2);
}
.gauge-conf-label {
  font-size: var(--font-sm);
  color: var(--text-secondary);
  font-weight: 400;
}

.gauge-prob {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  justify-content: center;
}
.prob-row {
  display: grid;
  grid-template-columns: 60px 1fr 70px;
  align-items: center;
  gap: var(--space-3);
}
.prob-label {
  font-size: var(--font-sm);
  color: var(--text-secondary);
}
.prob-bar-track {
  height: 12px;
  background: var(--bg-tertiary);
  border-radius: 6px;
  overflow: hidden;
}
.prob-bar-fill {
  height: 100%;
  border-radius: 6px;
  transition: width var(--transition-base);
}
.prob-bar-fill.up {
  background: var(--up);
}
.prob-bar-fill.down {
  background: var(--down);
}
.prob-value {
  font-size: var(--font-md);
  font-weight: 600;
  text-align: right;
}

.meta-strip {
  display: grid;
  grid-template-columns: repeat(5, 1fr);
  gap: 1px;
  background: var(--border-secondary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
  overflow: hidden;
}
.meta-cell {
  background: var(--bg-tertiary);
  padding: var(--space-3) var(--space-4);
  font-size: var(--font-sm);
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.meta-cell span {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.meta-cell strong {
  color: var(--text-primary);
  font-weight: 500;
}

.feature-section {
  background: var(--bg-tertiary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-md);
  padding: var(--space-4);
}
.feature-head {
  font-size: var(--font-sm);
  color: var(--text-secondary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
  margin-bottom: var(--space-3);
}
.feature-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
  gap: var(--space-2);
}
.feature-item {
  display: flex;
  justify-content: space-between;
  padding: var(--space-2) var(--space-3);
  background: var(--bg-secondary);
  border-radius: var(--radius-sm);
  font-size: var(--font-sm);
}
.feat-key {
  color: var(--text-secondary);
}
.feat-val {
  color: var(--text-primary);
  font-weight: 500;
}

.empty {
  padding: var(--space-8);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
}

.rank-stats {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}
.rank-stat {
  font-size: var(--font-xs);
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-weight: 500;
}
.rank-stat.up {
  background: var(--up-soft);
  color: var(--up);
}
.rank-stat.down {
  background: var(--down-soft);
  color: var(--down);
}
.rank-stat.flat {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
}

.rank-table {
  display: flex;
  flex-direction: column;
}
.rank-head,
.rank-row {
  display: grid;
  grid-template-columns: 1.5fr 1.2fr 80px 1.5fr 70px 70px;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-5);
  border-bottom: 1px solid var(--border-secondary);
}
.rank-head {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  font-size: var(--font-xs);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.rank-row {
  text-decoration: none;
  color: inherit;
}
.rank-row:last-child {
  border-bottom: none;
}
.rank-col {
  font-size: var(--font-sm);
}
.col-num {
  text-align: right;
}
.col-prob {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}
.conf-bar-track {
  flex: 1;
  height: 6px;
  background: var(--bg-tertiary);
  border-radius: 3px;
  overflow: hidden;
}
.conf-bar-fill {
  height: 100%;
  border-radius: 3px;
}
.conf-bar-fill.up {
  background: var(--up);
}
.conf-bar-fill.down {
  background: var(--down);
}
.conf-num {
  font-size: var(--font-xs);
  font-weight: 500;
  min-width: 40px;
  text-align: right;
}
.rank-num {
  display: inline-block;
  width: 24px;
  color: var(--text-tertiary);
  font-size: var(--font-xs);
  text-align: right;
}
.rank-code {
  color: var(--text-primary);
  font-weight: 500;
}
/* G24.4: rank-num 宽 24px 且右对齐，序号右缘直接贴上代码起点，
 * 视觉上粘成 "1000856.SZ"。给代码留出固定间隙。 */
.col-code {
  display: flex;
  align-items: baseline;
  gap: 8px;
}
.col-code .rank-num {
  flex-shrink: 0;
  width: auto;
  min-width: 24px;
}
/* G24.4: static 兜底模型提示徽标 */
.static-badge {
  padding: 2px 10px;
  border-radius: var(--radius-sm);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-primary);
  color: var(--text-secondary);
  font-size: var(--font-xs);
  cursor: help;
}
.dir-badge {
  display: inline-block;
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  font-weight: 500;
}
.dir-badge.up {
  background: var(--up-soft);
  color: var(--up);
}
.dir-badge.down {
  background: var(--down-soft);
  color: var(--down);
}
.dir-badge.flat {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
}
</style>
