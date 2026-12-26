import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createI18n } from 'vue-i18n'
import { reactive, ref } from 'vue'
import PublicModelsView from '../PublicModelsView.vue'
import PublicPricingView from '../PublicPricingView.vue'
import PublicStatusView from '../PublicStatusView.vue'
import PublicHomeView from '../PublicHomeView.vue'
import PublicModelDetailView from '../PublicModelDetailView.vue'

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

const storeMock = reactive({
  siteName: 'Acme AI',
  siteLogo: '',
  docUrl: '',
  brandConfig: {
    siteName: 'Acme AI',
    siteLogo: '',
    subtitle: 'Gateway'
  },
  cachedPublicSettings: {
    registration_enabled: true,
    backend_mode_enabled: false,
    model_plaza_enabled: true,
    doc_url: ''
  },
  isAuthenticated: false,
  isAdmin: false,
  fetchPublicSettings: vi.fn(),
  openCommandPalette: vi.fn()
})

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

const wrappers: Array<ReturnType<typeof mount>> = []

beforeEach(() => {
  apiGetMock.mockReset()
  apiPostMock.mockReset()
  window.localStorage.clear()
  storeMock.siteName = 'Acme AI'
  storeMock.brandConfig.siteName = 'Acme AI'
  storeMock.cachedPublicSettings.model_plaza_enabled = true
})

afterEach(() => {
  wrappers.splice(0).forEach((w) => w.unmount())
})

describe('Public portal and model plaza', () => {
  it('unifies capability pills including PDF, keeps load-more on client-filtered empty state, and recovers from SNAPSHOT_EXPIRED without snapshot jargon (P2-1, P3-1, P3-2)', async () => {
    const page1 = [
      {
        id: 'm_img_only',
        provider: 'openai',
        model: 'gpt-image-1',
        display_name: 'GPT Image 1',
        modalities: ['image'],
        actions: ['image.generate'],
        availability_state: 'live',
        route_state: 'eligible',
        price_state: 'priced'
      },
      {
        id: 'm_img_pdf',
        provider: 'google',
        model: 'gemini-vision-pdf',
        display_name: 'Gemini Vision PDF',
        modalities: ['image', 'pdf'],
        actions: ['image.generate'],
        availability_state: 'live',
        route_state: 'eligible',
        price_state: 'priced'
      }
    ]
    apiGetMock.mockImplementation(async (_url: string, config?: { params?: Record<string, unknown> }) => {
      const mods = Array.isArray(config?.params?.modality) ? (config.params.modality as string[]) : []
      const items = mods.length
        ? page1.filter((item) => mods.some((m) => item.modalities.includes(m)))
        : page1
      return {
        data: { items, next_cursor: 'cursor_2', as_of: '2026-11-22T00:00:00Z' }
      }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/model-plaza', component: PublicModelsView },
        { path: '/model-plaza/:id(.+)', component: { template: '<div />' } },
        { path: '/model-plaza/compare', component: { template: '<div />' } },
        { path: '/pricing', component: { template: '<div />' } },
        { path: '/:pathMatch(.*)*', component: { template: '<div />' } }
      ]
    })
    await router.push('/model-plaza')
    await router.isReady()

    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {} } })
    const wrapper = mount(PublicModelsView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(wrapper)
    await flushPromises()

    // Single unified capabilities pill row without duplicate availability/modality rows
    expect(wrapper.findAll('[data-testid="modality-filter-pills-row"]')).toHaveLength(1)

    // Unified PDF capability pill queries backend directly with modality=['pdf']
    await wrapper.get('[data-testid="modality-pill-pdf"]').trigger('click')
    await flushPromises()

    expect(apiGetMock).toHaveBeenLastCalledWith(
      '/api/v2/public/models',
      expect.objectContaining({
        params: expect.objectContaining({ modality: ['pdf'] })
      })
    )
    expect(wrapper.text()).toContain('Gemini Vision PDF')
    expect(wrapper.text()).not.toContain('GPT Image 1')
    expect(wrapper.text()).toContain('Showing 1 models')

    // Only favorites with empty page 1 still exposes Load more models button
    await wrapper.get('[data-testid="filter-favorites-only"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="empty-state-load-more"]').exists()).toBe(true)

    // First SNAPSHOT_EXPIRED on pagination auto-recovers silently by reloading from cursor=undefined
    apiGetMock.mockRejectedValueOnce({
      response: { status: 410, data: { reason: 'SNAPSHOT_EXPIRED', message: 'Expired' } }
    })
    await wrapper.get('[data-testid="empty-state-load-more"]').trigger('click')
    await flushPromises()
    const autoRecoverParams = apiGetMock.mock.calls[apiGetMock.mock.calls.length - 1][1]?.params
    expect(autoRecoverParams?.cursor).toBeUndefined()

    // Second SNAPSHOT_EXPIRED shows customer-safe fallback (no snapshot jargon) and Refresh resets cursor
    apiGetMock.mockRejectedValueOnce({
      response: { status: 410, data: { reason: 'SNAPSHOT_EXPIRED', message: 'Expired' } }
    })
    await wrapper.get('[data-testid="empty-state-load-more"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Model list updated')
    expect(wrapper.text().toLowerCase()).not.toContain('snapshot')
    expect(wrapper.text()).not.toContain('快照')

    apiGetMock.mockResolvedValueOnce({
      data: { items: page1, next_cursor: null }
    })
    const reloadBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().trim() === 'Refresh')
    expect(reloadBtn).toBeTruthy()
    await reloadBtn!.trigger('click')
    await flushPromises()
    const lastCallParams = apiGetMock.mock.calls[apiGetMock.mock.calls.length - 1][1]?.params
    expect(lastCallParams?.cursor).toBeUndefined()
  })

  it('preserves pricing table rows on pagination failure, keeps unpriced clean, and makes tiered detail badge clickable (P2-2, P3-3)', async () => {
    const pricingRows = [
      {
        id: 'm_unpriced_1',
        provider: 'openai',
        model: 'custom-vision',
        display_name: 'Custom Vision',
        modalities: ['image'],
        availability_state: 'live',
        route_state: 'eligible',
        price_state: 'unpriced'
      },
      {
        id: 'm_tiered_1',
        provider: 'anthropic',
        model: 'claude-tiered',
        display_name: 'Claude Tiered',
        modalities: ['text'],
        availability_state: 'live',
        route_state: 'eligible',
        billing: { state: 'conditional' }
      }
    ]
    apiGetMock.mockResolvedValueOnce({
      data: { items: pricingRows, next_cursor: 'cursor_2' }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/pricing', component: PublicPricingView },
        { path: '/model-plaza/:id(.+)', component: { template: '<div />' } },
        { path: '/:pathMatch(.*)*', component: { template: '<div />' } }
      ]
    })
    await router.push('/pricing')
    await router.isReady()

    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {} } })
    const wrapper = mount(PublicPricingView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(wrapper)
    await flushPromises()

    // Modality chips include Embeddings, Realtime, and PDF
    expect(wrapper.text()).toContain('Embeddings')
    expect(wrapper.text()).toContain('Realtime')
    expect(wrapper.text()).toContain('PDF')

    // Unpriced row shows Pricing TBD without a View pricing badge; tiered row renders clickable RouterLink
    expect(wrapper.text()).toContain('Pricing TBD')
    const inputDetailLinks = wrapper.findAll('[data-testid="pricing-see-detail-input"]')
    expect(inputDetailLinks).toHaveLength(1)
    expect(inputDetailLinks[0].attributes('href')).toBe('/model-plaza/m_tiered_1')
    expect(inputDetailLinks[0].text()).toBe('Tiered')

    // Pagination failure keeps loaded table visible
    apiGetMock.mockRejectedValueOnce(new Error('network blip'))
    const loadMoreBtn = wrapper.findAll('button').find((b) => b.text().includes('Load more models'))
    expect(loadMoreBtn).toBeTruthy()
    await loadMoreBtn!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Custom Vision')
    expect(wrapper.text()).toContain('Could not load more models')
    for (const forbidden of ['pi-ai', '社区', '内置', 'registry', 'snapshot', '快照', '非结算', 'Undeclared', '未声明']) {
      expect(wrapper.text()).not.toContain(forbidden)
    }
  })

  it.each([
    ['en', 'INSUFFICIENT_SAMPLES'], ['zh', 'INSUFFICIENT_SAMPLES'],
    ['en', 'STALE_DATA'], ['zh', 'SOURCE_UNAVAILABLE']
  ] as const)('keeps status source and reason internal in %s while showing useful metrics for %s', async (locale, reason) => {
    apiGetMock.mockImplementation(async (url: string) => {
      if (url === '/api/v2/public/status') {
        return {
          data: {
            overall: 'unknown',
            active_incident_count: '0',
            components: [
              { id: 'inference', name: 'Core API', state: 'unknown', source: 'gateway_observations',
                reason, success_rate: 0.975, ttft_p50_ms: 123, ttft_p95_ms: 456 },
              { id: 'openai_compatible', name: 'OpenAI', state: 'unknown', source: 'unavailable',
                reason: 'SOURCE_UNAVAILABLE' }
            ],
            incidents: []
          }
        }
      }
      return { data: { items: [] } }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/status', component: PublicStatusView },
        { path: '/:pathMatch(.*)*', component: { template: '<div />' } }
      ]
    })
    await router.push('/status')
    await router.isReady()

    const i18n = createI18n({ legacy: false, locale, messages: { en: {}, zh: {} } })
    const wrapper = mount(PublicStatusView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true, Teleport: true } }
    })
    wrappers.push(wrapper)
    await flushPromises()

    expect(wrapper.text()).toContain(locale === 'zh' ? 'API 核心服务' : 'Core API')
    expect(wrapper.text()).toContain(locale === 'zh' ? '暂无数据' : 'No recent data')
    expect(wrapper.text()).toContain('97.50%')
    expect(wrapper.text().includes(locale === 'zh' ? '流量较少' : 'Low traffic')).toBe(reason === 'INSUFFICIENT_SAMPLES')
    expect(wrapper.text()).toContain('123ms')
    for (const internal of [
      'gateway_observations', 'INSUFFICIENT_SAMPLES', 'SOURCE_UNAVAILABLE', 'STALE_DATA',
      'Gateway live traffic', '网关真实流量观测', 'Unobserved', '未观测',
      'Insufficient samples', '样本数未达阈值', 'Source unavailable', '遥测源不可用'
    ]) {
      expect(wrapper.html()).not.toContain(internal)
    }
    expect(wrapper.text()).not.toContain('unavailable')
  })

  it('prevents stale window overwrite and retries failed incident drawer without closing it (P2-3)', async () => {
    let resolveFirstWindow!: (val: unknown) => void
    const firstWindowPromise = new Promise((resolve) => {
      resolveFirstWindow = resolve
    })
    const incidentSummary = {
      id: 'inc_1',
      title: 'Upstream Latency Spike',
      severity: 'degraded',
      status: 'investigating',
      started_at: '2026-11-22T08:00:00Z',
      affected_components: ['openai']
    }

    apiGetMock.mockImplementation((url: string, config?: { params?: Record<string, unknown> }) => {
      if (url === '/api/v2/public/status' && config?.params?.window === '24h') {
        return firstWindowPromise
      }
      if (url === '/api/v2/public/status' && config?.params?.window === '7d') {
        return Promise.resolve({
          data: {
            overall: 'degraded',
            window: '7d',
            components: [{ id: 'openai', name: 'OpenAI 7d', state: 'degraded' }],
            incidents: [incidentSummary]
          }
        })
      }
      if (url === '/api/v2/public/status/incidents') {
        return Promise.resolve({ data: { items: [incidentSummary], next_cursor: null } })
      }
      if (url === '/api/v2/public/status/incidents/inc_1') {
        return Promise.reject(new Error('incident timeout'))
      }
      return Promise.resolve({ data: {} })
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/status', component: PublicStatusView },
        { path: '/:pathMatch(.*)*', component: { template: '<div />' } }
      ]
    })
    await router.push('/status')
    await router.isReady()

    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {} } })
    const wrapper = mount(PublicStatusView, {
      global: {
        plugins: [router, i18n],
        stubs: { SiteICPFooter: true, LocaleSwitcher: true, Teleport: true }
      }
    })
    wrappers.push(wrapper)

    // Switch to 7D before 24H resolves
    const btn7d = wrapper.findAll('button').find((b) => b.text().trim() === '7D')
    await btn7d!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('OpenAI 7d')

    // Resolve stale 24H request late — must NOT overwrite 7D
    resolveFirstWindow({
      data: {
        overall: 'operational',
        window: '24h',
        components: [{ id: 'stale', name: 'Stale 24h Component', state: 'operational' }],
        incidents: []
      }
    })
    await flushPromises()
    expect(wrapper.text()).toContain('OpenAI 7d')
    expect(wrapper.text()).not.toContain('Stale 24h Component')

    // Open incident drawer (fails once), then click Retry — must re-fetch instead of closing drawer
    const viewTimelineBtn = wrapper.findAll('button').find((b) => b.text().trim() === 'Timeline')
    expect(viewTimelineBtn).toBeTruthy()
    await viewTimelineBtn!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Failed to load incident updates')

    apiGetMock.mockResolvedValueOnce({
      data: {
        ...incidentSummary,
        updates: [{ id: 'u1', status: 'identified', message: 'Root cause found', created_at: '2026-11-22T08:15:00Z' }]
      }
    })
    const retryBtn = wrapper.findAll('button').find((b) => b.text().trim() === 'Retry')
    expect(retryBtn).toBeTruthy()
    await retryBtn!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Root cause found')
    for (const forbidden of ['inc_1', 'Undeclared', 'Unobserved', 'snapshot', '快照', 'registry']) {
      expect(wrapper.text()).not.toContain(forbidden)
    }
  })

  it('uses slashless live model in PublicHomeView hero snippet without internal headers (P2-4)', async () => {
    apiGetMock.mockImplementation(async (url: string) => {
      if (url === '/api/v2/public/status') {
        return { data: { overall: 'operational', components: [] } }
      }
      return {
        data: {
          items: [
            {
              id: 'm_gpt4o',
              provider: 'openai',
              model: 'gpt-4o',
              modalities: ['text'],
              actions: ['text.chat'],
              availability_state: 'live',
              route_state: 'eligible',
              price_state: 'priced'
            }
          ],
          next_cursor: null
        }
      }
    })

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
    await flushPromises()

    expect(wrapper.text()).toContain('"model":"gpt-4o"')
    expect(wrapper.text()).not.toContain('x-provider:')
    expect(wrapper.text()).not.toContain('x-execution-id:')
    expect(wrapper.text()).not.toContain('BYOK credentials credentials')
    expect(wrapper.get('[data-testid="home-vendor-count"]').text()).toBe('1')
  })

  it('counts distinct first-party vendors across multiple relay providers on PublicHomeView without leaking relay names', async () => {
    apiGetMock.mockImplementation(async (url: string) => {
      if (url === '/api/v2/public/status') {
        return { data: { overall: 'operational', components: [] } }
      }
      return {
        data: {
          items: [
            {
              id: 'm_claude_wb',
              provider: 'workbuddy',
              vendor: 'anthropic',
              model: 'claude-sonnet-4-5',
              modalities: ['text'],
              actions: ['text.chat'],
              availability_state: 'live',
              route_state: 'eligible',
              price_state: 'priced'
            },
            {
              id: 'm_claude_cur',
              provider: 'cursor',
              vendor: 'anthropic',
              model: 'claude-opus-4-1',
              modalities: ['text'],
              actions: ['text.chat'],
              availability_state: 'live',
              route_state: 'eligible',
              price_state: 'priced'
            },
            {
              id: 'm_glm_or',
              provider: 'openrouter',
              vendor: 'zhipu',
              model: 'z-ai/glm-5',
              modalities: ['text'],
              actions: ['text.chat'],
              availability_state: 'live',
              route_state: 'eligible',
              price_state: 'priced'
            }
          ],
          next_cursor: null
        }
      }
    })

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
    await flushPromises()

    expect(wrapper.text()).toContain('Vendors')
    expect(wrapper.get('[data-testid="home-vendor-count"]').text()).toBe('2')
    expect(wrapper.text()).toContain('claude-sonnet-4-5')
    expect(wrapper.text()).not.toContain('x-provider')
    expect(wrapper.text()).not.toContain('workbuddy')
    expect(wrapper.text()).not.toContain('openrouter')
  })

  it('sanitizes documentation_url, suppresses reference_price, guards training no-substring match, and uses dynamic siteName in PublicModelDetailView', async () => {
    apiGetMock.mockResolvedValueOnce({
      data: {
        model: {
          id: 'm_ref_img',
          provider: 'openai',
          model: 'gpt-image-1',
          display_name: 'GPT Image 1',
          catalog_version: 'private-catalog-version-abc123',
          source: { kinds: ['builtin_reviewed', 'pi_ai_reference'], candidate: true, discovered: true },
          evidence_state: 'stale',
          modalities: ['image'],
          actions: ['image.generate'],
          availability_state: 'catalog_only',
          route_state: 'ineligible',
          price_state: 'unpriced'
        },
        documentation_url: 'javascript:alert(1)',
        price_source: 'private-price-source',
        price_version: 'private-price-version-def456',
        metrics: { source: 'private-metrics-source', state: 'insufficient_samples' },
        reference_price: {
          source: 'pi-ai',
          input_rate: { currency: 'USD', amount: '5', per: '1000000', unit: 'input_token' }
        },
        endpoints: [
          {
            provider: 'openai',
            training: 'cannot_opt_out'
          }
        ]
      }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/model-plaza/:id(.+)', name: 'PublicModelDetail', component: PublicModelDetailView },
        { path: '/:pathMatch(.*)*', component: { template: '<div />' } }
      ]
    })
    await router.push('/model-plaza/m_ref_img')
    await router.isReady()
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {} } })
    const wrapper = mount(PublicModelDetailView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(wrapper)
    await flushPromises()

    // Malicious documentation_url is stripped
    expect(wrapper.find('a[href^="javascript:"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Model Docs')
    expect(wrapper.text()).not.toContain('Provider Docs')

    // Third-party reference price & internal provenance/jargon are completely suppressed
    const text = wrapper.text()
    expect(text).toContain('GPT Image 1')
    for (const internal of [
      'private-catalog-version-abc123', 'private-price-source',
      'private-price-version-def456', 'private-metrics-source', 'builtin_reviewed', 'pi_ai_reference',
      'Reviewed Registry', 'Stale', '证据已过期'
    ]) {
      expect(wrapper.html()).not.toContain(internal)
    }
    expect(text).not.toContain('$5.00')
    expect(text).not.toContain('Community Catalog')
    expect(text).not.toContain('Non-settlement')
    expect(text).not.toContain('pi-ai')
    expect(text).not.toContain('On demand')
    expect(text).not.toContain('Undeclared')
    expect(text).not.toContain('Unobserved')
    expect(text).not.toContain('snapshot')

    // cannot_opt_out is NOT mislabeled as "Not used for training" and raw enum is not leaked
    expect(text).not.toContain('Not used for training')
    expect(text).not.toContain('cannot_opt_out')

    // Image model snippet uses /v1/images/generations, starts collapsed, and uses coming-soon banner
    expect(wrapper.get('[data-testid="detail-quickstart-toggle"]').attributes('aria-expanded')).toBe('false')
    expect(text).toContain('/v1/images/generations')
    expect(text).toContain('not available')

    // Dynamic brand siteName reflected in document.title
    expect(document.title).toBe('GPT Image 1 - Acme AI')
  })

  it('constrains estimator controls, filter chips, tables, and long model IDs for 390px mobile viewports across pricing, plaza, and detail views (HF-3)', async () => {
    const longModel = {
      id: 'm_long_identifier_909f522e3d98067bf52f7e0bb06fdfe8',
      provider: 'nvidia-nim-enterprise',
      model: 'nvidia/llama-3.1-nemotron-ultra-253b-v1-instruct-fp8-dynamic',
      display_name: 'Nemotron 3 Nano 30B A3B Reasoning Extended Preview',
      modalities: ['text'],
      actions: ['text.chat'],
      protocols: ['openai_chat'],
      regions: ['us', 'eu'],
      availability_state: 'live',
      route_state: 'eligible',
      price_state: 'priced',
      input_rate: { currency: 'USD', amount: '1.25', per: '1000000', unit: 'input_token' },
      output_rate: { currency: 'USD', amount: '5.00', per: '1000000', unit: 'output_token' },
      billing: {
        state: 'priced',
        reference_price: {
          source: 'pi-ai',
          input_rate: { currency: 'USD', amount: '1.50', per: '1000000', unit: 'input_token' },
          output_rate: { currency: 'USD', amount: '6.00', per: '1000000', unit: 'output_token' }
        }
      },
      reference_price: {
        source: 'pi-ai',
        input_rate: { currency: 'USD', amount: '1.50', per: '1000000', unit: 'input_token' },
        output_rate: { currency: 'USD', amount: '6.00', per: '1000000', unit: 'output_token' }
      }
    }

    apiGetMock.mockImplementation(async (url: string) => {
      if (url.startsWith('/api/v2/public/models/')) {
        return {
          data: {
            model: longModel,
            aliases: ['nvidia/llama-3.1-nemotron-ultra-253b-v1-instruct-fp8-alias'],
            capabilities: [
              {
                action: 'text.chat',
                protocol: 'openai_chat',
                state: 'fresh',
                tools: 'supported',
                stream: 'supported'
              }
            ],
            reference_price: longModel.reference_price
          }
        }
      }
      return {
        data: {
          items: [longModel],
          next_cursor: null,
          as_of: '2026-11-23T00:00:00Z'
        }
      }
    })

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/pricing', component: PublicPricingView },
        { path: '/model-plaza', component: PublicModelsView },
        { path: '/model-plaza/:id(.+)', name: 'PublicModelDetail', component: PublicModelDetailView },
        { path: '/:pathMatch(.*)*', component: { template: '<div />' } }
      ]
    })
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {} } })

    // 1. PublicPricingView
    await router.push('/pricing')
    await router.isReady()
    const pricingWrapper = mount(PublicPricingView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(pricingWrapper)
    await flushPromises()

    const estimator = pricingWrapper.get('[data-testid="pricing-estimator"]')
    expect(estimator.classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full']))
    const estimatorSelect = pricingWrapper.get('[data-testid="pricing-estimator-model-select"]')
    expect(estimatorSelect.classes()).toEqual(
      expect.arrayContaining(['w-full', 'min-w-0', 'max-w-full', 'truncate'])
    )
    for (const input of estimator.findAll('input')) {
      expect(input.classes()).toEqual(expect.arrayContaining(['w-full', 'min-w-0', 'max-w-full']))
    }
    expect(
      pricingWrapper.get('[data-testid="modality-filter-pills-row"]').classes()
    ).toContain('flex-wrap')

    const pricingTableRegion = pricingWrapper.get('[role="region"][aria-label="Model pricing table"]')
    expect(pricingTableRegion.classes()).toEqual(
      expect.arrayContaining(['overflow-x-auto', 'min-w-0', 'max-w-full'])
    )
    expect(pricingWrapper.find('[data-testid="pricing-reference-rate-input"]').exists()).toBe(false)

    // 2. PublicModelsView
    await router.push('/model-plaza')
    const plazaWrapper = mount(PublicModelsView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(plazaWrapper)
    await flushPromises()

    const plazaTableRegion = plazaWrapper.get('[role="region"][aria-label="Models table"]')
    expect(plazaTableRegion.classes()).toEqual(
      expect.arrayContaining(['overflow-x-auto', 'min-w-0', 'max-w-full'])
    )
    await plazaWrapper.get('[data-testid="filter-more-toggle"]').trigger('click')
    await flushPromises()
    expect(plazaWrapper.get('[data-testid="filter-region-group"]').classes()).toEqual(
      expect.arrayContaining(['flex-wrap', 'min-w-0', 'max-w-full'])
    )

    // 3. PublicModelDetailView
    await router.push(`/model-plaza/${encodeURIComponent(longModel.id)}`)
    const detailWrapper = mount(PublicModelDetailView, {
      global: { plugins: [router, i18n], stubs: { SiteICPFooter: true, LocaleSwitcher: true } }
    })
    wrappers.push(detailWrapper)
    await flushPromises()

    const slugCode = detailWrapper.get('header code')
    expect(slugCode.classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full', 'break-all']))
    expect(detailWrapper.get('[data-testid="detail-section-quickstart"]').classes()).toEqual(
      expect.arrayContaining(['min-w-0', 'max-w-full', 'overflow-x-auto'])
    )
  })
})
