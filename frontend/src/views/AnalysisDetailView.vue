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
  if (t === 'up' || t === 'bull' || t === 'bullish') return 'up'
  if (t === 'down' || t === 'bear' || t === 'bearish') return 'down'
  return 'flat'
}

const trendLabel = (t?: string) => {
  switch (t) {
    case 'bull':
    case 'bullish':
      return '看多'
    case 'bear':
    case 'bearish':
      return '看空'
    case 'sideways':
    case 'flat':
      return '震荡'
    default:
      return t || '—'
  }
}

const confidencePct = computed(() => {
  const c = parseFloat(report.value?.confidence ?? '0')
  if (!isFinite(c)) return 0
  return Math.round(c * 100)
})

const scoreClass = (s: number): string => {
  if (s >= 70) return 'up'
  if (s <= 30) return 'down'
  return 'flat'
}

const severityClass = (s: number): string => {
  if (s >= 4) return 'down'  // 高危
  if (s >= 2) return 'flat'  // 中
  return 'up'  // 低
}

const back = () => router.push({ name: 'analyses' })

const fmtTime = (ts?: string) => {
  if (!ts) return '—'
  return new Date(ts).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <div class="page page-shell">
    <!-- 顶 bar：返回 + 标题 + 操作 hero -->
    <header class="topbar">
      <div
        class="back-btn"
        @click="back"
      >
        <span class="back-icon">←</span>
        <span>返回</span>
      </div>

      <div
        v-if="report"
        class="hero"
        :class="scoreClass(report.score)"
      >
        <div class="hero-score mono">
          {{ Math.round(report.score) }}
        </div>
      <div class="hero-meta">
        <div class="hero-eyebrow">AI RESEARCH</div>
        <div class="hero-code">
            {{ report.ts_code }}
          </div>
          <div
            class="hero-trend"
            :class="trendClass(report.trend)"
          >
            {{ trendLabel(report.trend) }}
          </div>
        </div>
        <div class="hero-action">
          <span
            class="action-badge"
            :class="actionMeta(report.action).cls"
          >
            {{ actionMeta(report.action).label }}
          </span>
          <div class="hero-conf muted">
            置信度 <span class="mono">{{ confidencePct }}%</span>
          </div>
        </div>
      </div>
    </header>

    <div
      v-if="loading"
      class="empty"
    >
      加载中…
    </div>

    <template v-else-if="report">
      <!-- 摘要 -->
      <section
        v-if="dashboard?.summary"
        class="panel"
      >
        <div class="panel-head">
          <h2 class="panel-title">
            摘要
          </h2>
        </div>
        <p class="summary-text">
          {{ dashboard.summary }}
        </p>
      </section>

      <!-- 关键点 -->
      <section
        v-if="dashboard?.key_points?.length"
        class="panel"
      >
        <div class="panel-head">
          <h2 class="panel-title">
            关键点
          </h2>
          <span class="muted">{{ dashboard.key_points.length }} 条</span>
        </div>
        <ol class="point-list">
          <li
            v-for="(p, i) in dashboard.key_points"
            :key="i"
          >
            {{ p }}
          </li>
        </ol>
      </section>

      <!-- 风险 + 催化剂 双列 -->
      <section
        v-if="dashboard?.risks?.length || dashboard?.catalysts?.length"
        class="grid-2"
      >
        <div
          v-if="dashboard.risks?.length"
          class="panel"
        >
          <div class="panel-head">
            <h2 class="panel-title">
              风险
            </h2>
            <span class="muted">{{ dashboard.risks.length }} 项</span>
          </div>
          <div class="item-list">
            <div
              v-for="(r, i) in dashboard.risks"
              :key="i"
              class="item"
              :class="severityClass(r.severity)"
            >
              <div class="item-bar" />
              <div class="item-body">
                <div class="item-title">
                  {{ r.title }}
                </div>
                <div
                  v-if="r.detail"
                  class="item-detail muted"
                >
                  {{ r.detail }}
                </div>
              </div>
              <div class="item-sev mono">
                L{{ r.severity }}
              </div>
            </div>
          </div>
        </div>

        <div
          v-if="dashboard.catalysts?.length"
          class="panel"
        >
          <div class="panel-head">
            <h2 class="panel-title">
              催化剂
            </h2>
            <span class="muted">{{ dashboard.catalysts.length }} 项</span>
          </div>
          <div class="item-list">
            <div
              v-for="(c, i) in dashboard.catalysts"
              :key="i"
              class="item up"
            >
              <div class="item-bar" />
              <div class="item-body">
                <div class="item-title">
                  {{ c.title }}
                </div>
                <div
                  v-if="c.detail"
                  class="item-detail muted"
                >
                  {{ c.detail }}
                </div>
              </div>
              <div class="item-sev mono">
                M{{ c.magnitude }}
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- 行动清单 -->
      <section
        v-if="dashboard?.action_checklist?.length"
        class="panel"
      >
        <div class="panel-head">
          <h2 class="panel-title">
            行动清单
          </h2>
        </div>
        <div class="checklist">
          <div
            v-for="(c, i) in dashboard.action_checklist"
            :key="i"
            class="check-item"
          >
            <span class="check-priority mono">P{{ c.priority }}</span>
            <span class="check-kind">{{ c.kind }}</span>
            <span class="check-detail">{{ c.detail }}</span>
          </div>
        </div>
      </section>

      <!-- reasoning -->
      <section
        v-if="dashboard?.reasoning"
        class="panel"
      >
        <div class="panel-head">
          <h2 class="panel-title">
            推理
          </h2>
        </div>
        <p class="reasoning">
          {{ dashboard.reasoning }}
        </p>
      </section>

      <!-- 元数据 -->
      <section class="panel">
        <div class="panel-head">
          <h2 class="panel-title">
            元数据
          </h2>
        </div>
        <div class="meta-grid">
          <div class="meta-item">
            <div class="meta-label">
              as_of
            </div>
            <div class="meta-value mono">
              {{ fmtTime(report.as_of) }}
            </div>
          </div>
          <div class="meta-item">
            <div class="meta-label">
              provider
            </div>
            <div class="meta-value">
              {{ report.provider || '—' }}
            </div>
          </div>
          <div class="meta-item">
            <div class="meta-label">
              model
            </div>
            <div class="meta-value">
              {{ report.model || '—' }}
            </div>
          </div>
          <div class="meta-item">
            <div class="meta-label">
              latency
            </div>
            <div class="meta-value mono">
              {{ report.latency_ms ?? '—' }}ms
            </div>
          </div>
          <div class="meta-item">
            <div class="meta-label">
              tokens
            </div>
            <div class="meta-value mono">
              {{ report.prompt_tokens ?? '—' }} in / {{ report.output_tokens ?? '—' }} out
            </div>
          </div>
          <div class="meta-item">
            <div class="meta-label">
              created_at
            </div>
            <div class="meta-value mono">
              {{ fmtTime(report.created_at) }}
            </div>
          </div>
        </div>
      </section>

      <!-- 原始 JSON -->
      <section class="panel">
        <div class="panel-head">
          <h2 class="panel-title">
            原始响应
          </h2>
          <el-button
            link
            size="small"
            @click="showRaw = !showRaw"
          >
            {{ showRaw ? '收起' : '展开' }}
          </el-button>
        </div>
        <pre
          v-if="showRaw"
          class="raw-json"
        >{{ report.raw_response || report.dashboard }}</pre>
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

.topbar {
  display: flex;
  align-items: center;
  gap: var(--space-5);
  padding: var(--space-4) var(--space-5);
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
}
.back-btn {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--text-secondary);
  cursor: pointer;
  font-size: var(--font-sm);
  padding: var(--space-2) var(--space-3);
  border-radius: var(--radius-sm);
  transition: background var(--transition-fast);
}
.back-btn:hover {
  background: var(--bg-tertiary);
  color: var(--text-primary);
}
.back-icon {
  font-size: var(--font-lg);
}

.hero {
  flex: 1;
  display: flex;
  align-items: center;
  gap: var(--space-5);
  padding: var(--space-3) var(--space-5);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-md);
}
.hero.up {
  border-color: var(--up);
}
.hero.down {
  border-color: var(--down);
}
.hero-score {
  font-size: 56px;
  font-weight: 700;
  line-height: 1;
  font-variant-numeric: tabular-nums;
}
.hero.up .hero-score {
  color: var(--up);
}
.hero.down .hero-score {
  color: var(--down);
}
.hero-meta {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.hero-eyebrow {
  color: var(--brand-teal, var(--brand));
  font-size: var(--font-xs);
  font-weight: 700;
  letter-spacing: 0.12em;
}
.hero-code {
  font-size: var(--font-lg);
  font-weight: 600;
  color: var(--text-primary);
  font-family: var(--font-mono);
}
.hero-trend {
  font-size: var(--font-sm);
}
.hero-trend.up { color: var(--up); }
.hero-trend.down { color: var(--down); }
.hero-trend.flat { color: var(--text-secondary); }
.hero-action {
  margin-left: auto;
  text-align: right;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: var(--space-2);
}
.action-badge {
  display: inline-block;
  padding: 4px 12px;
  border-radius: var(--radius-sm);
  font-size: var(--font-md);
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
  background: var(--bg-secondary);
  color: var(--text-secondary);
}
.hero-conf {
  font-size: var(--font-sm);
}

.empty {
  padding: var(--space-8);
  text-align: center;
  color: var(--text-tertiary);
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

.summary-text,
.reasoning {
  padding: var(--space-4) var(--space-5);
  color: var(--text-primary);
  line-height: 1.7;
  font-size: var(--font-md);
  white-space: pre-wrap;
  margin: 0;
}

.point-list {
  padding: var(--space-3) var(--space-5) var(--space-4) calc(var(--space-5) + 28px);
  margin: 0;
  color: var(--text-primary);
  line-height: 1.7;
}
.point-list li {
  margin-bottom: var(--space-2);
}

.grid-2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--space-4);
}
@media (max-width: 1024px) {
  .grid-2 {
    grid-template-columns: 1fr;
  }
}

.item-list {
  padding: var(--space-3) var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}
.item {
  display: flex;
  align-items: flex-start;
  gap: var(--space-3);
  padding: var(--space-2) var(--space-3);
  border-radius: var(--radius-sm);
  background: var(--bg-tertiary);
}
.item-bar {
  width: 3px;
  align-self: stretch;
  border-radius: 2px;
  background: var(--text-tertiary);
}
.item.up .item-bar { background: var(--up); }
.item.down .item-bar { background: var(--down); }
.item-body {
  flex: 1;
}
.item-title {
  font-size: var(--font-sm);
  color: var(--text-primary);
  font-weight: 500;
}
.item-detail {
  font-size: var(--font-xs);
  margin-top: 2px;
}
.item-sev {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  padding: 2px 6px;
  background: var(--bg-secondary);
  border-radius: var(--radius-sm);
  flex-shrink: 0;
}

.checklist {
  padding: var(--space-3) var(--space-5) var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}
.check-item {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-2) 0;
  border-bottom: 1px solid var(--border-secondary);
  font-size: var(--font-sm);
}
.check-item:last-child {
  border-bottom: none;
}
.check-priority {
  color: var(--brand);
  font-size: var(--font-xs);
  font-weight: 500;
  min-width: 32px;
}
.check-kind {
  color: var(--text-secondary);
  min-width: 80px;
}
.check-detail {
  color: var(--text-primary);
}

.meta-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
  gap: 1px;
  background: var(--border-secondary);
}
.meta-item {
  background: var(--bg-secondary);
  padding: var(--space-3) var(--space-4);
}
.meta-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
  margin-bottom: 2px;
}
.meta-value {
  font-size: var(--font-sm);
  color: var(--text-primary);
}

.raw-json {
  margin: 0;
  padding: var(--space-3) var(--space-5);
  background: var(--bg-primary);
  color: var(--text-secondary);
  font-family: var(--font-mono);
  font-size: var(--font-xs);
  line-height: 1.5;
  max-height: 400px;
  overflow: auto;
  white-space: pre-wrap;
}
</style>
