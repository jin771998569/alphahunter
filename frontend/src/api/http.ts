import axios, { type AxiosInstance, type AxiosRequestConfig } from 'axios'
import { ElMessage } from 'element-plus'
import { getActivePinia } from 'pinia'

import { useAuthStore } from '@/stores/auth'

const baseURL = import.meta.env.VITE_API_BASE_URL || '/api'

export const http: AxiosInstance = axios.create({
  baseURL,
  timeout: 15_000,
  headers: {
    'Content-Type': 'application/json',
  },
})

/**
 * 拿 auth token。pinia 还没 ready 时返回 null（不抛）。
 *
 * 为什么需要 defensive：
 *   - http.ts 在 main.ts 顶部就被 import（其他模块会 import 它）
 *   - Pinia 是 main.ts 后面才 `app.use(pinia)` 激活的
 *   - 早于 pinia 的 useAuthStore() 会触发 Vue 的
 *     "test inject(injectKey)! undefined" 警告 + 实际拿到 store 但
 *     状态不正确
 *   - 用 getActivePinia() gate 一下：pinia 没就绪就跳过 token 注入，
 *     请求照常发（对未鉴权接口无影响；鉴权接口少一个 header 会 401，
 *     进 response 拦截器被认作"未登录"自然处理）
 */
function tryGetToken(): string | null {
  if (!getActivePinia()) return null
  return useAuthStore().token
}

http.interceptors.request.use((config) => {
  // Phase G7.1: 从 auth store 读 token 注入 Authorization header
  const token = tryGetToken()
  if (token) {
    config.headers = config.headers ?? {}
    ;(config.headers as Record<string, string>).Authorization = `Bearer ${token}`
  }
  return config
})

// 避免循环 import：动态引用 router
let _router: { push: (path: string) => void } | null = null
export function bindRouter(r: { push: (path: string) => void }) {
  _router = r
}

http.interceptors.response.use(
  (resp) => resp,
  (error) => {
    // 401：token 无效 / 过期 → 清 session + 跳 login
    if (error?.response?.status === 401) {
      if (getActivePinia()) {
        const auth = useAuthStore()
        // 避免 /auth/login 自身的 401（密码错）也触发 redirect：检查 path
        const reqPath = error.config?.url ?? ''
        if (!reqPath.includes('/auth/login') && !reqPath.includes('/auth/signup')) {
          auth.clear()
          if (_router && window.location.pathname !== '/login') {
            _router.push('/login')
          }
        }
      }
    }
    const status = error?.response?.status
    // 404 在我们的语义里常是"暂无数据"（financial_indicator 等还没同步的
    // 表；后端用 ErrNotFound → 404 表达"该 ts_code 没记录"），不算用户错。
    // 组件自己处理"暂无数据" UI（参考 FinancialView 的 notFound 分支），
    // 拦截器不弹 ElMessage，避免 double-noise。
    if (status !== 404) {
      const msg =
        error?.response?.data?.detail ||
        error?.response?.data?.message ||
        error?.response?.data?.error ||
        error?.message ||
        '请求失败'
      ElMessage.error(msg)
    }
    return Promise.reject(error)
  },
)

export async function get<T>(url: string, config?: AxiosRequestConfig): Promise<T> {
  const resp = await http.get<T>(url, config)
  return resp.data
}

export async function post<T>(
  url: string,
  data?: unknown,
  config?: AxiosRequestConfig,
): Promise<T> {
  const resp = await http.post<T>(url, data, config)
  return resp.data
}

export async function del<T = void>(url: string, config?: AxiosRequestConfig): Promise<T> {
  const resp = await http.delete<T>(url, config)
  return resp.data
}

export async function patch<T>(
  url: string,
  data?: unknown,
  config?: AxiosRequestConfig,
): Promise<T> {
  const resp = await http.patch<T>(url, data, config)
  return resp.data
}
