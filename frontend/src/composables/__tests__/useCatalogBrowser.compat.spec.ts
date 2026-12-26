import { computed, defineComponent, h } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { CatalogListParams } from '@/features/catalog/contract'
import CatalogFilterBar from '@/components/catalog/CatalogFilterBar.vue'
import { useCatalogBrowser } from '../useCatalogBrowser'

const { listMock } = vi.hoisted(() => ({ listMock: vi.fn() }))
vi.mock('@/api/catalog', () => ({
  listPublicModels: listMock,
  isCatalogAbortError: () => false,
  isSnapshotExpiredError: () => false
}))

const mounted: Array<{ unmount: () => void }> = []
const items = [
  { id: 'live-connected', provider: 'openai', model: 'live', connected: true, availability_state: 'live', billing: { state: 'priced' } },
  { id: 'unpublished-connected', provider: 'openai', model: 'unpublished', connected: true, availability_state: 'catalog_only', billing: { state: 'priced' } },
  { id: 'unpublished-disconnected', provider: 'openai', model: 'disconnected', connected: false, availability_state: 'catalog_only', billing: { state: 'unpriced' } }
]

async function createBrowser(path: string, defaultAvailability: 'all' | 'live' = 'all') {
  let browser!: ReturnType<typeof useCatalogBrowser>
  const Harness = defineComponent({
    setup() {
      browser = useCatalogBrowser({ isZh: computed(() => false), defaultAvailability })
      return () => h(CatalogFilterBar, {
        isZh: false,
        query: browser.query.value,
        availabilityState: browser.availabilityState.value,
        billingFilter: browser.billingFilter.value,
        activeModalityPill: browser.activeModalityPill.value,
        selectedProtocols: browser.selectedProtocols.value,
        sort: browser.sort.value,
        viewMode: browser.viewMode.value,
        activeFilters: browser.activeFilters.value,
        compatibilityFilters: browser.compatibilityFilters.value,
        onSelectAvailability: browser.selectAvailabilityState,
        onSelectBilling: browser.selectBillingFilter,
        onSelectModalityPill: browser.selectModalityPill,
        onReset: browser.resetFilters
      })
    }
  })
  const router = createRouter({ history: createMemoryHistory(), routes: [
    { path: '/pricing', component: Harness },
    { path: '/model-plaza', component: Harness }
  ] })
  await router.push(path)
  await router.isReady()
  const wrapper = mount(Harness, { global: { plugins: [router] } })
  mounted.push(wrapper)
  return { browser, router, wrapper }
}

function expectRequest(params: Partial<CatalogListParams>) {
  expect(listMock).toHaveBeenLastCalledWith(expect.objectContaining(params), expect.any(Object))
}

beforeEach(() => {
  listMock.mockReset()
  listMock.mockImplementation(async (params) => ({
    items: items.filter((item) =>
      (params.connected === undefined || item.connected === params.connected) &&
      (!params.availability_state || item.availability_state === params.availability_state)
    ),
    next_cursor: null
  }))
})

afterEach(() => {
  for (const wrapper of mounted.splice(0)) wrapper.unmount()
})

describe('catalog compatibility', () => {
  it('applies the input filter within a legacy channel after sorting and reloading', async () => {
    listMock.mockResolvedValue({ items: [
      { ...items[0], modalities: ['text'] },
      { ...items[1], modalities: ['text', 'image'] }
    ] })
    const { browser, router } = await createBrowser('/model-plaza?channel=text&modality=image')
    await browser.load()
    expect(listMock).toHaveBeenCalledWith(expect.objectContaining({ modality: ['text'] }), expect.any(Object))
    expect(browser.displayedViewModels.value.map((item) => item.id)).toEqual([items[1].id])
    browser.setSort('name')
    await flushPromises()
    expect(router.currentRoute.value.query).toMatchObject({ channel: 'text', modality: ['image'] })
    const reloaded = await createBrowser(router.currentRoute.value.fullPath)
    await reloaded.browser.load()
    expect(reloaded.browser.displayedViewModels.value.map((item) => item.id)).toEqual([items[1].id])
    browser.selectModalityPill('all')
    await flushPromises()
    expect(router.currentRoute.value.query.channel).toBeUndefined()
    expect(router.currentRoute.value.query.modality).toBeUndefined()
  })

  it('preserves the pricing default after sorting and reloading a scoped link', async () => {
    const { browser, router } = await createBrowser('/pricing?availability=requires_scope', 'live')
    browser.setSort('name')
    await flushPromises()
    const reloaded = await createBrowser(router.currentRoute.value.fullPath, 'live')
    expect(reloaded.browser.availabilityState.value).toBe('live')
    reloaded.browser.setOnlyConnected(false)
    await flushPromises()
    expectRequest({ availability: 'requires_scope', availability_state: undefined, connected: undefined })
  })

  it('restores the default pricing request after toggling off and on, even across reloads', async () => {
    const { browser, router, wrapper } = await createBrowser('/pricing', 'live')
    await browser.load()
    expectRequest({ availability_state: 'live', connected: undefined })
    expect(browser.displayedViewModels.value.map((vm) => vm.id)).toEqual(['live-connected'])

    const toggle = wrapper.get('[data-testid="filter-only-connected"]')
    expect(toggle.attributes('aria-pressed')).toBe('true')
    await toggle.trigger('click')
    await flushPromises()
    expectRequest({ availability_state: undefined, connected: undefined })
    const reloaded = await createBrowser(router.currentRoute.value.fullPath, 'live')
    for (const page of [{ browser, router, wrapper }, reloaded]) {
      await page.wrapper.get('[data-testid="filter-only-connected"]').trigger('click')
      await flushPromises()
      expectRequest({ availability_state: 'live', connected: undefined })
      expect(page.browser.displayedViewModels.value.map((vm) => vm.id)).toEqual(['live-connected'])
      expect(page.router.currentRoute.value.query).toEqual({})
    }
  })

  it('allows an explicit connection query to include unpublished models on pricing', async () => {
    const { browser, wrapper } = await createBrowser('/pricing?connected=true', 'live')
    await browser.load()
    expectRequest({ availability_state: undefined, connected: true })
    expect(browser.displayedViewModels.value.map((vm) => vm.id)).toContain('unpublished-connected')
    const button = wrapper.get('[data-testid="filter-only-connected"]')
    await button.trigger('click')
    await flushPromises()
    expect(browser.displayedViewModels.value).toHaveLength(3)
    await button.trigger('click')
    await flushPromises()
    expectRequest({ availability_state: undefined, connected: true })
    expect(browser.displayedViewModels.value.map((vm) => vm.id)).toEqual(['live-connected', 'unpublished-connected'])
  })

  it('treats availability_state as independent of connection on both public pages', async () => {
    for (const [path, defaultAvailability] of [
      ['/model-plaza?availability_state=catalog_only', 'all'],
      ['/pricing?availability_state=catalog_only', 'live'],
      ['/model-plaza?availability_state=live', 'all']
    ] as const) {
      const { browser } = await createBrowser(path, defaultAvailability)
      await browser.load()
      const expected = path.endsWith('catalog_only') ? 'catalog_only' : 'live'
      expectRequest({ availability_state: expected, connected: undefined })
      if (expected === 'catalog_only') {
        expect(browser.displayedViewModels.value.map((vm) => vm.id)).toEqual([
          'unpublished-connected', 'unpublished-disconnected'
        ])
      }
    }
  })

  it('restores provider and priced billing through sorting, pagination, and visible reset', async () => {
    listMock.mockImplementation(async (params) => ({
      items: [],
      next_cursor: params.cursor ? null : 'page-2'
    }))
    const { browser, router, wrapper } = await createBrowser(
      '/model-plaza?provider=openai,anthropic&billing=priced'
    )
    await browser.load()
    expectRequest({ provider: ['openai', 'anthropic'], billing: 'priced' })
    expect(browser.activeFilters.value).toBe(true)
    expect(wrapper.find('[data-testid="filter-reset"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('openai')
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('priced')

    browser.setSort('name')
    await flushPromises()
    expect(router.currentRoute.value.query).toMatchObject({
      provider: ['openai', 'anthropic'], billing: 'priced', sort: 'name'
    })
    await browser.load(false)
    expectRequest({ provider: ['openai', 'anthropic'], billing: 'priced', sort: 'name', cursor: 'page-2' })

    await wrapper.get('[data-testid="filter-reset"]').trigger('click')
    await flushPromises()
    expect(browser.activeFilters.value).toBe(false)
    expect(router.currentRoute.value.query.provider).toBeUndefined()
    expect(router.currentRoute.value.query.billing).toBeUndefined()
    expectRequest({ provider: undefined, billing: undefined })
  })

  it('retains applied action and unrelated query parameters when sorting and resetting', async () => {
    const { browser, router } = await createBrowser(
      '/model-plaza?action=text.chat&utm_source=docs&campaign=launch#overview'
    )
    await browser.load()
    browser.setSort('name')
    await flushPromises()
    expect(router.currentRoute.value.query).toMatchObject({
      action: ['text.chat'], utm_source: 'docs', campaign: 'launch'
    })
    expectRequest({ action: ['text.chat'] })

    browser.resetFilters()
    await flushPromises()
    expect(router.currentRoute.value.query).toMatchObject({ utm_source: 'docs', campaign: 'launch' })
    expect(router.currentRoute.value.query.action).toBeUndefined()
    expect(router.currentRoute.value.hash).toBe('#overview')
  })

  it('restores old unavailable bookmarks and clears them on either page', async () => {
    for (const [path, defaultAvailability] of [
      ['/model-plaza?availability=unavailable', 'all'],
      ['/pricing?availability_state=unavailable', 'live']
    ] as const) {
      const { browser, router, wrapper } = await createBrowser(path, defaultAvailability)
      await browser.load()
      expectRequest({ availability: 'unavailable', availability_state: undefined, connected: undefined })
      expect(browser.activeFilters.value).toBe(true)
      browser.setSort('name')
      await flushPromises()
      expect(router.currentRoute.value.query.availability).toBe('unavailable')
      await wrapper.get('[data-testid="filter-reset"]').trigger('click')
      await flushPromises()
      expect(router.currentRoute.value.query.availability).toBeUndefined()
      expect(router.currentRoute.value.query.availability_state).toBeUndefined()
      expect(browser.activeFilters.value).toBe(false)
    }
  })

  it('preserves repeated legacy modalities until a new pill is selected', async () => {
    const { browser, router, wrapper } = await createBrowser(
      '/model-plaza?modality=text&modality=image_generation'
    )
    await browser.load()
    expectRequest({ modality: ['text', 'image_generation'] })
    expect(browser.activeFilters.value).toBe(true)
    expect(wrapper.find('[data-testid="filter-reset"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('text')
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('image_generation')
    expect(wrapper.get('[data-testid="modality-pill-text"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-testid="modality-pill-image_generation"]').attributes('aria-pressed')).toBe('true')
    browser.setSort('name')
    await flushPromises()
    expect(router.currentRoute.value.query.modality).toEqual(['text', 'image_generation'])
    await wrapper.get('[data-testid="modality-pill-text"]').trigger('click')
    await flushPromises()
    expectRequest({ modality: ['text'] })
    await wrapper.get('[data-testid="filter-reset"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.modality).toBeUndefined()
  })

  it('preserves an explicit connection and availability intersection', async () => {
    const { browser, router, wrapper } = await createBrowser(
      '/pricing?connected=true&availability_state=catalog_only', 'live'
    )
    await browser.load()
    expectRequest({ connected: true, availability_state: 'catalog_only' })
    expect(browser.displayedViewModels.value.map((vm) => vm.id)).toEqual(['unpublished-connected'])
    expect(browser.activeFilters.value).toBe(true)
    browser.setSort('name')
    await flushPromises()
    expect(router.currentRoute.value.query).toMatchObject({
      connected: 'true', availability_state: 'catalog_only'
    })
    await wrapper.get('[data-testid="filter-reset"]').trigger('click')
    await flushPromises()
    expectRequest({ connected: undefined, availability_state: 'live' })
  })

  it('retains varied billing, repeated providers, and legacy retention until reset', async () => {
    const { browser, router, wrapper } = await createBrowser(
      '/model-plaza?provider=openai,anthropic&provider=google&billing=varies&retention=zero,30d'
    )
    await browser.load()
    expectRequest({
      provider: ['openai', 'anthropic', 'google'], billing: 'conflict', retention: ['zero', '30d']
    })
    browser.setZeroRetentionOnly(false)
    await flushPromises()
    expectRequest({ billing: 'conflict', retention: ['30d'] })
    expect(router.currentRoute.value.query).toMatchObject({
      provider: ['openai', 'anthropic', 'google'], billing: 'varies', retention: ['30d']
    })
    await wrapper.get('[data-testid="filter-reset"]').trigger('click')
    await flushPromises()
    expect(browser.activeFilters.value).toBe(false)
    expect(router.currentRoute.value.query.provider).toBeUndefined()
    expect(router.currentRoute.value.query.billing).toBeUndefined()
    expect(router.currentRoute.value.query.retention).toBeUndefined()
  })

  it('does not hide server-matched unavailable models when their presentation is catalog-only', async () => {
    listMock.mockResolvedValue({
      items: [{
        id: 'unavailable-catalog',
        provider: 'openai',
        model: 'unavailable-catalog',
        connected: true,
        availability_state: 'catalog_only',
        availability: { state: 'unavailable', publication: 'unpublished', reason: 'platform_catalog' },
        billing: { state: 'unpriced' }
      }],
      next_cursor: null
    })
    const { browser } = await createBrowser('/model-plaza?availability=unavailable')
    await browser.load()
    expectRequest({ availability: 'unavailable' })
    expect(browser.displayedViewModels.value.map((vm) => vm.id)).toEqual(['unavailable-catalog'])
  })

  it('carries intersected connection, availability, and bookmark filters to every page', async () => {
    listMock.mockImplementation(async (params) => ({
      items: [],
      next_cursor: params.cursor ? null : 'page-2'
    }))
    const { browser, router } = await createBrowser(
      '/pricing?connected=true&availability_state=catalog_only&provider=openai&billing=priced' +
      '&action=text.chat&modality=text&modality=image_generation&protocol=openai_chat&region=us&retention=zero',
      'live'
    )
    await browser.load()
    await browser.load(false)
    expectRequest({
      connected: true,
      availability_state: 'catalog_only',
      provider: ['openai'],
      billing: 'priced',
      action: ['text.chat'],
      modality: ['text', 'image_generation'],
      protocol: ['openai_chat'],
      region: ['us'],
      retention: ['zero'],
      cursor: 'page-2'
    })
    browser.setSort('name')
    await flushPromises()
    expect(router.currentRoute.value.query).toMatchObject({
      connected: 'true', availability_state: 'catalog_only', provider: ['openai'], billing: 'priced',
      action: ['text.chat'], modality: ['text', 'image_generation'], protocol: ['openai_chat'],
      region: ['us'], retention: ['zero']
    })
  })

  it('keeps availability and availability_state independent through URL sync and reset', async () => {
    const { browser, router, wrapper } = await createBrowser(
      '/model-plaza?availability_state=catalog_only&availability=unavailable'
    )
    await browser.load()
    expectRequest({ availability_state: 'catalog_only', availability: 'unavailable' })
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('unavailable')
    browser.setSort('name')
    await flushPromises()
    expect(router.currentRoute.value.query).toMatchObject({
      availability_state: 'catalog_only', availability: 'unavailable'
    })
    const reloaded = await createBrowser(router.currentRoute.value.fullPath)
    await reloaded.browser.load()
    expectRequest({ availability_state: 'catalog_only', availability: 'unavailable' })
    await wrapper.get('[data-testid="filter-reset"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.availability).toBeUndefined()
    expect(router.currentRoute.value.query.availability_state).toBeUndefined()
    expect(browser.activeFilters.value).toBe(false)
  })

  it('accepts a standalone requires_scope availability filter without hiding it', async () => {
    const { browser, router, wrapper } = await createBrowser('/model-plaza?availability=requires_scope')
    await browser.load()
    expectRequest({ availability: 'requires_scope', availability_state: undefined })
    expect(browser.activeFilters.value).toBe(true)
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('requires_scope')
    browser.setSort('name')
    await flushPromises()
    expect(router.currentRoute.value.query.availability).toBe('requires_scope')
    await wrapper.get('[data-testid="filter-reset"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.availability).toBeUndefined()
  })

  it('clears both legacy unavailable parameters and keeps unrelated parameters after reload', async () => {
    const { browser, router } = await createBrowser(
      '/pricing?availability_state=unavailable&availability=unavailable&utm_source=docs', 'live'
    )
    await browser.load()
    browser.resetFilters()
    await flushPromises()
    expect(router.currentRoute.value.query.availability).toBeUndefined()
    expect(router.currentRoute.value.query.availability_state).toBeUndefined()
    expect(router.currentRoute.value.query.utm_source).toBe('docs')
    const reloaded = await createBrowser(router.currentRoute.value.fullPath, 'live')
    await reloaded.browser.load()
    expectRequest({ availability: undefined, availability_state: 'live' })
  })

  it('retains a pricing live and connected intersection after sorting and reload', async () => {
    const { browser, router } = await createBrowser('/pricing?availability_state=live&connected=true', 'live')
    await browser.load()
    browser.setSort('name')
    await flushPromises()
    expect(router.currentRoute.value.query).toMatchObject({ availability_state: 'live', connected: 'true' })
    const reloaded = await createBrowser(router.currentRoute.value.fullPath, 'live')
    await reloaded.browser.load()
    expectRequest({ availability_state: 'live', connected: true })
  })

  it('plaza live state does not impersonate the connected filter', async () => {
    const { browser, router, wrapper } = await createBrowser('/model-plaza?availability_state=live')
    await browser.load()
    const toggle = wrapper.get('[data-testid="filter-only-connected"]')
    expect(toggle.attributes('aria-pressed')).toBe('false')
    await toggle.trigger('click')
    await flushPromises()
    expectRequest({ connected: true, availability_state: 'live' })
    await toggle.trigger('click')
    await flushPromises()
    expectRequest({ connected: undefined, availability_state: 'live' })
    expect(router.currentRoute.value.query).toMatchObject({ availability_state: 'live' })
    expect(router.currentRoute.value.query.connected).toBeUndefined()
  })

  it('keeps explicit state and availability axis while toggling connection', async () => {
    const { browser, router, wrapper } = await createBrowser(
      '/pricing?availability_state=catalog_only&availability=unavailable', 'live'
    )
    await browser.load()
    const toggle = wrapper.get('[data-testid="filter-only-connected"]')
    expect(toggle.attributes('aria-pressed')).toBe('false')
    await toggle.trigger('click')
    await flushPromises()
    expectRequest({ connected: true, availability_state: 'catalog_only', availability: 'unavailable' })
    await toggle.trigger('click')
    await flushPromises()
    expectRequest({ connected: undefined, availability_state: 'catalog_only', availability: 'unavailable' })
    expect(router.currentRoute.value.query).toMatchObject({
      availability_state: 'catalog_only', availability: 'unavailable'
    })
  })

  it('shows and clears a valid custom protocol from a bookmark', async () => {
    const { browser, router, wrapper } = await createBrowser('/pricing?protocol=custom_proto', 'live')
    await browser.load()
    expectRequest({ protocol: ['custom_proto'] })
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('custom_proto')
    await wrapper.get('[data-testid="filter-reset"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.protocol).toBeUndefined()
    expectRequest({ protocol: undefined })
  })

  it('displays connected=false and allows an independent live state', async () => {
    const { browser, router, wrapper } = await createBrowser(
      '/pricing?connected=false&availability_state=live', 'live'
    )
    await browser.load()
    const toggle = wrapper.get('[data-testid="filter-only-connected"]')
    expect(toggle.attributes('aria-pressed')).toBe('false')
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('Not connected')
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('live')
    await toggle.trigger('click')
    await flushPromises()
    expectRequest({ connected: true, availability_state: 'live' })
    await toggle.trigger('click')
    await flushPromises()
    expect(toggle.attributes('aria-pressed')).toBe('false')
    expectRequest({ connected: undefined, availability_state: 'live' })
    expect(router.currentRoute.value.query.availability_state).toBe('live')
    await wrapper.get('[data-testid="filter-reset"]').trigger('click')
    await flushPromises()
    expect(toggle.attributes('aria-pressed')).toBe('true')
    expectRequest({ connected: undefined, availability_state: 'live' })
  })
})
