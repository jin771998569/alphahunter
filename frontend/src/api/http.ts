import axios, { type AxiosInstance, type AxiosRequestConfig } from 'axios'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '@/stores/auth'

const baseURL = import.meta.env.VITE_API_BASE_URL || '/api'

export const http: AxiosInstance = axios.create({
  baseURL,
  timeout: 15_000,
  headers: {
    'Content-Type': 'application/json',
  },
})

http.interceptors.request.use((config) => {
  // Phase G7.1: 从 auth store 读 token 注入 Authorization header
  const token = useAuthStore().token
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
    const msg =
      error?.response?.data?.detail ||
      error?.response?.data?.message ||
      error?.response?.data?.error ||
      error?.message ||
      '请求失败'
    ElMessage.error(msg)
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
