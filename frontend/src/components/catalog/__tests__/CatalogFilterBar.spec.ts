import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import CatalogFilterBar from '../CatalogFilterBar.vue'

function mountBar(overrides: Record<string, unknown> = {}) {
  return mount(CatalogFilterBar, {
    props: {
      isZh: true,
      query: '',
      availabilityState: 'all',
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
  it('searches all vendors and keeps selected vendors visible after collapsing', async () => {
    const wrapper = mountBar({ vendorOptions: Array.from({ length: 15 }, (_, i) => `vendor-${i}`), selectedVendors: ['zhipu'] })
    const expand = wrapper.get('[data-testid="filter-vendors-expand"]')
    await expand.trigger('click')
    await wrapper.get('input[aria-label="搜索厂商"]').setValue('智谱')
    expect(wrapper.find('[data-testid="filter-vendor-vendor-1"]').exists()).toBe(false)
    await expand.trigger('click')
    expect(wrapper.get('[data-testid="filter-vendor-zhipu"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-testid="modality-pill-speech_recognition"]').text()).toBe('语音识别')
    expect(wrapper.get('[data-testid="modality-pill-image_generation"]').text()).toBe('图像生成')
  })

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

  it('renders 2-tier toolbar with only-connected toggle (false by default), More filters popover, and ignores deprecated snapshot/origin props', async () => {
    const wrapper = mountBar({
      isZh: true,
      discoveredRegions: ['us', 'eu'],
      asOf: '2026-11-22T00:00:00Z',
      originFilter: 'pi_supplement'
    })

    const onlyConnectedBtn = wrapper.get('[data-testid="filter-only-connected"]')
    expect(onlyConnectedBtn.text()).toContain('仅看已接入')
    expect(onlyConnectedBtn.attributes('aria-pressed')).toBe('false')
    expect(wrapper.find('[data-testid="filter-more-count"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="filter-free-only"]').text()).toContain('仅看免费')
    expect(wrapper.get('[data-testid="modality-pill-pdf"]').text()).toBe('PDF')
    expect(wrapper.find('[data-testid="filter-more-popover"]').exists()).toBe(false)

    await onlyConnectedBtn.trigger('click')
    expect(wrapper.emitted('selectAvailability')).toEqual([['live']])

    await wrapper.get('[data-testid="filter-more-toggle"]').trigger('click')
    const popover = wrapper.get('[data-testid="filter-more-popover"]')
    expect(popover.text()).toContain('API 格式')
    expect(popover.text()).toContain('零数据留存')
    expect(popover.text()).not.toContain('包含未开放的模型')
    expect(popover.find('[data-testid="filter-include-coming-soon"]').exists()).toBe(false)

    const enLiveWrapper = mountBar({
      isZh: false,
      availabilityState: 'live'
    })
    const enOnlyConnectedBtn = enLiveWrapper.get('[data-testid="filter-only-connected"]')
    expect(enOnlyConnectedBtn.text()).toContain('Connected only')
    expect(enOnlyConnectedBtn.attributes('aria-pressed')).toBe('true')
    expect(enLiveWrapper.find('[data-testid="filter-more-count"]').exists()).toBe(false)
    await enOnlyConnectedBtn.trigger('click')
    expect(enLiveWrapper.emitted('selectAvailability')).toEqual([['all']])

    const text = wrapper.text()
    for (const forbidden of ['快照', 'snapshot', '社区', '内置', 'registry', 'pi-ai', 'pi_supplement']) {
      expect(text.toLowerCase()).not.toContain(forbidden)
    }
    expect(text).not.toMatch(/\bpi\b/i)
  })
})
