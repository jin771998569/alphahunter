import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { mockedRuns, mockedIndustries, mockedResults } = vi.hoisted(() => ({
  mockedRuns: vi.fn(),
  mockedIndustries: vi.fn(),
  mockedResults: vi.fn(),
}))

vi.mock('@/api/screener', () => ({
  fetchScreenRuns: mockedRuns,
  fetchScreenIndustries: mockedIndustries,
  fetchScreenResults: mockedResults,
}))

import ScreenerView from '@/views/ScreenerView.vue'

beforeEach(() => {
  mockedRuns.mockReset()
  mockedIndustries.mockReset()
  mockedResults.mockReset()
})

describe('ScreenerView', () => {
  it('renders industry ranking, candidate score, and warning state', async () => {
    mockedRuns.mockResolvedValue({ items: [{ id: 1, status: 'done', profile: 'swing', universe_count: 5000, filter_passed_count: 1, warnings: ['fund_missing'] }] })
    mockedIndustries.mockResolvedValue({ items: [{ id: 1, industry_code: 'BK0001', strength_score: 82, extra: { industry_name: '银行' } }] })
    mockedResults.mockResolvedValue({ items: [{ id: 3, ts_code: '000001.SZ', industry_code: 'BK0001', composite_score: 81.5, rank_in_run: 1, entered_ai: 1, factor_scores: { trend: 80 } }] })
    const wrapper = mount(ScreenerView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    expect(wrapper.text()).toContain('银行')
    expect(wrapper.text()).toContain('81.5')
    expect(wrapper.text()).toContain('fund_missing')
  })

  it('renders the empty state when no run exists', async () => {
    mockedRuns.mockResolvedValue({ items: [] })
    mockedIndustries.mockResolvedValue({ items: [] })
    const wrapper = mount(ScreenerView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    expect(wrapper.text()).toContain('该日期暂无筛选结果')
  })
})
