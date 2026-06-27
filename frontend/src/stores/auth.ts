import { defineStore } from 'pinia'
import { ref } from 'vue'

/** 鉴权状态（Phase 7 用户系统启用后填充）。 */
export const useAuthStore = defineStore('auth', () => {
  const token = ref<string | null>(null)
  const username = ref<string | null>(null)

  function setAuth(t: string, u: string) {
    token.value = t
    username.value = u
  }

  function clear() {
    token.value = null
    username.value = null
  }

  return { token, username, setAuth, clear }
})
