<script setup lang="ts">
import { onMounted, ref, computed } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  listAnalyses,
  createAnalysis,
  type AnalysisReport,
  parseDashboard,
} from '@/api/analyses'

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
    // http interceptor already toasted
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

const tagType = (status?: string): 'success' | 'danger' | 'warning' | 'info' => {
  switch (status) {
    case 'success': return 'success'
    case 'failed': return 'danger'
    case 'running': return 'warning'
    case 'pending': return 'info'
    default: return 'info'
  }
}

const summary = (row: any): string => {
  const d = parseDashboard(row?.dashboard)
  return d?.summary || row?.err_message || '-'
}

const openCreate = () => {
  dialogTsCode.value = ''
  dialogVisible.value = true
}

const submitCreate = async () => {
  if (!dialogTsCode.value.trim()) {
    ElMessage.warning('请输入股票代码（如 600519.SH）')
    return
  }
  dialogLoading.value = true
  try {
    const report = await createAnalysis({ ts_code: dialogTsCode.value.trim() })
    ElMessage.success(`分析完成：id=${report.id}`)
    dialogVisible.value = false
    await load()
    openDetail(report)
  } catch (e) {
    // http interceptor already toasted
    console.error(e)
  } finally {
    dialogLoading.value = false
  }
}

const hasData = computed(() => items.value.length > 0)
</script>

<template>
  <div class="analyses-view">
    <header class="page-header">
      <div>
        <h2>🎯 AI 决策仪表盘</h2>
        <p class="lead">LLM 驱动的多市场分析报告，按 ts_code / 状态筛选；点行查看完整决策卡。</p>
      </div>
      <el-button type="primary" @click="openCreate">新建分析</el-button>
    </header>

    <el-card class="filters">
      <el-form :inline="true">
        <el-form-item label="股票代码">
          <el-input
            v-model="filterTsCode"
            placeholder="600519.SH"
            clearable
            style="width: 160px"
            @keyup.enter="load"
          />
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="filterStatus" clearable placeholder="全部" style="width: 140px">
            <el-option label="成功" value="success" />
            <el-option label="失败" value="failed" />
            <el-option label="运行中" value="running" />
            <el-option label="待处理" value="pending" />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" @click="load">查询</el-button>
          <el-button @click="filterTsCode = ''; filterStatus = ''; load()">重置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card v-loading="loading">
      <el-table
        :data="items"
        stripe
        :empty-text="hasData ? ' ' : '暂无分析报告，点右上角「新建分析」试试'"
        @row-click="(row: any) => openDetail(row)"
        style="cursor: pointer"
      >
        <el-table-column prop="id" label="ID" width="80" />
        <el-table-column prop="ts_code" label="代码" width="120" />
        <el-table-column prop="as_of" label="分析时间" width="200">
          <template #default="{ row }">
            {{ row.as_of ? new Date(row.as_of).toLocaleString('zh-CN') : '-' }}
          </template>
        </el-table-column>
        <el-table-column label="评分" width="80">
          <template #default="{ row }">
            <el-tag :type="row.score >= 75 ? 'success' : row.score < 45 ? 'danger' : 'warning'" disable-transitions>
              {{ row.score }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="建议" width="100">
          <template #default="{ row }">
            {{ actionLabel(row.action) }}
          </template>
        </el-table-column>
        <el-table-column label="趋势" width="80">
          <template #default="{ row }">
            {{ trendLabel(row.trend) }}
          </template>
        </el-table-column>
        <el-table-column label="摘要" min-width="240">
          <template #default="{ row }">
            <span class="summary-cell">{{ summary(row) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="tagType(row.status)" disable-transitions>{{ row.status }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="耗时" width="90">
          <template #default="{ row }">
            {{ row.latency_ms ? `${row.latency_ms}ms` : '-' }}
          </template>
        </el-table-column>
      </el-table>

      <div class="footer">
        共 {{ total }} 条
      </div>
    </el-card>

    <!-- 新建分析对话框 -->
    <el-dialog v-model="dialogVisible" title="新建 AI 分析" width="480px">
      <el-form>
        <el-form-item label="股票代码">
          <el-input
            v-model="dialogTsCode"
            placeholder="600519.SH"
            @keyup.enter="submitCreate"
          />
        </el-form-item>
        <p class="hint">
          分析是同步调用，可能耗时 5-30 秒（取决于 LLM provider）。
        </p>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="dialogLoading" @click="submitCreate">
          开始分析
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.analyses-view {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.page-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
}
.lead {
  color: var(--el-text-color-secondary);
  margin-top: 4px;
}
.summary-cell {
  color: var(--el-text-color-regular);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.footer {
  margin-top: 12px;
  color: var(--el-text-color-secondary);
  text-align: right;
}
.hint {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
</style>