import { defineStore } from 'pinia'
import { ref } from 'vue'

export type Theme = 'dark' | 'light' | 'system'
export type ResolvedTheme = 'dark' | 'light'

const STORAGE_KEY = 'alphahunter.theme'

function readStored(): Theme {
  if (typeof localStorage === 'undefined') return 'system'
  const v = localStorage.getItem(STORAGE_KEY)
  if (v === 'dark' || v === 'light' || v === 'system') return v
  return 'system'
}

function systemPref(): ResolvedTheme {
  if (typeof window === 'undefined') return 'dark'
  if (typeof window.matchMedia !== 'function') return 'dark'
  return window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
}

function applyDomTheme(theme: Theme) {
  if (typeof document === 'undefined') return
  const resolved = theme === 'system' ? systemPref() : theme
  document.documentElement.setAttribute('data-theme', resolved)
  // 同步 color-scheme 给浏览器原生 UI（滚动条 / 表单控件 / 自动填充背景）
  document.documentElement.style.colorScheme = resolved
}

export const useThemeStore = defineStore('theme', () => {
  const theme = ref<Theme>(readStored())
  const resolved = ref<ResolvedTheme>(theme.value === 'system' ? systemPref() : theme.value)

  function set(next: Theme) {
    theme.value = next
    try {
      localStorage.setItem(STORAGE_KEY, next)
    } catch {
      // localStorage 不可用（隐私模式 / quota）— 静默忽略，session 内仍生效
    }
    resolved.value = next === 'system' ? systemPref() : next
    applyDomTheme(next)
  }

  function toggle() {
    // 在 dark/light 之间切换；system 视为 dark（多数 dev 默认）
    set(resolved.value === 'dark' ? 'light' : 'dark')
  }

  // 监听系统主题变化（仅 system 模式时跟随）
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    const mq = window.matchMedia('(prefers-color-scheme: light)')
    const onChange = () => {
      if (theme.value === 'system') {
        resolved.value = systemPref()
        applyDomTheme('system')
      }
    }
    if (typeof mq.addEventListener === 'function') {
      mq.addEventListener('change', onChange)
    } else {
      // Safari < 14 fallback
      mq.addListener(onChange)
    }
  }

  // 初次应用（mount 前 index.html 内联脚本已设过 data-theme，这里再覆盖一次以保持 store 同步）
  applyDomTheme(theme.value)

  return { theme, resolved, set, toggle }
})
