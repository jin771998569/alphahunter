import { describe, it, expect } from 'vitest'

import { concentrationBand, deviationFromAvgCost, peakBin, topNBins } from '@/utils/chip'
import type { ChipBin } from '@/api/chip'

// Helpers
function bin(price: number, ratio: number): ChipBin {
  return { price, ratio }
}

describe('topNBins', () => {
  it('returns the n highest-ratio bins sorted descending', () => {
    const bins = [bin(10, 0.05), bin(20, 0.30), bin(30, 0.15), bin(40, 0.50)]
    const top = topNBins(bins, 2)
    expect(top).toHaveLength(2)
    expect(top[0].price).toBe(40)
    expect(top[1].price).toBe(20)
  })

  it('returns all bins when n > length', () => {
    const bins = [bin(10, 0.5), bin(20, 0.5)]
    const top = topNBins(bins, 10)
    expect(top).toHaveLength(2)
  })

  it('returns empty array for empty / null-ish input', () => {
    expect(topNBins([], 5)).toEqual([])
    expect(topNBins([bin(10, 1)], 0)).toEqual([])
    expect(topNBins([bin(10, 1)], -1)).toEqual([])
  })

  it('does not mutate the input array', () => {
    const bins = [bin(10, 0.05), bin(20, 0.30), bin(30, 0.15)]
    const before = bins.map((b) => b.price)
    topNBins(bins, 2)
    expect(bins.map((b) => b.price)).toEqual(before)
  })
})

describe('peakBin', () => {
  it('returns the single bin with the highest ratio', () => {
    expect(peakBin([bin(10, 0.1), bin(20, 0.7), bin(30, 0.2)])).toEqual(bin(20, 0.7))
  })

  it('returns the first bin on ties (stable)', () => {
    const got = peakBin([bin(10, 0.5), bin(20, 0.5), bin(30, 0.5)])
    expect(got?.price).toBe(10)
  })

  it('returns null for empty input', () => {
    expect(peakBin([])).toBeNull()
  })
})

describe('concentrationBand', () => {
  it('returns the smallest band covering at least 90% of the mass', () => {
    // Mass distribution: 10% at 100, 80% at 200, 10% at 300.
    // The 90% threshold is reached as soon as we include 200, so the
    // band is [100, 200] with mass 0.9.
    const bins = [bin(200, 0.8), bin(100, 0.1), bin(300, 0.1)]
    const got = concentrationBand(bins, 0.9)
    expect(got).not.toBeNull()
    expect(got!.lo).toBe(100)
    expect(got!.hi).toBe(200)
    expect(got!.mass).toBeCloseTo(0.9, 5)
  })

  it('handles bins in any input order', () => {
    const a = concentrationBand([bin(100, 0.1), bin(200, 0.8), bin(300, 0.1)], 0.9)
    const b = concentrationBand([bin(300, 0.1), bin(200, 0.8), bin(100, 0.1)], 0.9)
    expect(a).toEqual(b)
  })

  it('returns the full range when the final bin accumulation crosses the target', () => {
    // total mass 0.5; target 0.9. The accumulator reaches target on
    // the last bin (0.5 / 0.5 = 1.0 >= 0.9), so the band is the
    // full range with mass = 1.0.
    const bins = [bin(100, 0.25), bin(200, 0.25)]
    const got = concentrationBand(bins, 0.9)
    expect(got).not.toBeNull()
    expect(got!.lo).toBe(100)
    expect(got!.hi).toBe(200)
    expect(got!.mass).toBeCloseTo(1.0, 5)
  })

  it('returns null for empty / invalid input', () => {
    expect(concentrationBand([], 0.9)).toBeNull()
    expect(concentrationBand([bin(10, 0)], 0.9)).toBeNull()
    expect(concentrationBand([bin(10, 0.5)], 0)).toBeNull()
    expect(concentrationBand([bin(10, 0.5)], 1.5)).toBeNull()
  })
})

describe('deviationFromAvgCost', () => {
  it('positive when current > avgCost', () => {
    expect(deviationFromAvgCost(110, 100)).toBeCloseTo(10, 5)
  })

  it('negative when current < avgCost', () => {
    expect(deviationFromAvgCost(90, 100)).toBeCloseTo(-10, 5)
  })

  it('zero when current == avgCost', () => {
    expect(deviationFromAvgCost(100, 100)).toBe(0)
  })

  it('returns null for null / undefined / non-positive avgCost', () => {
    expect(deviationFromAvgCost(null, 100)).toBeNull()
    expect(deviationFromAvgCost(100, null)).toBeNull()
    expect(deviationFromAvgCost(100, 0)).toBeNull()
    expect(deviationFromAvgCost(100, -1)).toBeNull()
    expect(deviationFromAvgCost(NaN, 100)).toBeNull()
    expect(deviationFromAvgCost(100, Infinity)).toBeNull()
  })
})
