import { defineStore } from 'pinia'
import { ref } from 'vue'

import {
  listSnapshots,
  takeSnapshot,
  type PortfolioSnapshot,
} from '@/api/snapshot'

/** Portfolio snapshot store（Phase G7.7 接后端）。 */
export const useSnapshotStore = defineStore('snapshot', () => {
  // key = portfolioId
  const itemsByPortfolio = ref<Record<number, PortfolioSnapshot[]>>({})
  const loading = ref<boolean>(false)
  const error = ref<string | null>(null)

  function getSnapshots(portfolioId: number): PortfolioSnapshot[] {
    return itemsByPortfolio.value[portfolioId] ?? []
  }

  /** 拉该 portfolio 的 snapshot 历史（force=true 强制重拉）。 */
  async function load(
    portfolioId: number,
    opts: { from?: string | null; to?: string | null; force?: boolean } = {}
  ): Promise<void> {
    const { from, to, force = false } = opts
    if (!force && itemsByPortfolio.value[portfolioId] !== undefined) return
    loading.value = true
    error.value = null
    try {
      const rows = await listSnapshots(portfolioId, from ?? null, to ?? null)
      itemsByPortfolio.value = {
        ...itemsByPortfolio.value,
        [portfolioId]: rows,
      }
    } catch (e) {
      error.value = (e as Error).message
    } finally {
      loading.value = false
    }
  }

  /** 手动落一条 snapshot（POST），落完 force 刷新。 */
  async function take(portfolioId: number): Promise<PortfolioSnapshot | null> {
    try {
      const view = await takeSnapshot(portfolioId)
      await load(portfolioId, { force: true })
      return view
    } catch (e) {
      error.value = (e as Error).message
      return null
    }
  }

  function reset(portfolioId?: number) {
    if (portfolioId !== undefined) {
      const next = { ...itemsByPortfolio.value }
      delete next[portfolioId]
      itemsByPortfolio.value = next
    } else {
      itemsByPortfolio.value = {}
    }
  }

  return {
    itemsByPortfolio,
    loading,
    error,
    getSnapshots,
    load,
    take,
    reset,
  }
})
