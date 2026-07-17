import { defineStore } from 'pinia'
import { ref } from 'vue'

import {
  listTransactions,
  recordTransaction,
  type RecordTransactionRequest,
  type RecordTransactionResult,
  type TransactionView,
} from '@/api/transaction'

/** 交易 store（Phase G7.6 接后端）。 */
export const useTransactionStore = defineStore('transaction', () => {
  const itemsByPortfolio = ref<Record<number, TransactionView[]>>({})
  const loading = ref<boolean>(false)
  const error = ref<string | null>(null)

  function getTransactions(portfolioId: number): TransactionView[] {
    return itemsByPortfolio.value[portfolioId] ?? []
  }

  /** 拉该 portfolio 全部 transaction。 */
  async function load(portfolioId: number, force: boolean = false): Promise<void> {
    if (!force && itemsByPortfolio.value[portfolioId] !== undefined) return
    loading.value = true
    error.value = null
    try {
      itemsByPortfolio.value = {
        ...itemsByPortfolio.value,
        [portfolioId]: await listTransactions(portfolioId),
      }
    } catch (e) {
      error.value = (e as Error).message
    } finally {
      loading.value = false
    }
  }

  async function record(
    portfolioId: number,
    req: RecordTransactionRequest
  ): Promise<RecordTransactionResult> {
    const res = await recordTransaction(portfolioId, req)
    await load(portfolioId, true)
    return res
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
    getTransactions,
    load,
    record,
    reset,
  }
})
