import { defineComponent, computed } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useCatalogBrowser } from '../useCatalogBrowser'

const { listPublicModelsMock } = vi.hoisted(() => ({
  listPublicModelsMock: vi.fn()
}))

vi.mock('@/api/catalog', () => ({
  listPublicModels: listPublicModelsMock,
  isCatalogAbortError: () => false,
  isSnapshotExpiredError: () => false
}))

describe('useCatalogBrowser vendor filtering', () => {
  beforeEach(() => {
    listPublicModelsMock.mockReset()
  })

  it('parses ?vendor=, sends vendor query param, builds vendorOptions without leaking relay providers, and syncs resets', async () => {
    listPublicModelsMock.mockResolvedValue({
      items: [
        {
          id: 'm_1',
          provider: 'workbuddy',
          vendor: 'anthropic',
          model: 'claude-sonnet-4-5',
          display_name: 'Claude Sonnet 4.5',
          catalog_version: 'cv_1',
          modalities: ['text'],
          protocols: ['anthropic_messages'],
          actions: ['text.chat'],
          regions: ['us'],
          context_tokens: '200000',
          maturity: 'stable',
          catalog_state: 'listed',
          access_state: 'allowed',
          route_state: 'eligible',
          price_state: 'priced',
          input_rate: null,
          output_rate: null,
          evidence_state: 'fresh',
          observed_at: '2026-12-20T00:00:00Z'
        },
        {
          id: 'm_2',
          provider: 'cursor',
          model: 'gpt-4.1',
          display_name: 'GPT-4.1',
          catalog_version: 'cv_1',
          modalities: ['text'],
          protocols: ['openai_chat'],
          actions: ['text.chat'],
          regions: ['us'],
          context_tokens: '128000',
          maturity: 'stable',
          catalog_state: 'listed',
          access_state: 'allowed',
          route_state: 'eligible',
          price_state: 'priced',
          input_rate: null,
          output_rate: null,
          evidence_state: 'fresh',
          observed_at: '2026-12-20T00:00:00Z'
        }
      ],
      next_cursor: null,
      as_of: '2026-12-20T00:00:00Z'
    })

    let browser!: ReturnType<typeof useCatalogBrowser>
    const Harness = defineComponent({
      setup() {
        browser = useCatalogBrowser({
          isZh: computed(() => false),
          defaultAvailability: 'live'
        })
        return {}
      },
      template: '<div />'
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/model-plaza', component: Harness }]
    })
    await router.push('/model-plaza?vendor=anthropic,inclusionai')
    await router.isReady()

    mount(Harness, { global: { plugins: [router] } })
    await browser.load(true)
    await flushPromises()

    expect(browser.vendors.value).toEqual(['anthropic', 'ant'])
    expect(listPublicModelsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({
        vendor: ['anthropic', 'ant']
      }),
      expect.any(Object)
    )

    browser.resetFilters()
    await flushPromises()

    expect(browser.vendors.value).toEqual([])
    expect(router.currentRoute.value.query.vendor).toBeUndefined()
    expect(browser.vendorOptions.value).toEqual(['ant', 'anthropic', 'openai'])
    expect(browser.vendorOptions.value).not.toContain('workbuddy')
    expect(browser.vendorOptions.value).not.toContain('cursor')

    browser.toggleFilterByKey('vendor', 'openai')
    await flushPromises()

    expect(browser.vendors.value).toEqual(['openai'])
    expect(router.currentRoute.value.query.vendor).toEqual(['openai'])
    expect(listPublicModelsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({
        vendor: ['openai']
      }),
      expect.any(Object)
    )
  })
})
