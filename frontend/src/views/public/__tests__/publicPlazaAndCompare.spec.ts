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

async function mountDetail(
  modelOverrides: Record<string, unknown>,
  detailOverrides: Record<string, unknown> = {},
  locale = 'en'
) {
  apiGetMock.mockResolvedValueOnce({
    data: {
      model: { ...sampleCatalogItems[0], ...modelOverrides },
      aliases: [],
      model_facts: [],
      capabilities: [],
      endpoints: [],
      additional_rates: [],
      time_bands: [],
      benchmarks: [],
      ...detailOverrides
    }
  })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/model-plaza/:id', component: PublicModelDetailView }]
  })
  await router.push(`/model-plaza/${MODEL_A_ID}`)
  const wrapper = mount(PublicModelDetailView, {
    global: {
      plugins: [router, createI18n({ legacy: false, locale, messages: { en: {}, zh: {} } })],
      stubs: { SiteICPFooter: true, LocaleSwitcher: true }
    }
  })
  wrappers.push(wrapper)
  await flushPromises()
  return wrapper
}

function detailCapability(overrides: Record<string, unknown> = {}) {
  return {
    action: 'text.chat',
    protocol: 'openai_chat',
    state: 'fresh',
    verified_at: '2026-12-27T00:00:00Z',
    expires_at: '2099-01-01T00:00:00Z',
    tools: 'unknown',
    stream: 'unknown',
    limitations: ['action_invocation_unmeasured'],
    ...overrides
  }
}

describe('public model detail API examples', () => {
  const chatPath = ['', 'v1', 'chat', 'completions'].join('/')
  const transcriptionPath = ['', 'v1', 'audio', 'transcriptions'].join('/')
  const candidate = {
    protocols: [],
    availability_state: 'catalog_only',
    availability: {
      state: 'requires_scope',
      publication: 'unpublished',
      access: 'requires_scope',
      reason: 'candidate_only'
    }
  }

  const scopePendingModel = (model: string) => ({
    id: MODEL_A_ID,
    model,
    display_name: model,
    connected: true,
    source: { kinds: [], candidate: false, discovered: null },
    catalog_state: 'listed',
    availability_state: 'catalog_only',
    access_state: 'requires_scope',
    route_state: 'requires_scope',
    price_state: 'unpriced',
    input_rate: null,
    output_rate: null,
    context_tokens: null,
    maturity: 'unknown',
    regions: [],
    capability_tags: [],
    actions: [],
    protocols: [],
    modalities: [],
    availability: { state: 'requires_scope', publication: 'unpublished', access: 'requires_scope', reason: 'scope_required' }
  })
  const scopePendingDetail = {
    common_facts: {
      context_tokens: null, context_kind: '', max_output_tokens: null, embedding_dimensions: null,
      tools: null, vision: null, reasoning: null, prompt_caching: null, pdf: null, modalities: null
    },
    model_facts: [], capabilities: [], endpoints: [],
    metrics: { source: 'unavailable', requests: null, ttft_samples: null, speed_samples: null,
      success_rate: null, ttft_p50_ms: null, output_tokens_per_second: null, state: 'withheld' }
  }

  it.each([
    ['ergo-1.0', 'ergo-1.0'],
    ['gemma-4-26b-a4b-it', 'gemma-4-26b-a4b-it'],
    ['respan/span-01-lite', 'respan%2Fspan-01-lite'],
    ['quote-\'"$&?#%雪', 'quote-%27%22%24%26%3F%23%25%E9%9B%AA']
  ])('shows and copies a query-only example for the scope-pending model %s', async (modelName, encodedModel) => {
    const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
    try {
      const wrapper = await mountDetail(scopePendingModel(modelName), scopePendingDetail)
      const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
      const toggle = quickstart.get('[data-testid="detail-quickstart-toggle"]')
      expect(toggle.attributes('aria-expanded')).toBe('false')
      expect(quickstart.text()).toContain('This model is not available for API calls.')
      expect(quickstart.text()).toContain('only queries whether the model is visible to your project API key')
      expect(wrapper.get('[data-testid="detail-declared-apis"]').text()).not.toContain('/v1/models')
      expect(wrapper.find('[data-testid="detail-format-apis"]').exists()).toBe(false)
      await toggle.trigger('click')
      expect(toggle.attributes('aria-expanded')).toBe('true')
      expect(quickstart.findAll('[role="tab"]').map((tab) => tab.text())).toEqual(['cURL', 'TypeScript', 'Python'])
      const expectedUrl = `${window.location.origin}/v1/models/${encodedModel}`
      for (const label of ['cURL', 'TypeScript', 'Python']) {
        await quickstart.findAll('[role="tab"]').find((tab) => tab.text() === label)!.trigger('click')
        const code = quickstart.get('[aria-label="Model API code snippet"]').text()
        expect(code).toContain(expectedUrl)
        expect(code).toContain('OMNIHIVE_API_KEY')
        expect(code).not.toContain(chatPath)
        expect(code).not.toContain('chat.completions')
        if (label === 'cURL') {
          expect(code).toContain(`'${expectedUrl}'`)
          expect(code).toContain('GET')
        } else if (label === 'Python') {
          expect(code).toContain(JSON.stringify(expectedUrl))
          expect(code).toContain('urllib.request')
          expect(code).toContain('method="GET"')
        } else {
          const fetch = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ id: modelName }) })
          const console = { log: vi.fn() }
          new Function('fetch', 'process', 'console', code)(
            fetch, { env: { OMNIHIVE_API_KEY: 'test-only' } }, console
          )
          await flushPromises()
          expect(fetch).toHaveBeenCalledWith(expectedUrl, {
            method: 'GET', headers: { Authorization: 'Bearer test-only' }
          })
          expect(console.log).toHaveBeenCalledWith({ id: modelName })
        }
        await quickstart.get('[aria-label="Copy snippet"]').trigger('click')
        await flushPromises()
        expect(writeText).toHaveBeenLastCalledWith(code)
      }
      await wrapper.get('[aria-label="Copy model ID"]').trigger('click')
      await flushPromises()
      expect(writeText).toHaveBeenLastCalledWith(modelName)
      await toggle.trigger('click')
      expect(toggle.attributes('aria-expanded')).toBe('false')
    } finally {
      if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
      else Reflect.deleteProperty(navigator, 'clipboard')
    }
  })

  it('explains in Chinese that the example only queries project key visibility', async () => {
    const wrapper = await mountDetail(scopePendingModel('sample-model'), scopePendingDetail, 'zh')
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    expect(quickstart.text()).toContain('该模型尚未开放调用。')
    expect(quickstart.text()).toContain('仅查询该模型是否对项目 API 密钥可见')
    expect(quickstart.text()).toContain('不代表支持推理')
  })

  it.each(['catalog', '.', '..', 'provider\\model', '/model', 'provider/', 'provider//model',
    'provider/./model', 'provider/../model', 'provider/ model', 'line\nbreak', 'control\u007f'])(
    'keeps the empty example for an unsafe or reserved model path %s', async (modelName) => {
      const wrapper = await mountDetail(scopePendingModel(modelName), scopePendingDetail)
      const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
      expect(quickstart.text()).toContain('No API example available yet')
      expect(quickstart.text()).not.toContain('/v1/models')
      expect(quickstart.text()).not.toContain(chatPath)
      expect(quickstart.find('[aria-label="Model API code snippet"]').exists()).toBe(false)
    }
  )

  it.each([
    ['realtime', ['realtime'], ['audio', 'image', 'text']],
    ['unknown candidate', [], ['text']]
  ])('does not invent a chat or unverified endpoint for %s', async (_name, actions, modalities) => {
    const wrapper = await mountDetail({ ...candidate, actions, modalities })
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    expect(quickstart.text()).toContain('No API example available yet')
    expect(quickstart.text()).not.toContain(chatPath)
    expect(quickstart.text()).not.toContain(transcriptionPath)
    expect(wrapper.text()).not.toContain('Chat Completions')
    expect(wrapper.find('[aria-label="Model API code snippet"]').exists()).toBe(false)
  })

  it('uses the Responses protocol rather than chat completions', async () => {
    const wrapper = await mountDetail(
      { actions: ['text.chat'], protocols: ['openai_responses'], modalities: ['text'] },
      { capabilities: [detailCapability({ protocol: 'openai_responses' })] }
    )
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    expect(quickstart.text()).toContain('/v1/responses')
    expect(quickstart.text()).not.toContain(chatPath)
    expect(wrapper.text()).not.toContain('Chat Completions')
    for (const label of ['TypeScript', 'Python']) {
      const tab = quickstart.findAll('[role="tab"]').find((entry) => entry.text() === label)
      expect(tab).toBeDefined()
      await tab!.trigger('click')
      const code = quickstart.get('[aria-label="Model API code snippet"]').text()
      expect(code).toContain('/v1/responses')
      expect(code).toContain(label === 'TypeScript' ? 'fetch(' : 'urllib.request')
      expect(quickstart.text()).not.toContain(chatPath)
    }
  })

  it('shows transcription upload syntax in all languages without claiming the candidate is available', async () => {
    const wrapper = await mountDetail({ ...candidate, actions: ['audio.transcription'], modalities: ['audio', 'text'] })
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    expect(quickstart.text()).toContain(transcriptionPath)
    expect(quickstart.text()).toContain('file=@sample.mp3')
    expect(quickstart.text()).toContain('not available')
    expect(quickstart.text()).toContain('shows request syntax only')
    expect(quickstart.text()).not.toContain('chat.completions')
    expect(quickstart.findAll('[role="tab"]').map((tab) => tab.text())).toEqual(['cURL', 'TypeScript', 'Python'])
    for (const [label, fileMarker] of [
      ['TypeScript', "file: fs.createReadStream('sample.mp3')"],
      ['Python', 'file=audio_file']
    ]) {
      const tab = quickstart.findAll('[role="tab"]').find((entry) => entry.text() === label)!
      await tab.trigger('click')
      const code = quickstart.get('[aria-label="Model API code snippet"]').text()
      expect(code).toContain('/v1')
      expect(code).toContain('client.audio.transcriptions.create')
      expect(code).toContain('auto/gemini-3.8-flash')
      expect(code).toContain('sample.mp3')
      expect(code).toContain(fileMarker)
      expect(code).not.toContain(chatPath)
    }
  })

  it('keeps explicit openai_chat text.completion examples, expansion, and copying', async () => {
    const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
    try {
      const modelName = 'legacy-completion-model'
      const wrapper = await mountDetail({
        model: modelName, actions: ['text.completion'], protocols: ['openai_chat'], modalities: ['text'],
        availability_state: 'live',
        availability: { state: 'requires_scope', publication: 'published', access: 'requires_scope', reason: 'scope_required' }
      })
      const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
      expect(quickstart.get('[data-testid="detail-quickstart-toggle"]').attributes('aria-expanded')).toBe('true')
      expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain(chatPath)
      for (const label of ['cURL', 'TypeScript', 'Python']) {
        await quickstart.findAll('[role="tab"]').find((tab) => tab.text() === label)!.trigger('click')
        const code = quickstart.get('[aria-label="Model API code snippet"]').text()
        expect(code).toContain(modelName)
        if (label !== 'cURL') expect(code).toContain('client.chat.completions.create')
        await quickstart.get('[aria-label="Copy snippet"]').trigger('click')
        await flushPromises()
        expect(writeText).toHaveBeenLastCalledWith(code)
      }
      await wrapper.get('[aria-label="Copy model ID"]').trigger('click')
      await flushPromises()
      expect(writeText).toHaveBeenLastCalledWith(modelName)
    } finally {
      if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
      else Reflect.deleteProperty(navigator, 'clipboard')
    }
  })

  it.each([{ protocols: [] }, { protocols: ['openai_responses'] }])('does not infer chat for text.completion without openai_chat: %o', async ({ protocols }) => {
    const wrapper = await mountDetail({ ...candidate, actions: ['text.completion'], protocols, modalities: ['text'] })
    expect(wrapper.get('[data-testid="detail-section-quickstart"]').text()).not.toContain(chatPath)
    expect(wrapper.text()).not.toContain('Chat Completions')
  })

  it('sends the original transcription model and file to a fake SDK receiver', async () => {
    const modelName = 'gpt-4o-mini-transcribe'
    const wrapper = await mountDetail({ ...candidate, model: modelName, actions: ['audio.transcription'], modalities: ['audio', 'text'] })
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    const curl = quickstart.get('[aria-label="Model API code snippet"]').text()
    expect(curl).toContain(transcriptionPath)
    expect(curl).toContain(`model=${modelName}`)
    expect(curl).toContain('file=@sample.mp3')
    expect(curl).toContain('-F')
    await quickstart.findAll('[role="tab"]').find((tab) => tab.text() === 'TypeScript')!.trigger('click')
    const code = quickstart.get('[aria-label="Model API code snippet"]').text()
    const file = { name: 'sample.mp3' }
    const createReadStream = vi.fn().mockReturnValue(file)
    const create = vi.fn().mockResolvedValue({ text: 'test result' })
    const OpenAI = vi.fn().mockImplementation(() => ({ audio: { transcriptions: { create } } }))
    const executable = code.replace(/^import .*\n/gm, '')
    await new Function('fs', 'OpenAI', 'process', 'console', `return (async () => {\n${executable}\n})()`)(
      { createReadStream }, OpenAI, { env: { OMNIHIVE_API_KEY: 'test-only' } }, { log: vi.fn() }
    )
    expect(createReadStream).toHaveBeenCalledWith('sample.mp3')
    expect(create).toHaveBeenCalledWith({ model: modelName, file })
    await quickstart.findAll('[role="tab"]').find((tab) => tab.text() === 'Python')!.trigger('click')
    const python = quickstart.get('[aria-label="Model API code snippet"]').text()
    expect(python).toContain('from openai import OpenAI')
    expect(python).toContain('open("sample.mp3", "rb")')
    expect(python).toContain(`client.audio.transcriptions.create(model="${modelName}", file=audio_file)`)
  })

  it('separates an inferred transcription format from declared APIs', async () => {
    const wrapper = await mountDetail({ ...candidate, model: 'gpt-4o-mini-transcribe', actions: ['audio.transcription'], modalities: ['audio', 'text'] })
    expect(wrapper.get('[data-testid="detail-declared-apis"]').text()).not.toContain(transcriptionPath)
    const formats = wrapper.get('[data-testid="detail-format-apis"]')
    expect(formats.text()).toContain(transcriptionPath)
    expect(formats.text()).toMatch(/not verified/i)
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    expect(quickstart.text()).toContain('shows request syntax only')
    expect(quickstart.text()).toContain('project key permissions')
  })

  it('explains the unverified format and project key permissions in Chinese', async () => {
    const wrapper = await mountDetail({ ...candidate, model: 'nemotron-3.5-embed-8b', actions: [], modalities: ['embedding'] }, {}, 'zh')
    expect(wrapper.get('[data-testid="detail-declared-apis"]').text()).not.toContain('/v1/embeddings')
    expect(wrapper.get('[data-testid="detail-format-apis"]').text()).toContain('未验证')
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    expect(quickstart.text()).toContain('仅展示请求格式')
    expect(quickstart.text()).toContain('项目密钥权限')
  })

  it('keeps the three nemotron embedding formats and copy without claiming the inferred endpoint is declared', async () => {
    const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
    try {
      const modelName = 'nemotron-3.5-embed-8b'
      const wrapper = await mountDetail({ ...candidate, model: modelName, actions: [], modalities: ['embedding'] })
      expect(wrapper.get('[data-testid="detail-declared-apis"]').text()).not.toContain('/v1/embeddings')
      expect(wrapper.get('[data-testid="detail-format-apis"]').text()).toContain('/v1/embeddings')
      expect(wrapper.get('[data-testid="detail-format-apis"]').text()).toMatch(/not verified/i)
      const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
      expect(quickstart.text()).toContain('not available')
      expect(quickstart.text()).toContain('shows request syntax only')
      expect(quickstart.text()).toContain('project key permissions')
      for (const label of ['cURL', 'TypeScript', 'Python']) {
        await quickstart.findAll('[role="tab"]').find((tab) => tab.text() === label)!.trigger('click')
        const code = quickstart.get('[aria-label="Model API code snippet"]').text()
        expect(code).toContain(modelName)
        if (label === 'cURL') expect(code).toContain('/v1/embeddings')
        else expect(code).toContain('client.embeddings.create')
        await quickstart.get('[aria-label="Copy snippet"]').trigger('click')
        await flushPromises()
        expect(writeText).toHaveBeenLastCalledWith(code)
      }
      await wrapper.get('[aria-label="Copy model ID"]').trigger('click')
      await flushPromises()
      expect(writeText).toHaveBeenLastCalledWith(modelName)
    } finally {
      if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
      else Reflect.deleteProperty(navigator, 'clipboard')
    }
  })

  it.each([
    ['declaration', []],
    ['connection only', [detailCapability({ action: 'audio.transcription', protocol: 'openai_audio', stream: 'supported', tools: 'supported' })]]
  ])('displays %s without treating the transcription action as verified', async (_label, capabilities) => {
    const wrapper = await mountDetail(
      { ...candidate, actions: ['audio.transcription'], protocols: ['openai_audio'], modalities: ['audio', 'text'] },
      { capabilities }
    )
    const declared = wrapper.get('[data-testid="detail-declared-apis"]')
    expect(declared.text()).toContain(transcriptionPath)
    expect(declared.text()).toMatch(/declar/i)
    expect(declared.text()).not.toContain('Streaming')
    expect(declared.text()).not.toContain('Tool calling')
  })

  it('shows measured streaming and tools only for a fresh action invocation', async () => {
    const wrapper = await mountDetail(
      { actions: ['text.chat'], protocols: ['openai_chat'], modalities: ['text'] },
      { capabilities: [detailCapability({ stream: 'supported', tools: 'supported', limitations: [] })] }
    )
    const declared = wrapper.get('[data-testid="detail-declared-apis"]')
    expect(declared.text()).toContain('Streaming')
    expect(declared.text()).toContain('Tool calling')
  })

  it.each([
    detailCapability({ protocol: 'openai_chat', state: 'stale' }),
    detailCapability({ protocol: 'openai_chat', expires_at: '2000-01-01T00:00:00Z' }),
    detailCapability({ action: 'image.generate', protocol: 'openai_images' })
  ])('does not let unrelated or expired capabilities hide another declared protocol', async (capability) => {
    const wrapper = await mountDetail(
      { actions: ['text.chat'], protocols: ['openai_responses'], modalities: ['text'] },
      { capabilities: [capability] }
    )
    expect(wrapper.get('[data-testid="detail-section-quickstart"]').text()).toContain('/v1/responses')
    expect(wrapper.get('[data-testid="detail-declared-apis"]').text()).toContain('/v1/responses')
    expect(wrapper.text()).not.toContain('Streaming')
    expect(wrapper.text()).not.toContain('Tool calling')
  })

  it('keeps an unaffected declared protocol when another protocol has expired', async () => {
    const wrapper = await mountDetail(
      { actions: ['text.chat'], protocols: ['openai_chat', 'openai_responses'], modalities: ['text'] },
      { capabilities: [detailCapability({ expires_at: '2000-01-01T00:00:00Z', stream: 'supported', tools: 'supported' })] }
    )
    expect(wrapper.get('[data-testid="detail-section-quickstart"]').text()).toContain('/v1/responses')
    expect(wrapper.get('[data-testid="detail-declared-apis"]').text()).not.toContain('Streaming')
    expect(wrapper.get('[data-testid="detail-declared-apis"]').text()).not.toContain('Tool calling')
  })

  it('lets a multimodal model select its declared image example while keeping chat as default', async () => {
    const wrapper = await mountDetail(
      { actions: ['text.chat', 'image.generate'], protocols: ['openai_chat', 'openai_images'], modalities: ['text', 'image'], availability_state: 'live' },
      { capabilities: [detailCapability()] }
    )
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain(chatPath)
    const selector = quickstart.get('[aria-label="API example"]')
    const imagePath = ['', 'v1', 'images', 'generations'].join('/')
    await selector.setValue(imagePath)
    expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain(imagePath)
    await quickstart.findAll('[role="tab"]').find((tab) => tab.text() === 'TypeScript')!.trigger('click')
    expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain('client.images.generate')
    await selector.setValue(chatPath)
    expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain('client.chat.completions.create')
  })

  it('does not turn an expired capability into a supported interface', async () => {
    const wrapper = await mountDetail(
      { actions: ['text.chat'], protocols: ['openai_chat'], modalities: ['text'] },
      { capabilities: [detailCapability({ state: 'stale' })] }
    )
    expect(wrapper.get('[data-testid="detail-section-quickstart"]').text()).toContain('No API example available yet')
    expect(wrapper.text()).not.toContain('Chat Completions')
  })

  it('shows a disclosed protocol even when the action has not been tested', async () => {
    const wrapper = await mountDetail(
      { actions: ['text.chat'], protocols: ['openai_chat'], modalities: ['text'] },
      { capabilities: [detailCapability({ verified_at: null })] }
    )
    expect(wrapper.get('[data-testid="detail-section-quickstart"]').text()).toContain(chatPath)
  })

  it.each([
    ['image.generate', ['image', 'text'], ['', 'v1', 'images', 'generations'].join('/'), 'client.images.generate', 'client.images.generate'],
    ['text.embeddings', ['text'], ['', 'v1', 'embeddings'].join('/'), 'client.embeddings.create', 'client.embeddings.create'],
    ['audio.tts', ['audio', 'text'], ['', 'v1', 'audio', 'speech'].join('/'), 'client.audio.speech.create', 'client.audio.speech.create'],
    ['video.generate', ['video', 'text'], ['', 'v1', 'videos'].join('/'), 'fetch(', 'requests.post']
  ])('preserves all three language examples for %s', async (action, modalities, path, tsMarker, pythonMarker) => {
    const wrapper = await mountDetail({ ...candidate, actions: [action], modalities })
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    expect(quickstart.findAll('[role="tab"]').map((tab) => tab.text())).toEqual(['cURL', 'TypeScript', 'Python'])
    expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain(path)
    for (const [label, marker] of [['TypeScript', tsMarker], ['Python', pythonMarker]]) {
      const tab = quickstart.findAll('[role="tab"]').find((entry) => entry.text() === label)!
      await tab.trigger('click')
      const code = quickstart.get('[aria-label="Model API code snippet"]').text()
      expect(code).toContain(marker)
      expect(code).not.toContain('client.chat.completions.create')
    }
  })

  it.each([
    ['openai_video', ['video.generate'], ['', 'v1', 'videos'].join('/')],
    ['openai_video', [], ['', 'v1', 'videos'].join('/')],
    ['openai_images', [], ['', 'v1', 'images', 'generations'].join('/')]
  ])('uses the disclosed %s protocol with actions %o', async (protocol, actions, path) => {
    const wrapper = await mountDetail({ ...candidate, actions, protocols: [protocol], modalities: ['text'] })
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain(path)
    expect(quickstart.text()).not.toContain(chatPath)
    expect(quickstart.findAll('[role="tab"]').map((tab) => tab.text())).toEqual(['cURL', 'TypeScript', 'Python'])
  })

  it('uses a verified capability attached to an endpoint', async () => {
    const wrapper = await mountDetail(
      { actions: ['text.chat'], protocols: ['openai_responses'], modalities: ['text'] },
      { endpoints: [{ provider: 'example', capabilities: [detailCapability({ protocol: 'openai_responses' })] }] }
    )
    expect(wrapper.get('[data-testid="detail-section-quickstart"]').text()).toContain('/v1/responses')
    expect(wrapper.text()).not.toContain('Chat Completions')
  })

  it('keeps an explicitly disclosed ordinary chat protocol from the public built-in catalog', async () => {
    const wrapper = await mountDetail(
      { actions: ['text.chat'], protocols: ['openai_chat'], modalities: ['text', 'image'], availability_state: 'live' },
      { capabilities: [detailCapability({ source: 'builtin_supplement', state: 'unknown', verified_at: null })] }
    )
    expect(wrapper.get('[data-testid="detail-section-quickstart"]').text()).toContain(chatPath)
    expect(wrapper.get('[data-testid="detail-quickstart-toggle"]').attributes('aria-expanded')).toBe('true')
  })

  it('keeps the chat example for the published multi-protocol control when chat is disclosed', async () => {
    const wrapper = await mountDetail({
      model: 'deepseek-flash',
      actions: ['text.chat'],
      protocols: ['anthropic_messages', 'openai_chat', 'openai_responses'],
      modalities: ['text'],
      availability_state: 'live',
      availability: { state: 'requires_scope', publication: 'published', access: 'requires_scope', reason: 'scope_required' }
    })
    const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
    expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain(chatPath)
    expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain('deepseek-flash')
    await quickstart.findAll('[role="tab"]').find((tab) => tab.text() === 'TypeScript')!.trigger('click')
    expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain('client.chat.completions.create')
  })

  it('does not infer chat from a protocol when the only disclosed action is realtime', async () => {
    const wrapper = await mountDetail({ ...candidate, actions: ['realtime'], protocols: ['openai_chat'], modalities: ['audio', 'text'] })
    expect(wrapper.get('[data-testid="detail-section-quickstart"]').text()).toContain('No API example available yet')
    expect(wrapper.text()).not.toContain('Chat Completions')
  })

  it('does not invent an image endpoint when the declared protocol conflicts with the action', async () => {
    const wrapper = await mountDetail({ ...candidate, actions: ['image.generate'], protocols: ['openai_audio'], modalities: ['image'] })
    expect(wrapper.get('[data-testid="detail-section-quickstart"]').text()).toContain('No API example available yet')
    expect(wrapper.text()).not.toContain(['', 'v1', 'images', 'generations'].join('/'))
  })

  it.each([
    { actions: ['text.chat'], protocols: ['openai_chat'], modalities: ['text', 'image'] },
    { actions: [], protocols: [], modalities: ['text'] }
  ])('preserves connected ordinary text examples for current and legacy responses', async (fields) => {
    const wrapper = await mountDetail({ ...fields, availability_state: 'live' })
    expect(wrapper.get('[data-testid="detail-quickstart-toggle"]').attributes('aria-expanded')).toBe('true')
    expect(wrapper.get('[data-testid="detail-section-quickstart"]').text()).toContain(chatPath)
    expect(wrapper.text()).toContain('Chat Completions')
  })

  it.each(['gemini-4-neon', 'claude-sonnet-4'])(
    'preserves the three original chat examples and copy ID for the published legacy control %s',
    async (modelName) => {
      const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
      const writeText = vi.fn().mockResolvedValue(undefined)
      Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
      try {
        const wrapper = await mountDetail({
          model: modelName,
          actions: [],
          protocols: [],
          modalities: [],
          availability_state: 'live',
          availability: {
            state: 'requires_scope', publication: 'published', access: 'requires_scope', reason: 'scope_required'
          }
        })
        const quickstart = wrapper.get('[data-testid="detail-section-quickstart"]')
        const toggle = quickstart.get('[data-testid="detail-quickstart-toggle"]')
        expect(toggle.attributes('aria-expanded')).toBe('true')
        expect(quickstart.findAll('[role="tab"]').map((tab) => tab.text())).toEqual(['cURL', 'TypeScript', 'Python'])
        expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain(chatPath)
        expect(quickstart.text()).toContain('Explain quantum routing in two sentences.')

        const typescript = quickstart.findAll('[role="tab"]').find((tab) => tab.text() === 'TypeScript')!
        await typescript.trigger('click')
        expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain("import OpenAI from 'openai'")
        expect(quickstart.text()).toContain('client.chat.completions.create')
        expect(quickstart.text()).toContain(modelName)

        const python = quickstart.findAll('[role="tab"]').find((tab) => tab.text() === 'Python')!
        await python.trigger('click')
        expect(quickstart.get('[aria-label="Model API code snippet"]').text()).toContain('from openai import OpenAI')
        expect(quickstart.text()).toContain('client.chat.completions.create')
        expect(quickstart.text()).toContain(modelName)

        await toggle.trigger('click')
        expect(toggle.attributes('aria-expanded')).toBe('false')
        await toggle.trigger('click')
        expect(toggle.attributes('aria-expanded')).toBe('true')
        await wrapper.get('[aria-label="Copy model ID"]').trigger('click')
        await flushPromises()
        expect(writeText).toHaveBeenCalledWith(modelName)
      } finally {
        if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
        else Reflect.deleteProperty(navigator, 'clipboard')
      }
    }
  )

  it('keeps the connected badge and expanded quickstart while explaining public key permissions', async () => {
    const wrapper = await mountDetail({
      actions: ['text.chat'],
      protocols: ['openai_chat'],
      availability_state: 'live',
      availability: { state: 'requires_scope', publication: 'published', access: 'requires_scope', reason: 'scope_required' }
    }, {}, 'zh')
    expect(wrapper.get('[data-testid="detail-availability-badge-live"]').text()).toContain('可用')
    expect(wrapper.get('[data-testid="detail-quickstart-toggle"]').attributes('aria-expanded')).toBe('true')
    expect(wrapper.get('[data-testid="detail-availability-summary"]').text()).toContain('项目')
    expect(wrapper.get('[data-testid="detail-availability-summary"]').text()).toContain('密钥')
    expect(wrapper.get('[data-testid="detail-availability-summary"]').text()).toContain('权限')
    expect(wrapper.get('[data-testid="detail-availability-summary"]').text()).not.toContain('登录')
    expect(wrapper.get('[data-testid="detail-availability-summary"]').text()).not.toContain('直接调用')
    expect(wrapper.text()).not.toContain('scope_required')
  })
})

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
