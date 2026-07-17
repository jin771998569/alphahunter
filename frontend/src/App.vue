<script setup lang="ts">
import { RouterView, useRoute } from 'vue-router'
import { computed, ref } from 'vue'
import { useThemeStore } from '@/stores/theme'
import { useAuthStore } from '@/stores/auth'
import { storeToRefs } from 'pinia'

const route = useRoute()
const auth = useAuthStore()

// TradingView 风格左侧导航：symbol icon + 文字
const navItems = [
  { path: '/', label: '看板', icon: '◆' },
  { path: '/stocks', label: '个股', icon: '◇' },
  { path: '/financial', label: '基本面', icon: '◉' },
  { path: '/industry', label: '行业', icon: '▤' },
  { path: '/forecast', label: '预测', icon: '◈' },
  { path: '/portfolio', label: '组合', icon: '◧' },
  { path: '/backtest', label: '回测', icon: '▦' },
  { path: '/agent', label: '策略问股', icon: '◊' },
  { path: '/scheduler', label: '调度', icon: '⏱' },
  { path: '/about', label: '关于', icon: '○' },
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
      <div
        class="brand"
        @click="toggleSidebar"
      >
        <div class="brand-mark">
          α
        </div>
        <span
          v-if="!collapsed"
          class="brand-text"
        >alphahunter</span>
      </div>

      <nav class="nav">
        <RouterLink
          v-for="item in navItems"
          :key="item.path"
          :to="item.path"
          class="nav-item"
          :class="{ active: activePath === item.path || (item.path !== '/' && activePath.startsWith(item.path)) }"
        >
          <span class="nav-icon">{{ item.icon }}</span>
          <span
            v-if="!collapsed"
            class="nav-label"
          >{{ item.label }}</span>
        </RouterLink>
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
  background: var(--bg-secondary);
  border-right: 1px solid var(--border-primary);
  display: flex;
  flex-direction: column;
  padding: var(--space-3) 0;
  position: sticky;
  top: 0;
  height: 100vh;
  overflow-y: auto;
}

.brand {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-4);
  cursor: pointer;
  user-select: none;
  margin-bottom: var(--space-3);
}
.brand-mark {
  width: 32px;
  height: 32px;
  border-radius: var(--radius-sm);
  background: linear-gradient(135deg, var(--brand) 0%, var(--up) 100%);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 18px;
  font-weight: 700;
  color: white;
  flex-shrink: 0;
}
.brand-text {
  font-size: var(--font-md);
  font-weight: 600;
  letter-spacing: 0.3px;
  color: var(--text-primary);
}

.nav {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 0 var(--space-2);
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
  background: var(--brand-soft);
  color: var(--brand);
  font-weight: 500;
}
.nav-item.active::before {
  content: '';
  position: absolute;
  left: -8px;
  top: 50%;
  transform: translateY(-50%);
  width: 3px;
  height: 16px;
  background: var(--brand);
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
  padding: var(--space-2) var(--space-4) var(--space-3);
  color: var(--text-tertiary);
  font-size: var(--font-xs);
}

.main {
  background: var(--bg-primary);
  min-height: 100vh;
  overflow-x: hidden;
}
</style>
