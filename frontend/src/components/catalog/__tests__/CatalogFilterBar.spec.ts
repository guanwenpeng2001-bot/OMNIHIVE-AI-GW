import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import CatalogFilterBar from '../CatalogFilterBar.vue'

function mountBar(overrides: Record<string, unknown> = {}) {
  return mount(CatalogFilterBar, {
    props: {
      isZh: true,
      query: '',
      availabilityState: 'live',
      billingFilter: 'all',
      activeModalityPill: 'all',
      selectedVendors: [],
      vendorOptions: ['alibaba', 'anthropic', 'zhipu'],
      sort: 'availability',
      viewMode: 'table',
      activeFilters: false,
      ...overrides
    }
  })
}

describe('CatalogFilterBar vendor filters', () => {
  it('renders translated zh/en vendor labels with icons and emits toggleFilter vendor', async () => {
    const zhWrapper = mountBar({ isZh: true, selectedVendors: ['zhipu'] })
    expect(zhWrapper.text()).toContain('厂商')
    expect(zhWrapper.get('[data-testid="filter-vendor-zhipu"]').text()).toContain('智谱 GLM')
    expect(zhWrapper.get('[data-testid="filter-vendor-alibaba"]').text()).toContain('阿里通义 Qwen')
    expect(zhWrapper.get('[data-testid="filter-vendor-zhipu"]').attributes('aria-pressed')).toBe('true')
    expect(zhWrapper.get('[data-testid="filter-vendor-zhipu"] svg').exists()).toBe(true)

    await zhWrapper.get('[data-testid="filter-vendor-anthropic"]').trigger('click')
    expect(zhWrapper.emitted('toggleFilter')).toEqual([['vendor', 'anthropic']])

    const enWrapper = mountBar({ isZh: false })
    expect(enWrapper.text()).toContain('Vendor')
    expect(enWrapper.get('[data-testid="filter-vendor-zhipu"]').text()).toContain('Zhipu GLM')
    expect(enWrapper.get('[data-testid="filter-vendor-alibaba"]').text()).toContain('Alibaba Qwen')
  })

  it('keeps URL-selected vendor visible even when vendorOptions has not loaded it yet', () => {
    const wrapper = mountBar({
      isZh: false,
      vendorOptions: [],
      selectedVendors: ['deepseek']
    })
    const chip = wrapper.get('[data-testid="filter-vendor-deepseek"]')
    expect(chip.text()).toContain('DeepSeek')
    expect(chip.attributes('aria-pressed')).toBe('true')
  })
})
