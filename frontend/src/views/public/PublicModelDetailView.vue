<script setup lang="ts">
import { sanitizeUrl } from '@/utils/url'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { applyRouteSeo } from '@/features/public/seo'
import { setDynamicRouteTitle } from '@/router/title'
import { useRoute, RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import PublicShell from '@/components/layout/PublicShell.vue'
import Badge from '@/components/ui/Badge.vue'
import CopyButton from '@/components/ui/CopyButton.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import ErrorState from '@/components/ui/ErrorState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import ModelPriceCell from '@/components/catalog/ModelPriceCell.vue'
import ModelStatusBadge from '@/components/catalog/ModelStatusBadge.vue'
import VendorIcon from '@/components/common/VendorIcon.vue'
import type { UiTone } from '@/components/ui/types'
import { useAppStore } from '@/stores'
import { curlResourceExample, modelLookupExample, requestExample } from '@/components/intro/quickstart'
import { getCatalogCopy } from '@/features/catalog/copy'
import { toCatalogModelVM } from '@/features/catalog/viewModel'
import {
  extractDisplayModalities,
  formatContextTokens,
  formatMetricsWindow,
  formatProtocolLabel,
  formatRateBandKind,
  formatRateBandPrice,
  maturityLabel,
  maturityTone,
  modalityLabel,
  modalityTone
} from '@/features/public/format'
import { getPublicModel, type PublicModelDetail } from '@/features/public/api'

interface FactRow {
  key: string
  label: string
  value?: string
  badge?: string
  badgeTone?: UiTone
  tooltip?: string
}

type ExampleKind = 'chat' | 'embedding' | 'image' | 'audio_stt' | 'audio_tts' | 'video' | 'responses' | 'messages' | 'gemini'

interface SupportedApiEndpoint {
  key: string
  name: string
  path: string
  protocolLabel?: string
  example?: ExampleKind
  evidence: 'declared' | 'format'
  streaming: boolean
  tools: boolean
}

const { locale } = useI18n()
const isZh = computed(() => String(locale?.value ?? '').startsWith('zh'))
const copy = computed(() => getCatalogCopy(isZh.value))
const route = useRoute()
let appStore: ReturnType<typeof useAppStore> | null = null
try {
  appStore = useAppStore()
} catch {
  appStore = null
}
const detail = ref<PublicModelDetail | null>(null)
const model = computed(() => detail.value?.model)
const modelVm = computed(() =>
  model.value
    ? toCatalogModelVM(model.value, detail.value, {
        isZh: isZh.value,
        perspective: 'public'
      })
    : null
)
let request = 0
let activeAbortController: AbortController | null = null
const loading = ref(true)
const error = ref<unknown>(null)
const snippetTab = ref<'curl' | 'ts' | 'python'>('curl')
const quickstartExpanded = ref(true)
const selectedExampleKey = ref('')

const siteName = computed(() => {
  const configured = appStore?.brandConfig?.siteName || appStore?.siteName
  return configured && configured.trim() ? configured.trim() : 'OmniHive'
})

const safeDocumentationUrl = computed(() => {
  const raw = detail.value?.documentation_url
  return raw ? sanitizeUrl(raw) : ''
})

const modelId = computed(() => {
  const rawParam = route.params.id
  const raw = Array.isArray(rawParam) ? rawParam.join('/') : String(rawParam ?? '')
  try {
    return decodeURIComponent(raw)
  } catch {
    return raw
  }
})

const compareRouteTarget = computed(() => ({
  path: '/model-plaza/compare',
  query: { ids: model.value?.id || modelId.value }
}))

const primaryFact = computed(() => {
  const list = detail.value?.model_facts ?? []
  return list.find((entry) => entry.state === 'fresh') ?? list[0] ?? null
})

const commonFact = computed(() => {
  const raw = detail.value?.common_facts
  if (!raw) return null
  return Array.isArray(raw) ? (raw[0] ?? null) : raw
})

const gatewayOrigin = computed(() => {
  if (typeof window !== 'undefined' && window.location?.origin) {
    return window.location.origin
  }
  return 'https://api.omnihive.dev'
})

const invocationModelName = computed(() => model.value?.model || model.value?.id || modelId.value)

const detailModalities = computed(() => {
  const consensusMods = commonFact.value?.modalities?.length ? commonFact.value.modalities : null
  const factMods = primaryFact.value?.modalities?.length ? primaryFact.value.modalities : null
  return extractDisplayModalities({
    modalities: consensusMods ?? factMods ?? model.value?.modalities ?? [],
    capability_tags: model.value?.capability_tags,
    actions: model.value?.actions ?? []
  })
})

const visibleDetailModalities = computed(() =>
  detailModalities.value
    .map((mod) => ({ key: mod, label: modalityLabel(mod, isZh.value) }))
    .filter((entry) => Boolean(entry.label))
)

const visibleMaturity = computed(() => {
  const resolved =
    (model.value?.maturity && String(model.value.maturity) !== 'unknown' ? model.value.maturity : null) ||
    (primaryFact.value?.maturity && String(primaryFact.value.maturity) !== 'unknown'
      ? primaryFact.value.maturity
      : null) ||
    detail.value?.compatibility?.find((c) => c.maturity && String(c.maturity) !== 'unknown')?.maturity ||
    null
  if (!resolved) return null
  const normalized = String(resolved).trim().toLowerCase()
  if (
    normalized === 'experimental' ||
    normalized === 'candidate' ||
    normalized === 'deprecated' ||
    normalized === 'closed'
  ) {
    return normalized
  }
  return null
})

const visibleAliases = computed(() =>
  (detail.value?.aliases ?? [])
    .map((entry) => String(entry ?? '').trim())
    .filter(Boolean)
)

const hasAdditionalRates = computed(() =>
  Boolean(detail.value?.additional_rates?.length || detail.value?.time_bands?.length)
)

const displayBillingReason = computed(() => {
  const billing = modelVm.value?.billing
  if (!billing?.reasonLabel) return null
  const rawReason = String(billing.reason ?? '').trim().toLowerCase()
  if (
    rawReason === 'offers_disagree' ||
    rawReason === 'conflicting_prices' ||
    billing.isError
  ) {
    return null
  }
  if (
    billing.state === 'unpriced' &&
    (rawReason === 'no_sale_tariff' ||
      rawReason === 'missing_price' ||
      rawReason === 'billing_provider_undetermined')
  ) {
    return null
  }
  return billing.reasonLabel
})

const exampleEndpoints = computed(() => apiEndpoints.value.filter((endpoint) => endpoint.example))
const exampleEndpoint = computed(() =>
  exampleEndpoints.value.find((endpoint) => endpoint.key === selectedExampleKey.value) ??
  exampleEndpoints.value.find((endpoint) => endpoint.example === 'chat') ??
  exampleEndpoints.value[0]
)
const activeExampleKey = computed({
  get: () => exampleEndpoint.value?.key ?? '',
  set: (key: string) => { selectedExampleKey.value = key }
})

const snippetTabs = [
  { id: 'curl', label: 'cURL' },
  { id: 'ts', label: 'TypeScript' },
  { id: 'python', label: 'Python' }
]

const modelLookup = computed(() => {
  const current = model.value
  if (!current || current.availability?.state !== 'requires_scope' ||
      current.actions?.some((action) => action.trim()) ||
      current.protocols?.some((protocol) => protocol.trim()) ||
      detailModalities.value.length || exampleEndpoints.value.length ||
      detail.value?.capabilities?.length ||
      detail.value?.endpoints?.some((endpoint) => endpoint.capabilities?.length)) return null
  return modelLookupExample(gatewayOrigin.value, current.model)
})

const integrationSnippet = computed(() => {
  const m = invocationModelName.value
  const endpoint = exampleEndpoint.value
  if (!endpoint?.example) return modelLookup.value?.[snippetTab.value] ?? ''
  const kind = endpoint.example
  if (kind === 'responses' || kind === 'messages' || kind === 'gemini') {
    const example = requestExample(gatewayOrigin.value, m, kind)
    const index = snippetTab.value === 'python' ? 1 : snippetTab.value === 'ts' ? 2 : 0
    return example.examples[index].code
  }
  if (kind === 'embedding') {
    if (snippetTab.value === 'ts') {
      return `import OpenAI from 'openai'

const client = new OpenAI({
  baseURL: '${gatewayOrigin.value}/v1',
  apiKey: process.env.OMNIHIVE_API_KEY
})

const embedding = await client.embeddings.create({
  model: '${m}',
  input: 'Semantic search query text'
})
console.log(embedding.data[0]?.embedding.length)`
    }
    if (snippetTab.value === 'python') {
      return `from openai import OpenAI
import os

client = OpenAI(
    base_url="${gatewayOrigin.value}/v1",
    api_key=os.environ["OMNIHIVE_API_KEY"],
)

resp = client.embeddings.create(
    model="${m}",
    input="Semantic search query text",
)
print(len(resp.data[0].embedding))`
    }
    return `curl ${gatewayOrigin.value}/v1/embeddings \\
  -H "Authorization: Bearer $OMNIHIVE_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "${m}",
    "input": "Semantic search query text"
  }'`
  }
  if (kind === 'image') {
    if (snippetTab.value === 'ts') {
      return `import OpenAI from 'openai'

const client = new OpenAI({
  baseURL: '${gatewayOrigin.value}/v1',
  apiKey: process.env.OMNIHIVE_API_KEY
})

const result = await client.images.generate({
  model: '${m}',
  prompt: 'Minimal architectural illustration of an AI gateway'
})
console.log(result.data?.[0]?.url)`
    }
    if (snippetTab.value === 'python') {
      return `from openai import OpenAI
import os

client = OpenAI(
    base_url="${gatewayOrigin.value}/v1",
    api_key=os.environ["OMNIHIVE_API_KEY"],
)

resp = client.images.generate(
    model="${m}",
    prompt="Minimal architectural illustration of an AI gateway",
)
print(resp.data[0].url)`
    }
    return `curl ${gatewayOrigin.value}/v1/images/generations \\
  -H "Authorization: Bearer $OMNIHIVE_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "${m}",
    "prompt": "Minimal architectural illustration of an AI gateway"
  }'`
  }
  if (kind === 'audio_stt') {
    if (snippetTab.value === 'ts') {
      return `import fs from 'node:fs'
import OpenAI from 'openai'

const client = new OpenAI({
  baseURL: '${gatewayOrigin.value}/v1',
  apiKey: process.env.OMNIHIVE_API_KEY
})

const transcript = await client.audio.transcriptions.create({
  model: '${m}',
  file: fs.createReadStream('sample.mp3')
})
console.log(transcript.text)`
    }
    if (snippetTab.value === 'python') {
      return `from openai import OpenAI
import os

client = OpenAI(
    base_url="${gatewayOrigin.value}/v1",
    api_key=os.environ["OMNIHIVE_API_KEY"],
)

with open("sample.mp3", "rb") as audio_file:
    transcript = client.audio.transcriptions.create(model="${m}", file=audio_file)
print(transcript.text)`
    }
    return curlResourceExample(gatewayOrigin.value, endpoint.path, 'Audio transcription', [
      `model=${m}`,
      'file=@sample.mp3'
    ]).code
  }
  if (kind === 'audio_tts') {
    if (snippetTab.value === 'ts') {
      return `import OpenAI from 'openai'

const client = new OpenAI({
  baseURL: '${gatewayOrigin.value}/v1',
  apiKey: process.env.OMNIHIVE_API_KEY
})

const speech = await client.audio.speech.create({
  model: '${m}',
  voice: 'alloy',
  input: 'Welcome to OmniHive unified inference gateway.'
})
console.log((await speech.arrayBuffer()).byteLength)`
    }
    if (snippetTab.value === 'python') {
      return `from openai import OpenAI
import os

client = OpenAI(
    base_url="${gatewayOrigin.value}/v1",
    api_key=os.environ["OMNIHIVE_API_KEY"],
)

resp = client.audio.speech.create(
    model="${m}",
    voice="alloy",
    input="Welcome to OmniHive unified inference gateway.",
)
resp.stream_to_file("speech.mp3")`
    }
    return `curl ${gatewayOrigin.value}/v1/audio/speech \\
  -H "Authorization: Bearer $OMNIHIVE_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "${m}",
    "voice": "alloy",
    "input": "Welcome to OmniHive unified inference gateway."
  }' --output speech.mp3`
  }
  if (kind === 'video') {
    if (snippetTab.value === 'ts') {
      return `const response = await fetch('${gatewayOrigin.value}/v1/videos/generations', {
  method: 'POST',
  headers: {
    Authorization: \`Bearer \${process.env.OMNIHIVE_API_KEY}\`,
    'Content-Type': 'application/json'
  },
  body: JSON.stringify({
    model: '${m}',
    prompt: 'A serene sunrise over coastal cliffs, cinematic lighting'
  })
})
console.log(await response.json())`
    }
    if (snippetTab.value === 'python') {
      return `import os, requests

resp = requests.post(
    "${gatewayOrigin.value}/v1/videos/generations",
    headers={"Authorization": f"Bearer {os.environ['OMNIHIVE_API_KEY']}"},
    json={
        "model": "${m}",
        "prompt": "A serene sunrise over coastal cliffs, cinematic lighting",
    },
    timeout=60,
)
print(resp.json())`
    }
    return `curl ${gatewayOrigin.value}/v1/videos/generations \\
  -H "Authorization: Bearer $OMNIHIVE_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "${m}",
    "prompt": "A serene sunrise over coastal cliffs, cinematic lighting"
  }'`
  }
  if (snippetTab.value === 'ts') {
    return `import OpenAI from 'openai'

const client = new OpenAI({
  baseURL: '${gatewayOrigin.value}/v1',
  apiKey: process.env.OMNIHIVE_API_KEY
})

const completion = await client.chat.completions.create({
  model: '${m}',
  messages: [{ role: 'user', content: 'Explain quantum routing in two sentences.' }]
})
console.log(completion.choices[0]?.message?.content)`
  }
  if (snippetTab.value === 'python') {
    return `from openai import OpenAI
import os

client = OpenAI(
    base_url="${gatewayOrigin.value}/v1",
    api_key=os.environ["OMNIHIVE_API_KEY"],
)

resp = client.chat.completions.create(
    model="${m}",
    messages=[{"role": "user", "content": "Explain quantum routing in two sentences."}],
)
print(resp.choices[0].message.content)`
  }
  return `curl ${gatewayOrigin.value}/v1/chat/completions \\
  -H "Authorization: Bearer $OMNIHIVE_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "${m}",
    "messages": [{"role": "user", "content": "Explain quantum routing in two sentences."}]
  }'`
})

function boolFactRow(
  key: string,
  label: string,
  val?: boolean | null,
  tooltip?: string
): FactRow | null {
  if (val === true) {
    return {
      key,
      label,
      badge: isZh.value ? '支持' : 'Supported',
      badgeTone: 'success',
      tooltip
    }
  }
  if (val === false) {
    return {
      key,
      label,
      badge: isZh.value ? '不支持' : 'Unsupported',
      badgeTone: 'neutral',
      tooltip
    }
  }
  return null
}

function formatRegionLabel(raw: string): string {
  switch (raw.trim().toLowerCase()) {
    case 'us':
      return copy.value.filters.regionUs
    case 'eu':
      return copy.value.filters.regionEu
    case 'apac':
      return copy.value.filters.regionApac
    case 'global':
      return copy.value.filters.regionGlobal
    default:
      return ''
  }
}

const NO_TRAIN_EXACT = new Set([
  'no',
  'none',
  'never',
  'false',
  'disabled',
  'off',
  'no_training',
  'not_trained',
  'never_trained',
  'zero_training',
  'prohibited'
])

function isNoTrainingDeclaration(raw: string): boolean {
  const normalized = raw.trim().toLowerCase().replace(/[\s-]+/g, '_')
  if (!normalized) return false
  return NO_TRAIN_EXACT.has(normalized)
}

const privacyFactRow = computed<FactRow | null>(() => {
  const endpoints = detail.value?.endpoints ?? []
  if (endpoints.length === 0) return null
  if (
    !endpoints.every(
      (ep) =>
        ep.privacy_evidence?.state === 'fresh' &&
        Boolean(ep.training) &&
        isNoTrainingDeclaration(ep.training)
    )
  ) {
    return null
  }
  return {
    key: 'privacy',
    label: isZh.value ? '数据隐私' : 'Data privacy',
    badge: isZh.value ? '不用于模型训练' : 'Not used for training',
    badgeTone: 'success'
  }
})

const facts = computed<FactRow[]>(() => {
  const fact = primaryFact.value
  const consensus = commonFact.value
  const ctxTokens = consensus?.context_tokens ?? fact?.context_tokens ?? model.value?.context_tokens
  const maxOutputTokens =
    consensus?.max_output_tokens ?? fact?.max_output_tokens ?? model.value?.max_output_tokens
  const rawModalities: string[] = consensus?.modalities?.length
    ? consensus.modalities
    : fact?.modalities?.length
      ? fact.modalities
      : (model.value?.modalities ?? [])
  const formattedModalities = Array.from(
    new Set(
      rawModalities
        .map((m: string) => modalityLabel(m, isZh.value))
        .filter(Boolean)
    )
  )
  const formattedRegions = Array.from(
    new Set(
      (modelVm.value?.regions ?? [])
        .map((region) => formatRegionLabel(region))
        .filter(Boolean)
    )
  )

  const parsedCtx = ctxTokens ? Number(ctxTokens) : NaN
  const ctxDisplay =
    Number.isFinite(parsedCtx) && parsedCtx > 0
      ? isZh.value
        ? `${parsedCtx.toLocaleString()} Token (${formatContextTokens(parsedCtx)})`
        : `${parsedCtx.toLocaleString()} tokens (${formatContextTokens(parsedCtx)})`
      : '—'

  const contextIsInputLimit = modelVm.value?.contextKind === 'input'
  const rows: FactRow[] = [
    {
      key: 'context',
      label: contextIsInputLimit
        ? (isZh.value ? '最大输入' : 'Max input')
        : (isZh.value ? '上下文长度' : 'Context window'),
      value: ctxDisplay,
      tooltip: contextIsInputLimit
        ? (isZh.value
            ? '单次请求允许的最大输入 Token 数。'
            : 'Maximum input tokens allowed in a single request.')
        : (isZh.value
            ? '单次请求支持的最大输入与输出总长度（按 Token 计算）。'
            : 'Maximum total tokens (input + output) supported in a single request.')
    }
  ]

  const parsedMaxOut = maxOutputTokens ? Number(maxOutputTokens) : NaN
  if (Number.isFinite(parsedMaxOut) && parsedMaxOut > 0) {
    rows.push({
      key: 'max_output',
      label: isZh.value ? '最大输出' : 'Max output',
      value: isZh.value
        ? `${parsedMaxOut.toLocaleString()} Token`
        : `${parsedMaxOut.toLocaleString()} tokens`
    })
  }

  if (formattedModalities.length > 0) {
    rows.push({
      key: 'modalities',
      label: isZh.value ? '支持模态' : 'Modalities',
      value: formattedModalities.join(isZh.value ? '、' : ', ')
    })
  }

  const provider = modelVm.value?.provider ?? ''
  if (provider) {
    rows.push({
      key: 'provider',
      label: isZh.value ? '供应商' : 'Provider',
      value: provider
    })
  }

  const toolsRow = boolFactRow(
    'tools',
    isZh.value ? '工具调用' : 'Tool calling',
    consensus?.tools ?? fact?.tools
  )
  if (toolsRow) rows.push(toolsRow)

  const reasoningRow = boolFactRow(
    'reasoning',
    isZh.value ? '深度推理' : 'Reasoning',
    consensus?.reasoning ?? fact?.reasoning
  )
  if (reasoningRow) rows.push(reasoningRow)

  const visionRow = boolFactRow(
    'vision',
    isZh.value ? '视觉理解' : 'Vision',
    consensus?.vision ?? fact?.vision
  )
  if (visionRow) rows.push(visionRow)

  const cachingRow = boolFactRow(
    'caching',
    isZh.value ? '提示词缓存' : 'Prompt caching',
    consensus?.prompt_caching ?? fact?.prompt_caching,
    isZh.value
      ? '自动复用重复的提示词前缀，降低响应延迟和输入费用。'
      : 'Reuses repeated prompt prefixes across requests to lower latency and input costs.'
  )
  if (cachingRow) rows.push(cachingRow)

  if (formattedRegions.length > 0) {
    rows.push({
      key: 'regions',
      label: isZh.value ? '部署区域' : 'Regions',
      value: formattedRegions.join(isZh.value ? '、' : ', ')
    })
  }

  if (privacyFactRow.value) {
    rows.push(privacyFactRow.value)
  }

  return rows
})

function resolveApiEndpoint(
  protocol?: string | null,
  action?: string | null
): Omit<SupportedApiEndpoint, 'evidence' | 'streaming' | 'tools'> | null {
  const p = String(protocol ?? '').trim().toLowerCase()
  const a = String(action ?? '').trim().toLowerCase()
  const textChat = a === 'chat' || a === 'text.chat'

  if (p === 'openai_responses' && (!a || textChat)) {
    return { key: '/v1/responses', name: 'Responses', path: '/v1/responses',
      protocolLabel: formatProtocolLabel(p), example: 'responses' }
  }
  if (p === 'anthropic_messages' && (!a || textChat)) {
    return { key: '/v1/messages', name: 'Anthropic Messages', path: '/v1/messages',
      protocolLabel: formatProtocolLabel(p), example: 'messages' }
  }
  if (p === 'gemini_generate' && (!a || textChat)) {
    return { key: '/v1beta/models/{model}:generateContent', name: 'Gemini',
      path: '/v1beta/models/{model}:generateContent', protocolLabel: formatProtocolLabel(p), example: 'gemini' }
  }
  if ((p === 'openai_chat' && (!a || textChat || a === 'text.completion')) || (!p && textChat)) {
    return { key: '/v1/chat/completions', name: isZh.value ? '对话补全' : 'Chat Completions',
      path: '/v1/chat/completions', protocolLabel: formatProtocolLabel('openai_chat'), example: 'chat' }
  }
  if ((p === 'openai_embeddings' && (!a || a === 'text.embeddings' || a === 'embeddings')) ||
      (!p && (a === 'text.embeddings' || a === 'embeddings'))) {
    return { key: '/v1/embeddings', name: isZh.value ? '向量嵌入' : 'Embeddings',
      path: '/v1/embeddings', protocolLabel: formatProtocolLabel('openai_embeddings'), example: 'embedding' }
  }
  if ((p === 'openai_images' && (!a || a === 'image.generate')) || (!p && a === 'image.generate')) {
    return { key: '/v1/images/generations', name: isZh.value ? '图像生成' : 'Images',
      path: '/v1/images/generations', protocolLabel: formatProtocolLabel('openai_images'), example: 'image' }
  }
  if ((!p || p === 'openai_audio') && (a === 'audio.stt' || a === 'audio.transcription')) {
    return { key: '/v1/audio/transcriptions', name: isZh.value ? '语音转文字' : 'Audio Transcriptions',
      path: '/v1/audio/transcriptions', example: 'audio_stt' }
  }
  if ((!p || p === 'openai_audio') && (a === 'audio.tts' || a === 'audio.speech')) {
    return { key: '/v1/audio/speech', name: isZh.value ? '文字转语音' : 'Text to Speech',
      path: '/v1/audio/speech', example: 'audio_tts' }
  }
  if ((p === 'openai_video' && (!a || a === 'video.generate')) || (!p && a === 'video.generate')) {
    return { key: '/v1/videos/generations', name: isZh.value ? '视频生成' : 'Video Generations',
      path: '/v1/videos/generations', example: 'video' }
  }
  if (p === 'openai_realtime' && a === 'realtime') {
    return { key: '/v1/realtime', name: 'Realtime', path: '/v1/realtime' }
  }
  return null
}

function equivalentAction(action: string): string {
  if (action === 'chat') return 'text.chat'
  if (action === 'embeddings') return 'text.embeddings'
  if (action === 'audio.transcription') return 'audio.stt'
  if (action === 'audio.speech') return 'audio.tts'
  return action
}

const apiEndpoints = computed<SupportedApiEndpoint[]>(() => {
  const merged = new Map<string, SupportedApiEndpoint>()
  const upsert = (
    spec: Omit<SupportedApiEndpoint, 'evidence' | 'streaming' | 'tools'> | null,
    evidence: SupportedApiEndpoint['evidence'],
    streaming = false,
    tools = false
  ) => {
    if (!spec) return
    const existing = merged.get(spec.key)
    if (existing) {
      if (evidence === 'declared') existing.evidence = evidence
      existing.streaming ||= streaming
      existing.tools ||= tools
    } else {
      merged.set(spec.key, { ...spec, evidence, streaming, tools })
    }
  }

  const actions = (model.value?.actions ?? []).map((action) => action.trim().toLowerCase()).filter(Boolean)
  const protocols = (model.value?.protocols ?? []).map((protocol) => protocol.trim().toLowerCase()).filter(Boolean)
  const capabilities = [
    ...(detail.value?.capabilities ?? []),
    ...(detail.value?.endpoints ?? []).flatMap((endpoint) => endpoint.capabilities ?? [])
  ]
  const isExpired = (cap: (typeof capabilities)[number]) => {
    const expiresAt = cap.expires_at ? Date.parse(cap.expires_at) : null
    return cap.state === 'stale' || (expiresAt !== null && (!Number.isFinite(expiresAt) || expiresAt <= Date.now()))
  }
  for (const cap of capabilities) {
    if (isExpired(cap)) continue
    const action = String(cap.action ?? '').trim().toLowerCase()
    const protocol = String(cap.protocol ?? '').trim().toLowerCase()
    if (action && actions.length && !actions.some((entry) => equivalentAction(entry) === equivalentAction(action))) continue
    if (protocol && protocols.length && !protocols.includes(protocol)) continue
    const invocationMeasured = cap.state === 'fresh' && Boolean(action && protocol) &&
      Number.isFinite(Date.parse(cap.verified_at ?? '')) &&
      !(cap.limitations ?? []).includes('action_invocation_unmeasured')
    for (const candidateProtocol of protocol ? [protocol] : protocols.length ? protocols : ['']) {
      for (const candidateAction of action ? [action] : actions.length ? actions : ['']) {
        upsert(resolveApiEndpoint(candidateProtocol, candidateAction),
          candidateProtocol ? 'declared' : 'format',
          invocationMeasured && cap.stream === 'supported', invocationMeasured && cap.tools === 'supported')
      }
    }
  }

  for (const protocol of protocols.length ? protocols : ['']) {
    for (const action of actions.length ? actions : ['']) {
      const expiredForPair = protocol && capabilities.some((cap) => {
        const capProtocol = String(cap.protocol ?? '').trim().toLowerCase()
        const capAction = String(cap.action ?? '').trim().toLowerCase()
        return isExpired(cap) && capProtocol === protocol &&
          (!capAction || !action || equivalentAction(capAction) === equivalentAction(action))
      })
      if (!expiredForPair) upsert(resolveApiEndpoint(protocol, action), protocol ? 'declared' : 'format')
    }
  }

  if (capabilities.length === 0 && actions.length === 0 && protocols.length === 0) {
    const modalities = detailModalities.value
    const pureEmbedding = modalities.length === 1 && modalities[0] === 'embedding'
    if (modelVm.value?.availability.isCallable || pureEmbedding) {
      const legacyAction = modalities.includes('embedding') ? 'text.embeddings'
        : modalities.length === 0 || modalities.includes('text') ? 'text.chat'
        : modalities.includes('image') ? 'image.generate'
        : modalities.includes('audio') ? 'audio.tts'
        : modalities.includes('video') ? 'video.generate'
        : ''
      upsert(resolveApiEndpoint(null, legacyAction), 'format')
    }
  }

  return Array.from(merged.values())
})
const supportedApiEndpoints = computed(() => apiEndpoints.value.filter((endpoint) => endpoint.evidence === 'declared'))
const formatApiEndpoints = computed(() => apiEndpoints.value.filter((endpoint) => endpoint.evidence === 'format'))

const hasLiveMetrics = computed(() => {
  const m = detail.value?.metrics
  if (!m) return false
  return (
    m.ttft_p50_ms != null ||
    m.output_tokens_per_second != null ||
    m.success_rate != null
  )
})

const metricsWindowLabel = computed(
  () => formatMetricsWindow(detail.value?.metrics, isZh.value) || (isZh.value ? '近 24 小时' : 'Last 24h')
)

function syncDetailSeo(): void {
  const loaded = detail.value?.model
  if (!loaded) return
  const modelTitle = loaded.display_name || loaded.model
  const activeSiteName = siteName.value
  setDynamicRouteTitle('PublicModelDetail', modelId.value, modelTitle)
  applyRouteSeo({
    title: `${modelTitle} - ${activeSiteName}`,
    description: isZh.value
      ? `${modelTitle} 的能力规格、上下文长度、调用价格与快速接入示例。`
      : `Capabilities, context window, API pricing, and quickstart examples for ${modelTitle}.`,
    canonicalPath: `/model-plaza/${encodeURIComponent(loaded.id || loaded.model)}`,
    siteName: activeSiteName
  })
}

async function load(): Promise<void> {
  const currentRequest = ++request
  activeAbortController?.abort()
  const controller = new AbortController()
  activeAbortController = controller
  detail.value = null
  setDynamicRouteTitle('PublicModelDetail', '', null)
  loading.value = true
  error.value = null
  try {
    const response = await getPublicModel(modelId.value, undefined, { signal: controller.signal })
    if (currentRequest === request) {
      detail.value = response
      snippetTab.value = 'curl'
      selectedExampleKey.value = ''
      const vm = toCatalogModelVM(response.model, response, {
        isZh: isZh.value,
        perspective: 'public'
      })
      quickstartExpanded.value = vm.availability.isCallable
      syncDetailSeo()
    }
  } catch (err) {
    if (controller.signal.aborted) return
    if (currentRequest === request) error.value = err
  } finally {
    if (currentRequest === request) {
      loading.value = false
      if (activeAbortController === controller) {
        activeAbortController = null
      }
    }
  }
}

watch(modelId, () => void load())
watch([siteName, isZh], () => syncDetailSeo())
onMounted(() => void load())
onBeforeUnmount(() => {
  activeAbortController?.abort()
  activeAbortController = null
  setDynamicRouteTitle('PublicModelDetail', '', null)
})
</script>

<template>
  <PublicShell>
    <div class="mb-6 flex items-center gap-2 text-xs text-oh-muted">
      <RouterLink to="/model-plaza" class="oh-focus-ring shrink-0 rounded-oh-xs hover:text-oh-primary">
        {{ isZh ? '模型广场' : 'Models' }}
      </RouterLink>
      <span>/</span>
      <span class="min-w-0 break-all font-mono text-oh-secondary">{{ model?.model || modelId }}</span>
    </div>

    <Skeleton v-if="loading" class="py-4" :lines="10" :label="isZh ? '正在加载模型详情' : 'Loading model details'" />
    <ErrorState
      v-else-if="error"
      :title="isZh ? '无法加载模型详情' : 'Failed to load model details'"
      :message="isZh ? '请稍后重试。' : 'Please try again in a moment.'"
      :retry-label="isZh ? '重试' : 'Retry'"
      @retry="load()"
    />

    <template v-else-if="model && modelVm">
      <!-- 1. Header -->
      <header class="flex flex-wrap items-start justify-between gap-4 border-b border-oh-default pb-6">
        <div class="min-w-0 max-w-full space-y-2">
          <div class="flex flex-wrap items-center gap-2">
            <span
              class="inline-flex items-center gap-1.5 break-all font-mono text-xs tracking-[0.12em] text-oh-muted"
              data-testid="detail-vendor-eyebrow"
            >
              <VendorIcon v-if="modelVm.vendor" :vendor="modelVm.vendor" size="xs" />
              <span>{{ modelVm.vendorLabel }}</span>
            </span>
            <ModelStatusBadge
              :badge="modelVm.availability.badge"
              size="xs"
              test-id-prefix="detail-availability-badge"
            />
            <Badge
              v-if="visibleMaturity && maturityLabel(visibleMaturity, isZh)"
              :tone="maturityTone(visibleMaturity)"
              size="xs"
              variant="outline"
            >
              {{ maturityLabel(visibleMaturity, isZh) }}
            </Badge>
            <Badge
              v-for="mod in visibleDetailModalities"
              :key="mod.key"
              :tone="modalityTone(mod.key)"
              size="xs"
              variant="subtle"
              :data-testid="`detail-modality-badge-${mod.key}`"
            >
              {{ mod.label }}
            </Badge>
          </div>
          <h1 class="max-w-full break-words [overflow-wrap:anywhere] text-3xl font-semibold tracking-tight text-oh-primary">
            {{ modelVm.displayName }}
          </h1>
          <p
            v-if="modelVm.description"
            data-testid="detail-description"
            class="max-w-[68ch] text-sm leading-relaxed text-oh-secondary"
          >
            {{ modelVm.description }}
          </p>
          <p data-testid="detail-availability-summary" class="max-w-[68ch] text-sm text-oh-secondary">
            {{ modelVm.availability.summarySentence }}
          </p>
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-xs text-oh-muted">
              {{ isZh ? '模型 ID' : 'Model ID' }}
            </span>
            <code
              class="min-w-0 max-w-full break-all rounded-oh-xs border border-oh-subtle bg-oh-subtle px-2 py-0.5 font-mono text-xs text-oh-primary"
            >
              {{ model.model }}
            </code>
            <CopyButton
              :value="model.model"
              variant="secondary"
              :aria-label="isZh ? '复制模型 ID' : 'Copy model ID'"
            />
          </div>
          <div v-if="visibleAliases.length" class="flex flex-wrap items-center gap-1.5 pt-0.5">
            <span class="inline-flex items-center text-xs text-oh-muted">
              <span>{{ isZh ? '兼容别名' : 'Aliases' }}</span>
              <HelpTooltip
                :content="
                  isZh
                    ? '在 API 请求的 model 参数中，也可直接使用以上任意别名。'
                    : 'Any of these model IDs can also be passed in the model parameter of your API requests.'
                "
              />
            </span>
            <span
              v-for="alias in visibleAliases"
              :key="alias"
              class="max-w-full break-all rounded-oh-xs border border-oh-subtle bg-oh-surface px-1.5 py-0.5 font-mono text-[11px] text-oh-secondary"
            >
              {{ alias }}
            </span>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <a
            v-if="safeDocumentationUrl"
            :href="safeDocumentationUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3.5 text-xs font-medium text-oh-secondary hover:border-oh-strong hover:text-oh-primary"
          >
            {{ isZh ? '官方文档 ↗' : 'Model Docs ↗' }}
          </a>
          <RouterLink
            :to="compareRouteTarget"
            class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3.5 text-[13px] font-medium text-oh-primary hover:border-oh-strong hover:bg-oh-hover"
          >
            {{ isZh ? '加入对比' : 'Compare' }}
          </RouterLink>
        </div>
      </header>

      <!-- 2. Pricing Section -->
      <section data-testid="detail-section-pricing" class="space-y-4 py-6">
        <div class="space-y-1">
          <h2 class="text-sm font-semibold text-oh-primary">
            {{ isZh ? '调用价格' : 'Pricing' }}
          </h2>
          <p v-if="modelVm.billing.hasSaleRates || modelVm.billing.isFree || hasAdditionalRates" class="text-xs text-oh-secondary">
            <span v-if="modelVm.provider" class="mr-2">
              {{ isZh ? '供应商' : 'Provider' }}
              <code class="break-all">{{ modelVm.provider }}</code>
            </span>
            {{ copy.billing.routeNote }}
          </p>
        </div>
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div class="flex min-w-0 flex-wrap items-start justify-between gap-4 rounded-oh-md border border-oh-default bg-oh-surface p-4">
            <div class="min-w-0">
              <p class="font-mono text-xs text-oh-muted">
                {{ isZh ? '输入 / 1M Tokens' : 'Input / 1M tokens' }}
              </p>
              <p v-if="displayBillingReason" class="mt-1.5 break-words text-xs text-oh-muted">
                {{ displayBillingReason }}
              </p>
            </div>
            <ModelPriceCell
              :billing="modelVm.billing"
              kind="input"
              :is-zh="isZh"
              @retry="load()"
            />
          </div>
          <div class="flex min-w-0 flex-wrap items-start justify-between gap-4 rounded-oh-md border border-oh-default bg-oh-surface p-4">
            <div class="min-w-0">
              <p class="font-mono text-xs text-oh-muted">
                {{ isZh ? '输出 / 1M Tokens' : 'Output / 1M tokens' }}
              </p>
              <p v-if="modelVm.billing.state === 'unpriced' && !displayBillingReason" class="mt-1.5 break-words text-xs text-oh-muted">
                {{ copy.billing.unpricedHint }}
              </p>
            </div>
            <ModelPriceCell
              :billing="modelVm.billing"
              kind="output"
              :is-zh="isZh"
              @retry="load()"
            />
          </div>
        </div>
        <div v-if="detail && hasAdditionalRates" class="rounded-oh-md border border-oh-default bg-oh-surface">
          <div class="border-b border-oh-subtle px-4 py-2.5">
            <h3 class="text-xs font-semibold text-oh-secondary">
              {{ isZh ? '缓存与附加费率' : 'Caching & Additional Rates' }}
            </h3>
          </div>
          <div class="divide-y divide-oh-subtle">
            <div
              v-for="(band, idx) in detail.additional_rates ?? []"
              :key="`rate-${idx}`"
              class="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 text-xs"
            >
              <div>
                <span class="font-medium text-oh-primary">{{ formatRateBandKind(band.kind, isZh) }}</span>
                <span v-if="band.min_tokens || band.max_tokens" class="ml-2 font-mono text-[11px] text-oh-muted">
                  [{{ formatContextTokens(band.min_tokens) }} – {{ band.max_tokens ? formatContextTokens(band.max_tokens) : '∞' }}]
                </span>
              </div>
              <span class="font-mono tabular-nums text-oh-primary">{{ formatRateBandPrice(band.rate, isZh) }}</span>
            </div>
            <div
              v-for="(tb, idx) in detail.time_bands ?? []"
              :key="`tb-${idx}`"
              class="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 text-xs"
            >
              <div class="flex flex-wrap items-center gap-2">
                <span class="inline-flex items-center font-medium text-oh-primary">
                  <span>{{ isZh ? '分时费率' : 'Time-of-day rate' }}</span>
                  <HelpTooltip
                    :content="
                      isZh
                        ? '在该时段内，调用费用按标准单价乘以对应倍率计费（如 ×0.5 表示 5 折）。'
                        : 'During this window, standard token rates are multiplied by the factor shown (e.g., ×0.5 means 50% off).'
                    "
                  />
                </span>
                <span class="font-mono text-oh-secondary">
                  {{ tb.start_time }}–{{ tb.end_time }} ({{ tb.timezone }})
                  <template v-if="tb.weekdays_only"> · {{ isZh ? '仅工作日' : 'Weekdays' }}</template>
                </span>
              </div>
              <Badge tone="accent" size="xs" variant="subtle" mono>×{{ tb.multiplier }}</Badge>
            </div>
          </div>
        </div>
      </section>

      <!-- 3. Specifications & Supported APIs Section -->
      <section data-testid="detail-section-capabilities" class="grid grid-cols-1 gap-6 py-2 lg:grid-cols-2">
        <div class="min-w-0">
          <h2 class="text-sm font-semibold text-oh-primary">
            {{ isZh ? '规格与能力' : 'Specifications & Capabilities' }}
          </h2>
          <dl class="mt-3 divide-y divide-oh-subtle rounded-oh-md border border-oh-default bg-oh-surface">
            <div v-for="fact in facts" :key="fact.key" class="px-4 py-3">
              <div class="flex flex-wrap items-center justify-between gap-3">
                <dt class="inline-flex items-center text-xs font-medium text-oh-secondary">
                  <span>{{ fact.label }}</span>
                  <HelpTooltip v-if="fact.tooltip" :content="fact.tooltip" />
                </dt>
                <dd class="min-w-0 break-words text-right font-mono text-xs tabular-nums text-oh-primary">
                  <Badge v-if="fact.badge" :tone="fact.badgeTone ?? 'neutral'" size="xs" variant="subtle">
                    {{ fact.badge }}
                  </Badge>
                  <span v-else>{{ fact.value }}</span>
                </dd>
              </div>
            </div>
          </dl>
        </div>

        <div class="min-w-0 space-y-6">
          <div data-testid="detail-declared-apis">
            <h2 class="text-sm font-semibold text-oh-primary">
              {{ isZh ? '支持的接口' : 'Supported APIs' }}
            </h2>
            <p v-if="supportedApiEndpoints.length" class="mt-2 text-xs text-oh-secondary">
              {{ isZh
                ? '接口协议声明不代表模型动作或项目密钥权限已经验证。'
                : 'A declared protocol does not verify model action support or project key permissions.' }}
            </p>
            <div v-if="supportedApiEndpoints.length" class="mt-3 divide-y divide-oh-subtle rounded-oh-md border border-oh-default bg-oh-surface">
              <div
                v-for="ep in supportedApiEndpoints"
                :key="ep.key"
                class="flex flex-wrap items-center justify-between gap-2 px-4 py-3"
              >
                <div class="min-w-0">
                  <div class="flex flex-wrap items-center gap-1.5 text-xs">
                    <span class="font-medium text-oh-primary">{{ ep.name }}</span>
                    <code class="break-all font-mono text-[11px] text-oh-muted">({{ ep.path }})</code>
                  </div>
                </div>
                <div v-if="ep.streaming || ep.tools" class="flex flex-wrap items-center gap-1.5">
                  <Badge v-if="ep.streaming" tone="success" size="xs" variant="subtle">
                    {{ isZh ? '流式输出' : 'Streaming' }}
                  </Badge>
                  <Badge v-if="ep.tools" tone="info" size="xs" variant="subtle">
                    {{ isZh ? '工具调用' : 'Tool calling' }}
                  </Badge>
                </div>
              </div>
            </div>
            <EmptyState
              v-else
              compact
              :title="isZh ? '暂无接口信息' : 'No API information available yet'"
            />
          </div>

          <div v-if="formatApiEndpoints.length" data-testid="detail-format-apis">
            <h3 class="text-sm font-semibold text-oh-primary">
              {{ isZh ? '请求格式示例' : 'Request format examples' }}
            </h3>
            <p class="mt-2 text-xs text-oh-secondary">
              {{ isZh ? '端点尚未验证，实际调用取决于模型支持情况和项目密钥权限。'
                : 'Endpoint not verified. Availability depends on model support and project key permissions.' }}
            </p>
            <div class="mt-3 divide-y divide-oh-subtle rounded-oh-md border border-oh-default bg-oh-surface">
              <div v-for="ep in formatApiEndpoints" :key="ep.key" class="flex flex-wrap items-center gap-1.5 px-4 py-3 text-xs">
                <span class="font-medium text-oh-primary">{{ ep.name }}</span>
                <code class="break-all font-mono text-[11px] text-oh-muted">({{ ep.path }})</code>
              </div>
            </div>
          </div>

          <div v-if="detail?.benchmarks?.length">
            <h2 class="text-sm font-semibold text-oh-primary">
              {{ isZh ? '基准评测' : 'Benchmarks' }}
            </h2>
            <div class="mt-3 divide-y divide-oh-subtle rounded-oh-md border border-oh-default bg-oh-surface">
              <div
                v-for="bm in detail.benchmarks"
                :key="bm.benchmark_id"
                class="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 text-xs"
              >
                <span class="min-w-0 break-all font-mono font-medium text-oh-primary">{{ bm.benchmark_id }}</span>
                <span class="font-mono font-semibold tabular-nums text-oh-primary">
                  {{ bm.value }} {{ bm.unit }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- 4. Quickstart Section -->
      <section
        data-testid="detail-section-quickstart"
        class="mt-6 min-w-0 max-w-full overflow-x-auto rounded-oh-md border border-oh-default bg-oh-surface"
      >
        <div
          v-if="!modelVm.availability.isCallable || model.availability?.state === 'requires_scope' || exampleEndpoint?.example === 'audio_stt' || exampleEndpoint?.evidence === 'format'"
          data-testid="detail-quickstart-banner"
          role="note"
          class="border-b border-oh-default bg-oh-subtle/60 px-4 py-2.5 text-xs text-oh-secondary"
        >
          {{
            modelVm.availability.state === 'catalog_only' && integrationSnippet && !modelLookup
              ? copy.empty.catalogOnlyQuickstartBanner
              : modelVm.availability.summarySentence
          }}
          <p v-if="modelLookup" class="mt-1">
            {{ isZh
              ? '此示例仅查询该模型是否对项目 API 密钥可见，不代表支持推理，也不保证可调用。'
              : 'This example only queries whether the model is visible to your project API key. It does not establish inference support or guarantee availability.' }}
          </p>
          <p v-if="exampleEndpoint?.example === 'audio_stt' || exampleEndpoint?.evidence === 'format'" class="mt-1">
            {{ isZh
              ? '此示例仅展示请求格式，实际调用取决于模型、接口支持情况和项目密钥权限。'
              : 'This example shows request syntax only. Availability depends on the model, API support, and project key permissions.' }}
          </p>
        </div>
        <div class="flex min-w-0 flex-wrap items-center justify-between gap-2 border-b border-oh-default px-4 py-2.5">
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <h2 class="text-xs font-semibold uppercase tracking-wider text-oh-secondary">
              {{ isZh ? '快速开始' : 'Quickstart' }}
            </h2>
            <select
              v-if="exampleEndpoints.length > 1"
              v-show="quickstartExpanded"
              v-model="activeExampleKey"
              :aria-label="isZh ? 'API 示例' : 'API example'"
              class="oh-focus-ring max-w-full rounded-oh-xs border border-oh-default bg-oh-surface px-2 py-0.5 text-xs text-oh-primary"
            >
              <option v-for="ep in exampleEndpoints" :key="ep.key" :value="ep.key">{{ ep.name }}</option>
            </select>
            <div
              v-if="integrationSnippet"
              v-show="quickstartExpanded"
              class="flex min-w-0 flex-wrap items-center gap-1"
              role="tablist"
              :aria-label="isZh ? '语言切换' : 'Language tabs'"
            >
              <button
                v-for="tab in snippetTabs"
                :key="tab.id"
                type="button"
                role="tab"
                :aria-selected="snippetTab === tab.id"
                :class="[
                  'oh-focus-ring rounded-oh-xs px-2 py-0.5 font-mono text-[11px] transition-colors',
                  snippetTab === tab.id
                    ? 'bg-oh-accent-subtle font-semibold text-oh-accent-text'
                    : 'text-oh-muted hover:text-oh-primary'
                ]"
                @click="snippetTab = tab.id as 'curl' | 'ts' | 'python'"
              >
                {{ tab.label }}
              </button>
            </div>
          </div>
          <div class="flex items-center gap-2">
            <button
              v-if="integrationSnippet"
              type="button"
              data-testid="detail-quickstart-toggle"
              class="oh-focus-ring rounded-oh-xs border border-oh-default px-2.5 py-1 font-mono text-[11px] text-oh-secondary hover:border-oh-strong hover:text-oh-primary"
              :aria-expanded="quickstartExpanded"
              @click="quickstartExpanded = !quickstartExpanded"
            >
              {{
                quickstartExpanded
                  ? (isZh ? '收起代码' : 'Hide code')
                  : (isZh ? '展开代码' : 'Show code')
              }}
            </button>
            <CopyButton
              v-if="integrationSnippet"
              v-show="quickstartExpanded"
              :value="integrationSnippet"
              variant="secondary"
              :aria-label="isZh ? '复制代码' : 'Copy snippet'"
            />
          </div>
        </div>
        <pre
          v-if="integrationSnippet"
          v-show="quickstartExpanded"
          class="oh-focus-ring min-w-0 max-w-full overflow-x-auto p-4 font-mono text-xs leading-relaxed text-oh-primary"
          tabindex="0"
          role="region"
          :aria-label="isZh ? '模型调用代码示例' : 'Model API code snippet'"
        ><code>{{ integrationSnippet }}</code></pre>
        <EmptyState v-else compact :title="isZh ? '暂无可用的 API 示例' : 'No API example available yet'" />
      </section>

      <!-- 5. Live Performance Section (Hidden when no live metrics exist) -->
      <section
        v-if="hasLiveMetrics"
        data-testid="detail-section-telemetry"
        class="mt-6 rounded-oh-md border border-oh-default bg-oh-surface p-4"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="text-sm font-semibold text-oh-primary">
            {{ isZh ? '实时性能' : 'Live Performance' }}
          </h2>
          <span class="font-mono text-[11px] text-oh-muted">
            {{ metricsWindowLabel }}
          </span>
        </div>
        <div class="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div class="min-w-0">
            <p class="inline-flex items-center text-xs text-oh-muted">
              <span>{{ isZh ? '首字延迟 (TTFT)' : 'Time to First Token (TTFT)' }}</span>
              <HelpTooltip
                :content="
                  isZh
                    ? '从发出请求到收到首个返回 Token 的中位耗时（P50），数值越低响应越快。'
                    : 'Median (P50) time from sending a request to receiving the first token. Lower is faster.'
                "
              />
            </p>
            <div class="mt-1.5 font-mono text-lg font-semibold tabular-nums text-oh-primary">
              {{ detail?.metrics?.ttft_p50_ms != null ? `${detail.metrics.ttft_p50_ms} ms` : '—' }}
            </div>
          </div>
          <div class="min-w-0">
            <p class="inline-flex items-center text-xs text-oh-muted">
              <span>{{ isZh ? '输出速度' : 'Output Speed' }}</span>
              <HelpTooltip
                :content="
                  isZh
                    ? '模型生成回复的平均速度（每秒输出的 Token 数）。'
                    : 'Average output generation speed in tokens per second (tokens/s).'
                "
              />
            </p>
            <div class="mt-1.5 font-mono text-lg font-semibold tabular-nums text-oh-primary">
              {{
                detail?.metrics?.output_tokens_per_second != null
                  ? `${detail.metrics.output_tokens_per_second.toFixed(1)} t/s`
                  : '—'
              }}
            </div>
          </div>
          <div class="min-w-0">
            <p class="text-xs text-oh-muted">
              {{ isZh ? '请求成功率' : 'Success Rate' }}
            </p>
            <div class="mt-1.5 font-mono text-lg font-semibold tabular-nums text-oh-primary">
              {{
                detail?.metrics?.success_rate != null
                  ? `${(detail.metrics.success_rate * 100).toFixed(2)}%`
                  : '—'
              }}
            </div>
          </div>
        </div>
      </section>
    </template>
    <EmptyState
      v-else
      :title="isZh ? '未找到该模型' : 'Model not found'"
      :description="isZh ? '该模型暂未上架或已下线。' : 'This model is unavailable or no longer listed.'"
    >
      <template #actions>
        <RouterLink
          to="/model-plaza"
          class="oh-focus-ring inline-flex h-8 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3.5 text-xs font-medium text-oh-primary hover:border-oh-strong hover:bg-oh-hover"
        >
          {{ isZh ? '返回模型广场' : 'Back to Models' }}
        </RouterLink>
      </template>
    </EmptyState>
  </PublicShell>
</template>
