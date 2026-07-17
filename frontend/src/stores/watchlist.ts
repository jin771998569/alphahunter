import { defineStore } from 'pinia'
import { ref } from 'vue'

import {
  addWatchlist,
  listWatchlist,
  removeWatchlist,
  type AddWatchlistRequest,
  type WatchlistItem,
} from '@/api/watchlist'

/** 自选股（Phase G7.2 接后端）。 */
export const useWatchlistStore = defineStore('watchlist', () => {
  const items = ref<WatchlistItem[]>([])
  const loaded = ref<boolean>(false)
  const loading = ref<boolean>(false)
  const error = ref<string | null>(null)

  /** 从后端拉一次。已加载过直接返回（除非 force=true）。 */
  async function load(force: boolean = false): Promise<void> {
    if (loaded.value && !force) return
    loading.value = true
    error.value = null
    try {
      items.value = await listWatchlist()
      loaded.value = true
    } catch (e) {
      error.value = (e as Error).message
    } finally {
      loading.value = false
    }
  }

  /** 加一项。成功追加到 items。 */
  async function add(req: AddWatchlistRequest): Promise<void> {
    const res = await addWatchlist(req)
    // 重新拉一次保证 group / sort_order / created_at 准确
    await load(true)
    void res
  }

  /** 删一项（按后端 id）。 */
  async function remove(id: number): Promise<void> {
    await removeWatchlist(id)
    items.value = items.value.filter((i) => i.id !== id)
  }

  /** 重新拉（user 切换 / add / patch 之后用）。 */
  function reset() {
    items.value = []
    loaded.value = false
    error.value = null
  }

  return { items, loaded, loading, error, load, add, remove, reset }
})
