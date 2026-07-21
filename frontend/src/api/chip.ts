// Chip distribution API client (Phase G16.4).
//
// Wraps the G16.2 backend endpoint that serves per-stock chip
// histograms. The response shape mirrors what the ChipDistributionChart
// component needs: top-level headline metrics (current / avg_cost /
// profit_ratio / min / max) plus the full bins array for the chart.
//
// `cached` indicates whether the value came from the nightly job's
// persisted cache (true) or was computed on demand (false). The UI
// uses it to render a "fresh" badge when the row was just computed.
//
// Failure mode: the endpoint may 404 if kline_daily is empty for the
// code (a just-listed stock with no history). We surface that as
// `null` so the chart component can render a graceful "no data"
// state instead of throwing.

import { http } from './http'

export interface ChipBin {
  price: number
  ratio: number
}

export interface ChipDistribution {
  ts_code: string
  as_of: string
  current_price?: number
  avg_cost?: number
  profit_ratio?: number
  min_price?: number
  max_price?: number
  days: number
  bins_count: number
  bins: ChipBin[]
  cached: boolean
}

export interface ChipFetchOptions {
  days?: number
  bins?: number
}

/**
 * Fetch chip distribution for a given ts_code.
 *
 * @param tsCode Stock code, e.g. "600519.SH".
 * @param opts.days Lookback window in trading days (default 120).
 * @param opts.bins Histogram resolution (default 80).
 *
 * @returns The chip distribution snapshot, or `null` if the
 *   endpoint returned 404 (no kline data, or cache miss + empty
 *   upstream). The caller decides whether to render a fallback.
 *
 * @throws On non-404 errors (network failure, 5xx) — the http
 *   interceptor will already have shown a toast. The component
 *   only catches and shows "no data" for null; anything else
 *   surfaces as the existing http error UX.
 */
export async function fetchChipDistribution(
  tsCode: string,
  opts: ChipFetchOptions = {},
): Promise<ChipDistribution | null> {
  if (!tsCode) return null
  const params: Record<string, number> = {}
  if (opts.days != null) params.days = opts.days
  if (opts.bins != null) params.bins = opts.bins

  try {
    const resp = await http.get<ChipDistribution>(
      `/v1/chip/${encodeURIComponent(tsCode)}`,
      { params },
    )
    return resp.data
  } catch (e) {
    // 404 (no kline data) is expected for fresh listings — surface
    // as null. Other errors fall through to the global interceptor.
    const status = (e as { response?: { status?: number } })?.response?.status
    if (status === 404) return null
    throw e
  }
}
