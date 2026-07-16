import { defineStore } from 'pinia'
import { ref } from 'vue'

import {
  type IndexInfo,
  type IndustryInfo,
  type Quote,
  fetchIndices,
  fetchRealtime,
  fetchSectors,
} from '@/api/market'
import { fetchSparkline, generateDevSparkline } from '@/api/sparkline'

/** 行情 store：指数 / 板块 / 自选股实时报价 + sparkline K线数据。 */
export const useMarketStore = defineStore('market', () => {
  const indices = ref<IndexInfo[]>([])
  const sectors = ref<IndustryInfo[]>([])
  const watchCodes = ref<string[]>([])
  const quotes = ref<Record<string, Quote>>({})
  const quotesUpdatedAt = ref<number>(0)
  const loading = ref<boolean>(false)
  const error = ref<string | null>(null)

  /** sparkline 数据：tsCode → close price 数组
   *  - fetch OK：真实 K 线 close 数组（最近 60 个交易日）
   *  - fetch 失败：dev 占位随机游走（保证 UI 不空白）
   *  - 未加载：空数组（Sparkline 组件显示空白）
   */
  const sparklines = ref<Record<string, number[]>>({})
  const sparklinesLoading = ref<boolean>(false)

  async function loadIndices(market?: string) {
    try {
      const resp = await fetchIndices(market)
      indices.value = resp.items
    } catch (e) {
      error.value = (e as Error).message
    }
  }

  async function loadSectors(level?: number) {
    try {
      const resp = await fetchSectors(level)
      sectors.value = resp.items
    } catch (e) {
      error.value = (e as Error).message
    }
  }

  /** 把自选股代码列表设置给 store。 */
  function setWatchCodes(codes: string[]) {
    watchCodes.value = codes
  }

  /** 拉一次实时报价，写入 quotes。 */
  async function refreshRealtime() {
    if (watchCodes.value.length === 0) {
      quotes.value = {}
      return
    }
    loading.value = true
    try {
      const resp = await fetchRealtime(watchCodes.value)
      const next: Record<string, Quote> = {}
      for (const q of resp.quotes) {
        next[q.ts_code] = q
      }
      quotes.value = next
      quotesUpdatedAt.value = Date.now()
    } catch (e) {
      error.value = (e as Error).message
    } finally {
      loading.value = false
    }
  }

  /** 批量拉多个 tsCode 的 sparkline 数据（G15.2：dev 占位 → 真实 K 线）
   *  - 已加载的 code 跳过（缓存）
   *  - fetch 失败的 code 用 dev 占位 fallback
   */
  async function loadSparklines(codes: string[], points: number = 60) {
    const todo = codes.filter((c) => c && !sparklines.value[c])
    if (todo.length === 0) return

    sparklinesLoading.value = true
    try {
      const results = await Promise.all(
        todo.map(async (code) => {
          const real = await fetchSparkline(code, points)
          const data = real.length >= 2
            ? real
            : generateDevSparkline(seedFromCode(code), points)
          return [code, data] as const
        })
      )
      const next = { ...sparklines.value }
      for (const [code, data] of results) {
        next[code] = data
      }
      sparklines.value = next
    } finally {
      sparklinesLoading.value = false
    }
  }

  return {
    indices,
    sectors,
    watchCodes,
    quotes,
    quotesUpdatedAt,
    loading,
    error,
    sparklines,
    sparklinesLoading,
    loadIndices,
    loadSectors,
    setWatchCodes,
    refreshRealtime,
    loadSparklines,
  }
})

/** 用 code 字符串算 seed（保持确定性） */
function seedFromCode(code: string): number {
  let s = 0
  for (let i = 0; i < code.length; i++) {
    s = s * 31 + code.charCodeAt(i)
  }
  return s
}

