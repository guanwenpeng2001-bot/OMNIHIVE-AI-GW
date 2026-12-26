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

  it('defaults availability to all with onlyConnected=false, toggles live/all cleanly, preserves URL filters, and keeps live default sensible for pricing', async () => {
    listPublicModelsMock.mockResolvedValue({
      items: [],
      next_cursor: null,
      as_of: '2026-12-20T00:00:00Z'
    })

    // 1. Default (plaza): availabilityState='all', onlyConnected=false, no availability_state query param
    let plazaBrowser!: ReturnType<typeof useCatalogBrowser>
    const PlazaHarness = defineComponent({
      setup() {
        plazaBrowser = useCatalogBrowser({
          isZh: computed(() => false)
        })
        return {}
      },
      template: '<div />'
    })

    const plazaRouter = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/model-plaza', component: PlazaHarness }]
    })
    await plazaRouter.push('/model-plaza')
    await plazaRouter.isReady()

    mount(PlazaHarness, { global: { plugins: [plazaRouter] } })
    await plazaBrowser.load(true)
    await flushPromises()

    expect(plazaBrowser.availabilityState.value).toBe('all')
    expect(plazaBrowser.onlyConnected.value).toBe(false)
    expect(plazaBrowser.activeFilters.value).toBe(false)
    expect(listPublicModelsMock.mock.calls[0]?.[0]?.availability_state).toBeUndefined()

    plazaBrowser.setOnlyConnected(true)
    await flushPromises()
    expect(plazaBrowser.availabilityState.value).toBe('live')
    expect(plazaBrowser.onlyConnected.value).toBe(true)
    expect(plazaBrowser.activeFilters.value).toBe(true)
    expect(plazaRouter.currentRoute.value.query.connected).toBe('true')
    expect(listPublicModelsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({ connected: true }),
      expect.any(Object)
    )

    plazaBrowser.setOnlyConnected(false)
    await flushPromises()
    expect(plazaBrowser.availabilityState.value).toBe('all')
    expect(plazaBrowser.onlyConnected.value).toBe(false)
    expect(plazaRouter.currentRoute.value.query.availability_state).toBeUndefined()
    expect(
      listPublicModelsMock.mock.calls[listPublicModelsMock.mock.calls.length - 1]?.[0]
        ?.availability_state
    ).toBeUndefined()

    // 2. Preserves ?availability_state=catalog_only URL filter
    let catalogOnlyBrowser!: ReturnType<typeof useCatalogBrowser>
    const CatalogOnlyHarness = defineComponent({
      setup() {
        catalogOnlyBrowser = useCatalogBrowser({
          isZh: computed(() => false),
          defaultAvailability: 'all'
        })
        return {}
      },
      template: '<div />'
    })
    const catalogOnlyRouter = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/model-plaza', component: CatalogOnlyHarness }]
    })
    await catalogOnlyRouter.push('/model-plaza?availability_state=catalog_only')
    await catalogOnlyRouter.isReady()
    mount(CatalogOnlyHarness, { global: { plugins: [catalogOnlyRouter] } })
    await catalogOnlyBrowser.load(true)
    await flushPromises()

    expect(catalogOnlyBrowser.availabilityState.value).toBe('catalog_only')
    expect(catalogOnlyBrowser.onlyConnected.value).toBe(false)
    expect(catalogOnlyBrowser.activeFilters.value).toBe(true)
    expect(listPublicModelsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({ connected: undefined, availability_state: 'catalog_only' }),
      expect.any(Object)
    )

    // 3. Pricing defaults to availability_state=live and syncs ?availability_state=all when toggled off
    let pricingBrowser!: ReturnType<typeof useCatalogBrowser>
    const PricingHarness = defineComponent({
      setup() {
        pricingBrowser = useCatalogBrowser({
          isZh: computed(() => false),
          defaultAvailability: 'live'
        })
        return {}
      },
      template: '<div />'
    })
    const pricingRouter = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/pricing', component: PricingHarness }]
    })
    await pricingRouter.push('/pricing')
    await pricingRouter.isReady()
    mount(PricingHarness, { global: { plugins: [pricingRouter] } })
    await pricingBrowser.load(true)
    await flushPromises()

    expect(pricingBrowser.availabilityState.value).toBe('live')
    expect(pricingBrowser.onlyConnected.value).toBe(false)
    expect(pricingBrowser.activeFilters.value).toBe(false)
    expect(listPublicModelsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({ connected: undefined, availability_state: 'live' }),
      expect.any(Object)
    )

    pricingBrowser.setOnlyConnected(false)
    await flushPromises()
    expect(pricingBrowser.availabilityState.value).toBe('all')
    expect(pricingBrowser.onlyConnected.value).toBe(false)
    expect(pricingRouter.currentRoute.value.query.availability_state).toBe('all')

    pricingBrowser.resetFilters()
    await flushPromises()
    expect(pricingBrowser.availabilityState.value).toBe('live')
    expect(pricingBrowser.onlyConnected.value).toBe(false)
    expect(pricingRouter.currentRoute.value.query.availability_state).toBeUndefined()
  })
})
