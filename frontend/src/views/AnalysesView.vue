<script setup lang="ts">
import { onMounted, ref, computed } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'

import {
  listAnalyses,
  createAnalysis,
  type AnalysisReport,
} from '@/api/analyses'
import PageHeader from '@/components/ui/PageHeader.vue'

const router = useRouter()

const loading = ref(false)
const items = ref<AnalysisReport[]>([])
const total = ref(0)
const filterTsCode = ref('')
const filterStatus = ref('')

// New-analysis dialog
const dialogVisible = ref(false)
const dialogTsCode = ref('')
const dialogLoading = ref(false)

const load = async () => {
  loading.value = true
  try {
    const resp = await listAnalyses({
      ts_code: filterTsCode.value || undefined,
      status: filterStatus.value || undefined,
      limit: 50,
    })
    items.value = resp.items
    total.value = resp.total
  } catch (e) {
    console.error(e)
  } finally {
    loading.value = false
  }
}

onMounted(load)

const openDetail = (row: AnalysisReport) => {
  if (!row?.id) return
  router.push({ name: 'analysis-detail', params: { id: String(row.id) } })
}

const actionMeta = (a?: string) => {
  switch (a) {
    case 'buy':
      return { label: '买入', cls: 'up' }
    case 'sell':
      return { label: '卖出', cls: 'down' }
    case 'hold':
      return { label: '持有', cls: 'flat' }
    case 'watch':
      return { label: '关注', cls: 'flat' }
    case 'skip':
      return { label: '跳过', cls: 'flat' }
    default:
      return { label: a || '—', cls: 'flat' }
  }
}

const trendClass = (t?: string): string => {
  if (t === 'up' || t === 'bullish') return 'up'
  if (t === 'down' || t === 'bearish') return 'down'
  return 'flat'
}

const statusMeta = (s: string) => {
  switch (s) {
    case 'success':
      return { label: '成功', cls: 'up' }
    case 'failed':
      return { label: '失败', cls: 'down' }
    case 'running':
      return { label: '运行中', cls: 'flat' }
    case 'pending':
      return { label: '排队', cls: 'flat' }
    default:
      return { label: s, cls: 'flat' }
  }
}

const scoreClass = (score: number): string => {
  if (score >= 70) return 'up'
  if (score <= 30) return 'down'
  return 'flat'
}

const newAnalysis = async () => {
  if (!dialogTsCode.value.trim()) {
    ElMessage.warning('请输入 ts_code')
    return
  }
  dialogLoading.value = true
  try {
    const r = await createAnalysis({ ts_code: dialogTsCode.value.trim() })
    ElMessage.success('分析任务已创建，id=' + r.id)
    dialogVisible.value = false
    dialogTsCode.value = ''
    await load()
  } catch (e) {
    console.error(e)
  } finally {
    dialogLoading.value = false
  }
}

// 统计：按状态分组
const stats = computed(() => {
  const success = items.value.filter((r) => r.status === 'success').length
  const failed = items.value.filter((r) => r.status === 'failed').length
  const inFlight = items.value.filter((r) => r.status === 'running' || r.status === 'pending').length
  return { success, failed, inFlight, total: items.value.length }
})

const fmtTime = (ts?: string) => {
  if (!ts) return '—'
  return new Date(ts).toLocaleString('zh-CN', { hour12: false, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
}
const fmtScore = (s: number) => (s ?? 0).toFixed(0)
</script>

<template>
  <div class="page page-shell">
    <PageHeader
      eyebrow="AI RESEARCH"
      title="决策报告"
      summary="AI 分析历史 · 评分 · 操作建议 · 状态"
    >
      <template #actions>
        <div class="hero-stats">
        <div class="stat">
          <div class="stat-value mono">
            {{ stats.success }}
          </div>
          <div class="stat-label">
            成功
          </div>
        </div>
        <div class="stat">
          <div class="stat-value mono">
            {{ stats.inFlight }}
          </div>
          <div class="stat-label">
            运行中
          </div>
        </div>
        <div class="stat">
          <div class="stat-value mono down">
            {{ stats.failed }}
          </div>
          <div class="stat-label">
            失败
          </div>
        </div>
        </div>
        <el-button
          type="primary"
          @click="dialogVisible = true"
        >
          新建分析
        </el-button>
      </template>
    </PageHeader>

    <!-- 过滤条 -->
    <div class="filter-bar">
      <el-input
        v-model="filterTsCode"
        placeholder="按代码过滤（600519.SH）"
        size="default"
        clearable
        @keyup.enter="load"
        @clear="load"
      />
      <el-select
        v-model="filterStatus"
        placeholder="状态"
        size="default"
        clearable
        @change="load"
        @clear="load"
      >
        <el-option
          label="全部"
          value=""
        />
        <el-option
          label="成功"
          value="success"
        />
        <el-option
          label="失败"
          value="failed"
        />
        <el-option
          label="运行中"
          value="running"
        />
        <el-option
          label="排队"
          value="pending"
        />
      </el-select>
      <el-button
        :loading="loading"
        @click="load"
      >
        查询
      </el-button>
      <span class="muted total-count">共 {{ total }} 条</span>
    </div>

    <!-- 报告列表 -->
    <section class="panel">
      <div
        v-if="loading"
        class="empty"
      >
        <div class="spinner" />
        加载中…
      </div>
      <div
        v-else-if="!items.length"
        class="empty"
      >
        暂无报告 · 点右上「新建分析」开始
      </div>
      <div
        v-else
        class="report-list"
      >
        <div
          v-for="row in items"
          :key="row.id"
          class="report-row row-hover"
          @click="openDetail(row)"
        >
          <div
            class="rep-score"
            :class="scoreClass(row.score)"
          >
            <div class="score-num mono">
              {{ fmtScore(row.score) }}
            </div>
            <div class="score-label">
              综合分
            </div>
          </div>
          <div class="rep-main">
            <div class="rep-code-row">
              <span class="rep-code mono">{{ row.ts_code }}</span>
              <span
                class="action-badge"
                :class="actionMeta(row.action).cls"
              >
                {{ actionMeta(row.action).label }}
              </span>
              <span
                class="trend-icon"
                :class="trendClass(row.trend)"
              >
                {{ row.trend === 'up' || row.trend === 'bullish' ? '▲' : row.trend === 'down' || row.trend === 'bearish' ? '▼' : '◆' }}
              </span>
            </div>
            <div class="rep-meta muted">
              <span v-if="row.provider">模型 {{ row.provider }}</span>
              <span v-if="row.model"> · {{ row.model }}</span>
              <span v-if="row.latency_ms"> · {{ row.latency_ms }}ms</span>
              <span v-if="row.output_tokens"> · {{ row.output_tokens }} tokens</span>
            </div>
          </div>
          <div class="rep-status">
            <span
              class="status-pill"
              :class="statusMeta(row.status).cls"
            >
              <span
                v-if="row.status === 'running' || row.status === 'pending'"
                class="pulse"
              />
              {{ statusMeta(row.status).label }}
            </span>
            <div class="rep-time dim">
              {{ fmtTime(row.created_at) }}
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- 新建分析 dialog -->
    <el-dialog
      v-model="dialogVisible"
      title="新建分析"
      width="420px"
    >
      <el-form @submit.prevent="newAnalysis">
        <el-form-item label="ts_code">
          <el-input
            v-model="dialogTsCode"
            placeholder="如 600519.SH"
          />
        </el-form-item>
        <p class="muted">
          分析会调用 LLM（mock / openai_compatible 看 config 配的 provider）
        </p>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="dialogLoading"
          @click="newAnalysis"
        >
          开始
        </el-button>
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
.hero-stats {
  display: flex;
  gap: var(--space-5);
  align-items: center;
}
.stat {
  text-align: center;
}
.stat-value {
  font-size: var(--font-2xl);
  font-weight: 700;
  color: var(--text-primary);
  line-height: 1.1;
}
.stat-value.down {
  color: var(--down);
}
.stat-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
  margin-top: 2px;
}

.filter-bar {
  display: flex;
  gap: var(--space-3);
  align-items: center;
}
.filter-bar :deep(.el-input) {
  width: 240px;
}
.filter-bar :deep(.el-select) {
  width: 140px;
}
.total-count {
  margin-left: auto;
}

.panel {
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  overflow: hidden;
}
.empty {
  padding: var(--space-8);
  text-align: center;
  color: var(--text-tertiary);
  font-size: var(--font-sm);
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--space-3);
}
.spinner {
  width: 16px;
  height: 16px;
  border: 2px solid var(--border-primary);
  border-top-color: var(--brand);
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}
@keyframes spin {
  to { transform: rotate(360deg); }
}

.report-list {
  display: flex;
  flex-direction: column;
}
.report-row {
  display: grid;
  grid-template-columns: 80px 1fr 200px;
  align-items: center;
  gap: var(--space-4);
  padding: var(--space-3) var(--space-5);
  border-bottom: 1px solid var(--border-secondary);
  cursor: pointer;
}
.report-row:last-child {
  border-bottom: none;
}
.rep-score {
  text-align: center;
  padding: var(--space-2);
  border-radius: var(--radius-md);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-secondary);
}
.rep-score.up {
  border-color: var(--up);
  color: var(--up);
}
.rep-score.down {
  border-color: var(--down);
  color: var(--down);
}
.score-num {
  font-size: var(--font-2xl);
  font-weight: 700;
  line-height: 1;
}
.score-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  margin-top: 2px;
}
.rep-score.up .score-label,
.rep-score.down .score-label {
  color: inherit;
  opacity: 0.7;
}

.rep-code-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-bottom: 4px;
}
.rep-code {
  font-size: var(--font-md);
  font-weight: 500;
  color: var(--text-primary);
}
.trend-icon {
  font-size: var(--font-md);
}
.trend-icon.up {
  color: var(--up);
}
.trend-icon.down {
  color: var(--down);
}
.trend-icon.flat {
  color: var(--text-secondary);
}
.rep-meta {
  font-size: var(--font-xs);
}

.action-badge {
  display: inline-block;
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  font-weight: 500;
}
.action-badge.up {
  background: var(--up-soft);
  color: var(--up);
}
.action-badge.down {
  background: var(--down-soft);
  color: var(--down);
}
.action-badge.flat {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
}

.rep-status {
  text-align: right;
}
.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 10px;
  border-radius: 12px;
  font-size: var(--font-xs);
  font-weight: 500;
}
.status-pill.up {
  background: var(--up-soft);
  color: var(--up);
}
.status-pill.down {
  background: var(--down-soft);
  color: var(--down);
}
.status-pill.flat {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
}
.pulse {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  animation: pulse 1.4s ease-in-out infinite;
}
@keyframes pulse {
  0%, 100% { opacity: 0.3; }
  50% { opacity: 1; }
}
.rep-time {
  margin-top: 4px;
}
</style>
