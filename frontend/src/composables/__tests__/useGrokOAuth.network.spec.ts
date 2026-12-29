import { beforeEach, describe, expect, it, vi } from 'vitest'
import zhAdmin from '@/i18n/locales/zh/admin/accounts'
import enAdmin from '@/i18n/locales/en/admin/accounts'

const mocks = vi.hoisted(() => ({
  generate: vi.fn(), exchange: vi.fn(), refresh: vi.fn(), showError: vi.fn(), locale: 'zh'
}))

vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: mocks.showError }) }))
vi.mock('@/api/admin', () => ({
  adminAPI: { grok: { generateAuthUrl: mocks.generate, exchangeCode: mocks.exchange, refreshGrokToken: mocks.refresh } }
}))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => {
      const messages: unknown = mocks.locale === 'zh' ? zhAdmin : enAdmin
      const value = key.split('.').slice(1).reduce<unknown>(
        (item, part) => item && typeof item === 'object' ? (item as Record<string, unknown>)[part] : undefined,
        messages
      )
      return typeof value === 'string' ? value : key
    }
  })
}))

import { useGrokOAuth } from '../useGrokOAuth'

const firstAttempt = { auth_url: 'https://example.test/authorize/first', session_id: 'session-1', state: 'state-1' }
const secondAttempt = { auth_url: 'https://example.test/authorize/second', session_id: 'session-2', state: 'state-2' }

describe('Grok OAuth network failures', () => {
  beforeEach(() => {
    mocks.generate.mockReset().mockResolvedValue(firstAttempt)
    mocks.exchange.mockReset()
    mocks.refresh.mockReset()
    mocks.showError.mockReset()
    mocks.locale = 'zh'
  })

  const cases = [
    ['zh', 'GROK_OAUTH_DIRECT_UNAVAILABLE', '服务器直连 xAI 授权服务失败'],
    ['zh', 'GROK_OAUTH_PROXY_UNAVAILABLE', '所选网络出口'],
    ['zh', 'GROK_OAUTH_REQUEST_FAILED', '无法连接 xAI 授权服务'],
    ['en', 'GROK_OAUTH_DIRECT_UNAVAILABLE', 'direct connection'],
    ['en', 'GROK_OAUTH_PROXY_UNAVAILABLE', 'selected network'],
    ['en', 'GROK_OAUTH_REQUEST_FAILED', 'connect to the xAI authorization service']
  ] as const

  it.each(cases)('localizes %s %s during generation, exchange, and refresh', async (locale, reason, expected) => {
    mocks.locale = locale
    const failure = { status: 503, reason, message: 'synthetic network failure' }

    mocks.generate.mockRejectedValueOnce(failure)
    const generation = useGrokOAuth()
    expect(await generation.generateAuthUrl(undefined)).toBe(false)
    expect(generation.error.value).toContain(expected)
    expect(mocks.showError).not.toHaveBeenCalled()

    const exchange = useGrokOAuth()
    await exchange.generateAuthUrl(undefined)
    mocks.exchange.mockRejectedValueOnce(failure)
    expect(await exchange.exchangeAuthCode({ code: 'sample-code', sessionId: 'session-1', state: 'state-1' })).toBeNull()
    expect(exchange.error.value).toContain(expected)
    expect(exchange.error.value).toContain(locale === 'zh' ? '重新生成授权链接' : 'generate a new authorization link')
    expect(exchange.authUrl.value).toBe('')
    expect(exchange.sessionId.value).toBe('')
    expect(exchange.state.value).toBe('')
    expect(mocks.showError).not.toHaveBeenCalled()

    const refresh = useGrokOAuth()
    mocks.refresh.mockRejectedValueOnce(failure)
    expect(await refresh.validateRefreshToken('sample-refresh')).toBeNull()
    expect(refresh.error.value).toContain(expected)
  })

  it('keeps the attempt after a local required-field failure', async () => {
    const oauth = useGrokOAuth()
    await oauth.generateAuthUrl(undefined)
    expect(await oauth.exchangeAuthCode({ code: ' ', sessionId: 'session-1', state: 'state-1' })).toBeNull()
    expect(mocks.exchange).not.toHaveBeenCalled()
    expect(oauth.authUrl.value).toBe(firstAttempt.auth_url)
    expect(oauth.sessionId.value).toBe(firstAttempt.session_id)
    expect(oauth.state.value).toBe(firstAttempt.state)
  })

  it('preserves the attempt when exchange is cancelled', async () => {
    const oauth = useGrokOAuth()
    await oauth.generateAuthUrl(undefined)
    mocks.exchange.mockRejectedValueOnce({ code: 'ERR_CANCELED' })
    expect(await oauth.exchangeAuthCode({ code: 'sample-code', sessionId: 'session-1', state: 'state-1' })).toBeNull()
    expect(oauth.authUrl.value).toBe(firstAttempt.auth_url)
    expect(oauth.sessionId.value).toBe(firstAttempt.session_id)
    expect(oauth.error.value).toBe('')
    expect(mocks.showError).not.toHaveBeenCalled()
  })

  it('does not let an old exchange failure invalidate a newer link', async () => {
    const oauth = useGrokOAuth()
    await oauth.generateAuthUrl(undefined)
    let rejectOld!: (error: unknown) => void
    mocks.exchange.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectOld = reject }))
    const oldExchange = oauth.exchangeAuthCode({ code: 'sample-code', sessionId: 'session-1', state: 'state-1' })
    mocks.generate.mockResolvedValueOnce(secondAttempt)
    await oauth.generateAuthUrl(undefined)
    rejectOld({ reason: 'GROK_OAUTH_DIRECT_UNAVAILABLE' })
    expect(await oldExchange).toBeNull()
    expect(oauth.authUrl.value).toBe(secondAttempt.auth_url)
    expect(oauth.sessionId.value).toBe(secondAttempt.session_id)
    expect(oauth.state.value).toBe(secondAttempt.state)
    expect(oauth.error.value).toBe('')
    expect(mocks.showError).not.toHaveBeenCalled()
  })

  it.each([
    ['zh', 'GROK_OAUTH_DIRECT_UNAVAILABLE', '服务器直连', '仍可继续授权'],
    ['zh', 'GROK_OAUTH_PROXY_UNAVAILABLE', '所选网络出口', '仍可继续授权'],
    ['en', 'GROK_OAUTH_DIRECT_UNAVAILABLE', 'direct connection', 'continue'],
    ['en', 'GROK_OAUTH_PROXY_UNAVAILABLE', 'selected network', 'continue']
  ] as const)('shows a non-blocking %s %s warning and clears it on recovery', async (locale, warning, description, continueHint) => {
    mocks.locale = locale
    mocks.generate.mockResolvedValueOnce({ ...firstAttempt, network_warning: warning }).mockResolvedValueOnce(secondAttempt)
    mocks.exchange.mockResolvedValueOnce({ access_token: 'synthetic-access' })
    const oauth = useGrokOAuth()

    expect(await oauth.generateAuthUrl(undefined)).toBe(true)
    expect(oauth.authUrl.value).toBe(firstAttempt.auth_url)
    expect(oauth.sessionId.value).toBe(firstAttempt.session_id)
    expect(oauth.networkWarning.value).toContain(description)
    expect(oauth.networkWarning.value).toContain(continueHint)
    expect(mocks.showError).not.toHaveBeenCalled()
    expect(await oauth.exchangeAuthCode({ code: 'sample-code', sessionId: 'session-1', state: 'state-1' })).toEqual({ access_token: 'synthetic-access' })

    expect(await oauth.generateAuthUrl(undefined)).toBe(true)
    expect(oauth.authUrl.value).toBe(secondAttempt.auth_url)
    expect(oauth.sessionId.value).toBe(secondAttempt.session_id)
    expect(oauth.state.value).toBe(secondAttempt.state)
    expect(oauth.networkWarning.value).toBe('')
  })

  it('clears a previous warning while generating and when resetting', async () => {
    const warnedAttempt = { ...firstAttempt, network_warning: 'GROK_OAUTH_DIRECT_UNAVAILABLE' }
    mocks.generate.mockResolvedValueOnce(warnedAttempt).mockResolvedValueOnce(warnedAttempt)
    const oauth = useGrokOAuth()
    await oauth.generateAuthUrl(undefined)
    expect(oauth.networkWarning.value).not.toBe('')
    oauth.resetState()
    expect(oauth.networkWarning.value).toBe('')
    await oauth.generateAuthUrl(undefined)
    expect(oauth.networkWarning.value).not.toBe('')
    let resolveNext!: (value: typeof secondAttempt) => void
    mocks.generate.mockImplementationOnce(() => new Promise(resolve => { resolveNext = resolve }))
    const pending = oauth.generateAuthUrl(undefined)
    expect(oauth.authUrl.value).toBe('')
    expect(oauth.state.value).toBe('')
    expect(oauth.networkWarning.value).toBe('')
    resolveNext(secondAttempt)
    await pending
    expect(oauth.networkWarning.value).toBe('')
  })

  it('ignores a warning attached to an expired link response', async () => {
    let resolveOld!: (value: typeof firstAttempt & { network_warning: string }) => void
    mocks.generate.mockImplementationOnce(() => new Promise(resolve => { resolveOld = resolve }))
      .mockResolvedValueOnce(secondAttempt)
    const oauth = useGrokOAuth()
    const oldRequest = oauth.generateAuthUrl(undefined)
    expect(await oauth.generateAuthUrl(undefined)).toBe(true)
    resolveOld({ ...firstAttempt, network_warning: 'GROK_OAUTH_PROXY_UNAVAILABLE' })
    expect(await oldRequest).toBe(false)
    expect(oauth.authUrl.value).toBe(secondAttempt.auth_url)
    expect(oauth.sessionId.value).toBe(secondAttempt.session_id)
    expect(oauth.state.value).toBe(secondAttempt.state)
    expect(oauth.networkWarning.value).toBe('')
    expect(mocks.showError).not.toHaveBeenCalled()
  })
})
