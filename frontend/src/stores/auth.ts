import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

import { login as apiLogin, signup as apiSignup, me as apiMe, type UserInfo } from '@/api/auth'

const TOKEN_KEY = 'alphahunter.token'
const USER_KEY = 'alphahunter.user'

function readStoredToken(): string | null {
  if (typeof localStorage === 'undefined') return null
  return localStorage.getItem(TOKEN_KEY)
}
function readStoredUser(): UserInfo | null {
  if (typeof localStorage === 'undefined') return null
  const raw = localStorage.getItem(USER_KEY)
  if (!raw) return null
  try {
    return JSON.parse(raw) as UserInfo
  } catch {
    return null
  }
}

/** 鉴权状态（Phase G7.1 用户系统）。 */
export const useAuthStore = defineStore('auth', () => {
  const token = ref<string | null>(readStoredToken())
  const user = ref<UserInfo | null>(readStoredUser())

  const isAuthenticated = computed(() => !!token.value)

  function setSession(t: string, u: UserInfo) {
    token.value = t
    user.value = u
    try {
      localStorage.setItem(TOKEN_KEY, t)
      localStorage.setItem(USER_KEY, JSON.stringify(u))
    } catch {
      // localStorage 不可用（隐私模式 / quota）— session 内仍生效
    }
  }

  function clear() {
    token.value = null
    user.value = null
    try {
      localStorage.removeItem(TOKEN_KEY)
      localStorage.removeItem(USER_KEY)
    } catch {
      // ignore
    }
  }

  /** 用 username/password 登录，成功后 setSession。 */
  async function login(username: string, password: string): Promise<void> {
    const resp = await apiLogin({ username, password })
    setSession(resp.token, { id: resp.user_id, username, is_active: 1, created_at: '' })
  }

  /** 用 username/email/password 注册，成功后 setSession。 */
  async function signup(username: string, password: string, email?: string): Promise<void> {
    const resp = await apiSignup({ username, password, email })
    setSession(resp.token, { id: resp.user_id, username, is_active: 1, created_at: '' })
  }

  /** 调 /auth/me 拿最新 user 信息，401 → clear session。 */
  async function refresh(): Promise<void> {
    if (!token.value) return
    try {
      const u = await apiMe()
      user.value = u
      try {
        localStorage.setItem(USER_KEY, JSON.stringify(u))
      } catch {
        // ignore
      }
    } catch {
      // 401 / network error → 清 session
      clear()
    }
  }

  return { token, user, isAuthenticated, login, signup, refresh, clear, setSession }
})
