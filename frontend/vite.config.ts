import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import AutoImport from 'unplugin-auto-import/vite'
import Components from 'unplugin-vue-components/vite'
import { ElementPlusResolver } from 'unplugin-vue-components/resolvers'
import { fileURLToPath, URL } from 'node:url'

// 多 worktree 并行开发时，各自的后端端口用环境变量覆盖：
//   API_PROXY_TARGET=http://localhost:8889 npm run dev
const apiTarget = process.env.API_PROXY_TARGET || 'http://localhost:8888'

export default defineConfig({
  plugins: [
    vue(),
    AutoImport({
      resolvers: [ElementPlusResolver()],
      imports: ['vue', 'vue-router', 'pinia'],
      dts: 'src/auto-imports.d.ts',
    }),
    Components({
      resolvers: [ElementPlusResolver()],
      dts: 'src/components.d.ts',
    }),
  ],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  server: {
    port: 3000,
    host: '0.0.0.0',
    proxy: {
      '/api': {
        target: apiTarget,
        changeOrigin: true,
        // G7.8 gotcha 的另一半：同源 POST 浏览器会带 Origin header，
        // dev server 端口（3001/3002…）不在后端 cors_origins 白名单里
        // 时，gin-contrib/cors 会对 POST 直接 403（GET 不带 Origin
        // 所以只有部分接口坏，很迷惑）。代理层剥掉 Origin，任何 dev
        // 端口都不再受白名单约束。
        configure: (proxy) => {
          proxy.on('proxyReq', (proxyReq) => {
            proxyReq.removeHeader('origin')
          })
        },
      },
      '/ws': {
        target: apiTarget.replace(/^http/, 'ws'),
        ws: true,
        changeOrigin: true,
      },
    },
  },
  build: {
    target: 'es2022',
    sourcemap: true,
    chunkSizeWarningLimit: 1500,
  },
})
