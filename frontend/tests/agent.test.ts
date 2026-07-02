import { describe, it, expect } from 'vitest'
import { parseMessages } from '@/api/agent'

describe('parseMessages', () => {
  it('returns empty for undefined/empty', () => {
    expect(parseMessages(undefined)).toEqual([])
    expect(parseMessages('')).toEqual([])
  })

  it('filters out system messages', () => {
    const raw = JSON.stringify([
      { role: 'system', content: 'hidden' },
      { role: 'user', content: 'hi' },
      { role: 'assistant', content: 'hello' },
    ])
    const out = parseMessages(raw)
    expect(out).toHaveLength(2)
    expect(out[0].role).toBe('user')
    expect(out[1].role).toBe('assistant')
  })

  it('returns [] for bad JSON', () => {
    expect(parseMessages('not json')).toEqual([])
  })

  it('returns [] for non-array JSON', () => {
    expect(parseMessages('{"foo":"bar"}')).toEqual([])
  })
})