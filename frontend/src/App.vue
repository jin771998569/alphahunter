<script setup lang="ts">
import { RouterView, useRoute } from 'vue-router'
import { computed, ref } from 'vue'
import { useThemeStore } from '@/stores/theme'
import { useAuthStore } from '@/stores/auth'
import { storeToRefs } from 'pinia'

const route = useRoute()
const auth = useAuthStore()

// 智能情报台导航：按工作流分组，保持 path 与既有路由兼容。
const navGroups = [
  {
    label: '市场',
    items: [
      { path: '/', label: '行情看板', icon: '◆' },
      { path: '/stocks', label: '个股', icon: '◇' },
      { path: '/industry', label: '行业', icon: '▤' },
      { path: '/news', label: '资讯', icon: '▥' },
      { path: '/top-list', label: '龙虎榜', icon: '↗' },
      { path: '/zt-pool', label: '涨停池', icon: '△' },
    ],
  },
  {
    label: '研究',
    items: [
      { path: '/financial', label: '基本面', icon: '◉' },
      { path: '/tech', label: '技术分析', icon: '⌁' },
      { path: '/forecast', label: '预测', icon: '◈' },
      { path: '/ai-pick', label: 'AI 选股', icon: '✦' },
      { path: '/screener', label: '筛选工作台', icon: '◎' },
      { path: '/analyses', label: '分析报告', icon: '▧' },
      { path: '/agent', label: '策略问股', icon: '◊' },
    ],
  },
  {
    label: '组合',
    items: [
      { path: '/portfolio', label: '投资组合', icon: '◧' },
      { path: '/paper-trade', label: '模拟盘', icon: '◎' },
      { path: '/backtest', label: '回测', icon: '▦' },
    ],
  },
  {
    label: '系统',
    items: [
      { path: '/scheduler', label: '调度', icon: '⏱' },
      { path: '/about', label: '关于', icon: '○' },
    ],
  },
]

const activePath = computed(() => route.path)
const collapsed = ref(false)

function toggleSidebar() {
  collapsed.value = !collapsed.value
}

// G15.4：主题切换。太阳=当前是暗色（点 → 切浅色），月亮=当前是浅色（点 → 切暗色）
const themeStore = useThemeStore()
const { resolved: resolvedTheme } = storeToRefs(themeStore)
const isDark = computed(() => resolvedTheme.value === 'dark')
</script>

<template>
  <div
    class="layout"
    :class="{ 'sidebar-collapsed': collapsed }"
  >
    <!-- 左侧栏（TradingView 风格） -->
    <aside class="sidebar">
      <button
        class="brand"
        type="button"
        aria-label="折叠或展开导航"
        @click="toggleSidebar"
      >
        <div class="brand-mark">
          α
        </div>
        <span
          v-if="!collapsed"
          class="brand-text"
        >alphahunter</span>
      </button>

      <nav class="nav">
        <div
          v-for="group in navGroups"
          :key="group.label"
          class="nav-group"
        >
          <div
            v-if="!collapsed"
            class="nav-group-label"
          >
            {{ group.label }}
          </div>
          <RouterLink
            v-for="item in group.items"
            :key="item.path"
            :to="item.path"
            class="nav-item"
            :class="{ active: activePath === item.path || (item.path !== '/' && activePath.startsWith(item.path)) }"
            :aria-current="activePath === item.path || (item.path !== '/' && activePath.startsWith(item.path)) ? 'page' : undefined"
          >
            <span class="nav-icon">{{ item.icon }}</span>
            <span
              v-if="!collapsed"
              class="nav-label"
            >{{ item.label }}</span>
          </RouterLink>
        </div>
      </nav>

      <div class="sidebar-bottom">
        <button
          class="theme-toggle"
          :class="{ 'is-collapsed': collapsed }"
          :title="isDark ? '切换到浅色' : '切换到深色'"
          :aria-label="isDark ? '切换到浅色' : '切换到深色'"
          @click="themeStore.toggle()"
        >
          <span class="theme-icon">
            {{ isDark ? '☀' : '☾' }}
          </span>
          <span
            v-if="!collapsed"
            class="theme-label"
          >
            {{ isDark ? '浅色' : '深色' }}
          </span>
        </button>

        <button
          v-if="auth.isAuthenticated"
          class="theme-toggle"
          :class="{ 'is-collapsed': collapsed }"
          title="退出登录"
          aria-label="退出登录"
          data-test="logout-btn"
          @click="auth.clear()"
        >
          <span class="theme-icon">⏻</span>
          <span
            v-if="!collapsed"
            class="theme-label"
          >
            {{ auth.user?.username || '退出' }}
          </span>
        </button>

        <div class="sidebar-footer">
          <span class="connection-status">
            <span class="connection-dot" />
            <span v-if="!collapsed">研究台在线</span>
          </span>
          <span
            v-if="!collapsed"
            class="version"
          >v0.1 · 投研辅助</span>
        </div>
      </div>
    </aside>

    <!-- 右侧主区 -->
    <main class="main">
      <RouterView />
    </main>
  </div>
</template>

<style scoped>
.layout {
  display: grid;
  grid-template-columns: var(--sidebar-width) 1fr;
  min-height: 100vh;
  transition: grid-template-columns var(--transition-base);
}
.layout.sidebar-collapsed {
  grid-template-columns: var(--sidebar-collapsed-width) 1fr;
}

.sidebar {
  background: linear-gradient(180deg, var(--surface-shell, var(--bg-secondary)) 0%, var(--bg-secondary) 100%);
  border-right: 1px solid var(--border-primary);
  display: flex;
  flex-direction: column;
  padding: var(--space-4) 0 var(--space-3);
  position: sticky;
  top: 0;
  height: 100vh;
  overflow-y: auto;
}

.brand {
  appearance: none;
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-4);
  width: 100%;
  background: transparent;
  border: 0;
  cursor: pointer;
  font: inherit;
  user-select: none;
  margin-bottom: var(--space-3);
}
.brand-mark {
  width: 34px;
  height: 34px;
  border: 1px solid rgba(53, 208, 177, 0.35);
  border-radius: 10px;
  background: linear-gradient(145deg, var(--brand-teal, var(--brand)) 0%, var(--brand-strong) 100%);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 18px;
  font-weight: 700;
  color: white;
  flex-shrink: 0;
}
.brand-text {
  color: var(--text-primary);
  font-size: var(--font-lg);
  font-weight: 700;
  letter-spacing: 0.2px;
}

.nav {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 0 var(--space-2);
}

.nav-group {
  margin-bottom: var(--space-4);
}

.nav-group-label {
  padding: 0 var(--space-3) var(--space-2);
  color: var(--text-tertiary);
  font-size: var(--font-xs);
  font-weight: 700;
  letter-spacing: 0.12em;
}

.nav-item {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-2) var(--space-3);
  border-radius: var(--radius-sm);
  color: var(--text-secondary);
  text-decoration: none;
  font-size: var(--font-md);
  transition: background var(--transition-fast), color var(--transition-fast);
  position: relative;
}
.nav-item:hover {
  background: var(--bg-tertiary);
  color: var(--text-primary);
}
.nav-item.active {
  background: var(--brand-teal-soft, var(--brand-soft));
  color: var(--brand-teal, var(--brand));
  font-weight: 650;
}
.nav-item.active::before {
  content: '';
  position: absolute;
  left: -8px;
  top: 50%;
  transform: translateY(-50%);
  width: 3px;
  height: 16px;
  background: var(--brand-teal, var(--brand));
  border-radius: 0 2px 2px 0;
}
.nav-icon {
  width: 20px;
  text-align: center;
  font-size: 14px;
  flex-shrink: 0;
}
.nav-label {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.sidebar-bottom {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  border-top: 1px solid var(--border-secondary);
}

.theme-toggle {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-2) var(--space-4);
  margin: var(--space-2) var(--space-2) 0;
  background: transparent;
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-sm);
  color: var(--text-secondary);
  font-family: inherit;
  font-size: var(--font-md);
  cursor: pointer;
  transition: background var(--transition-fast), color var(--transition-fast),
    border-color var(--transition-fast);
  user-select: none;
}
.theme-toggle:hover {
  background: var(--bg-tertiary);
  border-color: var(--border-hover);
  color: var(--text-primary);
}
.theme-toggle:active {
  background: var(--bg-elevated);
}
.theme-toggle.is-collapsed {
  justify-content: center;
  padding: var(--space-2) 0;
  margin-left: var(--space-2);
  margin-right: var(--space-2);
}
.theme-icon {
  font-size: 16px;
  width: 20px;
  text-align: center;
  flex-shrink: 0;
  color: var(--brand);
}
.theme-label {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.sidebar-footer {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding: var(--space-2) var(--space-4) var(--space-3);
  color: var(--text-tertiary);
  font-size: var(--font-xs);
}

.connection-status {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
  color: var(--text-secondary);
}

.connection-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--brand-teal, var(--brand));
  box-shadow: 0 0 0 4px var(--brand-teal-soft, var(--brand-soft));
}

.main {
  background: var(--bg-primary);
  min-height: 100vh;
  overflow-x: hidden;
}

@media (max-width: 680px) {
  .layout,
  .layout.sidebar-collapsed {
    display: flex;
    flex-direction: column;
  }

  .sidebar {
    position: sticky;
    z-index: 10;
    top: 0;
    flex-direction: row;
    align-items: center;
    width: 100%;
    height: auto;
    min-height: 58px;
    padding: var(--space-2);
    overflow-x: auto;
    overflow-y: hidden;
    background: var(--surface-shell, var(--bg-secondary));
    box-shadow: var(--shadow-md);
  }

  .brand {
    width: auto;
    flex-shrink: 0;
    padding: var(--space-2);
    margin: 0 var(--space-2) 0 0;
  }

  .brand-text,
  .nav-group-label,
  .sidebar-footer,
  .theme-label {
    display: none;
  }

  .nav {
    flex: 1;
    flex-direction: row;
    width: max-content;
    gap: var(--space-1);
    padding: 0;
  }

  .nav-group {
    display: flex;
    flex-shrink: 0;
    gap: var(--space-1);
    margin: 0;
  }

  .nav-item {
    min-height: 36px;
    padding: var(--space-2) var(--space-3);
  }

  .nav-item.active::before {
    top: auto;
    right: 50%;
    bottom: -2px;
    left: 50%;
    width: 18px;
    height: 2px;
    transform: translateX(-50%);
    border-radius: 2px 2px 0 0;
  }

  .sidebar-bottom {
    flex-shrink: 0;
    flex-direction: row;
    gap: var(--space-1);
    border-top: 0;
  }

  .theme-toggle {
    width: 36px;
    height: 36px;
    margin: 0;
    padding: 0;
    justify-content: center;
  }

  .main {
    min-width: 0;
  }
}
</style>
