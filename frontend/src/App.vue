<script setup lang="ts">
import { RouterView } from 'vue-router'
import { ref } from 'vue'

const activeIndex = ref('/')
</script>

<template>
  <el-container class="layout">
    <el-header class="header">
      <div class="brand">alphahunter</div>
      <el-menu
        :default-active="activeIndex"
        mode="horizontal"
        :ellipsis="false"
        router
        @select="(idx: string) => (activeIndex = idx)"
      >
        <el-menu-item index="/">看板</el-menu-item>
        <el-menu-item index="/stocks">个股</el-menu-item>
        <el-menu-item index="/financial">基本面</el-menu-item>
        <el-menu-item index="/industry">行业</el-menu-item>
        <el-menu-item index="/forecast">预测</el-menu-item>
        <el-menu-item index="/portfolio">组合</el-menu-item>
        <el-menu-item index="/backtest">回测</el-menu-item>
        <el-menu-item index="/about">关于</el-menu-item>
      </el-menu>
    </el-header>

    <el-main class="main">
      <RouterView />
    </el-main>

    <el-footer class="footer">alphahunter · 量化研究投研辅助系统</el-footer>
  </el-container>
</template>

<style scoped>
.layout {
  min-height: 100vh;
}

.header {
  display: flex;
  align-items: center;
  gap: 32px;
  border-bottom: 1px solid var(--el-border-color);
}

.brand {
  font-size: 20px;
  font-weight: 600;
  letter-spacing: 0.5px;
}

.main {
  padding: 24px;
  max-width: 1440px;
  margin: 0 auto;
  width: 100%;
}

.footer {
  text-align: center;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
</style>
