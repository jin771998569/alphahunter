<script setup lang="ts">
import { onMounted, ref, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  getAnalysis,
  parseDashboard,
  type AnalysisReport,
  type DecisionDashboard,
} from '@/api/analyses'

const route = useRoute()
const router = useRouter()

const loading = ref(false)
const report = ref<AnalysisReport | null>(null)
const dashboard = ref<DecisionDashboard | null>(null)
const showRaw = ref(false)

const load = async () => {
  const id = Number(route.params.id)
  if (!id) return
  loading.value = true
  try {
    const r = await getAnalysis(id)
    report.value = r
    dashboard.value = parseDashboard(r.dashboard)
  } catch (e) {
    console.error(e)
  } finally {
    loading.value = false
  }
}

onMounted(load)

const actionLabel = (a?: string) => {
  switch (a) {
    case 'buy': return '🟢 买入'
    case 'sell': return '🔴 卖出'
    case 'hold': return '🟡 持有'
    case 'watch': return '👀 关注'
    case 'skip': return '⚪ 跳过'
    default: return a || '-'
  }
}
const trendLabel = (t?: string) => {
  switch (t) {
    case 'bull': return '看多'
    case 'bear': return '看空'
    case 'sideways': return '震荡'
    default: return t || '-'
  }
}

const confidencePct = computed(() => {
  const c = parseFloat(report.value?.confidence ?? '0')
  if (!isFinite(c)) return 0
  return Math.round(c * 100)
})

const back = () => router.push({ name: 'analyses' })
</script>

<template>
  <div class="analysis-detail" v-loading="loading">
    <el-page-header @back="back" :icon="undefined">
      <template #content>
        <span class="back-text">返回列表</span>
      </template>
    </el-page-header>

    <template v-if="report">
      <el-card class="header-card">
        <div class="header">
          <div>
            <h1>{{ report.ts_code }}</h1>
            <p class="lead">
              {{ report.as_of ? new Date(report.as_of).toLocaleString('zh-CN') : '-' }}
              · provider={{ report.provider || '-' }} · model={{ report.model || '-' }}
            </p>
          </div>
          <div class="score-block">
            <div class="score-num" :class="{
              success: report.score >= 75,
              danger: report.score < 45,
              warning: report.score >= 45 && report.score < 75,
            }">{{ report.score }}</div>
            <div class="score-label">评分</div>
          </div>
          <div class="meta-block">
            <el-tag size="large" effect="plain">{{ actionLabel(report.action) }}</el-tag>
            <el-tag size="large" effect="plain" type="info">{{ trendLabel(report.trend) }}</el-tag>
            <div class="conf">置信度 {{ confidencePct }}%</div>
          </div>
        </div>
      </el-card>

      <template v-if="report.status === 'failed'">
        <el-alert type="error" :closable="false" show-icon>
          <p>分析失败：{{ report.err_message || '未知错误' }}</p>
        </el-alert>
      </template>

      <template v-else-if="dashboard">
        <el-row :gutter="16">
          <el-col :span="16">
            <el-card>
              <template #header>
                <h3>📋 摘要</h3>
              </template>
              <p class="summary">{{ dashboard.summary || '（无摘要）' }}</p>

              <template v-if="dashboard.key_points?.length">
                <h4>关键点</h4>
                <ul>
                  <li v-for="(kp, i) in dashboard.key_points" :key="i">{{ kp }}</li>
                </ul>
              </template>
            </el-card>

            <el-card v-if="dashboard.reasoning">
              <template #header><h3>🧠 分析推理</h3></template>
              <pre class="reasoning">{{ dashboard.reasoning }}</pre>
            </el-card>
          </el-col>

          <el-col :span="8">
            <el-card v-if="dashboard.risks?.length">
              <template #header><h3>⚠️ 风险 ({{ dashboard.risks.length }})</h3></template>
              <div v-for="(r, i) in dashboard.risks" :key="i" class="risk-item">
                <div class="risk-head">
                  <span class="risk-title">{{ r.title }}</span>
                  <el-rate
                    :model-value="r.severity"
                    disabled
                    :max="5"
                    :show-text="false"
                    :show-score="false"
                  />
                </div>
                <div v-if="r.detail" class="risk-detail">{{ r.detail }}</div>
              </div>
            </el-card>

            <el-card v-if="dashboard.catalysts?.length">
              <template #header><h3>✨ 催化 ({{ dashboard.catalysts.length }})</h3></template>
              <div v-for="(c, i) in dashboard.catalysts" :key="i" class="catalyst-item">
                <div class="catalyst-head">
                  <span class="catalyst-title">{{ c.title }}</span>
                  <el-rate
                    :model-value="c.magnitude"
                    disabled
                    :max="5"
                    :show-text="false"
                    :show-score="false"
                  />
                </div>
                <div v-if="c.detail" class="catalyst-detail">{{ c.detail }}</div>
              </div>
            </el-card>

            <el-card v-if="dashboard.action_checklist?.length">
              <template #header><h3>✅ 操作清单</h3></template>
              <ul class="checklist">
                <li v-for="(item, i) in dashboard.action_checklist" :key="i">
                  <el-tag size="small" effect="plain">{{ item.kind }}</el-tag>
                  <span>{{ item.detail }}</span>
                  <el-tag size="small" :type="item.priority >= 4 ? 'danger' : 'info'">
                    P{{ item.priority }}
                  </el-tag>
                </li>
              </ul>
            </el-card>
          </el-col>
        </el-row>
      </template>

      <el-card>
        <template #header>
          <div class="raw-header">
            <h3>🔧 调试信息</h3>
            <el-button size="small" @click="showRaw = !showRaw">
              {{ showRaw ? '隐藏原始' : '显示原始' }}
            </el-button>
          </div>
        </template>
        <div v-if="showRaw">
          <p>Tokens: {{ report.prompt_tokens }} prompt + {{ report.output_tokens }} output · latency {{ report.latency_ms }}ms</p>
          <h4>Raw Prompt</h4>
          <pre class="raw">{{ report.raw_prompt }}</pre>
          <h4>Raw Response</h4>
          <pre class="raw">{{ report.raw_response }}</pre>
        </div>
      </el-card>
    </template>

    <el-empty v-else-if="!loading" description="未找到该分析报告" />
  </div>
</template>

<style scoped>
.analysis-detail {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.back-text {
  color: var(--el-text-color-regular);
  font-size: 14px;
  margin-left: 8px;
}
.header {
  display: flex;
  align-items: center;
  gap: 32px;
}
.header h1 {
  margin: 0;
  font-size: 24px;
}
.lead {
  color: var(--el-text-color-secondary);
  margin-top: 4px;
}
.score-block {
  text-align: center;
}
.score-num {
  font-size: 56px;
  font-weight: 700;
  line-height: 1;
}
.score-num.success { color: var(--el-color-success); }
.score-num.danger { color: var(--el-color-danger); }
.score-num.warning { color: var(--el-color-warning); }
.score-label {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  margin-top: 4px;
}
.meta-block {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: flex-start;
}
.conf {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  margin-top: 4px;
}
.summary {
  font-size: 15px;
  line-height: 1.6;
  color: var(--el-text-color-regular);
}
.reasoning {
  white-space: pre-wrap;
  font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
  font-size: 14px;
  line-height: 1.7;
  background: var(--el-fill-color-light);
  padding: 12px;
  border-radius: 4px;
}
.risk-item, .catalyst-item {
  padding: 8px 0;
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.risk-item:last-child, .catalyst-item:last-child {
  border-bottom: none;
}
.risk-head, .catalyst-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.risk-detail, .catalyst-detail {
  margin-top: 4px;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.checklist {
  list-style: none;
  padding: 0;
  margin: 0;
}
.checklist li {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 0;
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.checklist li:last-child {
  border-bottom: none;
}
.raw {
  white-space: pre-wrap;
  word-break: break-word;
  background: var(--el-fill-color-light);
  padding: 12px;
  border-radius: 4px;
  font-size: 12px;
  max-height: 400px;
  overflow-y: auto;
}
.raw-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>