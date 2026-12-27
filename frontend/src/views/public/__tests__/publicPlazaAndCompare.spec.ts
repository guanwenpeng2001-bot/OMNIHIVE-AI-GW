import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createI18n } from 'vue-i18n'
import { ref } from 'vue'
import PublicCompareView from '../PublicCompareView.vue'
import PublicModelsView from '../PublicModelsView.vue'
import PublicModelDetailView from '../PublicModelDetailView.vue'
import PublicPricingView from '../PublicPricingView.vue'
import PublicHomeView from '../PublicHomeView.vue'
import { matchesModalityFilter, modalityLabel } from '@/features/public/format'

const { apiGetMock, apiPostMock } = vi.hoisted(() => ({
  apiGetMock: vi.fn(),
  apiPostMock: vi.fn()
}))

vi.mock('@/api/client', () => ({
  apiClient: {
    get: apiGetMock,
    post: apiPostMock
  }
}))

const storeMock = {
  siteName: 'OmniHive',
  siteLogo: '',
  docUrl: '',
  cachedPublicSettings: { registration_enabled: true, backend_mode_enabled: false, doc_url: '' },
  isAuthenticated: false,
  isAdmin: false,
  fetchPublicSettings: vi.fn(),
  openCommandPalette: vi.fn()
}

vi.mock('@/stores', () => ({
  useAppStore: () => storeMock,
  useAuthStore: () => storeMock
}))
vi.mock('@/stores/auth', () => ({
  useAuthStore: () => storeMock
}))
vi.mock('@/composables/useThemeDirection', () => ({
  useThemeDirection: () => ({ isDark: ref(true), toggleDarkMode: vi.fn() })
}))
vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard: vi.fn().mockResolvedValue(true) })
}))

const MODEL_A_ID = 'm_0123456789abcdef0123456789abcdef'
const MODEL_B_ID = 'm_fedcba9876543210fedcba9876543210'

const sampleCatalogItems = [
  {
    id: MODEL_A_ID,
    provider: 'openai',
    model: 'auto/gemini-3.8-flash',
    display_name: 'Gemini 3.8 Flash',
    context_tokens: '1000000',
    modalities: ['text', 'image'],
    protocols: ['openai_chat'],
    actions: ['text.chat'],
    regions: ['eu', 'us'],
    maturity: 'stable',
    route_state: 'eligible',
    price_state: 'priced',
    input_rate: { currency: 'USD', amount: '0.075', per: '1000000', unit: 'input_token' },
    output_rate: { currency: 'USD', amount: '0.3', per: '1000000', unit: 'output_token' }
  },
  {
    id: MODEL_B_ID,
    provider: 'anthropic',
    model: 'claude-sonnet-5-5',
    display_name: 'Claude Sonnet 5.5',
    context_tokens: '200000',
    modalities: ['text'],
    protocols: ['anthropic_messages'],
    actions: ['text.chat'],
    regions: ['us'],
    maturity: 'stable',
    route_state: 'eligible',
    price_state: 'priced',
    input_rate: { currency: 'USD', amount: '3', per: '1000000', unit: 'input_token' },
    output_rate: { currency: 'USD', amount: '15', per: '1000000', unit: 'output_token' }
  }
]

const wrappers: Array<ReturnType<typeof mount>> = []

beforeEach(() => {
  apiGetMock.mockReset()
  apiPostMock.mockReset()
  window.localStorage.clear()
})

afterEach(() => {
  wrappers.splice(0).forEach((w) => w.unmount())
})

describe('PublicCompareView, PublicModelsView & PublicModelDetailView', () => {
  it('shows a filtered empty state for a saved provider query', async () => {
    apiGetMock.mockResolvedValue({ data: { items: [], next_cursor: null } })
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/model-plaza', component: PublicModelsView }]
    })
    await router.push('/model-plaza?provider=openai')
    const wrapper = mount(PublicModelsView, {
      global: {
        plugins: [router, createI18n({ legacy: false, locale: 'en', messages: { en: {} } })],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(wrapper)
    await flushPromises()
    expect(wrapper.text()).toContain('No models match your filters')
    await wrapper.get('[data-testid="filter-reset"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('No models available yet')
  })

  it('auto-recalculates interactive scenario cost with debounce and omits internal telemetry metadata in PublicCompareView', async () => {
    apiGetMock.mockResolvedValueOnce({
      data: { items: sampleCatalogItems, next_cursor: null }
    })
    apiPostMock.mockImplementation(async (_url: string, body: { scenario?: { requests?: string } }) => {
      const isUpdatedScenario = body?.scenario?.requests === '250'
      return {
        data: {
          catalog_version: 'cat_v1',
          as_of: '2026-11-20T12:00:00Z',
          rows: [
            {
              model_id: MODEL_A_ID,
              capabilities: { tools: 'supported', stream: 'supported' },
              metrics: {
                window: '24h (2026-11-19 → 2026-11-20)',
                source: 'gateway_observations',
                requests: '1420',
                success_rate: 0.9985,
                ttft_p50_ms: 210,
                output_tokens_per_second: 148.4
              },
              quote: {
                state: 'estimated',
                price_version: 'pv_20261120',
                estimated_charge: {
                  currency: 'USD',
                  amount: isUpdatedScenario ? '1.125' : '0.135'
                },
                components: isUpdatedScenario
                  ? []
                  : [
                      { kind: 'input', quantity: '800000', raw_amount: '0.06' },
                      { kind: 'cache_read', quantity: '200000', raw_amount: '0.015' },
                      { kind: 'output', quantity: '200000', raw_amount: '0.06' }
                    ]
              }
            },
            {
              model_id: MODEL_B_ID,
              capabilities: { tools: 'supported', stream: 'supported' },
              metrics: {
                window_start: '2026-11-19T12:00:00Z',
                window_end: '2026-11-20T12:00:00Z',
                source: 'unavailable',
                requests: null,
                state: 'insufficient_samples'
              },
              quote: {
                state: 'estimated',
                estimated_charge: {
                  currency: 'USD',
                  amount: isUpdatedScenario ? '45.00' : '5.46'
                },
                components: []
              }
            }
          ]
        }
      }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/model-plaza/compare', component: PublicCompareView },
        { path: '/:pathMatch(.*)*', component: { template: '<div />' } }
      ]
    })
    await router.push(`/model-plaza/compare?ids=${encodeURIComponent('auto/gemini-3.8-flash')},${MODEL_B_ID}`)
    await router.isReady()

    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {}, zh: {} } })
    const wrapper = mount(PublicCompareView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(wrapper)
    await flushPromises()

    // Initial compare resolves canonical slug to stable ID and sends default scenario
    expect(apiPostMock).toHaveBeenNthCalledWith(1, '/api/v2/public/models/compare', {
      model_ids: [MODEL_A_ID, MODEL_B_ID],
      scenario: {
        input_tokens: '10000',
        cached_input_tokens: '2000',
        output_tokens: '2000',
        requests: '100'
      }
    })

    // Internal telemetry metadata rows and jargon are removed
    expect(wrapper.find('tr[data-metric-key="metrics-window"]').exists()).toBe(false)
    expect(wrapper.find('tr[data-metric-key="metrics-source"]').exists()).toBe(false)
    expect(wrapper.find('tr[data-metric-key="metrics-requests"]').exists()).toBe(false)
    for (const forbidden of ['Gateway live traffic', 'Unobserved', 'Undeclared', 'cat_v1', 'snapshot']) {
      expect(wrapper.text()).not.toContain(forbidden)
    }

    // New capability rows & live performance metrics render cleanly
    expect(wrapper.get('tr[data-metric-key="modalities"]').text()).toContain('Text, Image')
    expect(wrapper.get('tr[data-metric-key="prompt-caching"]').text()).toContain('Supported')

    // Update scenario calculator inputs — auto-recalculates after 250ms debounce
    vi.useFakeTimers()
    try {
      await wrapper.get('[data-testid="scenario-input-tokens"]').setValue('50000')
      await wrapper.get('[data-testid="scenario-cached-tokens"]').setValue('10000')
      await wrapper.get('[data-testid="scenario-output-tokens"]').setValue('5000')
      await wrapper.get('[data-testid="scenario-request-count"]').setValue('250')
      vi.advanceTimersByTime(300)
      await flushPromises()
    } finally {
      vi.useRealTimers()
    }

    expect(apiPostMock).toHaveBeenLastCalledWith('/api/v2/public/models/compare', {
      model_ids: [MODEL_A_ID, MODEL_B_ID],
      scenario: {
        input_tokens: '50000',
        cached_input_tokens: '10000',
        output_tokens: '5000',
        requests: '250'
      }
    })
    const quoteRow = wrapper.get('tr[data-metric-key="scenario-quote"]')
    expect(quoteRow.text()).toContain('$1.125')
    expect(quoteRow.text()).toContain('$45.00')
  })

  it('wires region & retention filters in PublicModelsView and renders identical adaptive rates on /model-plaza/auto%2Fgemini-3.8-flash', async () => {
    apiGetMock.mockResolvedValue({
      data: { items: [sampleCatalogItems[0]], next_cursor: null, as_of: '2026-11-20T12:00:00Z' }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/model-plaza', component: PublicModelsView },
        { path: '/model-plaza/:id(.+)', component: PublicModelDetailView },
        { path: '/:pathMatch(.*)*', component: { template: '<div />' } }
      ]
    })
    await router.push('/model-plaza')
    await router.isReady()

    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {}, zh: {} } })
    const listWrapper = mount(PublicModelsView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(listWrapper)
    await flushPromises()

    // List displays $0.075 and $0.30
    expect(listWrapper.text()).toContain('$0.075')
    expect(listWrapper.text()).toContain('$0.30')

    // Open More filters popover, then click region=eu and retention=zero filters
    await listWrapper.get('[data-testid="filter-more-toggle"]').trigger('click')
    await flushPromises()

    await listWrapper.get('[data-testid="filter-region-eu"]').trigger('click')
    await flushPromises()
    expect(apiGetMock).toHaveBeenLastCalledWith(
      '/api/v2/public/models',
      expect.objectContaining({
        params: expect.objectContaining({ region: ['eu'] })
      })
    )

    await listWrapper.get('[data-testid="filter-retention-zero"]').trigger('click')
    await flushPromises()
    expect(apiGetMock).toHaveBeenLastCalledWith(
      '/api/v2/public/models',
      expect.objectContaining({
        params: expect.objectContaining({ region: ['eu'], retention: ['zero'] })
      })
    )

    // Mount PublicModelDetailView on encoded slug URL /model-plaza/auto%2Fgemini-3.8-flash with 404 fallback
    apiGetMock.mockReset()
    apiGetMock
      .mockRejectedValueOnce({ status: 404, message: 'Not found' })
      .mockResolvedValueOnce({ data: { items: sampleCatalogItems } })
      .mockResolvedValueOnce({
        data: {
          model: sampleCatalogItems[0],
          price_version: 'pv_20261120',
          price_source: 'published'
        }
      })

    await router.push('/model-plaza/auto%2Fgemini-3.8-flash')
    const detailWrapper = mount(PublicModelDetailView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(detailWrapper)
    await flushPromises()

    expect(detailWrapper.text()).toContain('Gemini 3.8 Flash')
    expect(detailWrapper.text()).toContain('$0.075')
    expect(detailWrapper.text()).toContain('$0.30')
    expect(detailWrapper.text()).not.toContain('pv_20261120')
    expect(detailWrapper.text()).not.toContain('Undeclared')
    expect(detailWrapper.text()).not.toContain('Unobserved')
  })

  it.each([
    { label: 'partial token', state: 'partial', input: sampleCatalogItems[0].input_rate, extra: [], amount: '$0.075' },
    {
      label: 'per-request',
      state: 'priced',
      input: null,
      extra: [{ kind: 'request', rate: { currency: 'USD', amount: '1.25', per: '1', unit: 'request' } }],
      amount: '$1.25'
    }
  ])('identifies the provider and key group dependency for a $label rate', async ({ state, input, extra, amount }) => {
    apiGetMock.mockResolvedValue({
      data: {
        model: {
          ...sampleCatalogItems[0],
          billing: { state },
          input_rate: input,
          output_rate: null
        },
        additional_rates: extra
      }
    })
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/model-plaza/:id', component: PublicModelDetailView }]
    })
    await router.push(`/model-plaza/${MODEL_A_ID}`)
    const detail = mount(PublicModelDetailView, {
      global: {
        plugins: [router, createI18n({ legacy: false, locale: 'en', messages: { en: {} } })],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(detail)
    await flushPromises()

    const pricing = detail.get('[data-testid="detail-section-pricing"]').text()
    expect(pricing).toContain(amount)
    expect(pricing).toContain('Provider')
    expect(pricing).toContain('openai')
    expect(pricing).toContain('API key’s group')
  })

  it('does not override backend unpriced quote with local estimate in PublicCompareView', async () => {
    apiGetMock.mockResolvedValueOnce({
      data: { items: sampleCatalogItems, next_cursor: null }
    })
    apiPostMock.mockResolvedValueOnce({
      data: {
        catalog_version: 'cat_v1',
        as_of: '2026-11-20T12:00:00Z',
        rows: [
          {
            model_id: MODEL_A_ID,
            capabilities: { tools: 'supported', stream: 'supported' },
            quote: {
              state: 'unpriced',
              estimated_charge: null,
              components: []
            }
          },
          {
            model_id: MODEL_B_ID,
            capabilities: { tools: 'supported', stream: 'supported' },
            quote: {
              state: 'estimated',
              estimated_charge: { currency: 'USD', amount: '0.036' },
              components: [{ kind: 'total', quantity: '1', raw_amount: '0.036' }]
            }
          }
        ]
      }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/model-plaza/compare', component: PublicCompareView }]
    })
    await router.push(`/model-plaza/compare?ids=${MODEL_A_ID},${MODEL_B_ID}`)
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {} } })
    const wrapper = mount(PublicCompareView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(wrapper)
    await flushPromises()

    const quoteRow = wrapper.get('tr[data-metric-key="scenario-quote"]')
    expect(quoteRow.text()).toContain('Estimated cost')
    expect(quoteRow.text()).toContain('Pricing TBD')
    expect(quoteRow.text()).toContain('$0.036')
    expect(quoteRow.text()).not.toContain('$0.0135')
  })

  it('does not render $0.00 breakdown in PublicPricingView when output rate is missing', async () => {
    apiGetMock.mockResolvedValueOnce({
      data: {
        items: [
          {
            ...sampleCatalogItems[0],
            output_rate: null
          }
        ],
        next_cursor: null
      }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/pricing', component: PublicPricingView }]
    })
    await router.push('/pricing')
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {} } })
    const wrapper = mount(PublicPricingView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(wrapper)
    await flushPromises()

    const estimatorSection = wrapper.get('[data-testid="pricing-estimator"]')
    expect(estimatorSection.text()).not.toContain('$0.00')
    expect(estimatorSection.text()).toContain('—')
  })

  it('filters multimodal models via Modality pills and distinguishes live vs catalog_only models', async () => {
    const multimodalCatalog = [
      {
        id: 'm_11111111111111111111111111111111',
        provider: 'openai',
        model: 'gpt-4o',
        display_name: 'GPT-4o',
        description: 'Balanced multimodal model for everyday chat.',
        context_tokens: '128000',
        context_kind: 'total',
        max_output_tokens: '16384',
        modalities: ['text'],
        actions: ['text.chat'],
        protocols: ['openai_chat'],
        route_state: 'eligible',
        price_state: 'priced',
        availability_state: 'live',
        input_rate: { currency: 'USD', amount: '2.5', per: '1000000', unit: 'input_token' },
        output_rate: { currency: 'USD', amount: '10', per: '1000000', unit: 'output_token' }
      },
      {
        id: 'm_22222222222222222222222222222222',
        provider: 'openai',
        model: 'gpt-image-1',
        display_name: 'GPT Image 1',
        description: 'Image generation model from the reviewed catalog.',
        context_tokens: null,
        context_kind: 'total',
        max_output_tokens: '4096',
        modalities: ['image'],
        actions: ['image.generate'],
        protocols: ['openai_images'],
        route_state: 'ineligible',
        price_state: 'unpriced',
        availability_state: 'catalog_only',
        billing: {
          state: 'unpriced',
          reference_price: {
            source: 'pi-ai',
            input_rate: { currency: 'USD', amount: '5', per: '1000000', unit: 'input_token' },
            output_rate: { currency: 'USD', amount: '40', per: '1000000', unit: 'output_token' }
          }
        }
      },
      {
        id: 'm_33333333333333333333333333333333',
        provider: 'google',
        model: 'veo-2.0',
        display_name: 'Veo 2.0',
        modalities: ['video'],
        actions: ['video.generate'],
        route_state: 'ineligible',
        price_state: 'unpriced',
        availability_state: 'catalog_only'
      },
      {
        id: 'm_44444444444444444444444444444444',
        provider: 'openai',
        model: 'text-embedding-3-large',
        display_name: 'Text Embedding 3 Large',
        modalities: ['text'],
        actions: ['text.embeddings'],
        route_state: 'eligible',
        price_state: 'priced',
        input_rate: { currency: 'USD', amount: '0.13', per: '1000000', unit: 'input_token' }
      }
    ]

    apiGetMock.mockImplementation(async (_url: string, config?: { params?: Record<string, unknown> }) => {
      const params = config?.params ?? {}
      let filtered = [...multimodalCatalog]
      if (params.availability_state) {
        filtered = filtered.filter((item) => {
          const state = item.availability_state ?? (item.route_state === 'eligible' ? 'live' : 'catalog_only')
          return state === params.availability_state
        })
      }
      if (typeof params.connected === 'boolean') {
        filtered = filtered.filter((item) => (item.route_state === 'eligible') === params.connected)
      }
      if (Array.isArray(params.modality) && params.modality.length > 0) {
        filtered = filtered.filter((item) =>
          (params.modality as string[]).some((mod) => matchesModalityFilter(item, mod as any))
        )
      }
      return { data: { items: filtered, next_cursor: 'cursor_page_2' } }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/model-plaza', component: PublicModelsView },
        { path: '/model-plaza/:id', component: PublicModelDetailView }
      ]
    })
    await router.push('/model-plaza')
    await router.isReady()

    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {}, zh: {} } })
    const wrapper = mount(PublicModelsView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(wrapper)
    await flushPromises()

    const initialParams = apiGetMock.mock.calls[0]?.[1]?.params
    expect(initialParams?.availability_state).toBeUndefined()
    expect(initialParams).toEqual(expect.objectContaining({ sort: 'availability', limit: 100 }))
    // Default lists all models (Connected + Not connected) with only-connected toggle off by default
    const onlyConnectedToggle = wrapper.get('[data-testid="filter-only-connected"]')
    expect(onlyConnectedToggle.text()).toContain('Connected only')
    expect(onlyConnectedToggle.attributes('aria-pressed')).toBe('false')
    expect(wrapper.text()).toContain('GPT-4o')
    expect(wrapper.text()).toContain('GPT Image 1')
    expect(wrapper.get('[data-testid="availability-badge-live"]').text()).toContain('Connected')
    expect(wrapper.get('[data-testid="availability-badge-catalog_only"]').text()).toContain('Not connected')
    expect(wrapper.text()).not.toContain('Catalog Only')
    const rowDescriptions = wrapper.findAll('[data-testid="model-row-description"]').map((item) => item.text())
    expect(rowDescriptions).toEqual(
      expect.arrayContaining([
        expect.stringContaining('Balanced multimodal model'),
        expect.stringContaining('Image generation model')
      ])
    )
    for (const forbidden of ['Ref $5.00', 'Community Catalog', 'Non-settlement', 'pi-ai', 'On demand', 'Undeclared', 'Unobserved']) {
      expect(wrapper.text()).not.toContain(forbidden)
    }
    // When next_cursor is present, pill numeric counts must NOT show misleading unloaded counts
    expect(wrapper.get('[data-testid="modality-pill-speech_synthesis"]').text()).toBe('Text to speech')
    expect(wrapper.find('[data-testid="modality-badge-image"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="modality-badge-video"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="modality-badge-embedding"]').exists()).toBe(true)
    expect(modalityLabel('3d')).toBe('3D')

    // Toggling Connected only requests connected models and keeps badges visible in table & cards
    await onlyConnectedToggle.trigger('click')
    await flushPromises()
    expect(onlyConnectedToggle.attributes('aria-pressed')).toBe('true')
    expect(router.currentRoute.value.query.connected).toBe('true')
    expect(apiGetMock).toHaveBeenLastCalledWith(
      '/api/v2/public/models',
      expect.objectContaining({
        params: expect.objectContaining({ connected: true, sort: 'availability' })
      })
    )
    expect(wrapper.text()).toContain('GPT-4o')
    expect(wrapper.text()).not.toContain('GPT Image 1')
    expect(wrapper.get('[data-testid="availability-badge-live"]').text()).toContain('Connected')

    // Switch to Cards view: Connected badge stays visible next to model name even when filtered
    const cardsRadio = wrapper.findAll('button[role="radio"]').find((btn) => btn.text().trim() === 'Cards')
    expect(cardsRadio).toBeTruthy()
    await cardsRadio!.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="card-availability-badge-live"]').text()).toContain('Connected')

    // Toggle Connected only back off to show all models in cards (both Connected & Not connected)
    await onlyConnectedToggle.trigger('click')
    await flushPromises()
    expect(onlyConnectedToggle.attributes('aria-pressed')).toBe('false')
    expect(router.currentRoute.value.query.availability_state).toBeUndefined()
    expect(wrapper.get('[data-testid="card-availability-badge-live"]').text()).toContain('Connected')
    expect(wrapper.get('[data-testid="card-availability-badge-catalog_only"]').text()).toContain('Not connected')
    const cardDescriptions = wrapper.findAll('[data-testid="model-card-description"]').map((item) => item.text())
    expect(cardDescriptions).toEqual(
      expect.arrayContaining([
        expect.stringContaining('Balanced multimodal model'),
        expect.stringContaining('Image generation model')
      ])
    )
    expect(wrapper.text()).toContain('Out 16K')
    expect(wrapper.text()).toContain('Out 4K')

    const tableRadio = wrapper.findAll('button[role="radio"]').find((btn) => btn.text().trim() === 'Table')
    expect(tableRadio).toBeTruthy()
    await tableRadio!.trigger('click')
    await flushPromises()

    await wrapper.get('[data-testid="modality-pill-image_generation"]').trigger('click')
    await flushPromises()
    expect(apiGetMock).toHaveBeenLastCalledWith(
      '/api/v2/public/models',
      expect.objectContaining({
        params: expect.objectContaining({ modality: ['image_generation'] })
      })
    )
    expect(wrapper.text()).toContain('GPT Image 1')
    expect(wrapper.get('[data-testid="availability-badge-catalog_only"]').text()).toContain('Not connected')
    expect(wrapper.text()).not.toContain('Veo 2.0')
    expect(wrapper.text()).not.toContain('GPT-4o')

    await wrapper.get('[data-testid="modality-pill-video_generation"]').trigger('click')
    await flushPromises()
    expect(apiGetMock).toHaveBeenLastCalledWith(
      '/api/v2/public/models',
      expect.objectContaining({
        params: expect.objectContaining({ modality: ['video_generation'] })
      })
    )
    expect(wrapper.text()).toContain('Veo 2.0')
    expect(wrapper.text()).not.toContain('GPT Image 1')

    await wrapper.get('[data-testid="modality-pill-embedding"]').trigger('click')
    await flushPromises()
    expect(apiGetMock).toHaveBeenLastCalledWith(
      '/api/v2/public/models',
      expect.objectContaining({
        params: expect.objectContaining({ modality: ['embedding'] })
      })
    )
    expect(wrapper.text()).toContain('Text Embedding 3 Large')
    expect(wrapper.text()).not.toContain('Veo 2.0')

    await wrapper.get('[data-testid="modality-pill-all"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('GPT-4o')
    expect(wrapper.text()).toContain('Veo 2.0')

    // Also verify PublicModelDetailView renders Not available badge, modality badges, and hides empty telemetry/lifecycle
    apiGetMock.mockReset()
    apiGetMock.mockResolvedValueOnce({
      data: {
        model: multimodalCatalog[1],
        reference_price: multimodalCatalog[1].billing?.reference_price
      }
    })
    await router.push('/model-plaza/m_22222222222222222222222222222222')
    const detailWrapper = mount(PublicModelDetailView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(detailWrapper)
    await flushPromises()

    expect(detailWrapper.get('[data-testid="detail-availability-badge-catalog_only"]').text()).toContain(
      'Not available'
    )
    expect(detailWrapper.get('[data-testid="detail-description"]').text()).toContain(
      'Image generation model from the reviewed catalog.'
    )
    expect(detailWrapper.get('[data-testid="detail-modality-badge-image"]').text()).toContain('Image')
    expect(detailWrapper.text()).toContain('Max output')
    expect(detailWrapper.text()).toContain('4,096 tokens')
    expect(detailWrapper.text()).toContain('Provider')
    expect(detailWrapper.text()).toContain('openai')
    for (const forbidden of ['Ref $5.00', 'Community Catalog', 'Non-settlement', 'pi-ai', 'On demand', 'Undeclared', 'Unobserved']) {
      expect(detailWrapper.text()).not.toContain(forbidden)
    }
    expect(detailWrapper.find('[data-testid="detail-section-pricing"]').exists()).toBe(true)
    expect(detailWrapper.find('[data-testid="detail-section-capabilities"]').exists()).toBe(true)
    expect(detailWrapper.find('[data-testid="detail-section-quickstart"]').exists()).toBe(true)
    expect(detailWrapper.find('[data-testid="detail-section-lifecycle"]').exists()).toBe(false)
    expect(detailWrapper.find('[data-testid="detail-section-telemetry"]').exists()).toBe(false)
    expect(detailWrapper.get('[data-testid="detail-quickstart-toggle"]').attributes('aria-expanded')).toBe('false')
  })

  it('renders availability badges and only-connected toggle in PublicPricingView without reference_price leaks', async () => {
    const pricingItems = [
      {
        ...sampleCatalogItems[0],
        connected: true,
        availability_state: 'live'
      },
      {
        id: 'm_catalog_ref_1',
        connected: false,
        provider: 'openai',
        model: 'gpt-image-1',
        display_name: 'GPT Image 1',
        context_tokens: '32000',
        modalities: ['image'],
        route_state: 'ineligible',
        price_state: 'unpriced',
        availability_state: 'catalog_only',
        billing: {
          state: 'unpriced',
          reference_price: {
            source: 'pi-ai',
            input_rate: { currency: 'USD', amount: '5', per: '1000000', unit: 'input_token' },
            output_rate: { currency: 'USD', amount: '40', per: '1000000', unit: 'output_token' }
          }
        }
      },
      {
        id: 'm_connected_unpublished',
        provider: 'openai',
        model: 'connected-unpublished',
        display_name: 'Connected Unpublished',
        connected: true,
        availability_state: 'catalog_only',
        price_state: 'priced'
      }
    ]
    apiGetMock.mockImplementation(async (_url: string, config?: { params?: Record<string, unknown> }) => {
      const avail = config?.params?.availability_state
      const connected = config?.params?.connected
      const items = pricingItems.filter((item) =>
        (!avail || item.availability_state === avail) &&
        (typeof connected !== 'boolean' || item.connected === connected)
      )
      return { data: { items, next_cursor: null } }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/pricing', component: PublicPricingView },
        { path: '/model-plaza/:id', component: PublicModelDetailView }
      ]
    })
    await router.push('/pricing')
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {} } })
    const wrapper = mount(PublicPricingView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(wrapper)
    await flushPromises()

    const onlyConnectedToggle = wrapper.get('[data-testid="filter-only-connected"]')
    expect(onlyConnectedToggle.attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-testid="pricing-availability-badge-live"]').text()).toContain('Available')
    expect(wrapper.text()).not.toContain('GPT Image 1')
    expect(wrapper.text()).not.toContain('Connected Unpublished')
    expect(apiGetMock).toHaveBeenLastCalledWith(
      '/api/v2/public/models',
      expect.objectContaining({ params: expect.objectContaining({ availability_state: 'live' }) })
    )

    await onlyConnectedToggle.trigger('click')
    await flushPromises()
    expect(onlyConnectedToggle.attributes('aria-pressed')).toBe('false')
    expect(router.currentRoute.value.query.availability_state).toBe('all')
    expect(wrapper.get('[data-testid="pricing-availability-badge-catalog_only"]').text()).toContain(
      'Not available'
    )
    expect(wrapper.find('[data-testid="pricing-reference-rate-input"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="pricing-reference-rate-output"]').exists()).toBe(false)
    for (const forbidden of ['Ref $5.00', 'Ref $40.00', 'Community Catalog', 'Non-settlement', 'pi-ai', 'Undeclared']) {
      expect(wrapper.text()).not.toContain(forbidden)
    }

    await onlyConnectedToggle.trigger('click')
    await flushPromises()
    expect(onlyConnectedToggle.attributes('aria-pressed')).toBe('true')
    expect(router.currentRoute.value.query.availability_state).toBeUndefined()
    expect(router.currentRoute.value.query.connected).toBeUndefined()
    expect(apiGetMock).toHaveBeenLastCalledWith(
      '/api/v2/public/models',
      expect.objectContaining({
        params: expect.objectContaining({ availability_state: 'live' })
      })
    )
    expect(wrapper.text()).toContain('Gemini 3.8 Flash')
    expect(wrapper.text()).not.toContain('Connected Unpublished')
    expect(wrapper.text()).not.toContain('GPT Image 1')
  })

  it('clears a legacy pricing bookmark from the empty state without changing the live default', async () => {
    apiGetMock.mockImplementation(async (_url: string, config?: { params?: Record<string, unknown> }) => ({
      data: {
        items: config?.params?.provider ? [] : [{ ...sampleCatalogItems[0], connected: true, availability_state: 'live' }],
        next_cursor: null
      }
    }))
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/pricing', component: PublicPricingView }]
    })
    await router.push('/pricing?provider=openai&billing=priced&utm_source=docs')
    await router.isReady()
    const wrapper = mount(PublicPricingView, {
      global: {
        plugins: [router, createI18n({ legacy: false, locale: 'en', messages: { en: {} } })],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(wrapper)
    await flushPromises()

    expect(apiGetMock).toHaveBeenLastCalledWith('/api/v2/public/models', expect.objectContaining({
      params: expect.objectContaining({ provider: ['openai'], billing: 'priced', availability_state: 'live' })
    }))
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('openai')
    expect(wrapper.get('[data-testid="filter-compatibility-summary"]').text()).toContain('priced')
    const emptyActions = wrapper.get('[data-testid="pricing-empty-view-catalog-only"]').element.parentElement!
    const clearButton = wrapper.findAll('button').find((button) => button.element === emptyActions.querySelector('button'))
    expect(clearButton).toBeTruthy()
    await clearButton!.trigger('click')
    await flushPromises()

    expect(apiGetMock).toHaveBeenLastCalledWith('/api/v2/public/models', expect.objectContaining({
      params: expect.objectContaining({ availability_state: 'live' })
    }))
    const params = apiGetMock.mock.lastCall?.[1]?.params
    expect(params?.provider).toBeUndefined()
    expect(params?.billing).toBeUndefined()
    expect(router.currentRoute.value.query).toMatchObject({ utm_source: 'docs' })
    expect(router.currentRoute.value.query.provider).toBeUndefined()
    expect(router.currentRoute.value.query.billing).toBeUndefined()
    expect(wrapper.text()).toContain('Gemini 3.8 Flash')
  })

  it('omits public requires_scope badge, provides 3-action empty state on live filter, and separates varies vs error in Compare/Plaza', async () => {
    apiGetMock.mockImplementation(async (_url: string, config?: { params?: Record<string, unknown> }) => {
      if (config?.params?.connected === true) {
        return { data: { items: [], next_cursor: null } }
      }
      return {
        data: {
          items: [
            {
              id: 'm_scoped_pub',
              provider: 'openai',
              model: 'gpt-4.1',
              display_name: 'GPT-4.1',
              availability: { state: 'requires_scope', publication: 'published', access: 'requires_scope' },
              billing: {
                state: 'conflict'
              }
            },
            {
              id: 'm_err_pub',
              provider: 'anthropic',
              model: 'claude-4-opus',
              display_name: 'Claude 4 Opus',
              availability: { state: 'live', publication: 'published', access: 'allowed' },
              billing: { state: 'error', reason: 'price_read_failed' }
            }
          ],
          next_cursor: null
        }
      }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/model-plaza', component: PublicModelsView },
        { path: '/model-plaza/:id', component: PublicModelDetailView },
        { path: '/model-plaza/compare', component: PublicCompareView },
        { path: '/docs', component: { template: '<div />' } }
      ]
    })
    await router.push('/model-plaza')
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: {} } })
    const wrapper = mount(PublicModelsView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(wrapper)
    await flushPromises()

    // Public plaza defaults to all models and MUST NOT show "需项目授权" or "需开通权限" badge
    expect(wrapper.text()).not.toContain('需项目授权')
    expect(wrapper.text()).not.toContain('需开通权限')
    expect(wrapper.find('[data-testid="availability-badge-requires_scope"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="availability-badge-live"]').text()).toContain('已接入')
    expect(wrapper.text()).toContain('按方案计价')
    expect(wrapper.text()).not.toContain('按分组定价')
    expect(wrapper.text()).toContain('价格加载失败')

    // Toggling Connected only when live returns 0 models renders the 3-action empty state
    await wrapper.get('[data-testid="filter-only-connected"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('没有符合条件的可用模型')
    expect(wrapper.find('[data-testid="empty-state-view-catalog-only"]').exists()).toBe(true)
    expect(wrapper.find('a[href="/docs#support"]').exists()).toBe(true)

    await wrapper.get('[data-testid="empty-state-view-catalog-only"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Claude 4 Opus')

    // PublicCompareView also distinguishes error vs varies vs unpriced without collapsing error to unpriced
    apiGetMock.mockReset()
    apiGetMock.mockResolvedValueOnce({
      data: {
        items: [
          {
            id: MODEL_A_ID,
            provider: 'openai',
            model: 'gpt-4.1',
            availability: { state: 'live', publication: 'published', access: 'allowed' },
            billing: { state: 'conflict' }
          },
          {
            id: MODEL_B_ID,
            provider: 'anthropic',
            model: 'claude-4-opus',
            availability: { state: 'live', publication: 'published', access: 'allowed' },
            billing: { state: 'error', reason: 'price_read_failed' }
          }
        ],
        next_cursor: null
      }
    })
    apiPostMock.mockResolvedValueOnce({
      data: {
        catalog_version: 'cat_v2',
        as_of: '2026-11-23T00:00:00Z',
        rows: [
          {
            model_id: MODEL_A_ID,
            capabilities: { tools: 'supported', stream: 'supported' },
            quote: { state: 'unpriced', billing_state: 'conflict', estimated_charge: null, components: [] }
          },
          {
            model_id: MODEL_B_ID,
            capabilities: { tools: 'supported', stream: 'supported' },
            quote: { state: 'unpriced', billing_state: 'error', estimated_charge: null, components: [] }
          }
        ]
      }
    })
    await router.push(`/model-plaza/compare?ids=${MODEL_A_ID},${MODEL_B_ID}`)
    const compareWrapper = mount(PublicCompareView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(compareWrapper)
    await flushPromises()

    const quoteRow = compareWrapper.get('tr[data-metric-key="scenario-quote"]')
    expect(quoteRow.text()).toContain('按方案计价')
    expect(quoteRow.text()).not.toContain('按分组定价')
    expect(quoteRow.text()).toContain('价格加载失败')
    expect(quoteRow.find('[data-testid="compare-quote-retry"]').exists()).toBe(true)
  })

  it('renders anonymous published requires_scope offers as 已接入 alongside 未接入 on public plaza without any 需项目授权/需开通权限 badge', async () => {
    const items = [
      {
        id: 'm_be3_pub_1',
        connected: true,
        provider: 'anthropic',
        model: 'claude-sonnet-4-5',
        display_name: 'Claude Sonnet 4.5',
        availability_state: 'live',
        availability: {
          state: 'requires_scope',
          publication: 'published',
          access: 'requires_scope'
        },
        billing: {
          state: 'priced',
          sale_price: {
            input_rate: { currency: 'USD', amount: '3', per: '1000000', unit: 'input_token' },
            output_rate: { currency: 'USD', amount: '15', per: '1000000', unit: 'output_token' }
          }
        }
      },
      {
        id: 'm_be3_cat_1',
        connected: false,
        provider: 'meta',
        model: 'llama-4-scout',
        display_name: 'Llama 4 Scout',
        availability_state: 'catalog_only',
        availability: {
          state: 'requires_scope',
          publication: 'unpublished',
          access: 'requires_scope',
          reason: 'platform_catalog'
        }
      }
    ]
    apiGetMock.mockImplementation(async (_url: string, config?: { params?: Record<string, unknown> }) => ({
      data: {
        items: typeof config?.params?.connected === 'boolean'
          ? items.filter((item) => item.connected === config.params?.connected)
          : items,
        next_cursor: null
      }
    }))

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/model-plaza', component: PublicModelsView },
        { path: '/model-plaza/:id', component: PublicModelDetailView }
      ]
    })
    await router.push('/model-plaza')
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: {} } })
    const wrapper = mount(PublicModelsView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(wrapper)
    await flushPromises()

    // Default lists all models with 已接入 & 未接入 badges visible in table
    expect(wrapper.text()).toContain('Claude Sonnet 4.5')
    expect(wrapper.text()).toContain('Llama 4 Scout')
    expect(wrapper.get('[data-testid="availability-badge-live"]').text()).toContain('已接入')
    expect(wrapper.get('[data-testid="availability-badge-catalog_only"]').text()).toContain('未接入')
    expect(wrapper.find('[data-testid="availability-badge-requires_scope"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('需项目授权')
    expect(wrapper.text()).not.toContain('需开通权限')

    // Filtering to 仅看已接入 keeps 已接入 badge visible in both table and cards
    const onlyConnectedToggle = wrapper.get('[data-testid="filter-only-connected"]')
    expect(onlyConnectedToggle.text()).toContain('仅看已接入')
    expect(onlyConnectedToggle.attributes('aria-pressed')).toBe('false')
    await onlyConnectedToggle.trigger('click')
    await flushPromises()
    expect(onlyConnectedToggle.attributes('aria-pressed')).toBe('true')
    expect(wrapper.text()).toContain('Claude Sonnet 4.5')
    expect(wrapper.text()).not.toContain('Llama 4 Scout')
    expect(wrapper.get('[data-testid="availability-badge-live"]').text()).toContain('已接入')
    expect(wrapper.find('[data-testid="availability-badge-requires_scope"]').exists()).toBe(false)

    const cardsRadio = wrapper.findAll('button[role="radio"]').find((btn) => btn.text().trim() === '卡片')
    expect(cardsRadio).toBeTruthy()
    await cardsRadio!.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="card-availability-badge-live"]').text()).toContain('已接入')

    // Turning off 仅看已接入 shows both 已接入 & 未接入 badges in card view
    await onlyConnectedToggle.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="card-availability-badge-live"]').text()).toContain('已接入')
    expect(wrapper.get('[data-testid="card-availability-badge-catalog_only"]').text()).toContain('未接入')
  })

  const homeTextModel = (model: string, provider = 'anthropic') => ({
    id: `m_${model}`,
    provider,
    vendor: provider,
    model,
    display_name: model,
    connected: true,
    modalities: ['text'],
    actions: ['text.chat'],
    availability_state: 'live',
    route_state: 'eligible',
    price_state: 'priced'
  })

  async function mountHome() {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/', component: PublicHomeView },
        { path: '/:pathMatch(.*)*', component: { template: '<div />' } }
      ]
    })
    await router.push('/')
    await router.isReady()
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {} } })
    const wrapper = mount(PublicHomeView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(wrapper)
    return wrapper
  }

  function homeModelCalls() {
    return apiGetMock.mock.calls.filter(([url]) => url === '/api/v2/public/models')
  }

  it('reuses a safe summary sample and preserves counts, status, and loading', async () => {
    let resolveCatalog!: (value: unknown) => void
    let resolveStatus!: (value: unknown) => void
    apiGetMock.mockImplementation((url: string) => new Promise((resolve) => {
      if (url === '/api/v2/public/status') resolveStatus = resolve
      else resolveCatalog = resolve
    }))
    const wrapper = await mountHome()
    expect(wrapper.find('[aria-label="Loading model count"]').exists()).toBe(true)
    expect(wrapper.find('[aria-label="Loading service status"]').exists()).toBe(true)
    expect(homeModelCalls()).toHaveLength(1)
    expect(homeModelCalls()[0][1]).toEqual(expect.objectContaining({
      params: expect.objectContaining({ limit: 100, sort: 'availability' }),
      signal: expect.any(AbortSignal)
    }))

    resolveCatalog({ data: {
      items: [
        homeTextModel('alpha'),
        homeTextModel('beta', 'openai'),
        { ...homeTextModel('catalog', 'meta'), connected: false, availability_state: 'catalog_only' }
      ],
      vendors: ['anthropic', 'openai', 'meta'],
      next_cursor: null
    } })
    await flushPromises()
    expect(homeModelCalls()).toHaveLength(1)
    expect(wrapper.text()).toContain('"model":"alpha"')
    expect(wrapper.find('[aria-label="Loading model count"]').exists()).toBe(false)
    expect(wrapper.get('dt').element.nextElementSibling?.textContent?.trim()).toBe('3')
    expect(wrapper.get('[data-testid="home-vendor-count"]').text()).toBe('3')
    expect(wrapper.find('[aria-label="Loading service status"]').exists()).toBe(true)

    resolveStatus({ data: { overall: 'operational', components: [] } })
    await flushPromises()
    expect(wrapper.find('[aria-label="Loading service status"]').exists()).toBe(false)
  })

  it.each([
    {
      name: 'the summary is paginated',
      summary: { items: [homeTextModel('zeta'), homeTextModel('zulu', 'openai')], next_cursor: 'page-2' },
      count: '2+', vendors: '2+'
    },
    {
      name: 'the first page has no live text model',
      summary: { items: [{ ...homeTextModel('catalog'), connected: false, availability_state: 'catalog_only' }], next_cursor: null },
      count: '1', vendors: '1'
    },
    {
      name: 'a non-text live card could hide a matching offer',
      summary: { items: [homeTextModel('zeta'), { ...homeTextModel('zulu'), modalities: ['image'], actions: ['image.generate'] }], next_cursor: null },
      count: '2', vendors: '1'
    },
    {
      name: 'a live text card is not connected',
      summary: { items: [{ ...homeTextModel('zeta'), connected: false }], next_cursor: null },
      count: '1', vendors: '1'
    },
    {
      name: 'an unavailable card precedes an eligible card',
      summary: { items: [
        { ...homeTextModel('alpha'), availability: { state: 'unavailable', publication: 'published', access: 'allowed' } },
        homeTextModel('zeta')
      ], next_cursor: null },
      count: '2', vendors: '1'
    }
  ])('uses the filtered sample when $name', async ({ summary, count, vendors }) => {
    apiGetMock.mockImplementation(async (url: string, config?: { params?: Record<string, unknown> }) => {
      if (url === '/api/v2/public/status') return { data: { overall: 'operational', components: [] } }
      if (config?.params?.availability_state === 'live') {
        return { data: { items: [homeTextModel('filtered')], next_cursor: null } }
      }
      return { data: summary }
    })
    const wrapper = await mountHome()
    await flushPromises()
    expect(homeModelCalls()).toHaveLength(2)
    expect(homeModelCalls()[1][1]).toEqual(expect.objectContaining({
      params: expect.objectContaining({ availability_state: 'live', modality: ['text'], limit: 10, sort: 'name' }),
      signal: expect.any(AbortSignal)
    }))
    expect(wrapper.text()).toContain('"model":"filtered"')
    expect(wrapper.get('dt').element.nextElementSibling?.textContent?.trim()).toBe(count)
    expect(wrapper.get('[data-testid="home-vendor-count"]').text()).toBe(vendors)
    expect(wrapper.find('[aria-label="Loading model count"]').exists()).toBe(false)
  })

  it('keeps the complete vendor total without a plus on a paginated summary', async () => {
    apiGetMock.mockImplementation(async (url: string, config?: { params?: Record<string, unknown> }) => {
      if (url === '/api/v2/public/status') return { data: { overall: 'operational', components: [] } }
      if (config?.params?.availability_state === 'live') return { data: { items: [homeTextModel('filtered')], next_cursor: null } }
      return { data: { items: [homeTextModel('zeta')], vendors: ['anthropic', 'openai', 'meta'], next_cursor: 'page-2' } }
    })
    const wrapper = await mountHome()
    await flushPromises()
    expect(wrapper.get('dt').element.nextElementSibling?.textContent?.trim()).toBe('1+')
    expect(wrapper.get('[data-testid="home-vendor-count"]').text()).toBe('3')
  })

  it('loads the filtered sample if the summary request fails', async () => {
    apiGetMock.mockImplementation(async (url: string, config?: { params?: Record<string, unknown> }) => {
      if (url === '/api/v2/public/status') return { data: { overall: 'operational', components: [] } }
      if (config?.params?.availability_state === 'live') return { data: { items: [homeTextModel('filtered')], next_cursor: null } }
      throw new Error('summary failed')
    })
    const wrapper = await mountHome()
    await flushPromises()
    expect(homeModelCalls()).toHaveLength(2)
    expect(homeModelCalls()[1][1].signal).toBeInstanceOf(AbortSignal)
    expect(wrapper.text()).toContain('"model":"filtered"')
    expect(wrapper.get('dt').element.nextElementSibling?.textContent?.trim()).toBe('—')
    expect(wrapper.get('[data-testid="home-vendor-count"]').text()).toBe('—')
    expect(wrapper.find('[aria-label="Loading model count"]').exists()).toBe(false)
  })

  it('retains the summary sample when the filtered request fails', async () => {
    apiGetMock.mockImplementation(async (url: string, config?: { params?: Record<string, unknown> }) => {
      if (url === '/api/v2/public/status') return { data: { overall: 'operational', components: [] } }
      if (config?.params?.availability_state === 'live') throw new Error('filtered failed')
      return { data: { items: [homeTextModel('summary')], next_cursor: 'page-2' } }
    })
    const wrapper = await mountHome()
    await flushPromises()
    expect(homeModelCalls()).toHaveLength(2)
    expect(wrapper.text()).toContain('"model":"summary"')
    expect(wrapper.get('dt').element.nextElementSibling?.textContent?.trim()).toBe('1+')
  })

  it.each(['resolve', 'reject'])('aborts summary and status on unmount and makes no later request when they %s', async (outcome) => {
    let settleCatalog!: (value: unknown) => void
    apiGetMock.mockImplementation((url: string) => new Promise((resolve, reject) => {
      if (url !== '/api/v2/public/status') settleCatalog = outcome === 'resolve' ? resolve : reject
    }))
    const wrapper = await mountHome()
    const summary = homeModelCalls()[0][1].signal as AbortSignal
    const status = apiGetMock.mock.calls.find(([url]) => url === '/api/v2/public/status')![1].signal as AbortSignal
    expect(summary).toBeInstanceOf(AbortSignal)
    expect(status).toBeInstanceOf(AbortSignal)
    wrappers.splice(wrappers.indexOf(wrapper), 1)
    wrapper.unmount()
    expect(summary.aborted).toBe(true)
    expect(status.aborted).toBe(true)
    settleCatalog(outcome === 'resolve' ? { data: { items: [], next_cursor: null } } : new Error('late failure'))
    await flushPromises()
    expect(homeModelCalls()).toHaveLength(1)
  })

  it('shows the summary immediately and bounds the filtered sample by the original request deadline', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    try {
      let resolveSummary!: (value: unknown) => void
      apiGetMock.mockImplementation((url: string, config?: { params?: Record<string, unknown> }) => {
        if (url === '/api/v2/public/status') return Promise.resolve({ data: { overall: 'operational', components: [] } })
        if (config?.params?.availability_state === 'live') return new Promise(() => {})
        return new Promise((resolve) => { resolveSummary = resolve })
      })
      const wrapper = await mountHome()
      await vi.advanceTimersByTimeAsync(29_000)
      resolveSummary({ data: { items: [homeTextModel('summary')], next_cursor: 'more' } })
      await flushPromises()
      expect(wrapper.get('[data-testid="home-vendor-count"]').text()).toBe('1+')
      expect(wrapper.find('[aria-label="Loading model count"]').exists()).toBe(false)
      expect(wrapper.text()).toContain('"model":"summary"')
      const fallback = homeModelCalls()[1][1].signal as AbortSignal
      expect(fallback.aborted).toBe(false)
      await vi.advanceTimersByTimeAsync(1_000)
      expect(fallback.aborted).toBe(true)
    } finally {
      vi.useRealTimers()
    }
  })

  it('aborts an in-flight filtered fallback when Home unmounts', async () => {
    let resolveFallback!: (value: unknown) => void
    apiGetMock.mockImplementation((url: string, config?: { params?: Record<string, unknown> }) => {
      if (url === '/api/v2/public/status') return new Promise(() => {})
      if (config?.params?.availability_state === 'live') return new Promise((resolve) => { resolveFallback = resolve })
      return Promise.resolve({ data: { items: [], next_cursor: null } })
    })
    const wrapper = await mountHome()
    await flushPromises()
    expect(homeModelCalls()).toHaveLength(2)
    const fallback = homeModelCalls()[1][1].signal as AbortSignal
    expect(fallback).toBeInstanceOf(AbortSignal)
    wrappers.splice(wrappers.indexOf(wrapper), 1)
    wrapper.unmount()
    expect(fallback.aborted).toBe(true)
    resolveFallback({ data: { items: [homeTextModel('late')], next_cursor: null } })
    await flushPromises()
    expect(homeModelCalls()).toHaveLength(2)
  })

  it('skips catalog requests when the public plaza is disabled', async () => {
    const settings = storeMock.cachedPublicSettings as typeof storeMock.cachedPublicSettings & { model_plaza_enabled?: boolean }
    settings.model_plaza_enabled = false
    try {
      apiGetMock.mockResolvedValue({ data: { overall: 'operational', components: [] } })
      const wrapper = await mountHome()
      await flushPromises()
      expect(homeModelCalls()).toHaveLength(0)
      expect(wrapper.find('[aria-label="Loading model count"]').exists()).toBe(false)
    } finally {
      delete settings.model_plaza_enabled
    }
  })

  it('formats 3d modality as 3D and hides partial pill counts when next_cursor is non-null', async () => {
    expect(modalityLabel('3d', false)).toBe('3D')
    expect(modalityLabel('3d', true)).toBe('3D')

    apiGetMock.mockResolvedValueOnce({
      data: {
        items: [
          {
            id: 'm_page1',
            provider: 'openai',
            model: 'gpt-4o',
            display_name: 'GPT-4o',
            modalities: ['text'],
            actions: ['text.chat'],
            availability_state: 'live',
            route_state: 'eligible',
            price_state: 'priced'
          }
        ],
        next_cursor: 'cursor_page_2'
      }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/model-plaza', component: PublicModelsView },
        { path: '/model-plaza/:id', component: PublicModelDetailView },
        { path: '/model-plaza/compare', component: PublicCompareView }
      ]
    })
    await router.push('/model-plaza')
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {}, zh: {} } })
    const wrapper = mount(PublicModelsView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true }
      }
    })
    wrappers.push(wrapper)
    await flushPromises()

    expect(wrapper.get('[data-testid="modality-pill-video_generation"]').text()).toBe('Video generation')
    expect(wrapper.get('[data-testid="modality-pill-video_generation"]').text()).not.toContain('0')
  })

  it('presents first-party vendors with icons, grouping, and ?vendor= filtering across plaza, detail, compare, pricing, and home without leaking relay channels', async () => {
    const relayItems = [
      {
        id: MODEL_A_ID,
        provider: 'workbuddy',
        vendor: 'anthropic',
        model: 'claude-sonnet-4-5',
        display_name: 'Claude Sonnet 4.5',
        context_tokens: '200000',
        modalities: ['text'],
        protocols: ['anthropic_messages'],
        actions: ['text.chat'],
        regions: ['us'],
        maturity: 'stable',
        availability: { state: 'live', publication: 'published', access: 'allowed' },
        billing: {
          state: 'priced',
          sale_price: {
            input_rate: { currency: 'USD', amount: '3', per: '1000000', unit: 'input_token' },
            output_rate: { currency: 'USD', amount: '15', per: '1000000', unit: 'output_token' }
          }
        },
        input_rate: { currency: 'USD', amount: '3', per: '1000000', unit: 'input_token' },
        output_rate: { currency: 'USD', amount: '15', per: '1000000', unit: 'output_token' }
      },
      {
        id: MODEL_B_ID,
        provider: 'openrouter',
        vendor: 'zhipu',
        model: 'z-ai/glm-5',
        display_name: 'GLM-5',
        context_tokens: '128000',
        modalities: ['text'],
        protocols: ['openai_chat'],
        actions: ['text.chat'],
        regions: ['apac'],
        maturity: 'stable',
        availability: { state: 'live', publication: 'published', access: 'allowed' },
        billing: {
          state: 'priced',
          sale_price: {
            input_rate: { currency: 'USD', amount: '1', per: '1000000', unit: 'input_token' },
            output_rate: { currency: 'USD', amount: '2', per: '1000000', unit: 'output_token' }
          }
        },
        input_rate: { currency: 'USD', amount: '1', per: '1000000', unit: 'input_token' },
        output_rate: { currency: 'USD', amount: '2', per: '1000000', unit: 'output_token' }
      }
    ]

    apiGetMock.mockImplementation(async (url: string, config?: { params?: Record<string, unknown> }) => {
      if (url === '/api/v2/public/status') {
        return { data: { overall: 'operational', components: [] } }
      }
      if (url === `/api/v2/public/models/${MODEL_A_ID}`) {
        return {
          data: {
            model: relayItems[0],
            aliases: [],
            model_facts: [],
            capabilities: [],
            endpoints: [],
            additional_rates: [],
            time_bands: [],
            benchmarks: []
          }
        }
      }
      const vendors = Array.isArray(config?.params?.vendor) ? (config?.params?.vendor as string[]) : []
      const filtered = vendors.length
        ? relayItems.filter((item) => vendors.includes(item.vendor))
        : relayItems
      return { data: { items: filtered, next_cursor: null } }
    })

    apiPostMock.mockResolvedValue({
      data: {
        rows: [
          {
            model_id: MODEL_A_ID,
            capabilities: { tools: 'supported', stream: 'supported' },
            metrics: { state: 'insufficient_samples', source: 'unavailable' }
          },
          {
            model_id: MODEL_B_ID,
            capabilities: { tools: 'supported', stream: 'supported' },
            metrics: { state: 'insufficient_samples', source: 'unavailable' }
          }
        ]
      }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/', component: PublicHomeView },
        { path: '/model-plaza', component: PublicModelsView },
        { path: '/model-plaza/compare', component: PublicCompareView },
        { path: '/model-plaza/:id(.+)', name: 'PublicModelDetail', component: PublicModelDetailView },
        { path: '/pricing', component: PublicPricingView }
      ]
    })

    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: {}, en: {} } })

    // 1. PublicModelsView: vendor groups, icons, zh labels, no relay leaks, ?vendor= filter
    await router.push('/model-plaza')
    await router.isReady()
    const plaza = mount(PublicModelsView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(plaza)
    await flushPromises()

    expect(plaza.get('[data-testid="vendor-group-anthropic"]').text()).toContain('Anthropic')
    expect(plaza.get('[data-testid="vendor-group-zhipu"]').text()).toContain('智谱 GLM')
    expect(plaza.get('[data-testid="vendor-group-anthropic"] svg').exists()).toBe(true)
    expect(plaza.text()).not.toContain('workbuddy')
    expect(plaza.text()).not.toContain('openrouter')

    await plaza.get('[data-testid="filter-vendor-zhipu"]').trigger('click')
    await flushPromises()
    expect(apiGetMock).toHaveBeenLastCalledWith(
      '/api/v2/public/models',
      expect.objectContaining({
        params: expect.objectContaining({ vendor: ['zhipu'] })
      })
    )
    expect(router.currentRoute.value.query.vendor).toEqual(['zhipu'])
    expect(plaza.text()).toContain('GLM-5')
    expect(plaza.text()).not.toContain('Claude Sonnet 4.5')

    // 2. PublicModelDetailView: header eyebrow shows vendor icon + label, not relay provider
    await router.push(`/model-plaza/${MODEL_A_ID}`)
    const detail = mount(PublicModelDetailView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(detail)
    await flushPromises()

    const eyebrow = detail.get('[data-testid="detail-vendor-eyebrow"]')
    expect(eyebrow.text()).toContain('Anthropic')
    expect(eyebrow.text()).not.toContain('workbuddy')
    expect(eyebrow.find('svg').exists()).toBe(true)
    const priceSection = detail.get('[data-testid="detail-section-pricing"]')
    expect(priceSection.text()).toContain('供应商')
    expect(priceSection.text()).toContain('workbuddy')
    expect(priceSection.text()).toContain('API 密钥的分组')

    // 3. PublicCompareView: search matches vendor label/slug and compare row renders vendor
    await router.push(`/model-plaza/compare?ids=${MODEL_A_ID},${MODEL_B_ID}`)
    const compare = mount(PublicCompareView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(compare)
    await flushPromises()

    const vendorRow = compare.get('tr[data-metric-key="vendor"]')
    expect(vendorRow.text()).toContain('厂商')
    expect(vendorRow.text()).toContain('Anthropic')
    expect(vendorRow.text()).toContain('智谱 GLM')
    expect(vendorRow.text()).not.toContain('workbuddy')
    expect(vendorRow.text()).not.toContain('openrouter')
    expect(vendorRow.findAll('[data-testid="compare-vendor-cell"] svg').length).toBe(2)

    await compare.get('input[type="search"]').setValue('智谱')
    await flushPromises()
    expect(compare.text()).toContain('GLM-5')

    // 4. PublicPricingView: vendor column, estimator select label, and vendor chips
    await router.push('/pricing')
    const pricing = mount(PublicPricingView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(pricing)
    await flushPromises()

    expect(pricing.get('[data-testid="pricing-estimator-model-select"]').text()).toContain('GLM-5 (智谱 GLM)')
    expect(pricing.get('[data-testid="pricing-estimator"]').text()).toContain('API 密钥的分组')
    expect(pricing.text()).not.toContain('workbuddy')
    expect(pricing.text()).not.toContain('openrouter')
    expect(pricing.findAll('[data-testid="pricing-vendor-label"] svg').length).toBe(2)
  })
})
