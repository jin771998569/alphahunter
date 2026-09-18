<script setup lang="ts">
import { useRouter } from 'vue-router'

const router = useRouter()
</script>

<template>
  <div class="not-found">
    <div class="nf-bg" />
    <div class="nf-card">
      <div class="nf-code">
        404
      </div>
      <div class="nf-title">
        页面不存在
      </div>
      <div class="nf-sub">
        你访问的地址没找到 · 检查一下 URL？
      </div>
      <div class="nf-actions">
        <el-button
          type="primary"
          @click="router.push('/')"
        >
          回到首页
        </el-button>
        <el-button @click="router.back()">
          返回上一页
        </el-button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.not-found {
  min-height: 60vh;
  display: flex;
  align-items: center;
  justify-content: center;
  position: relative;
  padding: var(--space-6);
}
.nf-bg {
  position: absolute;
  inset: 0;
  background: radial-gradient(circle at center, var(--brand-soft) 0%, transparent 60%);
  pointer-events: none;
}
.nf-card {
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  padding: var(--space-10) var(--space-8);
  text-align: center;
  position: relative;
  z-index: 1;
  box-shadow: var(--shadow-lg);
  min-width: 360px;
}
.nf-code {
  font-size: 96px;
  font-weight: 700;
  line-height: 1;
  letter-spacing: -3px;
  background: linear-gradient(135deg, var(--up) 0%, var(--brand) 100%);
  -webkit-background-clip: text;
  background-clip: text;
  -webkit-text-fill-color: transparent;
  margin-bottom: var(--space-3);
  font-family: var(--font-mono);
}
.nf-title {
  font-size: var(--font-xl);
  font-weight: 600;
  color: var(--text-primary);
  margin-bottom: var(--space-2);
}
.nf-sub {
  font-size: var(--font-sm);
  color: var(--text-secondary);
  margin-bottom: var(--space-5);
}
.nf-actions {
  display: flex;
  gap: var(--space-3);
  justify-content: center;
}
</style>
