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

/** 行情 store：指数 / 板块 / 自选股实时报价。 */
export const useMarketStore = defineStore('market', () => {
  const indices = ref<IndexInfo[]>([])
  const sectors = ref<IndustryInfo[]>([])
  const watchCodes = ref<string[]>([])
  const quotes = ref<Record<string, Quote>>({})
  const quotesUpdatedAt = ref<number>(0)
  const loading = ref<boolean>(false)
  const error = ref<string | null>(null)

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

  return {
    indices,
    sectors,
    watchCodes,
    quotes,
    quotesUpdatedAt,
    loading,
    error,
    loadIndices,
    loadSectors,
    setWatchCodes,
    refreshRealtime,
  }
})
