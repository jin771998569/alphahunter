<script setup lang="ts">
import { useRoute } from 'vue-router'
import { computed } from 'vue'

const route = useRoute()
const code = computed(() => (route.params.code as string) || '')
</script>

<template>
  <div>
    <h2>个股详情 {{ code ? `· ${code}` : '' }}</h2>
    <p class="lead">Phase 3 起：K 线 / 技术指标 / 基本面 / 预测卡片</p>
    <el-empty description="占位页，等待 Phase 3 填充" />
  </div>
</template>

<style scoped>
.lead {
  color: var(--el-text-color-secondary);
}
</style>
