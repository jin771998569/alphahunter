// Pure helpers for the chip-distribution histogram.
//
// The backend (G16.x) ships a sorted-by-price bins array; these
// helpers derive the presentation-layer fields (top-N peaks, 90%
// concentration band, peak bin) without any I/O. Pure functions
// so they can be unit-tested in isolation and benchmarked.
//
// All helpers are null-safe: empty input → null, not an error.

import type { ChipBin } from '@/api/chip'

/** Return the N bins with the highest ratio, sorted descending. */
export function topNBins(bins: ChipBin[], n: number): ChipBin[] {
  if (!Array.isArray(bins) || bins.length === 0 || n <= 0) return []
  const cp = bins.slice()
  cp.sort((a, b) => (b.ratio - a.ratio) || (a.price - b.price))
  return cp.slice(0, n)
}

/** The single bin with the highest ratio, or null if bins is empty. */
export function peakBin(bins: ChipBin[]): ChipBin | null {
  if (!Array.isArray(bins) || bins.length === 0) return null
  let best = bins[0]
  for (let i = 1; i < bins.length; i++) {
    if (bins[i].ratio > best.ratio) best = bins[i]
  }
  return best
}

/**
 * 90% concentration band: the smallest contiguous price interval
 * that contains at least 90% of the total chip mass.
 *
 * Algorithm: sort by price ascending, walk accumulating the ratio
 * mass, return [firstPrice, firstPriceReachesThreshold] as soon as
 * cumulative / total ≥ 0.9. Returns null when the histogram is
 * empty or has no positive mass.
 *
 * Why "smallest contiguous" and not "spread to top-N": a
 * concentrated band is a strong support / resistance signal; a
 * spread-out band is a sign of recent churn. The single-number
 * width is what the UI displays.
 */
export function concentrationBand(
  bins: ChipBin[],
  target = 0.9,
): { lo: number; hi: number; mass: number } | null {
  if (!Array.isArray(bins) || bins.length === 0) return null
  if (target <= 0 || target > 1) return null

  const sorted = bins.slice().sort((a, b) => a.price - b.price)
  const total = sorted.reduce((s, b) => s + b.ratio, 0)
  if (total <= 0) return null

  let acc = 0
  for (let i = 0; i < sorted.length; i++) {
    acc += sorted[i].ratio
    if (acc / total >= target) {
      return { lo: sorted[0].price, hi: sorted[i].price, mass: acc / total }
    }
  }
  return null
}

/**
 * Percentage deviation of `current` from `avgCost`. Positive means
 * the spot price is above the average cost (more holders in profit);
 * negative means below. Returns null when either input is missing
 * or avgCost is non-positive.
 */
export function deviationFromAvgCost(
  current: number | null | undefined,
  avgCost: number | null | undefined,
): number | null {
  if (current == null || avgCost == null) return null
  if (!Number.isFinite(current) || !Number.isFinite(avgCost)) return null
  if (avgCost <= 0) return null
  return ((current - avgCost) / avgCost) * 100
}
