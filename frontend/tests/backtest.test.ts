import { describe, it, expect } from 'vitest'
import {
  parseMetrics,
  parseEquityCurve,
  returnTagType,
  formatPct,
  formatMoney,
  type Metrics,
  type EquityPoint,
} from '@/api/backtest'

describe('backtest api helpers', () => {
  it('parseMetrics parses a JSON string', () => {
    const raw = JSON.stringify({ total_return: 0.25, sharpe: 1.5, win_rate: 0.6 })
    const m = parseMetrics(raw) as Metrics
    expect(m).not.toBeNull()
    expect(m!.total_return).toBe(0.25)
    expect(m!.sharpe).toBe(1.5)
  })

  it('parseMetrics returns null on missing or invalid input', () => {
    expect(parseMetrics(undefined)).toBeNull()
    expect(parseMetrics('')).toBeNull()
    expect(parseMetrics('not json')).toBeNull()
  })

  it('parseEquityCurve returns an array on valid JSON', () => {
    const raw = JSON.stringify([
      { date: '2026-01-01', cash: 1000, pos_qty: 0, price: 10, equity: 1000 },
    ])
    const arr = parseEquityCurve(raw) as EquityPoint[]
    expect(arr).not.toBeNull()
    expect(arr!.length).toBe(1)
    expect(arr![0].equity).toBe(1000)
  })

  it('parseEquityCurve returns null on invalid JSON', () => {
    expect(parseEquityCurve('garbage')).toBeNull()
    expect(parseEquityCurve(undefined)).toBeNull()
    expect(parseEquityCurve('')).toBeNull()
  })

  it('returnTagType maps positive/negative/zero', () => {
    expect(returnTagType(0.1)).toBe('success')
    expect(returnTagType(-0.1)).toBe('danger')
    expect(returnTagType(0)).toBe('info')
  })

  it('formatPct handles valid + edge inputs', () => {
    expect(formatPct(0.25)).toBe('25.00%')
    expect(formatPct(0)).toBe('0.00%')
    expect(formatPct(-0.1234)).toBe('-12.34%')
    expect(formatPct(NaN)).toBe('-')
    expect(formatPct(Infinity)).toBe('-')
  })

  it('formatMoney handles valid + edge inputs', () => {
    expect(formatMoney(1234.56)).toBe('¥1,234.56')
    expect(formatMoney(0)).toBe('¥0.00')
    expect(formatMoney(-100)).toBe('¥-100.00')
    expect(formatMoney(NaN)).toBe('-')
  })
})