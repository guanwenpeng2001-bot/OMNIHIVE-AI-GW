import { describe, expect, it } from 'vitest'
import { toCatalogModelVM } from '../viewModel'
import type { CatalogModelSummary } from '../contract'

function baseSummary(overrides: Partial<CatalogModelSummary> = {}): CatalogModelSummary {
  return {
    id: 'm_test_1',
    provider: 'anthropic',
    model: 'claude-sonnet-4-5',
    display_name: 'Claude Sonnet 4.5',
    catalog_version: 'cv_1',
    protocols: ['anthropic_messages'],
    actions: ['text.chat'],
    modalities: ['text'],
    regions: ['us'],
    context_tokens: '200000',
    maturity: 'stable',
    catalog_state: 'listed',
    access_state: 'unknown',
    route_state: 'unknown',
    price_state: 'unpriced',
    input_rate: null,
    output_rate: null,
    evidence_state: 'fresh',
    observed_at: '2026-11-22T00:00:00Z',
    ...overrides
  }
}

describe('toCatalogModelVM 3-axis projection', () => {
  it.each([
    ['amazon.nova-canvas-v1:0', 'bedrock', 'amazon'],
    ['amazon.titan-embed-text-v2:0', 'bedrock', 'amazon'],
    ['sora-2', 'openrouter', 'openai'],
    ['text-embedding-v4', 'openrouter', 'alibaba'],
    ['magpie-tts-v1', 'openrouter', 'nvidia']
  ])('recognizes the vendor for %s when the response omits it', (model, provider, vendor) => {
    const summary = baseSummary({ model, provider })
    expect(toCatalogModelVM(summary, null, { isZh: false }).vendor).toBe(vendor)
  })

  it('never guesses availability from price_state, route_state, or rates when availability fields are missing', () => {
    const vm = toCatalogModelVM(
      baseSummary({
        route_state: 'eligible',
        price_state: 'priced',
        input_rate: { currency: 'USD', amount: '3', per: '1000000', unit: 'input_token' }
      }),
      null,
      { isZh: true }
    )

    expect(vm.availability.state).toBe('unknown')
    expect(vm.availability.badge).toBeNull()
    expect(vm.availability.isCallable).toBe(false)
  })

  it('suppresses internal origin badges and reference prices in public perspective while preserving them for admin', () => {
    const summary = baseSummary({
      source: {
        kinds: ['builtin_reviewed', 'pi_ai_reference', 'account_declaration'],
        candidate: true,
        discovered: true
      },
      availability: {
        state: 'live',
        publication: 'published',
        access: 'allowed'
      },
      billing: {
        state: 'unpriced',
        reason: 'no_sale_tariff',
        reference_price: {
          source: 'pi-ai',
          state: 'priced',
          additional_rates: null,
          time_bands: null,
          output_rate: null,
          input_rate: { currency: 'USD', amount: '3', per: '1000000', unit: 'input_token' }
        }
      }
    })

    const publicVm = toCatalogModelVM(summary, null, { isZh: true, perspective: 'public' })
    expect(publicVm.origin.kinds).toEqual([])
    expect(publicVm.origin.badges).toEqual([])
    expect(publicVm.origin.primaryBadge).toBeNull()
    expect(publicVm.billing.reference).toBeNull()
    expect(publicVm.billing.pricingMode).toBe('unpriced')
    expect(publicVm.billing.isEstimatable).toBe(false)
    expect(publicVm.catalogVersion).toBeNull()
    expect(publicVm.observedAt).toBeNull()

    const adminVm = toCatalogModelVM(summary, null, { isZh: true, perspective: 'admin' })
    const joinedOriginLabels = adminVm.origin.badges.map((b) => b.label).join(' | ')
    expect(joinedOriginLabels).toContain('内置审阅')
    expect(joinedOriginLabels).toContain('社区目录（pi）')
    expect(joinedOriginLabels).toContain('上游实时发现')
    expect(joinedOriginLabels).not.toContain('pi-ai')
    expect(adminVm.billing.reference?.sourceLabel).toBe('社区目录（pi）')
    expect(adminVm.billing.reference?.disclaimer).toBe('非网关结算价')
    expect(adminVm.billing.pricingMode).toBe('reference_only')
    expect(adminVm.billing.isEstimatable).toBe(false)
  })

  it('does not claim access or denial before the customer scope is known', () => {
    const summary = baseSummary({
      availability: {
        state: 'requires_scope',
        publication: 'published',
        access: 'requires_scope'
      }
    })

    const publicZh = toCatalogModelVM(summary, null, { isZh: true, perspective: 'public' })
    expect(publicZh.origin.kinds).toEqual([])
    expect(publicZh.availability.state).toBe('requires_scope')
    expect(publicZh.availability.isCallable).toBe(false)
    expect(publicZh.availability.badge).toBeNull()
    expect(publicZh.availability.summarySentence).toContain('登录后查看')

    const publicEn = toCatalogModelVM(summary, null, { isZh: false, perspective: 'public' })
    expect(publicEn.availability.badge).toBeNull()
    expect(publicEn.availability.summarySentence).toContain('Sign in')
    expect(publicEn.availability.isCallable).toBe(false)

    const scopedZh = toCatalogModelVM(summary, null, { isZh: true, perspective: 'scoped' })
    expect(scopedZh.availability.state).toBe('requires_scope')
    expect(scopedZh.availability.badge?.label).toBe('需开通权限')
    expect(scopedZh.availability.isCallable).toBe(false)

    const scopedEn = toCatalogModelVM(summary, null, { isZh: false, perspective: 'scoped' })
    expect(scopedEn.availability.badge?.label).toBe('Access required')

    const adminVm = toCatalogModelVM(summary, null, { isZh: true, perspective: 'admin' })
    expect(adminVm.origin.kinds).toContain('channel_published')
  })

  it('keeps the connected badge for a published legacy live model while explaining key permissions', () => {
    const summary = baseSummary({
      availability_state: 'live',
      availability: {
        state: 'requires_scope',
        publication: 'published',
        access: 'requires_scope',
        reason: 'scope_required'
      }
    })

    const zh = toCatalogModelVM(summary, null, { isZh: true, perspective: 'public' })
    expect(zh.availability.badge?.state).toBe('live')
    expect(zh.availability.isCallable).toBe(true)
    expect(zh.availability.summarySentence).toContain('项目')
    expect(zh.availability.summarySentence).toContain('密钥')
    expect(zh.availability.summarySentence).toContain('权限')
    expect(zh.availability.summarySentence).not.toContain('直接调用')
    expect(zh.availability.summarySentence).not.toContain('登录')

    const en = toCatalogModelVM(summary, null, { isZh: false, perspective: 'public' })
    expect(en.availability.badge?.state).toBe('live')
    expect(en.availability.summarySentence).toMatch(/project.*key.*permission/i)
    expect(en.availability.summarySentence).not.toContain('Sign in')
  })

  it('keeps the original public message when a live response does not require scope', () => {
    const summary = baseSummary({ availability: { state: 'live', publication: 'published', access: 'allowed' } })
    const vm = toCatalogModelVM(summary, null, { isZh: true, perspective: 'public' })
    expect(vm.availability.summarySentence).toBe('可使用 API 密钥直接调用。')
  })

  it('distinguishes catalog_only, unavailable, varies, partial, unknown billing reasons, and error states cleanly', () => {
    const platformOnly = toCatalogModelVM(
      baseSummary({
        source: { kinds: ['platform_preset'], candidate: true, discovered: false },
        availability: {
          state: 'requires_scope',
          publication: 'unpublished',
          access: 'requires_scope',
          reason: 'candidate_only'
        }
      }),
      null,
      { isZh: true }
    )
    expect(platformOnly.availability.state).toBe('catalog_only')
    expect(platformOnly.availability.badge?.label).toBe('未开放')
    expect(platformOnly.availability.summarySentence).toBe('该模型尚未开放调用。')
    expect(platformOnly.availability.reason).toBeNull()

    const discoveredOnly = toCatalogModelVM(
      baseSummary({
        availability: {
          state: 'unavailable',
          publication: 'unpublished',
          access: 'denied',
          reason: 'discovered_without_eligible_binding'
        }
      }),
      null,
      { isZh: true }
    )
    expect(discoveredOnly.availability.state).toBe('catalog_only')
    expect(discoveredOnly.availability.summarySentence).toBe('该模型尚未开放调用。')

    const listedUnroutedPublic = toCatalogModelVM(
      baseSummary({
        availability: {
          state: 'unavailable',
          publication: 'published',
          access: 'denied',
          reason: 'published_without_eligible_binding'
        }
      }),
      null,
      { isZh: true, perspective: 'public' }
    )
    expect(listedUnroutedPublic.availability.state).toBe('unavailable')
    expect(listedUnroutedPublic.availability.badge?.label).toBe('暂不可用')

    const listedUnroutedAdmin = toCatalogModelVM(
      baseSummary({
        availability: {
          state: 'unavailable',
          publication: 'published',
          access: 'denied',
          reason: 'published_without_eligible_binding'
        }
      }),
      null,
      { isZh: true, perspective: 'admin' }
    )
    expect(listedUnroutedAdmin.availability.state).toBe('listed_unrouted')

    const variesVm = toCatalogModelVM(
      baseSummary({
        billing: {
          state: 'conflict',
          reason: 'offers_disagree'
        }
      }),
      null,
      { isZh: true }
    )
    expect(variesVm.billing.isGroupVarying).toBe(true)
    expect(variesVm.billing.modeBadge?.label).toBe('按方案计价')
    expect(variesVm.billing.inputDisplay).toBe('按方案计价')
    expect(variesVm.billing.isEstimatable).toBe(false)

    const unknownReasonVm = toCatalogModelVM(
      baseSummary({
        billing: {
          state: 'unpriced',
          reason: 'no_eligible_binding'
        }
      }),
      null,
      { isZh: false }
    )
    expect(unknownReasonVm.billing.reasonLabel).toBeNull()

    const errorVm = toCatalogModelVM(
      baseSummary({
        billing: { state: 'error', reason: 'price_read_failed' }
      }),
      null,
      { isZh: true }
    )
    expect(errorVm.billing.isError).toBe(true)
    expect(errorVm.billing.isFree).toBe(false)
    expect(errorVm.billing.modeBadge?.label).toBe('价格加载失败')

    const be4Partial = toCatalogModelVM(
      baseSummary({
        billing: { state: 'partial', reason: 'partial_price' }
      }),
      {
        model: baseSummary(),
        aliases: [],
        model_facts: [],
        common_facts: {
          context_kind: 'input',
          embedding_dimensions: null,
          vision: null,
          reasoning: null,
          prompt_caching: null,
          pdf: null,
          context_tokens: '128000',
          max_output_tokens: '16384',
          modalities: ['text'],
          tools: true
        },
        capabilities: [],
        endpoints: [],
        price_version: null,
        price_source: '',
        additional_rates: [],
        time_bands: [],
        metrics: {
          window_start: '',
          window_end: '',
          source: 'unavailable',
          requests: null,
          ttft_samples: null,
          speed_samples: null,
          success_rate: null,
          ttft_p50_ms: null,
          output_tokens_per_second: null,
          state: 'insufficient_samples'
        },
        benchmarks: [],
        documentation_url: null,
        redactions: []
      },
      { isZh: true }
    )
    expect(be4Partial.billing.modeBadge).toBeNull()
    expect(be4Partial.billing.reasonLabel).toBe('部分方案价格待公布')
    expect(be4Partial.contextDisplay).toBe('128K')
  })

  it('maps first-party vendor slugs and zh/en labels while preserving provider identity and supporting older fixtures', () => {
    const relayExplicit = toCatalogModelVM(
      baseSummary({
        provider: 'workbuddy',
        vendor: 'anthropic',
        model: 'claude-sonnet-4-5'
      }),
      null,
      { isZh: true }
    )
    expect(relayExplicit.provider).toBe('workbuddy')
    expect(relayExplicit.vendor).toBe('anthropic')
    expect(relayExplicit.vendorLabel).toBe('Anthropic')

    const zhipuZh = toCatalogModelVM(
      baseSummary({
        provider: 'openrouter',
        vendor: 'zhipu',
        model: 'z-ai/glm-5'
      }),
      null,
      { isZh: true }
    )
    const zhipuEn = toCatalogModelVM(
      baseSummary({
        provider: 'openrouter',
        vendor: 'zhipu',
        model: 'z-ai/glm-5'
      }),
      null,
      { isZh: false }
    )
    expect(zhipuZh.vendor).toBe('zhipu')
    expect(zhipuZh.vendorLabel).toBe('智谱 GLM')
    expect(zhipuEn.vendorLabel).toBe('Zhipu GLM')

    const legacyInclusion = toCatalogModelVM(
      baseSummary({
        provider: 'bailing',
        vendor: 'inclusionai',
        model: 'ling-1t'
      }),
      null,
      { isZh: true }
    )
    expect(legacyInclusion.vendor).toBe('ant')
    expect(legacyInclusion.vendorLabel).toBe('蚂蚁百灵')

    // Older fixture without vendor field: infer first-party vendor from model ID, never expose relay
    const olderRelayFixture = toCatalogModelVM(
      baseSummary({
        provider: 'cursor',
        model: 'auto/gemini-3.8-flash'
      }),
      null,
      { isZh: false }
    )
    expect(olderRelayFixture.provider).toBe('cursor')
    expect(olderRelayFixture.vendor).toBe('google')
    expect(olderRelayFixture.vendorLabel).toBe('Google')

    // Older fixture on relay with unknown model falls back to omnihive rather than leaking relay name
    const unknownRelayModel = toCatalogModelVM(
      baseSummary({
        provider: 'commandcode',
        model: 'internal-custom-model'
      }),
      null,
      { isZh: false }
    )
    expect(unknownRelayModel.vendor).toBe('omnihive')
    expect(unknownRelayModel.vendorLabel).toBe('OmniHive')
  })

  it('projects description, context kind, and output limits from the plaza summary and detail facts', () => {
    const summaryVm = toCatalogModelVM(
      baseSummary({
        provider: 'openai',
        description: 'Catalog description',
        connected: false,
        availability_state: 'catalog_only',
        context_tokens: '128000',
        context_kind: 'total',
        max_output_tokens: '16384',
        modalities: ['text', 'image', 'audio', 'video']
      }),
      null,
      { isZh: false }
    )
    expect(summaryVm.description).toBe('Catalog description')
    expect(summaryVm.provider).toBe('openai')
    expect(summaryVm.contextKind).toBe('total')
    expect(summaryVm.contextDisplay).toBe('128K')
    expect(summaryVm.maxOutputTokens).toBe('16384')
    expect(summaryVm.maxOutputDisplay).toBe('16K')
    expect(summaryVm.modalities).toEqual(['text', 'image', 'audio', 'video'])
    expect(summaryVm.raw.connected).toBe(false)

    const detailVm = toCatalogModelVM(baseSummary({ description: 'Summary description' }), {
      model: baseSummary(),
      aliases: [],
      model_facts: [],
      common_facts: {
        description: 'Detail description',
        context_kind: 'input',
        embedding_dimensions: null,
        vision: null,
        reasoning: null,
        prompt_caching: null,
        pdf: null,
        context_tokens: '256000',
        max_output_tokens: '32000',
        modalities: ['text'],
        tools: null
      },
      capabilities: [],
      endpoints: [],
      price_version: null,
      price_source: '',
      additional_rates: [],
      time_bands: [],
      metrics: {
        window_start: '',
        window_end: '',
        source: 'unavailable',
        requests: null,
        ttft_samples: null,
        speed_samples: null,
        success_rate: null,
        ttft_p50_ms: null,
        output_tokens_per_second: null,
        state: 'insufficient_samples'
      },
      benchmarks: [],
      documentation_url: null,
      redactions: []
    })
    expect(detailVm.description).toBe('Detail description')
    expect(detailVm.contextKind).toBe('input')
    expect(detailVm.maxOutputTokens).toBe('32000')
    expect(detailVm.maxOutputDisplay).toBe('32K')

    const absentVm = toCatalogModelVM(baseSummary({ context_tokens: null }), null, { isZh: false })
    expect(absentVm.description).toBe('')
    expect(absentVm.contextKind).toBe('')
    expect(absentVm.maxOutputTokens).toBeNull()
    expect(absentVm.maxOutputDisplay).toBe('—')
  })
})
