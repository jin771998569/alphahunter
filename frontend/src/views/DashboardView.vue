<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'

import { useMarketStore } from '@/stores/market'

const store = useMarketStore()

const newCode = ref('')

onMounted(async () => {
  await Promise.all([store.loadIndices(), store.loadSectors(2)])
  // 默认自选：贵州茅台 + 平安银行 + 沪深 300 + 半导体板块
  store.setWatchCodes(['600519.SH', '000001.SZ', '000300.SH', 'BK0481'])
  await store.refreshRealtime()
})

const quoteRows = computed(() => {
  return store.watchCodes.map((code) => {
    const q = store.quotes[code]
    return {
      code,
      name:
        store.indices.find((i) => i.ts_code === code)?.name ??
        store.sectors.find((s) => s.code === code)?.name ??
        code,
      price: q?.price,
      changePct: q?.change_pct,
      preClose: q?.pre_close,
      open: q?.open,
      high: q?.high,
      low: q?.low,
      source: q?.source ?? '—',
      snapshotTime: q?.snapshot_time,
    }
  })
})

function addCode() {
  const code = newCode.value.trim()
  if (!code) return
  if (store.watchCodes.includes(code)) return
  store.setWatchCodes([...store.watchCodes, code])
  newCode.value = ''
  void store.refreshRealtime()
}

function removeCode(code: string) {
  store.setWatchCodes(store.watchCodes.filter((c) => c !== code))
  void store.refreshRealtime()
}

async function refresh() {
  await store.refreshRealtime()
}
</script>

<template>
  <div>
    <h2>行情看板</h2>
    <p class="lead">
      Phase 2: 自选股实时报价 + 指数 / 板块列表。后端通过 Redis 3s TTL 缓存，akshare 兜底。
    </p>

    <el-row :gutter="16" class="meta">
      <el-col :span="8">
        <el-card>
          <template #header>自选股报价</template>
          <el-tag v-if="store.quotesUpdatedAt" type="info" size="small">
            更新于 {{ new Date(store.quotesUpdatedAt).toLocaleTimeString() }}
          </el-tag>
          <el-button
            size="small"
            :loading="store.loading"
            @click="refresh"
          >
            刷新
          </el-button>
        </el-card>
      </el-col>
      <el-col :span="8">
        <el-card>
          <template #header>指数 ({{ store.indices.length }})</template>
          数据源：index_basic 表
        </el-card>
      </el-col>
      <el-col :span="8">
        <el-card>
          <template #header>板块 ({{ store.sectors.length }})</template>
          数据源：industry 表（L2）
        </el-card>
      </el-col>
    </el-row>

    <el-card class="section">
      <template #header>
        <div class="card-header">
          <span>自选股实时报价</span>
          <el-input
            v-model="newCode"
            placeholder="ts_code e.g. 600519.SH"
            size="small"
            style="width: 240px; margin-right: 8px"
            @keyup.enter="addCode"
          />
          <el-button size="small" type="primary" @click="addCode">
            添加
          </el-button>
        </div>
      </template>

      <el-table :data="quoteRows" stripe>
        <el-table-column prop="code" label="代码" width="120" />
        <el-table-column prop="name" label="名称" />
        <el-table-column label="现价" width="100">
          <template #default="{ row }">
            {{ row.price ?? '—' }}
          </template>
        </el-table-column>
        <el-table-column label="涨跌%" width="100">
          <template #default="{ row }">
            <span
              v-if="row.changePct != null"
              :style="{ color: row.changePct >= 0 ? '#f56c6c' : '#67c23a' }"
            >
              {{ row.changePct.toFixed(2) }}%
            </span>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column label="今开" width="90">
          <template #default="{ row }">{{ row.open ?? '—' }}</template>
        </el-table-column>
        <el-table-column label="最高" width="90">
          <template #default="{ row }">{{ row.high ?? '—' }}</template>
        </el-table-column>
        <el-table-column label="最低" width="90">
          <template #default="{ row }">{{ row.low ?? '—' }}</template>
        </el-table-column>
        <el-table-column label="数据源" width="100">
          <template #default="{ row }">
            <el-tag size="small">{{ row.source }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="80">
          <template #default="{ row }">
            <el-button size="small" link @click="removeCode(row.code)">
              移除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-row :gutter="16" class="section">
      <el-col :span="12">
        <el-card>
          <template #header>指数列表</template>
          <el-table :data="store.indices.slice(0, 10)" size="small" max-height="400">
            <el-table-column prop="ts_code" label="代码" width="110" />
            <el-table-column prop="name" label="名称" />
            <el-table-column prop="market" label="市场" width="70" />
            <el-table-column prop="publisher" label="发布方" width="100" />
          </el-table>
        </el-card>
      </el-col>
      <el-col :span="12">
        <el-card>
          <template #header>板块列表</template>
          <el-table :data="store.sectors.slice(0, 10)" size="small" max-height="400">
            <el-table-column prop="code" label="代码" width="120" />
            <el-table-column prop="name" label="名称" />
            <el-table-column prop="level" label="层级" width="60" />
            <el-table-column prop="parent_code" label="父级" width="120" />
          </el-table>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<style scoped>
.lead {
  color: var(--el-text-color-secondary);
}
.meta {
  margin-bottom: 16px;
}
.section {
  margin-top: 16px;
}
.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
</style>
