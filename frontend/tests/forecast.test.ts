import { describe, it, expect } from 'vitest'
import { directionLabel, directionTagType } from '@/api/forecast'

// directionLabel + directionTagType are tiny presentation helpers, but
// they're the only thing keeping the page template thin. A few
// independent assertions catch regressions in the rank table's color
// tag — that mismatch was the kind of bug that took until QA last time.

describe('directionLabel', () => {
  it('returns 看涨 for +1', () => {
    expect(directionLabel(1)).toBe('看涨 ▲')
  })

  it('returns 看跌 for -1', () => {
    expect(directionLabel(-1)).toBe('看跌 ▼')
  })

  it('returns 震荡 for 0', () => {
    expect(directionLabel(0)).toBe('震荡 ◆')
  })

  it('falls through unknown values to 震荡', () => {
    expect(directionLabel(2)).toBe('震荡 ◆')
    expect(directionLabel(-2)).toBe('震荡 ◆')
    expect(directionLabel(99)).toBe('震荡 ◆')
  })
})

describe('directionTagType', () => {
  it('uses danger for +1', () => {
    expect(directionTagType(1)).toBe('danger')
  })

  it('uses success for -1', () => {
    expect(directionTagType(-1)).toBe('success')
  })

  it('uses info for 0', () => {
    expect(directionTagType(0)).toBe('info')
  })

  it('falls through unknown values to info', () => {
    expect(directionTagType(7)).toBe('info')
  })
})
