import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { mockedRoute, replace } = vi.hoisted(() => ({
  mockedRoute: { params: {} as Record<string, string> },
  replace: vi.fn(),
}))

vi.mock('vue-router', () => ({
  useRoute: () => mockedRoute,
  useRouter: () => ({ replace }),
}))

vi.mock('@/api/market', () => ({
  fetchStocks: vi.fn(),
  fetchStockDetail: vi.fn(),
  fetchRealtime: vi.fn(),
  fetchKLine: vi.fn(),
}))

vi.mock('@/composables/useWebSocket', async () => {
  const { ref } = await import('vue')
  return {
    useWebSocket: () => ({
      connected: ref(false),
      lastMessage: ref(null),
      lastError: ref(null),
      connect: vi.fn(),
      send: vi.fn(),
      close: vi.fn(),
    }),
  }
})

vi.mock('@/components/KLineChart.vue', () => ({
  default: {
    props: ['data', 'height'],
    template: '<div data-test="kline-chart" />',
  },
}))

import {
  fetchKLine,
  fetchRealtime,
  fetchStockDetail,
  fetchStocks,
} from '@/api/market'
import StockDetailView from '@/views/StockDetailView.vue'

function mountView() {
  return mount(StockDetailView, {
    global: {
      stubs: {
        'el-tag': { template: '<div><slot /></div>' },
        'el-button': { template: '<button><slot /></button>' },
        'el-alert': {
          props: ['title'],
          template: '<div class="alert-stub">{{ title }}</div>',
        },
      },
    },
  })
}

beforeEach(() => {
  mockedRoute.params = {}
  vi.clearAllMocks()
})

describe('StockDetailView', () => {
  it('selects the first active stock when route has no code', async () => {
    vi.mocked(fetchStocks).mockResolvedValue({
      items: [{ ts_code: '000524.SZ' }],
      total: 1,
      limit: 1,
      offset: 0,
    } as never)

    const wrapper = mountView()
    await flushPromises()

    expect(fetchStocks).toHaveBeenCalledWith({ is_active: 1, limit: 1, offset: 0 })
    expect(replace).toHaveBeenCalledWith('/stocks/000524.SZ')
    wrapper.unmount()
  })

  it('keeps detail and K-line data when quote loading fails', async () => {
    mockedRoute.params = { code: '000524.SZ' }
    vi.mocked(fetchStockDetail).mockResolvedValue({
      ts_code: '000524.SZ',
      name: '岭南控股',
      market: 'SZ',
    } as never)
    vi.mocked(fetchRealtime).mockRejectedValue(new Error('quote unavailable'))
    vi.mocked(fetchKLine).mockResolvedValue({
      ts_code: '000524.SZ',
      freq: 'daily',
      adj: 'qfq',
      points: [{ trade_time: '2026-07-17', close: 10 }],
    } as never)

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.text()).toContain('岭南控股')
    expect(wrapper.text()).toContain('1 根')
    expect(wrapper.html()).toContain('实时行情加载失败')
    wrapper.unmount()
  })
})
