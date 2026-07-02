import { describe, it, expect } from 'vitest'
import { parseDashboard, type DecisionDashboard } from '@/api/analyses'

describe('parseDashboard', () => {
  it('returns null for empty', () => {
    expect(parseDashboard(undefined)).toBeNull()
    expect(parseDashboard('')).toBeNull()
  })

  it('parses a valid dashboard JSON', () => {
    const dash: DecisionDashboard = {
      score: 75,
      action: 'buy',
      trend: 'bull',
      confidence: 0.7,
      summary: 'ok',
      risks: [{ title: 'r', severity: 3 }],
      catalysts: [{ title: 'c', magnitude: 4 }],
    }
    expect(parseDashboard(JSON.stringify(dash))).toEqual(dash)
  })

  it('returns null on bad JSON', () => {
    expect(parseDashboard('not json')).toBeNull()
  })
})