import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/dist/locale/zh-cn.mjs'
import 'element-plus/dist/index.css'

// 自定义样式：design tokens → theme variants → 全局样式
// tokens 在前（提供 :root 暗色默认值作为 base）
// dark / light 在后（按 data-theme 属性激活对应覆盖）
import './assets/styles/tokens.css'
import './assets/styles/dark.css'
import './assets/styles/light.css'

import App from './App.vue'
import router from './router'
import { useThemeStore } from './stores/theme'
import { bindRouter } from './api/http'
import './style.css'

const app = createApp(App)
const pinia = createPinia()

app.use(pinia)
// G15.4：在 router 之前触发 theme store 初始化，让 [data-theme] 立即生效。
// index.html 头部已有内联脚本防 FOUC，store 这次再设一次是 idempotent。
useThemeStore()

app.use(router)
// G7.1：把 router 绑到 http.ts，让 401 拦截器能 redirect /login
bindRouter(router)

app.use(ElementPlus, { locale: zhCn })

app.mount('#app')
