import { describe, expect, it } from 'vitest'

describe('test environment', () => {
  it('binds jsdom localStorage to globalThis', () => {
    expect(globalThis.localStorage).toBe(window.localStorage)

    localStorage.setItem('g16-probe', 'ok')
    expect(localStorage.getItem('g16-probe')).toBe('ok')
    localStorage.removeItem('g16-probe')
  })
})
