import { describe, it, expect } from 'vitest'
import {
  signalLabel,
  directionTagType,
  recommendationLabel,
  type SignalSummary,
} from '@/api/tech'

describe('tech api helpers', () => {
  it('signalLabel translates known types to Chinese', () => {
    expect(signalLabel('ma_golden_cross')).toBe('MA 金叉')
    expect(signalLabel('head_shoulders_top')).toBe('头肩顶')
    expect(signalLabel('triangle_symmetric')).toBe('收敛三角形')
  })

  it('signalLabel falls back to raw type for unknown ids', () => {
    expect(signalLabel('totally_new_signal')).toBe('totally_new_signal')
  })

  it('directionTagType maps bullish/bearish/neutral', () => {
    expect(directionTagType('bullish')).toBe('success')
    expect(directionTagType('bearish')).toBe('danger')
    expect(directionTagType('neutral')).toBe('info')
    expect(directionTagType('unknown')).toBe('info')
  })

  it('recommendationLabel maps buy/sell/hold with emoji pills', () => {
    expect(recommendationLabel('buy')).toContain('买入')
    expect(recommendationLabel('sell')).toContain('卖出')
    expect(recommendationLabel('hold')).toContain('持有')
    expect(recommendationLabel('unknown')).toBe('unknown')
  })
})

describe('SignalSummary shape', () => {
  // Sanity check that the type contract still lines up with what the
  // backend produces. If a field is renamed on either side this
  // fixture breaks at compile time.
  it('accepts an indicator signal', () => {
    const sig: SignalSummary = {
      index: 50,
      type: 'ma_golden_cross',
      source: 'indicator',
      direction: 'bullish',
      strength: 1.0,
      note: 'MA short crossed above MA long',
    }
    expect(sig.direction).toBe('bullish')
  })

  it('accepts a pattern signal', () => {
    const sig: SignalSummary = {
      index: 10,
      type: 'head_shoulders_top',
      source: 'pattern',
      direction: 'bearish',
      strength: 0.75,
      note: 'head 25.00 shoulders 22.00/22.00',
    }
    expect(sig.source).toBe('pattern')
  })
})