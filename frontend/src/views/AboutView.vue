<script setup lang="ts">
</script>

<template>
  <div>
    <h2>关于 alphahunter</h2>
    <p>个人量化研究 + 投研辅助系统。Phase 0 脚手架。</p>
    <el-descriptions :column="1" border>
      <el-descriptions-item label="前端">Vue 3.5 + TypeScript 5 + Vite 6 + Pinia + Element Plus</el-descriptions-item>
      <el-descriptions-item label="后端">Python 3.14 + FastAPI + SQLAlchemy 2.0 async</el-descriptions-item>
      <el-descriptions-item label="数据源">akshare / tushare</el-descriptions-item>
      <el-descriptions-item label="设计文档">
        <a href="/ARCHITECTURE.md" target="_blank">docs/ARCHITECTURE.md</a>
      </el-descriptions-item>
    </el-descriptions>
  </div>
</template>
