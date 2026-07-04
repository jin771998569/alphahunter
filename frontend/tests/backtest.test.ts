import { describe, it, expect } from 'vitest'
import {
  parseMetrics,
  parseEquityCurve,
  returnTagType,
  formatPct,
  formatMoney,
  statusTagType,
  statusLabel,
  isTerminalStatus,
  isInFlightStatus,
  nextPollDelayMs,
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

describe('async lifecycle helpers (Phase G13.1)', () => {
  it('statusTagType maps each status to the right tag color', () => {
    expect(statusTagType('pending')).toBe('warning')
    expect(statusTagType('running')).toBe('warning')
    expect(statusTagType('success')).toBe('success')
    expect(statusTagType('failed')).toBe('danger')
    // Sync runs don't expose status — should not throw, should
    // default to neutral 'info' so the UI doesn't claim the run is
    // in-flight when it's actually a completed sync row.
    expect(statusTagType(undefined)).toBe('info')
    expect(statusTagType(null)).toBe('info')
    expect(statusTagType('')).toBe('info')
  })

  it('statusLabel returns Chinese labels for known statuses', () => {
    expect(statusLabel('pending')).toBe('排队中')
    expect(statusLabel('running')).toBe('执行中')
    expect(statusLabel('success')).toBe('已完成')
    expect(statusLabel('failed')).toBe('失败')
    expect(statusLabel(undefined)).toBe('同步完成')
    expect(statusLabel(null)).toBe('同步完成')
  })

  it('isTerminalStatus returns true only for success/failed', () => {
    expect(isTerminalStatus('success')).toBe(true)
    expect(isTerminalStatus('failed')).toBe(true)
    expect(isTerminalStatus('pending')).toBe(false)
    expect(isTerminalStatus('running')).toBe(false)
    expect(isTerminalStatus(undefined)).toBe(false)
    expect(isTerminalStatus(null)).toBe(false)
    expect(isTerminalStatus('')).toBe(false)
  })

  it('isInFlightStatus returns true only for pending/running', () => {
    expect(isInFlightStatus('pending')).toBe(true)
    expect(isInFlightStatus('running')).toBe(true)
    expect(isInFlightStatus('success')).toBe(false)
    expect(isInFlightStatus('failed')).toBe(false)
    expect(isInFlightStatus(undefined)).toBe(false)
  })

  it('nextPollDelayMs grows linearly and caps at max', () => {
    // Default profile: 1500, 2000, 2500, 3000, 3500, ..., 5000 (cap)
    expect(nextPollDelayMs(0)).toBe(1500)
    expect(nextPollDelayMs(1)).toBe(2000)
    expect(nextPollDelayMs(2)).toBe(2500)
    expect(nextPollDelayMs(7)).toBe(5000) // 1500 + 7*500 = 5000 (at cap)
    expect(nextPollDelayMs(8)).toBe(5000) // would be 5500 — capped
    expect(nextPollDelayMs(100)).toBe(5000) // very late — still capped
  })

  it('nextPollDelayMs honors custom params', () => {
    expect(nextPollDelayMs(0, 500, 100, 1000)).toBe(500)
    expect(nextPollDelayMs(3, 500, 100, 1000)).toBe(800)
    expect(nextPollDelayMs(20, 500, 100, 1000)).toBe(1000) // capped
  })
})