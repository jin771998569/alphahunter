// 测试全局 setup
// - 把 el-* / El* 视为自定义元素，避免 VTU 报"未注册组件"警告
// - 单元测试不关心样式/交互，不需要 ElementPlus 真实注册
import { config } from '@vue/test-utils'

config.global.config.compilerOptions = {
  ...(config.global.config.compilerOptions ?? {}),
  isCustomElement: (tag: string) => tag.startsWith('el-') || tag.startsWith('El'),
}
