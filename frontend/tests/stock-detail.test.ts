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

vi.mock('@/api/chip', () => ({
  fetchChipDistribution: vi.fn(),
}))

vi.mock('@/api/depth', () => ({
  fetchDepthByCode: vi.fn(),
  fetchDepthAggregateByCode: vi.fn().mockResolvedValue(null),
}))

vi.mock('@/api/large_order', () => ({
  fetchLargeOrderByCode: vi.fn(),
}))

vi.mock('@/api/cancel_signal', () => ({
  fetchCancelSignalByCode: vi.fn(),
}))

// G19.4: AI 选股 latest-pick API. StockDetailView calls
// fetchAIPickLatestByCode in the loadSnapshot parallel
// fetch; without the mock, the test would hit a real
// network and fail.
vi.mock('@/api/ai_pick', () => ({
  fetchAIPickLatestByCode: vi.fn(),
  postAIPickGenerate: vi.fn(),
}))

// G21.3: news / 公告流 latest-N API. StockDetailView calls
// fetchNewsLatestByCode in the loadSnapshot parallel fetch;
// mock it to avoid a real network call. The default mock
// returns null (no news yet) which exercises the empty-state
// branch; specific tests can override.
vi.mock('@/api/news', () => ({
  fetchNewsLatestByCode: vi.fn().mockResolvedValue(null),
  fetchNewsByDate: vi.fn(),
  fetchNewsByCode: vi.fn(),
}))

// G18.10: order-book imbalance + spread signal APIs.
// Both default to null (no signals yet) so the
// component-level empty state renders. Specific tests
// can override to assert wiring.
vi.mock('@/api/extra_signals', () => ({
  fetchImbalanceByCode: vi.fn().mockResolvedValue(null),
  fetchSpreadSignalByCode: vi.fn().mockResolvedValue(null),
  fetchBookLockByCode: vi.fn().mockResolvedValue(null),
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

// G16.4: chip chart uses vue-echarts which doesn't play well with
// jsdom's missing canvas / resize-observer. Stub it like KLineChart.
vi.mock('@/components/ChipDistributionChart.vue', () => ({
  default: {
    props: ['data', 'height'],
    template: '<div data-test="chip-chart" />',
  },
}))

// G16.5: ChipMetricsPanel is pure-Vue (no ECharts) so it could run
// in jsdom, but the existing tests keep it stubbed for symmetry
// with ChipDistributionChart — the panel is tested in its own file
// (chip-utils.test.ts) via the pure helpers.
vi.mock('@/components/ChipMetricsPanel.vue', () => ({
  default: {
    props: ['data'],
    template: '<div data-test="chip-metrics" />',
  },
}))

// G17.5: TopListByCodePanel + ZtPoolByCodePanel — they fetch their
// own data and have no ECharts. Stub them like ChipMetricsPanel
// since the rendering details are covered in their own test files
// (top-list.test.ts / zt-pool.test.ts). We only care here that
// StockDetailView correctly wires the panel + tsCode prop.
vi.mock('@/components/TopListByCodePanel.vue', () => ({
  default: {
    props: ['tsCode', 'days'],
    template: '<div data-test="top-list-panel-stub" :data-tscode="tsCode" />',
  },
}))

vi.mock('@/components/ZtPoolByCodePanel.vue', () => ({
  default: {
    props: ['tsCode', 'days'],
    template: '<div data-test="zt-pool-panel-stub" :data-tscode="tsCode" />',
  },
}))

// G18.5: 盘口 3 panels — stub them in the same shape as
// TopListByCodePanel / ZtPoolByCodePanel above. The
// per-panel test files (depth.test.ts, large-order.test.ts,
// cancel-signal.test.ts) cover the API client details.
vi.mock('@/components/DepthLadderChart.vue', () => ({
  default: {
    props: ['data', 'height'],
    template: '<div data-test="depth-chart-stub" :data-hasdata="!!data" />',
  },
}))

vi.mock('@/components/LargeOrderStream.vue', () => ({
  default: {
    props: ['data', 'days'],
    template: '<div data-test="lo-stream-stub" :data-hasdata="!!data" :data-days="days" />',
  },
}))

// G18.11b: 大单 side-flow bar chart — uses vue-echarts so we
// stub it. The aggregation logic is unit-tested in
// large-order.test.ts; here we only assert StockDetailView
// wires the panel + data + daysAgo props.
vi.mock('@/components/LargeOrderSideFlow.vue', () => ({
  default: {
    props: ['data', 'daysAgo', 'height'],
    template: '<div data-test="lo-side-flow-stub" :data-hasdata="!!(data && data.items && data.items.length)" :data-daysago="daysAgo" />',
  },
}))

vi.mock('@/components/CancelSignalBadge.vue', () => ({
  default: {
    props: ['data', 'minutes'],
    template: '<div data-test="cancel-badge-stub" :data-hasdata="!!data" />',
  },
}))

// G18.11a: cancel-signal bar chart (撤单柱状图) — uses
// vue-echarts which doesn't play well with jsdom, so we
// stub it. The bucketing logic is unit-tested in
// cancel-signal.test.ts; here we only assert that
// StockDetailView wires the panel + data prop.
vi.mock('@/components/CancelSignalBarChart.vue', () => ({
  default: {
    props: ['data', 'bucketMinutes', 'height'],
    template: '<div data-test="cancel-bar-chart-stub" :data-hasdata="!!(data && data.items && data.items.length)" :data-bucket="bucketMinutes" />',
  },
}))

// G19.4: AI 选股 verdict badge stub. AIPickBadge has its own
// test file (ai_pick.test.ts) for the API + parse details; here
// we only assert that StockDetailView wires the panel + props.
vi.mock('@/components/AIPickBadge.vue', () => ({
  default: {
    props: ['tsCode', 'data'],
    template: '<div data-test="ai-pick-badge-stub" :data-tscode="tsCode" :data-hasdata="!!data" />',
  },
}))

// G21.3: news / 公告 panel stub. NewsPanel has its own test
// file (news.test.ts) for the API client; here we only assert
// that StockDetailView wires the panel + tsCode + data props.
vi.mock('@/components/NewsPanel.vue', () => ({
  default: {
    props: ['tsCode', 'data'],
    template: '<div data-test="news-panel-stub" :data-tscode="tsCode" :data-len="data ? data.length : 0" />',
  },
}))

// G18.10: imbalance + spread panel stubs. Each has its
// own test file (extra_signals.test.ts) for the API
// client; here we only assert that StockDetailView wires
// the panel + tsCode + data props.
vi.mock('@/components/ImbalancePanel.vue', () => ({
  default: {
    props: ['tsCode', 'data'],
    template: '<div data-test="imbalance-panel-stub" :data-tscode="tsCode" :data-len="data ? data.length : 0" />',
  },
}))
vi.mock('@/components/SpreadSignalPanel.vue', () => ({
  default: {
    props: ['tsCode', 'data'],
    template: '<div data-test="spread-panel-stub" :data-tscode="tsCode" :data-len="data ? data.length : 0" />',
  },
}))
vi.mock('@/components/BookLockPanel.vue', () => ({
  default: {
    props: ['tsCode', 'data'],
    template: '<div data-test="book-lock-panel-stub" :data-tscode="tsCode" :data-len="data ? data.length : 0" />',
  },
}))
vi.mock('@/components/DepthProfilePanel.vue', () => ({
  default: {
    props: ['data', 'height'],
    template: '<div data-test="depth-profile-panel-stub" :data-len="data && data.items ? data.items.length : 0" :data-period="data && data.period ? data.period : \'\'" />',
  },
}))

import {
  fetchKLine,
  fetchRealtime,
  fetchStockDetail,
  fetchStocks,
} from '@/api/market'
import { fetchChipDistribution } from '@/api/chip'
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
        // G18.11c: 盘口 period radio group. Stub the
        // components so jsdom doesn't choke on the
        // unplugin-vue-components resolution path.
        // el-radio-group uses v-model under the hood
        // (modelValue + update:modelValue event), so we
        // render as a <select> with a @change that emits
        // the v-model update — vue-test-utils' setValue
        // works against <select> elements natively.
        'el-radio-group': {
          props: ['modelValue'],
          emits: ['update:modelValue'],
          template: '<select data-test="el-radio-group-stub" :data-value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><slot /></select>',
        },
        'el-radio-button': {
          props: ['value', 'label'],
          template: '<option data-test="el-radio-button-stub" :value="value">{{ label }}</option>',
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

  // G16.4: chip distribution panel wiring. The chart component is
  // stubbed (vue-echarts is heavy and useless in jsdom), so we only
  // assert that the section + summary metrics render correctly when
  // the chip API returns data.
  it('renders the chip section with summary metrics when chip data is available', async () => {
    mockedRoute.params = { code: '600519.SH' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '600519.SH', name: '贵州茅台', market: 'SH' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '600519.SH', freq: 'daily', adj: 'qfq', points: [] } as never)
    vi.mocked(fetchChipDistribution).mockResolvedValue({
      ts_code: '600519.SH',
      as_of: '2026-07-17',
      current_price: 1700.5,
      avg_cost: 1650.0,
      profit_ratio: 0.62,
      min_price: 1500,
      max_price: 1800,
      days: 120,
      bins_count: 80,
      cached: true,
      bins: [],
    } as never)

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.html()).toContain('data-test="chip-chart"')
    expect(wrapper.text()).toContain('筹码分布')
    expect(wrapper.text()).toContain('近 120 日')
    expect(wrapper.text()).toContain('平均成本')
    expect(wrapper.text()).toContain('1650.00')
    expect(wrapper.text()).toContain('获利比例')
    expect(wrapper.text()).toContain('62.0%')
    expect(wrapper.html()).toContain('data-testid="chip-cached"')
    wrapper.unmount()
  })

  it('omits chip summary when chip data is null (no kline / 404)', async () => {
    mockedRoute.params = { code: '999999.SH' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '999999.SH', name: 'X', market: 'SH' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '999999.SH', freq: 'daily', adj: 'qfq', points: [] } as never)
    vi.mocked(fetchChipDistribution).mockResolvedValue(null) // backend returned 404

    const wrapper = mountView()
    await flushPromises()

    // The section header is always present; the summary metrics are
    // gated on chipData so they should NOT be in the DOM.
    expect(wrapper.text()).toContain('筹码分布')
    expect(wrapper.text()).not.toContain('平均成本')
    expect(wrapper.text()).not.toContain('获利比例')
    wrapper.unmount()
  })

  // G21.3: news / 公告 panel wiring. Verifies the panel renders
  // with the correct tsCode prop, and that fetchNewsLatestByCode
  // is called with the right limit. Default mock returns null
  // (no news yet → empty state), so the panel renders 0 rows.
  it('renders the news panel with the current tsCode and 0 rows when API returns null', async () => {
    mockedRoute.params = { code: '600519.SH' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '600519.SH', name: '贵州茅台', market: 'SH' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '600519.SH', freq: 'daily', adj: 'qfq', points: [] } as never)

    const { fetchNewsLatestByCode } = await import('@/api/news')
    vi.mocked(fetchNewsLatestByCode).mockResolvedValue(null)

    const wrapper = mountView()
    await flushPromises()

    expect(fetchNewsLatestByCode).toHaveBeenCalledWith('600519.SH', { limit: 10 })
    expect(wrapper.html()).toContain('data-test="news-panel-stub"')
    expect(wrapper.html()).toContain('data-tscode="600519.SH"')
    expect(wrapper.html()).toContain('data-len="0"')
    expect(wrapper.text()).toContain('资讯 / 公告')
    wrapper.unmount()
  })

  it('passes news rows through to the panel when API returns data', async () => {
    mockedRoute.params = { code: '000001.SZ' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '000001.SZ', name: '平安银行', market: 'SZ' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '000001.SZ', freq: 'daily', adj: 'qfq', points: [] } as never)

    const { fetchNewsLatestByCode } = await import('@/api/news')
    vi.mocked(fetchNewsLatestByCode).mockResolvedValue({
      ts_code: '000001.SZ',
      limit: 10,
      count: 2,
      items: [
        { id: 1, ts_code: '000001.SZ', title: 'A', summary: '', url: '', source: 'eastmoney', sentiment: 'positive', category: '', pub_time: '2026-07-22T10:00:00Z', created_at: '2026-07-22T18:00:00Z', updated_at: '2026-07-22T18:00:00Z' },
        { id: 2, ts_code: '000001.SZ', title: 'B', summary: '', url: '', source: 'eastmoney', sentiment: 'negative', category: '', pub_time: '2026-07-22T09:00:00Z', created_at: '2026-07-22T18:00:00Z', updated_at: '2026-07-22T18:00:00Z' },
      ],
    })

    const wrapper = mountView()
    await flushPromises()

    // data-len = 2 (the panel stub exposes the length)
    expect(wrapper.html()).toContain('data-len="2"')
    expect(wrapper.html()).toContain('data-tscode="000001.SZ"')
    wrapper.unmount()
  })

  // G18.10: order-book imbalance + spread signal wiring.
  // Verifies both panels are mounted with the right
  // tsCode + 0-row data on the default-mock path
  // (no signals yet).
  it('renders the G18.10 imbalance and spread panels with 0 rows on null', async () => {
    mockedRoute.params = { code: '600519.SH' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '600519.SH', name: '贵州茅台', market: 'SH' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '600519.SH', freq: 'daily', adj: 'qfq', points: [] } as never)

    const { fetchImbalanceByCode, fetchSpreadSignalByCode, fetchBookLockByCode } = await import('@/api/extra_signals')
    vi.mocked(fetchImbalanceByCode).mockResolvedValue(null)
    vi.mocked(fetchSpreadSignalByCode).mockResolvedValue(null)
    vi.mocked(fetchBookLockByCode).mockResolvedValue(null)

    const { fetchDepthAggregateByCode } = await import('@/api/depth')
    vi.mocked(fetchDepthAggregateByCode).mockResolvedValue(null)

    const wrapper = mountView()
    await flushPromises()

    expect(fetchImbalanceByCode).toHaveBeenCalledWith('600519.SH', { minutes: 60 })
    expect(fetchSpreadSignalByCode).toHaveBeenCalledWith('600519.SH', { minutes: 60 })
    expect(fetchBookLockByCode).toHaveBeenCalledWith('600519.SH', { minutes: 60 })
    // G18.x.b: depth aggregate default period is 5m
    expect(fetchDepthAggregateByCode).toHaveBeenCalledWith('600519.SH', { period: '5m' })
    expect(wrapper.html()).toContain('data-test="imbalance-panel-stub"')
    expect(wrapper.html()).toContain('data-test="spread-panel-stub"')
    expect(wrapper.html()).toContain('data-test="book-lock-panel-stub"')
    expect(wrapper.html()).toContain('data-test="depth-profile-panel-stub"')
    expect(wrapper.html()).toContain('data-tscode="600519.SH"')
    // 0 rows on null
    expect(wrapper.html()).toContain('data-len="0"')
    wrapper.unmount()
  })

  it('passes imbalance + spread rows through to the panels when API returns data', async () => {
    mockedRoute.params = { code: '000001.SZ' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '000001.SZ', name: '平安银行', market: 'SZ' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '000001.SZ', freq: 'daily', adj: 'qfq', points: [] } as never)

    const { fetchImbalanceByCode, fetchSpreadSignalByCode, fetchBookLockByCode } = await import('@/api/extra_signals')
    vi.mocked(fetchImbalanceByCode).mockResolvedValue({
      ts_code: '000001.SZ',
      minutes: 60,
      count: 1,
      items: [
        { id: 1, ts_code: '000001.SZ', signal_time: '2026-07-22T10:00:00Z', bid_total: '1000', ask_total: '100', imbalance_pct: '0.8182', signal_type: 'imbalance_buy_extreme', levels_used: 5, created_at: '2026-07-22T10:00:00Z' },
      ],
    })
    vi.mocked(fetchSpreadSignalByCode).mockResolvedValue({
      ts_code: '000001.SZ',
      minutes: 60,
      count: 2,
      items: [
        { id: 1, ts_code: '000001.SZ', signal_time: '2026-07-22T10:00:00Z', bid1: '100', ask1: '102', curr_spread_pct: '0.02', baseline_spread_pct: '0.001', ratio: '20', signal_type: 'spread_widening', window_minutes: 5, created_at: '2026-07-22T10:00:00Z' },
        { id: 2, ts_code: '000001.SZ', signal_time: '2026-07-22T10:01:00Z', bid1: '100', ask1: '101.5', curr_spread_pct: '0.015', baseline_spread_pct: '0.001', ratio: '15', signal_type: 'spread_widening', window_minutes: 5, created_at: '2026-07-22T10:01:00Z' },
      ],
    })
    // G18.10 cleanup: book_lock rows (L1 crossed/locked).
    vi.mocked(fetchBookLockByCode).mockResolvedValue({
      ts_code: '000001.SZ',
      minutes: 60,
      count: 3,
      items: [
        { id: 1, ts_code: '000001.SZ', signal_time: '2026-07-22T10:00:00Z', bid1: '100.05', ask1: '100.00', lock_type: 'crossed', created_at: '2026-07-22T10:00:00Z' },
        { id: 2, ts_code: '000001.SZ', signal_time: '2026-07-22T10:01:00Z', bid1: '100.00', ask1: '100.00', lock_type: 'locked', created_at: '2026-07-22T10:01:00Z' },
        { id: 3, ts_code: '000001.SZ', signal_time: '2026-07-22T10:02:00Z', bid1: '100.10', ask1: '100.00', lock_type: 'crossed', created_at: '2026-07-22T10:02:00Z' },
      ],
    })

    const wrapper = mountView()
    await flushPromises()

    // Imbalance panel sees 1 row, spread panel sees 2.
    // The stub template uses data-len for the row count.
    const html = wrapper.html()
    // Both panels share the same data-tscode attribute on
    // the same element (only one of each kind per page);
    // use a per-panel selector via data-test.
    expect(html).toContain('data-test="imbalance-panel-stub"')
    expect(html).toContain('data-test="spread-panel-stub"')
    expect(html).toContain('data-test="book-lock-panel-stub"')
    // Verify row counts via the data-len attr on each.
    const imbMatch = html.match(/data-test="imbalance-panel-stub"[^>]*data-len="(\d+)"/)
    const spMatch = html.match(/data-test="spread-panel-stub"[^>]*data-len="(\d+)"/)
    const blMatch = html.match(/data-test="book-lock-panel-stub"[^>]*data-len="(\d+)"/)
    expect(imbMatch?.[1]).toBe('1')
    expect(spMatch?.[1]).toBe('2')
    expect(blMatch?.[1]).toBe('3')
    wrapper.unmount()
  })

  // G18.11a: 撤单柱状图 panel. The bar chart is mounted
  // alongside the G18.5 badge in the same 盘口 cell, sharing
  // the same data prop (no extra fetch). We only assert
  // that the chart stub is rendered with the right
  // bucket_minutes and that data is forwarded.
  it('renders the G18.11a cancel-signal bar chart with 5-minute buckets and no data on null', async () => {
    mockedRoute.params = { code: '600519.SH' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '600519.SH', name: '贵州茅台', market: 'SH' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '600519.SH', freq: 'daily', adj: 'qfq', points: [] } as never)

    const { fetchCancelSignalByCode } = await import('@/api/cancel_signal')
    vi.mocked(fetchCancelSignalByCode).mockResolvedValue(null)

    const wrapper = mountView()
    await flushPromises()

    // The bar chart stub should be in the DOM with the
    // configured bucket size and "no data" state.
    expect(wrapper.html()).toContain('data-test="cancel-bar-chart-stub"')
    expect(wrapper.html()).toContain('data-bucket="5"')
    expect(wrapper.html()).toContain('data-hasdata="false"')
    // The badge stub should still be there too.
    expect(wrapper.html()).toContain('data-test="cancel-badge-stub"')
    wrapper.unmount()
  })

  it('passes cancel-signal rows through to the bar chart when API returns data', async () => {
    mockedRoute.params = { code: '000001.SZ' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '000001.SZ', name: '平安银行', market: 'SZ' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '000001.SZ', freq: 'daily', adj: 'qfq', points: [] } as never)

    const { fetchCancelSignalByCode } = await import('@/api/cancel_signal')
    vi.mocked(fetchCancelSignalByCode).mockResolvedValue({
      ts_code: '000001.SZ',
      minutes: 60,
      count: 3,
      items: [
        { id: 1, ts_code: '000001.SZ', signal_time: '2026-07-22T10:25:00Z', side: 'buy', level: 1, price: '10.00', volume_before: '200', volume_after: '50', volume_drop: '150', signal_type: 'rapid_drop', created_at: '2026-07-22T10:25:00Z' },
        { id: 2, ts_code: '000001.SZ', signal_time: '2026-07-22T10:25:30Z', side: 'sell', level: 2, price: '10.05', volume_before: '300', volume_after: '0', volume_drop: '300', signal_type: 'sudden_clear', created_at: '2026-07-22T10:25:30Z' },
        { id: 3, ts_code: '000001.SZ', signal_time: '2026-07-22T10:11:00Z', side: 'buy', level: 1, price: '10.00', volume_before: '100', volume_after: '20', volume_drop: '80', signal_type: 'rapid_drop', created_at: '2026-07-22T10:11:00Z' },
      ],
    })

    const wrapper = mountView()
    await flushPromises()

    // Both badge and bar chart should see the same data.
    const html = wrapper.html()
    expect(html).toContain('data-test="cancel-badge-stub"')
    expect(html).toContain('data-test="cancel-bar-chart-stub"')
    expect(html).toContain('data-hasdata="true"')
    // bucket_minutes was forwarded
    expect(html).toContain('data-bucket="5"')
    wrapper.unmount()
  })

  // G18.11b: 大单 side-flow bar chart. The parent's
  // fetch window is bumped from 1 day (minutes: 1440) to
  // 14 days (minutes: 1440 * 14) so the bar has enough
  // data to draw a meaningful trend. The LargeOrderStream
  // is unchanged in behavior — its `days="1"` prop still
  // means "today only" because G18.11b also fixed the
  // `days` prop to actually filter.
  it('bumps large-order fetch window to 14 days and wires the side-flow bar chart', async () => {
    mockedRoute.params = { code: '600519.SH' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '600519.SH', name: '贵州茅台', market: 'SH' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '600519.SH', freq: 'daily', adj: 'qfq', points: [] } as never)

    const { fetchLargeOrderByCode } = await import('@/api/large_order')
    vi.mocked(fetchLargeOrderByCode).mockResolvedValue(null)

    const wrapper = mountView()
    await flushPromises()

    // 14 days = 1440 * 14 = 20160 minutes
    expect(fetchLargeOrderByCode).toHaveBeenCalledWith('600519.SH', { minutes: 20160 })
    // Stream keeps today only
    const streamMatch = wrapper.html().match(/data-test="lo-stream-stub"[^>]*data-days="(\d+)"/)
    expect(streamMatch?.[1]).toBe('1')
    // Bar uses the full 14-day window
    const barMatch = wrapper.html().match(/data-test="lo-side-flow-stub"[^>]*data-daysago="(\d+)"/)
    expect(barMatch?.[1]).toBe('14')
    wrapper.unmount()
  })

  it('passes large-order rows through to both the stream and the side-flow bar', async () => {
    mockedRoute.params = { code: '000001.SZ' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '000001.SZ', name: '平安银行', market: 'SZ' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '000001.SZ', freq: 'daily', adj: 'qfq', points: [] } as never)

    const { fetchLargeOrderByCode } = await import('@/api/large_order')
    vi.mocked(fetchLargeOrderByCode).mockResolvedValue({
      ts_code: '000001.SZ',
      days: 14,
      count: 2,
      items: [
        { id: 1, ts_code: '000001.SZ', trade_time: '2026-07-22', side: 'buy', price: '0', volume: '0', amount: '10000000', tier: '5m', order_type: '主力', created_at: '2026-07-22', updated_at: '2026-07-22' },
        { id: 2, ts_code: '000001.SZ', trade_time: '2026-07-21', side: 'sell', price: '0', volume: '0', amount: '3000000', tier: '1m', order_type: '大单', created_at: '2026-07-21', updated_at: '2026-07-21' },
      ],
    })

    const wrapper = mountView()
    await flushPromises()

    const html = wrapper.html()
    expect(html).toContain('data-test="lo-stream-stub"')
    expect(html).toContain('data-test="lo-side-flow-stub"')
    // Both panels see data
    expect(html.match(/data-test="lo-stream-stub"[^>]*data-hasdata="true"/)).toBeTruthy()
    expect(html.match(/data-test="lo-side-flow-stub"[^>]*data-hasdata="true"/)).toBeTruthy()
    wrapper.unmount()
  })

  // G18.11c: 盘口 period radio group. Default is '5m'
  // (matches the prior hard-coded behavior, so existing
  // users see no change on first load).
  it('renders the 盘口 period radio group with default 5m and three options', async () => {
    mockedRoute.params = { code: '600519.SH' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '600519.SH', name: '贵州茅台', market: 'SH' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '600519.SH', freq: 'daily', adj: 'qfq', points: [] } as never)

    const wrapper = mountView()
    await flushPromises()

    const html = wrapper.html()
    // The radio group stub exposes the current modelValue.
    expect(html).toMatch(/data-test="el-radio-group-stub" data-value="5m"/)
    // Three radio buttons (1m, 5m, 15m) with the right values.
    const buttons = html.match(/data-test="el-radio-button-stub" value="(\d+m)"/g) ?? []
    expect(buttons).toHaveLength(3)
    expect(buttons.join(',')).toContain('value="1m"')
    expect(buttons.join(',')).toContain('value="5m"')
    expect(buttons.join(',')).toContain('value="15m"')
    wrapper.unmount()
  })

  it('fetches cancel-signal with the default-5m window (60 minutes) on initial load', async () => {
    mockedRoute.params = { code: '600519.SH' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '600519.SH', name: '贵州茅台', market: 'SH' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '600519.SH', freq: 'daily', adj: 'qfq', points: [] } as never)

    const { fetchCancelSignalByCode } = await import('@/api/cancel_signal')
    vi.mocked(fetchCancelSignalByCode).mockResolvedValue(null)

    const wrapper = mountView()
    await flushPromises()

    // Default 5m → 60min window, exactly once on initial load.
    expect(vi.mocked(fetchCancelSignalByCode)).toHaveBeenCalledTimes(1)
    expect(vi.mocked(fetchCancelSignalByCode)).toHaveBeenLastCalledWith('600519.SH', { minutes: 60 })
    wrapper.unmount()
  })

  it('refetches cancel-signal with a new window when the period changes', async () => {
    mockedRoute.params = { code: '600519.SH' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '600519.SH', name: '贵州茅台', market: 'SH' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '600519.SH', freq: 'daily', adj: 'qfq', points: [] } as never)

    const { fetchCancelSignalByCode } = await import('@/api/cancel_signal')
    vi.mocked(fetchCancelSignalByCode).mockResolvedValue(null)

    const wrapper = mountView()
    await flushPromises()

    // Switch to '1m' (30min window) and '15m' (120min window)
    // in sequence. Each switch should re-fire the cancel
    // signal fetch with the matching minutes.
    const radioGroup = wrapper.find('[data-test="el-radio-group-stub"]')
    // The stub doesn't fully emulate v-model wiring, so
    // we set pankouPeriod directly via the component's
    // exposed state. We do this by finding the radio
    // group and triggering a change with the new value.
    await radioGroup.setValue('1m')
    await flushPromises()
    expect(vi.mocked(fetchCancelSignalByCode)).toHaveBeenLastCalledWith('600519.SH', { minutes: 30 })

    await radioGroup.setValue('15m')
    await flushPromises()
    expect(vi.mocked(fetchCancelSignalByCode)).toHaveBeenLastCalledWith('600519.SH', { minutes: 120 })

    // And back to 5m (60min window).
    await radioGroup.setValue('5m')
    await flushPromises()
    expect(vi.mocked(fetchCancelSignalByCode)).toHaveBeenLastCalledWith('600519.SH', { minutes: 60 })

    // 1 initial + 3 changes = 4 calls total
    expect(vi.mocked(fetchCancelSignalByCode)).toHaveBeenCalledTimes(4)
    wrapper.unmount()
  })

  it('passes the period-aware bucket size to the cancel-signal bar chart', async () => {
    mockedRoute.params = { code: '600519.SH' }
    vi.mocked(fetchStockDetail).mockResolvedValue({ ts_code: '600519.SH', name: '贵州茅台', market: 'SH' } as never)
    vi.mocked(fetchRealtime).mockResolvedValue({ quotes: [] } as never)
    vi.mocked(fetchKLine).mockResolvedValue({ ts_code: '600519.SH', freq: 'daily', adj: 'qfq', points: [] } as never)

    const wrapper = mountView()
    await flushPromises()

    // Default 5m → bucket=5
    expect(wrapper.html()).toMatch(/data-test="cancel-bar-chart-stub"[^>]*data-bucket="5"/)

    // Switch to 1m → bucket=1
    const radioGroup = wrapper.find('[data-test="el-radio-group-stub"]')
    await radioGroup.setValue('1m')
    await flushPromises()
    expect(wrapper.html()).toMatch(/data-test="cancel-bar-chart-stub"[^>]*data-bucket="1"/)

    // Switch to 15m → bucket=15
    await radioGroup.setValue('15m')
    await flushPromises()
    expect(wrapper.html()).toMatch(/data-test="cancel-bar-chart-stub"[^>]*data-bucket="15"/)
    wrapper.unmount()
  })
})
