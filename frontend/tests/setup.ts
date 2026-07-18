// 测试全局 setup
// - 把 el-* / El* 视为自定义元素，避免 VTU 报"未注册组件"警告
// - 单元测试不关心样式/交互，不需要 ElementPlus 真实注册
import { config } from '@vue/test-utils'

function createMemoryStorage(): Storage {
  const entries = new Map<string, string>()

  return {
    get length() {
      return entries.size
    },
    clear() {
      entries.clear()
    },
    getItem(key: string) {
      return entries.get(String(key)) ?? null
    },
    key(index: number) {
      return [...entries.keys()][index] ?? null
    },
    removeItem(key: string) {
      entries.delete(String(key))
    },
    setItem(key: string, value: string) {
      entries.set(String(key), String(value))
    },
  }
}

Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: createMemoryStorage(),
})
Object.defineProperty(globalThis, 'sessionStorage', {
  configurable: true,
  value: createMemoryStorage(),
})

config.global.config.compilerOptions = {
  ...(config.global.config.compilerOptions ?? {}),
  isCustomElement: (tag: string) => tag.startsWith('el-') || tag.startsWith('El'),
}
