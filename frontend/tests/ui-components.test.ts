import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'

import PageHeader from '@/components/ui/PageHeader.vue'
import SectionPanel from '@/components/ui/SectionPanel.vue'
import MetricCard from '@/components/ui/MetricCard.vue'
import SignalTag from '@/components/ui/SignalTag.vue'
import StateBlock from '@/components/ui/StateBlock.vue'

describe('shared intelligence desk UI components', () => {
  it('PageHeader renders context, title, summary and actions slot', () => {
    const wrapper = mount(PageHeader, {
      props: { eyebrow: 'MARKET INTELLIGENCE', title: '行情看板', summary: '盘中市场状态' },
      slots: { actions: '<button>刷新</button>' },
    })

    expect(wrapper.find('[data-test="page-header"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('MARKET INTELLIGENCE')
    expect(wrapper.text()).toContain('行情看板')
    expect(wrapper.text()).toContain('盘中市场状态')
    expect(wrapper.text()).toContain('刷新')
  })

  it('SectionPanel renders title, meta and body slot', () => {
    const wrapper = mount(SectionPanel, {
      props: { title: '主要指数', meta: '8 项' },
      slots: { default: '<div data-test="panel-body">指数内容</div>' },
    })

    expect(wrapper.find('[data-test="section-panel"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('主要指数')
    expect(wrapper.text()).toContain('8 项')
    expect(wrapper.find('[data-test="panel-body"]').exists()).toBe(true)
  })

  it('MetricCard exposes direction class without changing the value', () => {
    const wrapper = mount(MetricCard, {
      props: { label: '涨跌比', value: '1.42', detail: '较昨日', direction: 'up' },
    })

    expect(wrapper.find('[data-test="metric-card"]').classes()).toContain('is-up')
    expect(wrapper.text()).toContain('涨跌比')
    expect(wrapper.text()).toContain('1.42')
    expect(wrapper.text()).toContain('较昨日')
  })

  it('SignalTag maps semantic tone to a stable class', () => {
    const wrapper = mount(SignalTag, {
      props: { label: '实时连接', tone: 'brand' },
    })

    expect(wrapper.find('[data-test="signal-tag"]').classes()).toContain('tone-brand')
    expect(wrapper.text()).toContain('实时连接')
  })

  it('StateBlock renders loading, empty and error copy', () => {
    for (const state of ['loading', 'empty', 'error'] as const) {
      const wrapper = mount(StateBlock, {
        props: { state, title: `${state} 状态`, detail: '状态说明' },
      })

      expect(wrapper.find(`[data-state="${state}"]`).exists()).toBe(true)
      expect(wrapper.text()).toContain(`${state} 状态`)
      expect(wrapper.text()).toContain('状态说明')
    }
  })
})
