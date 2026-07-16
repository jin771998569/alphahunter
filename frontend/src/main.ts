import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/dist/locale/zh-cn.mjs'
import 'element-plus/dist/index.css'

// 自定义样式：design tokens（必须在 dark.css 之前以便变量可被覆盖）
import './assets/styles/tokens.css'
import './assets/styles/dark.css'

import App from './App.vue'
import router from './router'
import './style.css'

const app = createApp(App)

// G15：暗色主题默认开启（行业参考：TradingView / 雪球暗 / 东方财富暗）
// 想切浅色：注释掉下面这行 html.dark 的添加；或者未来加 light.css 切换
document.documentElement.classList.add('dark')

app.use(createPinia())
app.use(router)
app.use(ElementPlus, { locale: zhCn })

app.mount('#app')
