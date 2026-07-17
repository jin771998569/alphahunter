import { defineStore } from 'pinia'
import { ref } from 'vue'

import {
  addPosition,
  getPortfolioSummary,
  listPositions,
  removePosition,
  type AddPositionRequest,
  type PositionView,
  type PortfolioSummary,
} from '@/api/position'

/** 持仓 store（Phase G7.4 接后端）。 */
export const usePositionStore = defineStore('position', () => {
  const itemsByPortfolio = ref<Record<number, PositionView[]>>({})
  const summaryByPortfolio = ref<Record<number, PortfolioSummary | null>>({})
  const loading = ref<boolean>(false)
  const error = ref<string | null>(null)

  function getPositions(portfolioId: number): PositionView[] {
    return itemsByPortfolio.value[portfolioId] ?? []
  }

  function getSummary(portfolioId: number): PortfolioSummary | null {
    return summaryByPortfolio.value[portfolioId] ?? null
  }

  /** 拉该 portfolio 的 position + summary。 */
  async function load(portfolioId: number, force: boolean = false): Promise<void> {
    if (!force && itemsByPortfolio.value[portfolioId] !== undefined) return
    loading.value = true
    error.value = null
    try {
      const [positions, summary] = await Promise.all([
        listPositions(portfolioId),
        getPortfolioSummary(portfolioId),
      ])
      itemsByPortfolio.value = {
        ...itemsByPortfolio.value,
        [portfolioId]: positions,
      }
      summaryByPortfolio.value = {
        ...summaryByPortfolio.value,
        [portfolioId]: summary,
      }
    } catch (e) {
      error.value = (e as Error).message
    } finally {
      loading.value = false
    }
  }

  async function add(portfolioId: number, req: AddPositionRequest): Promise<void> {
    await addPosition(portfolioId, req)
    await load(portfolioId, true)
  }

  async function remove(portfolioId: number, posId: number): Promise<void> {
    await removePosition(portfolioId, posId)
    // 本地 filter
    const cur = itemsByPortfolio.value[portfolioId] ?? []
    itemsByPortfolio.value = {
      ...itemsByPortfolio.value,
      [portfolioId]: cur.filter((p) => p.id !== posId),
    }
    // summary 重新拉（total 变了）
    try {
      const summary = await getPortfolioSummary(portfolioId)
      summaryByPortfolio.value = {
        ...summaryByPortfolio.value,
        [portfolioId]: summary,
      }
    } catch {
      // ignore
    }
  }

  function reset(portfolioId?: number) {
    if (portfolioId !== undefined) {
      const next = { ...itemsByPortfolio.value }
      delete next[portfolioId]
      itemsByPortfolio.value = next
      const nextSum = { ...summaryByPortfolio.value }
      delete nextSum[portfolioId]
      summaryByPortfolio.value = nextSum
    } else {
      itemsByPortfolio.value = {}
      summaryByPortfolio.value = {}
    }
  }

  return {
    itemsByPortfolio,
    summaryByPortfolio,
    loading,
    error,
    getPositions,
    getSummary,
    load,
    add,
    remove,
    reset,
  }
})
