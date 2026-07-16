<script setup lang="ts">
import { useRouter } from 'vue-router'

const router = useRouter()
</script>

<template>
  <div class="page">
    <header class="topbar">
      <div>
        <h1 class="page-title">
          投资组合
        </h1>
        <p class="muted">
          组合管理 · 持仓 · 成本 · 浮动盈亏 · 收益率
        </p>
      </div>
    </header>

    <section class="panel empty-panel">
      <div class="empty-icon">
        📊
      </div>
      <div class="empty-title">
        组合功能规划中
      </div>
      <p class="empty-desc">
        计划在 G16+ 实施：<br>
        · 多组合（实盘 / 模拟 / 策略 A/B） <br>
        · 持仓跟踪 + 平均成本 <br>
        · 浮动盈亏 + 已实现盈亏 <br>
        · 收益率曲线 + 风险指标（夏普 / 最大回撤）
      </p>
      <div class="empty-actions">
        <el-button @click="router.push('/backtest')">
          试一下回测
        </el-button>
        <el-button
          type="primary"
          @click="router.push('/forecast')"
        >
          看预测
        </el-button>
      </div>
    </section>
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

.panel {
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  padding: var(--space-10) var(--space-5);
}
.empty-panel {
  text-align: center;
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
  max-width: 520px;
  margin: 0 auto var(--space-5);
}
.empty-actions {
  display: flex;
  gap: var(--space-3);
  justify-content: center;
}
</style>
