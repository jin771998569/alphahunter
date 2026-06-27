<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'

import { fetchIndustryStocks, type IndustryStock } from '@/api/fundamental'
import { useMarketStore } from '@/stores/market'

const route = useRoute()
const store = useMarketStore()

const industryCode = ref<string>(
  (route.params.code as string) || 'BK0446'
)

const peerStocks = ref<IndustryStock[]>([])
const loading = ref(false)
const error = ref<string | null>(null)

async function load() {
  loading.value = true
  error.value = null
  try {
    const resp = await fetchIndustryStocks(industryCode.value, 50)
    peerStocks.value = resp.items
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

watch(industryCode, load)
onMounted(async () => {
  await store.loadSectors(2)
  await load()
})

const sectorName = computed(() => {
  const s = store.sectors.find((s) => s.code === industryCode.value)
  return s?.name ?? industryCode.value
})
</script>

<template>
  <div>
    <h2>行业分析 · {{ sectorName }}</h2>
    <p class="lead">
      行业成分股：同 industry 字符串匹配。涨跌榜 / 资金流入 / 龙头股识别
      留到 Phase 5 补全。
    </p>

    <el-card class="bar">
      <el-input v-model="industryCode" placeholder="行业代码 e.g. BK0446" style="width: 200px" />
      <el-button type="primary" :loading="loading" @click="load">查询</el-button>
    </el-card>

    <el-alert v-if="error" type="error" :title="error" show-icon :closable="false" />

    <el-table v-if="peerStocks.length > 0" :data="peerStocks" stripe class="section">
      <el-table-column prop="ts_code" label="代码" width="120" />
      <el-table-column prop="name" label="名称" />
      <el-table-column prop="market" label="市场" width="80" />
    </el-table>

    <el-card class="section">
      <template #header>板块列表（用于切换）</template>
      <el-table :data="store.sectors.slice(0, 30)" size="small" max-height="400">
        <el-table-column prop="code" label="代码" width="120" />
        <el-table-column prop="name" label="名称" />
        <el-table-column prop="level" label="层级" width="60" />
        <el-table-column prop="parent_code" label="父级" width="120" />
      </el-table>
    </el-card>
  </div>
</template>

<style scoped>
.lead {
  color: var(--el-text-color-secondary);
}
.bar {
  margin: 16px 0;
  display: flex;
  gap: 12px;
  align-items: center;
}
.section {
  margin-top: 16px;
}
</style>
