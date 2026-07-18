import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/fundamental', () => ({
  fetchFinancial: vi.fn(),
  fetchFinancialHistory: vi.fn(),
}))

import { fetchFinancial, fetchFinancialHistory } from '@/api/fundamental'
import FinancialView from '@/views/FinancialView.vue'

function mountView() {
  return mount(FinancialView, {
    global: {
      stubs: {
        'el-input': {
          inheritAttrs: false,
          props: ['modelValue'],
          template: '<input :value="modelValue">',
        },
        'el-button': {
          template: '<button><slot /></button>',
        },
      },
    },
  })
}

describe('FinancialView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('explains that missing reports are filled incrementally', async () => {
    const notFound = Object.assign(new Error('not found'), {
      response: { status: 404 },
    })
    vi.mocked(fetchFinancial).mockRejectedValue(notFound)
    vi.mocked(fetchFinancialHistory).mockRejectedValue(notFound)

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.text()).toContain('财务数据正在按披露期增量同步')
    expect(wrapper.text()).not.toContain('目前是 stub')
    wrapper.unmount()
  })
})
