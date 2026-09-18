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

// G24.4: single-flight 会话复核。此前任意一个接口 401 就立刻清
// session 踢回 /login，太激进——G24.2/G24.3 两次"路由挂错组，带
// 有效 token 也 401"的后端 bug 都被放大成"用户莫名被登出"。现在
// 401 先探测 /auth/me：token 真失效才丢会话跳登录；token 仍有效
// 视为单点故障，用户留在当前页，只报该接口的错误。
let _verifyInFlight: Promise<void> | null = null
function verifyThenMaybeKick() {
  if (getActivePinia()) {
    const auth = useAuthStore()
    if (!_verifyInFlight) {
      _verifyInFlight = auth
        .refresh()
        .catch(() => {})
        .finally(() => {
          _verifyInFlight = null
        })
    }
    void _verifyInFlight.then(() => {
      if (!auth.isAuthenticated && _router && window.location.pathname !== '/login') {
        _router.push('/login')
      }
    })
  }
}

http.interceptors.response.use(
  (resp) => resp,
  (error) => {
    const status = error?.response?.status
    const reqPath = error.config?.url ?? ''
    // 401：先区分"会话真失效"和"个别接口坏掉"（见 verifyThenMaybeKick）
    if (status === 401) {
      const isAuthPath =
        reqPath.includes('/auth/login') ||
        reqPath.includes('/auth/signup') ||
        reqPath.includes('/auth/me')
      if (!isAuthPath && getActivePinia()) {
        verifyThenMaybeKick()
      }
    }
    // 静默的状态码 / 端点组合：这些是"暂无数据"语义，不是用户错。
    //   - 404 全局：financial_indicator 等表为空 / 该 ts_code 没记录
    //   - 502 / 400 on /v1/stocks/.../kline：板块代码（BK 前缀）或源
    //     数据故障 — sparkline 静默给空数组即可，UI 会显示空白
    //   - 400 on /v1/stocks/.../kline：validateTsCode 拒 BK 前缀也是
    //     expected，DashboardView 主动过滤了，但兜底这里再静默一次
    const isKline = reqPath.includes('/kline')
    const isSilent = status === 404 || ((status === 502 || status === 400) && isKline)
    if (!isSilent) {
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

export async function put<T>(
  url: string,
  data?: unknown,
  config?: AxiosRequestConfig,
): Promise<T> {
  const resp = await http.put<T>(url, data, config)
  return resp.data
}
