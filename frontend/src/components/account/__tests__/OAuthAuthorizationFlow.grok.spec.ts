import { computed, defineComponent, ref } from 'vue'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Account } from '@/types'

const mocks = vi.hoisted(() => ({ generate: vi.fn(), exchange: vi.fn(), showError: vi.fn() }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: mocks.showError, showSuccess: vi.fn() }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isSimpleMode: true }) }))
vi.mock('@/api/client', () => ({ apiClient: { post: vi.fn(), delete: vi.fn().mockResolvedValue({}) } }))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    grok: { generateAuthUrl: mocks.generate, exchangeCode: mocks.exchange },
    accounts: {},
    settings: { getSettings: vi.fn().mockResolvedValue({}), getWebSearchEmulationConfig: vi.fn().mockResolvedValue({}) },
    tlsFingerprintProfiles: { list: vi.fn().mockResolvedValue([]) }
  }
}))
vi.mock('@/api/admin/platformModelPresets', () => ({ getPlatformModelPresets: vi.fn().mockResolvedValue([]) }))
vi.mock('@/api/admin/proxyGroups', () => ({ proxyGroupsAPI: { list: vi.fn().mockResolvedValue({ items: [], total: 0 }) } }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => ({
    'admin.accounts.oauth.grok.generateAuthUrl': 'Generate link',
    'admin.accounts.oauth.regenerate': 'Regenerate link',
    'admin.accounts.oauth.completeAuth': 'Complete authorization',
    'admin.accounts.oauth.grok.retryAuthorization': 'Generate a new authorization link and authorize again.',
    'admin.accounts.oauth.grok.warnings.GROK_OAUTH_DIRECT_UNAVAILABLE': 'Direct network check failed. You can continue authorization.',
    'admin.accounts.oauth.grok.errors.GROK_OAUTH_DIRECT_UNAVAILABLE': 'Server direct connection failed.'
  } as Record<string, string>)[key] ?? key })
}))

import OAuthAuthorizationFlow from '../OAuthAuthorizationFlow.vue'
import CreateAccountModal from '../CreateAccountModal.vue'
import ReAuthAccountModal from '@/components/admin/account/ReAuthAccountModal.vue'
import { useGrokOAuth } from '@/composables/useGrokOAuth'

const firstAttempt = { auth_url: 'https://example.test/authorize/first', session_id: 'session-1', state: 'state-1' }
const secondAttempt = { auth_url: 'https://example.test/authorize/second', session_id: 'session-2', state: 'state-2' }
const networkFailure = { status: 503, reason: 'GROK_OAUTH_DIRECT_UNAVAILABLE', message: 'synthetic failure' }

const CreateFlow = defineComponent({
  components: { OAuthAuthorizationFlow },
  setup() {
    const oauth = useGrokOAuth()
    const flow = ref<{ authCode: string; oauthState: string } | null>(null)
    const canSubmit = computed(() => Boolean(flow.value?.authCode.trim() && oauth.sessionId.value && !oauth.loading.value))
    const exchange = async () => {
      if (!canSubmit.value || !flow.value) return
      await oauth.exchangeAuthCode({
        code: flow.value.authCode,
        state: flow.value.oauthState || oauth.state.value,
        sessionId: oauth.sessionId.value
      })
    }
    return { oauth, flow, canSubmit, exchange }
  },
  template: `<div>
    <OAuthAuthorizationFlow ref="flow" add-method="oauth" platform="grok"
      :show-cookie-option="false" :auth-url="oauth.authUrl.value" :session-id="oauth.sessionId.value"
      :loading="oauth.loading.value" :error="oauth.error.value" :network-warning="oauth.networkWarning?.value"
      @generate-url="oauth.generateAuthUrl(undefined)" />
    <button data-testid="submit" :disabled="!canSubmit" @click="exchange">Complete authorization</button>
  </div>`
})

const stubs = {
  Icon: true,
  BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
  AccountModelConfigurationSection: true
}

function button(wrapper: VueWrapper, label: string) {
  const result = wrapper.findAll('button').find(item => item.text().trim() === label)
  if (!result) throw new Error(`Missing button: ${label}`)
  return result
}

async function pasteCode(wrapper: VueWrapper, value: string) {
  await wrapper.get('textarea').setValue(value)
  await flushPromises()
}

describe('Grok manual authorization interaction', () => {
  beforeEach(() => {
    mocks.generate.mockReset()
    mocks.exchange.mockReset()
    mocks.showError.mockReset()
  })

  it('shows generation and exchange failures once and starts a fresh create attempt', async () => {
    mocks.generate.mockRejectedValueOnce(networkFailure).mockResolvedValueOnce(firstAttempt).mockResolvedValueOnce(secondAttempt)
    mocks.exchange.mockRejectedValueOnce(networkFailure).mockResolvedValueOnce({ access_token: 'synthetic-access' })
    const wrapper = mount(CreateFlow, { global: { stubs } })

    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    const alerts = wrapper.findAll('[role="alert"]')
    expect(alerts).toHaveLength(1)
    expect(alerts[0].text()).toContain('Server direct connection failed.')
    expect(button(wrapper, 'Generate link').element.parentElement?.contains(alerts[0].element)).toBe(true)
    expect(mocks.showError).not.toHaveBeenCalled()

    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    await pasteCode(wrapper, 'code=old-code&state=old-state')
    await wrapper.get('[data-testid="submit"]').trigger('click')
    await flushPromises()
    expect(mocks.exchange).toHaveBeenCalledWith(expect.objectContaining({ code: 'old-code', state: 'old-state', session_id: 'session-1' }))
    expect(wrapper.get('textarea').element.value).toBe('')
    expect((wrapper.get('[data-testid="submit"]').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.findAll('[role="alert"]')).toHaveLength(1)
    expect(wrapper.get('[role="alert"]').text()).toContain('Generate a new authorization link')
    expect(mocks.showError).not.toHaveBeenCalled()

    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    await pasteCode(wrapper, 'new-code')
    await wrapper.get('[data-testid="submit"]').trigger('click')
    await flushPromises()
    expect(mocks.exchange).toHaveBeenLastCalledWith(expect.objectContaining({ code: 'new-code', state: 'state-2', session_id: 'session-2' }))
    wrapper.unmount()
  })

  it('clears the old code and callback state when only regenerating a link', async () => {
    mocks.generate.mockResolvedValueOnce(firstAttempt).mockResolvedValueOnce(secondAttempt)
    mocks.exchange.mockResolvedValueOnce({ access_token: 'synthetic-access' })
    const wrapper = mount(CreateFlow, { global: { stubs } })
    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    await pasteCode(wrapper, 'code=old-code&state=old-state')
    await button(wrapper, 'Regenerate link').trigger('click')
    await flushPromises()
    expect(wrapper.get('textarea').element.value).toBe('')
    await pasteCode(wrapper, 'new-code')
    await wrapper.get('[data-testid="submit"]').trigger('click')
    await flushPromises()
    expect(mocks.exchange).toHaveBeenCalledWith(expect.objectContaining({ code: 'new-code', state: 'state-2', session_id: 'session-2' }))
    wrapper.unmount()
  })

  it('shows a non-blocking warning beside the created link and clears it after recovery', async () => {
    mocks.generate.mockResolvedValueOnce({ ...firstAttempt, network_warning: 'GROK_OAUTH_DIRECT_UNAVAILABLE' }).mockResolvedValueOnce(secondAttempt)
    mocks.exchange.mockResolvedValueOnce({ access_token: 'synthetic-access' })
    const wrapper = mount(CreateFlow, { global: { stubs } })
    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    const warning = wrapper.get('[role="status"]')
    expect(warning.text()).toContain('You can continue authorization')
    expect(button(wrapper, 'Regenerate link').element.parentElement?.parentElement?.contains(warning.element)).toBe(true)
    expect(wrapper.get('textarea').element.value).toBe('')
    expect(mocks.showError).not.toHaveBeenCalled()
    await pasteCode(wrapper, 'sample-code')
    await wrapper.get('[data-testid="submit"]').trigger('click')
    await flushPromises()
    expect(mocks.exchange).toHaveBeenCalledWith(expect.objectContaining({ code: 'sample-code', state: 'state-1' }))
    await button(wrapper, 'Regenerate link').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="status"]').exists()).toBe(false)
    expect(wrapper.get('textarea').element.value).toBe('')
    wrapper.unmount()
  })

  it('shows the warning without blocking the actual reauthorization modal', async () => {
    mocks.generate.mockResolvedValueOnce({ ...firstAttempt, network_warning: 'GROK_OAUTH_DIRECT_UNAVAILABLE' })
    mocks.exchange.mockRejectedValueOnce(networkFailure)
    const wrapper = mount(ReAuthAccountModal, {
      props: { show: true, account: { id: 71, name: 'Synthetic account', platform: 'grok', type: 'oauth', credentials: {} } as Account },
      global: { stubs }
    })
    await wrapper.get('input[value="manual"]').setValue()
    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="status"]').text()).toContain('You can continue authorization')
    expect(wrapper.get('textarea').element.value).toBe('')
    expect(mocks.showError).not.toHaveBeenCalled()
    await pasteCode(wrapper, 'sample-code')
    await button(wrapper, 'Complete authorization').trigger('click')
    await flushPromises()
    expect(mocks.exchange).toHaveBeenCalledWith(expect.objectContaining({ code: 'sample-code', state: 'state-1' }))
    expect(wrapper.find('[role="status"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('keeps the actual create flow current when an older exchange fails', async () => {
    let rejectOld!: (error: unknown) => void
    let resolveNew!: (value: typeof secondAttempt) => void
    mocks.generate.mockResolvedValueOnce({ ...firstAttempt, network_warning: 'GROK_OAUTH_DIRECT_UNAVAILABLE' })
      .mockImplementationOnce(() => new Promise(resolve => { resolveNew = resolve }))
    mocks.exchange.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectOld = reject }))
      .mockRejectedValueOnce(networkFailure)
    const wrapper = mount(CreateAccountModal, {
      props: { show: true, proxies: [], groups: [] },
      shallow: true,
      global: { stubs: { ...stubs, OAuthAuthorizationFlow: false } }
    })
    const form = wrapper.vm as unknown as { form: { platform: string }; accountCategory: string; step: number }
    form.form.platform = 'grok'
    form.accountCategory = 'oauth-based'
    await flushPromises()
    form.step = 2
    await flushPromises()

    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="status"]').text()).toContain('You can continue authorization')
    expect(wrapper.get('textarea').element.value).toBe('')
    await pasteCode(wrapper, 'code=old-code&state=old-state')
    await button(wrapper, 'Complete authorization').trigger('click')
    expect(button(wrapper, 'Regenerate link').attributes('disabled')).toBeDefined()
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    form.form.platform = 'grok'
    form.accountCategory = 'oauth-based'
    await flushPromises()
    form.step = 2
    await flushPromises()
    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    rejectOld(networkFailure)
    await flushPromises()
    expect((button(wrapper, 'admin.accounts.oauth.generating').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(mocks.showError).not.toHaveBeenCalled()

    resolveNew(secondAttempt)
    await flushPromises()
    expect(wrapper.find('[role="status"]').exists()).toBe(false)
    await pasteCode(wrapper, 'new-code')
    await button(wrapper, 'Complete authorization').trigger('click')
    await flushPromises()
    expect(mocks.exchange).toHaveBeenLastCalledWith(expect.objectContaining({ code: 'new-code', state: 'state-2', session_id: 'session-2' }))
    expect(wrapper.get('textarea').element.value).toBe('')
    expect((button(wrapper, 'Complete authorization').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.get('[role="alert"]').text()).toContain('Generate a new authorization link')
    wrapper.unmount()
  })

  it('does not resubmit a consumed code when later create validation fails', async () => {
    mocks.generate.mockResolvedValueOnce(firstAttempt)
    mocks.exchange.mockResolvedValueOnce({ access_token: 'synthetic-access' })
    const wrapper = mount(CreateAccountModal, {
      props: { show: true, proxies: [], groups: [] },
      shallow: true,
      global: { stubs: { ...stubs, OAuthAuthorizationFlow: false } }
    })
    const form = wrapper.vm as unknown as {
      form: { platform: string }; accountCategory: string; step: number
      tempUnschedEnabled: boolean; tempUnschedRules: unknown[]
    }
    form.form.platform = 'grok'
    form.accountCategory = 'oauth-based'
    await flushPromises()
    form.step = 2
    form.tempUnschedEnabled = true
    form.tempUnschedRules = []
    await flushPromises()
    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    await pasteCode(wrapper, 'sample-code')
    await button(wrapper, 'Complete authorization').trigger('click')
    await flushPromises()
    expect(mocks.exchange).toHaveBeenCalledTimes(1)
    expect(mocks.showError).toHaveBeenCalledWith('admin.accounts.tempUnschedulable.rulesInvalid')
    expect(wrapper.get('textarea').element.value).toBe('')
    expect((button(wrapper, 'Complete authorization').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.get('[role="alert"]').text()).toContain('Generate a new authorization link')
    wrapper.unmount()
  })

  it('continues to account review after a successful create exchange with a warning', async () => {
    mocks.generate.mockResolvedValueOnce({ ...firstAttempt, network_warning: 'GROK_OAUTH_DIRECT_UNAVAILABLE' })
    let finishExchange!: (value: unknown) => void
    mocks.exchange.mockImplementationOnce(() => new Promise(resolve => { finishExchange = resolve }))
    const draft = {
      credential_draft: 'synthetic-draft', revision: 'first', platform: 'grok', type: 'oauth', expires_at: '2099-01-01T00:00:00Z'
    }
    const wrapper = mount(CreateAccountModal, {
      props: { show: true, proxies: [], groups: [] },
      shallow: true,
      global: { stubs: { ...stubs, OAuthAuthorizationFlow: false } }
    })
    const form = wrapper.vm as unknown as { form: { platform: string }; accountCategory: string; step: number }
    form.form.platform = 'grok'
    form.accountCategory = 'oauth-based'
    await flushPromises()
    form.step = 2
    await flushPromises()
    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="status"]').text()).toContain('You can continue authorization')
    await pasteCode(wrapper, 'sample-code')
    const submit = button(wrapper, 'Complete authorization')
    await Promise.all([submit.trigger('click'), submit.trigger('click')])
    expect(mocks.exchange).toHaveBeenCalledTimes(1)
    expect(button(wrapper, 'Regenerate link').attributes('disabled')).toBeDefined()
    await button(wrapper, 'Regenerate link').trigger('click')
    expect(mocks.generate).toHaveBeenCalledTimes(1)
    finishExchange(draft)
    await flushPromises()
    expect(wrapper.find('[data-testid="account-review"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="confirm-account-review"]').exists()).toBe(true)
    expect(wrapper.get('textarea').element.value).toBe('')
    expect(mocks.showError).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('invalidates the attempt in the actual reauthorization modal', async () => {
    mocks.generate.mockResolvedValueOnce(firstAttempt).mockResolvedValueOnce(secondAttempt)
    mocks.exchange.mockRejectedValueOnce(networkFailure).mockResolvedValueOnce({ access_token: 'synthetic-access' })
    const wrapper = mount(ReAuthAccountModal, {
      props: { show: true, account: { id: 71, name: 'Synthetic account', platform: 'grok', type: 'oauth', credentials: {} } as Account },
      global: { stubs }
    })
    await wrapper.get('input[value="manual"]').setValue()
    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    await pasteCode(wrapper, 'code=old-code&state=old-state')
    await button(wrapper, 'Complete authorization').trigger('click')
    await flushPromises()
    expect(mocks.exchange).toHaveBeenCalledWith(expect.objectContaining({ code: 'old-code', state: 'old-state', session_id: 'session-1' }))
    expect(wrapper.get('textarea').element.value).toBe('')
    expect((button(wrapper, 'Complete authorization').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.get('[role="alert"]').text()).toContain('Generate a new authorization link')
    expect(mocks.showError).not.toHaveBeenCalled()
    await button(wrapper, 'Generate link').trigger('click')
    await flushPromises()
    await pasteCode(wrapper, 'new-code')
    await button(wrapper, 'Complete authorization').trigger('click')
    await flushPromises()
    expect(mocks.exchange).toHaveBeenLastCalledWith(expect.objectContaining({ code: 'new-code', state: 'state-2', session_id: 'session-2' }))
    expect(wrapper.get('textarea').element.value).toBe('')
    expect((button(wrapper, 'Complete authorization').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.get('[role="alert"]').text()).toContain('Generate a new authorization link')
    wrapper.unmount()
  })
})
