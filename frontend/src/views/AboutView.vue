<script setup lang="ts">
const stack = [
  { layer: '前端', items: 'Vue 3.5 + TypeScript 5 + Vite 6 + Pinia + Element Plus + ECharts' },
  { layer: '后端', items: 'Go 1.22+ + Gin + GORM + Viper + Zap + robfig/cron' },
  { layer: '数据源', items: 'Tencent / BaoStock / AkShare / openai_compatible LLM' },
  { layer: '基础设施', items: 'MySQL 8 / Redis 7 / Prometheus / Alertmanager / Grafana' },
  { layer: '部署', items: 'docker compose (Go era) · TLS · 多副本 backend' },
]

const roadmap = [
  { version: 'G0–G3', desc: '脚手架 + 调度器 + 数据接入' },
  { version: 'G4–G7', desc: '行情 / 基本面 / 技术分析 / 用户' },
  { version: 'G8–G11', desc: 'Docker 化 + 分析 / agent / 信号' },
  { version: 'G12–G13.5', desc: '多源聚合 + 预测 + WebSocket + 回测' },
  { version: 'G13.6+', desc: 'Prometheus 监控 + WS pub/sub + jobs 锁 + 多副本' },
  { version: 'G15+', desc: '前端 TradingView 暗色 + 设计系统' },
]
</script>

<template>
  <div class="page page-shell">
    <header class="topbar">
      <div>
        <div class="hero-eyebrow">SYSTEM CONTROL</div>
        <h1 class="page-title">
          关于 alphahunter
        </h1>
        <p class="muted">
          个人量化研究 + 投研辅助系统 · Go 时代（G3+）
        </p>
      </div>
      <a
        href="https://github.com"
        target="_blank"
        rel="noopener"
        class="muted link"
      >
        源码 →
      </a>
    </header>

    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          技术栈
        </h2>
      </div>
      <div class="stack-list">
        <div
          v-for="s in stack"
          :key="s.layer"
          class="stack-row"
        >
          <div class="stack-layer">
            {{ s.layer }}
          </div>
          <div class="stack-items">
            {{ s.items }}
          </div>
        </div>
      </div>
    </section>

    <section class="panel">
      <div class="panel-head">
        <h2 class="panel-title">
          路线图
        </h2>
        <span class="muted">G0 → G15+</span>
      </div>
      <div class="roadmap">
        <div
          v-for="(r, i) in roadmap"
          :key="r.version"
          class="roadmap-item"
        >
          <div class="roadmap-step">
            #{{ i + 1 }}
          </div>
          <div class="roadmap-version mono">
            {{ r.version }}
          </div>
          <div class="roadmap-desc">
            {{ r.desc }}
          </div>
        </div>
      </div>
    </section>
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
.link {
  font-size: var(--font-sm);
  color: var(--brand);
}

.panel {
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  overflow: hidden;
}
.panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--space-3) var(--space-5);
  border-bottom: 1px solid var(--border-secondary);
}
.panel-title {
  font-size: var(--font-md);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0;
}

.stack-list {
  display: flex;
  flex-direction: column;
}
.stack-row {
  display: grid;
  grid-template-columns: 100px 1fr;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-5);
  border-bottom: 1px solid var(--border-secondary);
}
.stack-row:last-child {
  border-bottom: none;
}
.stack-layer {
  font-size: var(--font-sm);
  color: var(--text-secondary);
  font-weight: 500;
}
.stack-items {
  font-size: var(--font-sm);
  color: var(--text-primary);
}

.roadmap {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 1px;
  background: var(--border-secondary);
}
.roadmap-item {
  background: var(--bg-secondary);
  padding: var(--space-3) var(--space-4);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.roadmap-step {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}
.roadmap-version {
  font-size: var(--font-md);
  color: var(--brand);
  font-weight: 500;
}
.roadmap-desc {
  font-size: var(--font-sm);
  color: var(--text-primary);
}
</style>
