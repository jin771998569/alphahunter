import { defineStore } from 'pinia'
import { ref } from 'vue'

/** 自选股（Phase 7 起接后端）。 */
export interface WatchItem {
  tsCode: string
  name: string
  groupName: string
  note?: string
}

export const useWatchlistStore = defineStore('watchlist', () => {
  const items = ref<WatchItem[]>([])

  function add(item: WatchItem) {
    if (!items.value.find((i) => i.tsCode === item.tsCode)) {
      items.value.push(item)
    }
  }

  function remove(tsCode: string) {
    items.value = items.value.filter((i) => i.tsCode !== tsCode)
  }

  return { items, add, remove }
})
