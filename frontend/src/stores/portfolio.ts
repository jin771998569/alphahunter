import { defineStore } from 'pinia'
import { ref } from 'vue'

import {
  createPortfolio,
  deletePortfolio,
  listPortfolios,
  updatePortfolio,
  type CreatePortfolioRequest,
  type Portfolio,
  type UpdatePortfolioRequest,
} from '@/api/portfolio'

/** 组合 store（Phase G7.3 接后端）。 */
export const usePortfolioStore = defineStore('portfolio', () => {
  const items = ref<Portfolio[]>([])
  const loaded = ref<boolean>(false)
  const loading = ref<boolean>(false)
  const error = ref<string | null>(null)

  async function load(force: boolean = false): Promise<void> {
    if (loaded.value && !force) return
    loading.value = true
    error.value = null
    try {
      items.value = await listPortfolios()
      loaded.value = true
    } catch (e) {
      error.value = (e as Error).message
    } finally {
      loading.value = false
    }
  }

  async function create(req: CreatePortfolioRequest): Promise<Portfolio> {
    const res = await createPortfolio(req)
    await load(true)
    // 回填新创建的完整对象（list 后能从 store 拿）
    const found = items.value.find((p) => p.id === res.id)
    if (!found) {
      throw new Error('created portfolio not found after refresh')
    }
    return found
  }

  async function update(id: number, req: UpdatePortfolioRequest): Promise<void> {
    await updatePortfolio(id, req)
    await load(true)
  }

  async function remove(id: number): Promise<void> {
    await deletePortfolio(id)
    items.value = items.value.filter((p) => p.id !== id)
  }

  function reset() {
    items.value = []
    loaded.value = false
    error.value = null
  }

  return { items, loaded, loading, error, load, create, update, remove, reset }
})
