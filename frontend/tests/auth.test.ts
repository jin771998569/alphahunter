import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useAuthStore } from '@/stores/auth'
import * as authApi from '@/api/auth'

// 强制 localStorage 干净
beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
  vi.restoreAllMocks()
})

describe('useAuthStore', () => {
  it('starts unauthenticated when no token in localStorage', () => {
    const auth = useAuthStore()
    expect(auth.isAuthenticated).toBe(false)
    expect(auth.token).toBe(null)
    expect(auth.user).toBe(null)
  })

  it('hydrates from localStorage when token is present', () => {
    localStorage.setItem('alphahunter.token', 'cached-jwt')
    localStorage.setItem(
      'alphahunter.user',
      JSON.stringify({ id: 7, username: 'cached', is_active: 1, created_at: '' })
    )
    const auth = useAuthStore()
    expect(auth.isAuthenticated).toBe(true)
    expect(auth.token).toBe('cached-jwt')
    expect(auth.user?.id).toBe(7)
    expect(auth.user?.username).toBe('cached')
  })

  it('login() calls backend and persists session', async () => {
    const loginSpy = vi.spyOn(authApi, 'login').mockResolvedValue({
      token: 'jwt-from-server',
      user_id: 42,
    })
    const auth = useAuthStore()
    await auth.login('alice', 'secret123')

    expect(loginSpy).toHaveBeenCalledWith({ username: 'alice', password: 'secret123' })
    expect(auth.token).toBe('jwt-from-server')
    expect(auth.user?.id).toBe(42)
    expect(auth.user?.username).toBe('alice')
    expect(localStorage.getItem('alphahunter.token')).toBe('jwt-from-server')
  })

  it('signup() calls backend and persists session', async () => {
    const signupSpy = vi.spyOn(authApi, 'signup').mockResolvedValue({
      token: 'new-jwt',
      user_id: 100,
    })
    const auth = useAuthStore()
    await auth.signup('bob', 'secret123', 'bob@example.com')

    expect(signupSpy).toHaveBeenCalledWith({
      username: 'bob',
      password: 'secret123',
      email: 'bob@example.com',
    })
    expect(auth.token).toBe('new-jwt')
    expect(auth.user?.username).toBe('bob')
  })

  it('signup() omits email when not provided', async () => {
    const signupSpy = vi.spyOn(authApi, 'signup').mockResolvedValue({
      token: 'new-jwt',
      user_id: 100,
    })
    const auth = useAuthStore()
    await auth.signup('bob', 'secret123')

    expect(signupSpy).toHaveBeenCalledWith({
      username: 'bob',
      password: 'secret123',
      email: undefined,
    })
  })

  it('clear() removes token + user from store and localStorage', () => {
    localStorage.setItem('alphahunter.token', 'jwt')
    localStorage.setItem('alphahunter.user', JSON.stringify({ id: 1, username: 'x' }))
    const auth = useAuthStore()
    expect(auth.isAuthenticated).toBe(true)

    auth.clear()

    expect(auth.isAuthenticated).toBe(false)
    expect(auth.token).toBe(null)
    expect(auth.user).toBe(null)
    expect(localStorage.getItem('alphahunter.token')).toBe(null)
    expect(localStorage.getItem('alphahunter.user')).toBe(null)
  })

  it('refresh() updates user from /auth/me', async () => {
    localStorage.setItem('alphahunter.token', 'jwt')
    const auth = useAuthStore()
    const meSpy = vi.spyOn(authApi, 'me').mockResolvedValue({
      id: 1,
      username: 'alice',
      email: 'alice@example.com',
      is_active: 1,
      created_at: '2026-01-01T00:00:00Z',
    })

    await auth.refresh()

    expect(meSpy).toHaveBeenCalled()
    expect(auth.user?.email).toBe('alice@example.com')
  })

  it('refresh() with no token is a no-op (does not call /auth/me)', async () => {
    const auth = useAuthStore()
    const meSpy = vi.spyOn(authApi, 'me')

    await auth.refresh()

    expect(meSpy).not.toHaveBeenCalled()
  })

  it('refresh() clears session when /auth/me fails', async () => {
    localStorage.setItem('alphahunter.token', 'expired-jwt')
    localStorage.setItem('alphahunter.user', JSON.stringify({ id: 1, username: 'x' }))
    const auth = useAuthStore()
    vi.spyOn(authApi, 'me').mockRejectedValue(new Error('401'))

    await auth.refresh()

    expect(auth.isAuthenticated).toBe(false)
    expect(localStorage.getItem('alphahunter.token')).toBe(null)
  })
})
