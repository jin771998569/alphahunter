<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import dayjs from 'dayjs'

import PageHeader from '@/components/ui/PageHeader.vue'
import SignalTag from '@/components/ui/SignalTag.vue'
import {
  fetchScreenIndustries,
  fetchScreenResults,
  fetchScreenRuns,
  type IndustrySnapshot,
  type ScreenResult,
  type ScreenRun,
} from '@/api/screener'

const today = dayjs().format('YYYY-MM-DD')
const date = ref(today)
const loading = ref(false)
const error = ref<string | null>(null)
const runs = ref<ScreenRun[]>([])
const industries = ref<IndustrySnapshot[]>([])
const results = ref<ScreenResult[]>([])
const selected = ref<ScreenResult | null>(null)

const run = computed(() => runs.value.find((item) => item.status === 'done') ?? runs.value[0] ?? null)
const hasData = computed(() => industries.value.length > 0 || results.value.length > 0)

async function load() {
  if (!date.value) return
  loading.value = true
  error.value = null
  selected.value = null
  runs.value = []
  industries.value = []
  results.value = []
  try {
    const [runResponse, industryResponse] = await Promise.all([
      fetchScreenRuns(date.value),
      fetchScreenIndustries(date.value),
    ])
    runs.value = runResponse.items ?? []
    industries.value = industryResponse.items ?? []
    const selectedRun = runs.value.find((item) => item.status === 'done') ?? runs.value[0]
    if (selectedRun) {
      const resultResponse = await fetchScreenResults(selectedRun.id)
      results.value = resultResponse.items ?? []
    }
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : '加载失败'
  } finally {
    loading.value = false
  }
}

function score(value: number | null | undefined): string {
  return value == null ? '—' : value.toFixed(1)
}

function factorSummary(row: ScreenResult): string {
  const factors = row.factor_scores ?? {}
  return Object.entries(factors)
    .slice(0, 3)
    .map(([key, value]) => `${key} ${value.toFixed(0)}`)
    .join(' · ')
}

onMounted(load)
</script>

<template>
  <div class="screener-view page-shell">
    <PageHeader
      eyebrow="AI RESEARCH / G26"
      title="行业先行 · AI 选股"
      summary="先判断市场与行业阶段，再在行业内部筛选 5–20 日候选，所有分数和证据可回溯。"
    >
      <template #actions>
        <SignalTag :label="run ? `${run.filter_passed_count} 个候选` : '等待运行'" :tone="run ? 'brand' : 'neutral'" />
        <label class="date-label">
          <span>运行日</span>
          <input v-model="date" type="date" :max="today" class="date-input" @change="load" />
        </label>
        <button class="btn" :disabled="loading" @click="load">{{ loading ? '加载中…' : '刷新' }}</button>
      </template>
    </PageHeader>

    <section v-if="error" class="error-banner">加载失败：{{ error }}</section>

    <section v-if="run" class="run-strip">
      <div><span>状态</span><strong>{{ run.status === 'done' ? '已完成' : run.status }}</strong></div>
      <div><span>股票池</span><strong>{{ run.universe_count }}</strong></div>
      <div><span>入选</span><strong>{{ run.filter_passed_count }}</strong></div>
      <div><span>策略</span><strong>{{ run.profile }}</strong></div>
    </section>

    <section v-if="run?.warnings?.length" class="warning-banner">
      数据降级提示：{{ run.warnings.join('、') }}
    </section>

    <section v-if="!loading && !error && !hasData" class="empty-state">
      <p>该日期暂无筛选结果</p>
      <p class="hint">请先完成行情、行业分类和行业快照同步；调度默认关闭，便于先做纸面验证。</p>
    </section>

    <div v-if="hasData" class="workbench-grid">
      <section class="panel industry-panel">
        <header class="panel-head">
          <div><span class="panel-kicker">INDUSTRY RANKING</span><h2>行业强弱</h2></div>
          <span class="panel-count">{{ industries.length }} 个行业</span>
        </header>
        <div class="industry-list">
          <button v-for="(item, index) in industries" :key="item.id || item.industry_code" class="industry-row" type="button">
            <span class="rank">{{ String(index + 1).padStart(2, '0') }}</span>
            <span class="industry-main"><strong>{{ item.extra?.industry_name || item.industry_code }}</strong><small>{{ item.industry_code }} · 20日 {{ score(item.change_pct_20d) }}%</small></span>
            <span class="industry-score">{{ score(item.strength_score) }}</span>
          </button>
        </div>
      </section>

      <section class="panel candidate-panel">
        <header class="panel-head">
          <div><span class="panel-kicker">CANDIDATES</span><h2>候选股票</h2></div>
          <span class="panel-count">{{ results.length }} 只</span>
        </header>
        <div v-if="results.length" class="candidate-list">
          <button v-for="item in results" :key="item.id" class="candidate-row" :class="{ selected: selected?.id === item.id }" type="button" @click="selected = item">
            <span class="rank">#{{ item.rank_in_run }}</span>
            <span class="candidate-main"><strong>{{ item.ts_code }}</strong><small>{{ item.industry_code }} · {{ factorSummary(item) || '因子证据待补齐' }}</small></span>
            <span class="candidate-score">{{ item.composite_score.toFixed(1) }}</span>
          </button>
        </div>
        <div v-else class="panel-empty">硬过滤后暂无候选</div>
      </section>
    </div>

    <section v-if="selected" class="detail-panel panel">
      <header class="panel-head"><div><span class="panel-kicker">AUDIT DETAIL</span><h2>{{ selected.ts_code }} · 评分证据</h2></div><button class="close-btn" type="button" @click="selected = null">关闭</button></header>
      <div class="detail-grid">
        <div v-for="(value, key) in selected.factor_scores" :key="key" class="factor-card"><span>{{ key }}</span><strong>{{ value.toFixed(1) }}</strong></div>
      </div>
      <p class="detail-note">综合分 {{ selected.composite_score.toFixed(1) }} · 行业 {{ selected.industry_code }} · AI 复核{{ selected.ai_pick_id ? '已完成' : '待复核' }}</p>
    </section>

    <footer class="page-note">研究提示：当前策略处于 draft / paper 阶段，不构成买卖建议。历史 AI 结果仍可在 <RouterLink to="/ai-pick">AI 选股记录</RouterLink> 查看。</footer>
  </div>
</template>

<style scoped>
.screener-view { padding: var(--space-8) 0; }
.date-label { display: flex; align-items: center; gap: var(--space-2); font-size: var(--font-sm); }
.date-input { padding: var(--space-1) var(--space-2); border: 1px solid var(--border-secondary); border-radius: var(--radius-sm); background: var(--bg-primary); color: var(--text-primary); }
.btn, .close-btn { border: 0; border-radius: var(--radius-sm); padding: var(--space-2) var(--space-3); color: white; background: var(--brand-teal, var(--brand)); cursor: pointer; }
.btn:disabled { opacity: .5; cursor: not-allowed; }
.run-strip { display: grid; grid-template-columns: repeat(4, 1fr); gap: 1px; margin: var(--space-5) 0; background: var(--border-primary); border: 1px solid var(--border-primary); border-radius: var(--radius-md); overflow: hidden; }
.run-strip div { padding: var(--space-4); background: var(--bg-secondary); display: flex; flex-direction: column; gap: var(--space-1); }
.run-strip span, .panel-kicker { color: var(--text-tertiary); font-size: 11px; letter-spacing: .12em; text-transform: uppercase; }
.run-strip strong { color: var(--text-primary); font-size: var(--font-lg); }
.warning-banner, .error-banner { padding: var(--space-3); margin-bottom: var(--space-4); border-radius: var(--radius-sm); }
.warning-banner { color: var(--warning, #d9972b); background: color-mix(in srgb, var(--warning, #d9972b) 12%, transparent); }
.error-banner { color: var(--up); background: var(--up-soft); }
.workbench-grid { display: grid; grid-template-columns: minmax(280px, .9fr) minmax(360px, 1.4fr); gap: var(--space-4); }
.panel { background: var(--bg-secondary); border: 1px solid var(--border-primary); border-radius: var(--radius-md); overflow: hidden; }
.panel-head { display: flex; justify-content: space-between; align-items: center; padding: var(--space-4); border-bottom: 1px solid var(--border-primary); }
.panel-head h2 { margin: var(--space-1) 0 0; font-size: var(--font-lg); }
.panel-count { color: var(--text-tertiary); font-size: var(--font-sm); }
.industry-row, .candidate-row { width: 100%; display: grid; align-items: center; gap: var(--space-3); text-align: left; color: inherit; background: transparent; border: 0; border-bottom: 1px solid var(--border-primary); padding: var(--space-3) var(--space-4); cursor: pointer; }
.industry-row { grid-template-columns: 28px 1fr 48px; }
.candidate-row { grid-template-columns: 42px 1fr 58px; }
.industry-row:hover, .candidate-row:hover, .candidate-row.selected { background: color-mix(in srgb, var(--brand) 8%, transparent); }
.rank { color: var(--text-tertiary); font-variant-numeric: tabular-nums; }
.industry-main, .candidate-main { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.industry-main strong, .candidate-main strong { color: var(--text-primary); }
.industry-main small, .candidate-main small { overflow: hidden; color: var(--text-tertiary); text-overflow: ellipsis; white-space: nowrap; }
.industry-score, .candidate-score { color: var(--brand); font-weight: 700; text-align: right; font-variant-numeric: tabular-nums; }
.panel-empty, .empty-state { padding: var(--space-8); text-align: center; color: var(--text-secondary); }
.hint, .page-note, .detail-note { color: var(--text-tertiary); font-size: var(--font-sm); }
.detail-panel { margin-top: var(--space-4); }
.close-btn { background: transparent; color: var(--text-secondary); border: 1px solid var(--border-secondary); }
.detail-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(130px, 1fr)); gap: var(--space-3); padding: var(--space-4); }
.factor-card { padding: var(--space-3); border: 1px solid var(--border-primary); border-radius: var(--radius-sm); display: flex; justify-content: space-between; background: var(--bg-primary); }
.factor-card span { color: var(--text-tertiary); }
.factor-card strong { color: var(--brand); }
.detail-note, .page-note { padding: 0 var(--space-4) var(--space-4); }
.page-note { margin-top: var(--space-5); }
.page-note a { color: var(--brand); }
@media (max-width: 800px) { .workbench-grid { grid-template-columns: 1fr; } .run-strip { grid-template-columns: repeat(2, 1fr); } }
</style>
