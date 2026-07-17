<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'

import { usePortfolioStore } from '@/stores/portfolio'
import type { Portfolio } from '@/api/portfolio'

const store = usePortfolioStore()
const showCreate = ref(false)
const createForm = ref({ name: '', initial_cash: '100000' })
const editingId = ref<number | null>(null)
const editForm = ref({ name: '', initial_cash: '' })

onMounted(() => {
  void store.load()
})

const items = computed<Portfolio[]>(() => store.items)

function fmtCash(cash: string): string {
  const n = Number(cash)
  if (!Number.isFinite(n)) return cash
  return `¥ ${n.toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}

async function submitCreate() {
  const name = createForm.value.name.trim()
  if (!name) {
    ElMessage.warning('请输入组合名')
    return
  }
  if (!/^\d+(\.\d{1,4})?$/.test(createForm.value.initial_cash)) {
    ElMessage.warning('初始资金格式不对（最多 4 位小数）')
    return
  }
  try {
    await store.create({ name, initial_cash: createForm.value.initial_cash })
    showCreate.value = false
    createForm.value = { name: '', initial_cash: '100000' }
    ElMessage.success('组合已创建')
  } catch (e) {
    void e
  }
}

function startEdit(p: Portfolio) {
  editingId.value = p.id
  editForm.value = { name: p.name, initial_cash: p.initial_cash }
}

async function submitEdit() {
  if (editingId.value == null) return
  const name = editForm.value.name.trim()
  if (!name) {
    ElMessage.warning('请输入组合名')
    return
  }
  if (!/^\d+(\.\d{1,4})?$/.test(editForm.value.initial_cash)) {
    ElMessage.warning('初始资金格式不对')
    return
  }
  try {
    await store.update(editingId.value, { name, initial_cash: editForm.value.initial_cash })
    editingId.value = null
    ElMessage.success('已更新')
  } catch (e) {
    void e
  }
}

function cancelEdit() {
  editingId.value = null
}

async function removePortfolio(p: Portfolio) {
  try {
    await ElMessageBox.confirm(
      `确认删除组合「${p.name}」？持仓不会自动删，请先清空。`,
      '删除组合',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' }
    )
  } catch {
    return // user cancelled
  }
  try {
    await store.remove(p.id)
    ElMessage.success('已删除')
  } catch (e) {
    void e
  }
}
</script>

<template>
  <div class="page">
    <header class="topbar">
      <div>
        <h1 class="page-title">投资组合</h1>
        <p class="muted">多组合管理 · 初始资金 · 持仓在 G7.4 加入</p>
      </div>
      <el-button type="primary" data-test="portfolio-create" @click="showCreate = true">
        + 新建组合
      </el-button>
    </header>

    <div v-if="store.error" class="err-banner">
      加载失败：{{ store.error }}
    </div>

    <div v-if="!items.length && !store.loading" class="panel empty-panel">
      <div class="empty-icon">📊</div>
      <div class="empty-title">还没有组合</div>
      <p class="empty-desc">
        点右上「新建组合」开始。G7.4 会加入持仓跟踪 + 浮动盈亏计算。
      </p>
    </div>

    <section v-else class="panel">
      <el-table :data="items" stripe>
        <el-table-column prop="id" label="ID" width="80" />
        <el-table-column label="组合名" min-width="160">
          <template #default="{ row }: { row: Portfolio }">
            <template v-if="editingId === row.id">
              <el-input v-model="editForm.name" size="small" />
            </template>
            <template v-else>
              <span class="portfolio-name">{{ row.name }}</span>
            </template>
          </template>
        </el-table-column>
        <el-table-column label="初始资金" min-width="160">
          <template #default="{ row }: { row: Portfolio }">
            <template v-if="editingId === row.id">
              <el-input v-model="editForm.initial_cash" size="small" />
            </template>
            <template v-else>
              <span class="mono">{{ fmtCash(row.initial_cash) }}</span>
            </template>
          </template>
        </el-table-column>
        <el-table-column label="创建时间" min-width="180">
          <template #default="{ row }: { row: Portfolio }">
            <span class="muted">{{ row.created_at?.replace('T', ' ').slice(0, 19) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="200" align="right">
          <template #default="{ row }: { row: Portfolio }">
            <template v-if="editingId === row.id">
              <el-button size="small" type="primary" @click="submitEdit">保存</el-button>
              <el-button size="small" @click="cancelEdit">取消</el-button>
            </template>
            <template v-else>
              <el-button size="small" @click="startEdit(row)">编辑</el-button>
              <el-button size="small" type="danger" @click="removePortfolio(row)">删除</el-button>
            </template>
          </template>
        </el-table-column>
      </el-table>
    </section>

    <!-- 新建组合 dialog -->
    <el-dialog v-model="showCreate" title="新建组合" width="420px" :close-on-click-modal="false">
      <el-form label-position="top">
        <el-form-item label="组合名（1-64 字符）" required>
          <el-input v-model="createForm.name" placeholder="e.g. 模拟盘" maxlength="64" />
        </el-form-item>
        <el-form-item label="初始资金（元，最多 4 位小数）" required>
          <el-input v-model="createForm.initial_cash" placeholder="100000" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showCreate = false">取消</el-button>
        <el-button type="primary" :loading="store.loading" @click="submitCreate">创建</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.page {
  padding: var(--space-5) var(--space-6);
  max-width: var(--content-max-width);
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--space-4) var(--space-5);
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
}
.page-title {
  font-size: var(--font-2xl);
  font-weight: 600;
  margin: 0 0 4px;
}
.muted {
  color: var(--text-secondary);
  font-size: var(--font-sm);
  margin: 0;
}
.mono {
  font-family: var(--font-mono);
  font-variant-numeric: tabular-nums;
}
.portfolio-name {
  font-weight: 500;
  color: var(--text-primary);
}

.err-banner {
  padding: var(--space-3) var(--space-4);
  background: rgba(246, 70, 93, 0.1);
  border: 1px solid rgba(246, 70, 93, 0.3);
  border-radius: var(--radius-sm);
  color: var(--up);
  font-size: var(--font-sm);
}

.panel {
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  padding: var(--space-4) var(--space-2);
}
.empty-panel {
  text-align: center;
  padding: var(--space-10) var(--space-5);
}
.empty-icon {
  font-size: 64px;
  margin-bottom: var(--space-4);
  opacity: 0.6;
}
.empty-title {
  font-size: var(--font-xl);
  font-weight: 600;
  color: var(--text-primary);
  margin-bottom: var(--space-3);
}
.empty-desc {
  font-size: var(--font-sm);
  color: var(--text-secondary);
  line-height: 1.8;
  max-width: 480px;
  margin: 0 auto;
}
</style>
