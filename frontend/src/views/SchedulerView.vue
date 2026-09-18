<script setup lang="ts">
import { onMounted, onUnmounted, ref, computed } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'

import {
  fetchSchedulerJobs,
  createSchedulerJob,
  updateSchedulerJob,
  deleteSchedulerJob,
  runSchedulerJob,
  type SchedulerJobDTO,
  type CreateJobRequest,
} from '@/api/scheduler'

// AllKnownNames — the 8 predefined job names hard-coded in
// server/jobs/dispatch.go's knownJobNames map. The admin UI
// can't add brand-new job types (the implementation isn't
// serializable), but it can enable / re-schedule any of these.
// Hard-coded here instead of round-tripped from the server so
// the create-job dialog is offline-friendly.
const KNOWN_NAMES = [
  'stock_list_sync',
  'kline_sync',
  'quote_sync',
  'index_list_sync',
  'industry_sync',
  'daily_analysis',
  'forecast_batch',
  'snapshot_daily',
]

const items = ref<SchedulerJobDTO[]>([])
const loading = ref(false)
const autoRefresh = ref(true)
let pollHandle: ReturnType<typeof setInterval> | null = null
const POLL_MS = 5_000

// Create dialog state
const createVisible = ref(false)
const createSubmitting = ref(false)
const createForm = ref<CreateJobRequest>({
  name: KNOWN_NAMES[0],
  spec: '0 0 * * * *',
  enabled: true,
  description: '',
})

// Edit dialog state
const editVisible = ref(false)
const editSubmitting = ref(false)
const editForm = ref({
  name: '',
  spec: '',
  enabled: true,
  description: '',
})

async function load() {
  loading.value = true
  try {
    items.value = await fetchSchedulerJobs()
  } catch (e) {
    // http interceptor already ElMessage.error'd; just clear the
    // list so the empty state shows.
    items.value = []
  } finally {
    loading.value = false
  }
}

function startPoll() {
  if (pollHandle != null) return
  pollHandle = setInterval(() => {
    if (!autoRefresh.value) return
    load()
  }, POLL_MS)
}

function stopPoll() {
  if (pollHandle != null) {
    clearInterval(pollHandle)
    pollHandle = null
  }
}

function toggleAutoRefresh(v: string | number | boolean) {
  // el-switch's change event passes boolean|string|number depending
  // on the model. We always use a boolean v-model so coerce defensively.
  const next = Boolean(v)
  autoRefresh.value = next
  if (next) {
    ElMessage.info('已恢复自动刷新')
  } else {
    ElMessage.info('已暂停自动刷新')
  }
}

onMounted(() => {
  load()
  startPoll()
})

onUnmounted(() => {
  stopPoll()
})

// --- helpers ---

function fmtTime(ts?: string, fallback = '—') {
  if (!ts) return fallback
  // Backend returns RFC3339 — Date.parse handles it natively.
  const d = new Date(ts)
  if (Number.isNaN(d.getTime())) return ts
  // G24.4: Go 零值时间（0001-01-01）代表"从未运行/未排期"，直接
  // toLocaleString 会渲染成 "1/1/1 08:05:43" 这类怪串。
  if (d.getFullYear() < 2000) return fallback
  return d.toLocaleString('zh-CN', { hour12: false })
}

function isValidSpecClient(spec: string): string | null {
  // Mirror the backend ValidateCronSpec loose check: we count
  // whitespace-separated fields. The server (robfig/cron) accepts
  // 5 or 6 fields, but per G14.1 the admin UI is 6-field only
  // (5-field yaml entries are auto-promoted to 6-field by the
  // seed). Client-side we just verify it has 5+ spaces.
  if (!spec || !spec.trim()) return 'cron 表达式不能为空'
  const fieldCount = spec.trim().split(/\s+/).length
  if (fieldCount < 5) {
    return 'cron 表达式至少需要 5 段（推荐 6 段：秒 分 时 日 月 周）'
  }
  return null
}

const liveCount = computed(() => items.value.filter((j) => j.live).length)
const enabledCount = computed(() => items.value.filter((j) => j.enabled).length)

// --- create ---

function openCreate() {
  createForm.value = {
    name: KNOWN_NAMES[0],
    spec: '0 0 * * * *',
    enabled: true,
    description: '',
  }
  createVisible.value = true
}

async function submitCreate() {
  const err = isValidSpecClient(createForm.value.spec)
  if (err) {
    ElMessage.error(err)
    return
  }
  createSubmitting.value = true
  try {
    const r = await createSchedulerJob({
      name: createForm.value.name,
      spec: createForm.value.spec.trim(),
      enabled: createForm.value.enabled,
      description: createForm.value.description,
    })
    ElMessage.success(`已创建: ${r.name}`)
    createVisible.value = false
    await load()
  } catch (e) {
    // http interceptor surfaces the server error
  } finally {
    createSubmitting.value = false
  }
}

// --- edit ---

function openEdit(row: SchedulerJobDTO) {
  editForm.value = {
    name: row.name,
    spec: row.spec,
    enabled: row.enabled,
    description: row.description || '',
  }
  editVisible.value = true
}

async function submitEdit() {
  const err = isValidSpecClient(editForm.value.spec)
  if (err) {
    ElMessage.error(err)
    return
  }
  editSubmitting.value = true
  try {
    await updateSchedulerJob(editForm.value.name, {
      spec: editForm.value.spec.trim(),
      enabled: editForm.value.enabled,
      description: editForm.value.description,
    })
    ElMessage.success(`已更新: ${editForm.value.name}`)
    editVisible.value = false
    await load()
  } catch (e) {
    // surfaced
  } finally {
    editSubmitting.value = false
  }
}

// --- run ---

async function runJob(row: SchedulerJobDTO) {
  try {
    const r = await runSchedulerJob(row.name)
    ElMessage.success(`${r.job} 已触发`)
    await load()
  } catch (e) {
    // surfaced
  }
}

// --- delete ---

async function confirmDelete(row: SchedulerJobDTO) {
  try {
    await ElMessageBox.confirm(
      `确认删除调度任务「${row.name}」？此操作不可撤销（重启后从 yaml seed 不会恢复，因为 DB 还有其它行，seed 会跳过）。`,
      '删除确认',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
    )
  } catch {
    return // user cancelled
  }
  try {
    await deleteSchedulerJob(row.name)
    ElMessage.success(`已删除: ${row.name}`)
    await load()
  } catch (e) {
    // surfaced
  }
}
</script>

<template>
  <div class="page page-shell">
    <!-- 顶 bar -->
    <header class="topbar">
      <div>
        <div class="hero-eyebrow">SYSTEM CONTROL</div>
        <h1 class="page-title">
          调度管理
        </h1>
        <p class="muted">
          后台 cron 任务 · DB 驱动（改完即生效，无需重启）
        </p>
      </div>
      <div class="hero-stats">
        <div class="stat">
          <div class="stat-value mono">
            {{ enabledCount }}
          </div>
          <div class="stat-label">
            已启用
          </div>
        </div>
        <div class="stat">
          <div class="stat-value mono up">
            {{ liveCount }}
          </div>
          <div class="stat-label">
            已注册
          </div>
        </div>
        <div class="stat">
          <div class="stat-value mono">
            {{ items.length }}
          </div>
          <div class="stat-label">
            总数
          </div>
        </div>
      </div>
      <div class="actions">
        <el-switch
          v-model="autoRefresh"
          inline-prompt
          active-text="自动"
          inactive-text="暂停"
          @change="toggleAutoRefresh"
        />
        <el-button @click="load">
          刷新
        </el-button>
        <el-button
          type="primary"
          @click="openCreate"
        >
          新建
        </el-button>
      </div>
    </header>

    <!-- 表格 -->
    <section class="panel">
      <div
        v-if="loading && !items.length"
        class="empty"
      >
        <div class="spinner" />
        加载中…
      </div>
      <div
        v-else-if="!items.length"
        class="empty"
      >
        暂无调度任务
      </div>
      <el-table
        v-else
        :data="items"
        row-key="name"
        stripe
        size="default"
      >
        <el-table-column
          prop="name"
          label="任务名"
          min-width="180"
        >
          <template #default="{ row: r }">
            <span class="mono name-cell">{{ (r as SchedulerJobDTO).name }}</span>
            <el-tag
              v-if="!(r as SchedulerJobDTO).live"
              size="small"
              type="info"
              class="live-tag"
            >
              未注册
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="spec"
          label="cron 表达式"
          min-width="200"
        >
          <template #default="{ row: r }">
            <code class="spec-cell">{{ (r as SchedulerJobDTO).spec }}</code>
          </template>
        </el-table-column>
        <el-table-column
          label="启用"
          width="100"
          align="center"
        >
          <template #default="{ row: r }">
            <el-tag
              :type="(r as SchedulerJobDTO).enabled ? 'success' : 'info'"
              size="small"
            >
              {{ (r as SchedulerJobDTO).enabled ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="description"
          label="描述"
          min-width="200"
          show-overflow-tooltip
        />
        <el-table-column
          label="下次执行"
          width="170"
        >
          <template #default="{ row: r }">
            <span class="dim">{{ fmtTime((r as SchedulerJobDTO).next_run) }}</span>
          </template>
        </el-table-column>
        <el-table-column
          label="上次执行"
          width="170"
        >
          <template #default="{ row: r }">
            <span class="dim">{{ fmtTime((r as SchedulerJobDTO).prev_run, '从未') }}</span>
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="280"
          align="right"
        >
          <template #default="{ row: r }">
            <el-button
              size="small"
              plain
              @click="openEdit(r as SchedulerJobDTO)"
            >
              编辑
            </el-button>
            <el-button
              size="small"
              type="primary"
              plain
              @click="runJob(r as SchedulerJobDTO)"
            >
              运行
            </el-button>
            <el-popconfirm
              title="确认删除该任务？"
              confirm-button-text="删除"
              cancel-button-text="取消"
              @confirm="confirmDelete(r as SchedulerJobDTO)"
            >
              <template #reference>
                <el-button
                  size="small"
                  type="danger"
                  plain
                >
                  删除
                </el-button>
              </template>
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
    </section>

    <!-- 新建 dialog -->
    <el-dialog
      v-model="createVisible"
      title="新建调度任务"
      width="520px"
    >
      <el-form @submit.prevent="submitCreate">
        <el-form-item label="任务名">
          <el-select
            v-model="createForm.name"
            style="width: 100%"
            filterable
          >
            <el-option
              v-for="n in KNOWN_NAMES"
              :key="n"
              :label="n"
              :value="n"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="cron 表达式">
          <el-input
            v-model="createForm.spec"
            placeholder="6 字段: 秒 分 时 日 月 周（如 0 0 9 * * 1-5）"
          />
          <div class="hint-text">
            服务端只接受 6 字段（秒=0 即按分钟触发），yaml 里的 5 字段会在 seed 时自动加 "0 " 前缀
          </div>
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="createForm.enabled" />
        </el-form-item>
        <el-form-item label="描述">
          <el-input
            v-model="createForm.description"
            type="textarea"
            :rows="2"
            placeholder="可选"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="createSubmitting"
          @click="submitCreate"
        >
          创建
        </el-button>
      </template>
    </el-dialog>

    <!-- 编辑 dialog -->
    <el-dialog
      v-model="editVisible"
      title="编辑调度任务"
      width="520px"
    >
      <el-form @submit.prevent="submitEdit">
        <el-form-item label="任务名">
          <el-input
            v-model="editForm.name"
            disabled
          />
        </el-form-item>
        <el-form-item label="cron 表达式">
          <el-input
            v-model="editForm.spec"
            placeholder="6 字段: 秒 分 时 日 月 周"
          />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="editForm.enabled" />
        </el-form-item>
        <el-form-item label="描述">
          <el-input
            v-model="editForm.description"
            type="textarea"
            :rows="2"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="editSubmitting"
          @click="submitEdit"
        >
          保存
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
.stat-value.up {
  color: var(--up);
}
.stat-label {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
  margin-top: 2px;
}

.actions {
  display: flex;
  align-items: center;
  gap: var(--space-3);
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

.name-cell {
  font-size: var(--font-sm);
  font-weight: 500;
  color: var(--text-primary);
  margin-right: 6px;
}
.live-tag {
  vertical-align: middle;
}
.spec-cell {
  font-family: var(--font-mono, ui-monospace, SFMono-Regular, monospace);
  font-size: var(--font-xs);
  background: var(--bg-tertiary);
  padding: 2px 6px;
  border-radius: 4px;
  color: var(--text-primary);
}
.dim {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
}
.hint-text {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  margin-top: 4px;
  line-height: 1.5;
}
</style>
