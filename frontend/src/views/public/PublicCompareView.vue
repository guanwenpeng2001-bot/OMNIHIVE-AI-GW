<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import PublicShell from '@/components/layout/PublicShell.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import CopyButton from '@/components/ui/CopyButton.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import ErrorState from '@/components/ui/ErrorState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import ModelPriceCell from '@/components/catalog/ModelPriceCell.vue'
import ModelStatusBadge from '@/components/catalog/ModelStatusBadge.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import VendorIcon from '@/components/common/VendorIcon.vue'
import { getCatalogCopy } from '@/features/catalog/copy'
import { formatVendorLabel, resolveCatalogModelVendor } from '@/features/catalog/vendors'
import { toCatalogModelVM, type CatalogModelVM } from '@/features/catalog/viewModel'
import {
  extractDisplayModalities,
  formatContextTokens,
  modalityLabel
} from '@/features/public/format'
import {
  calculateExactScenarioBreakdown,
  formatExactRationalCurrency,
  parseNonNegativeDecimal,
  parseNonNegativeInt
} from '@/features/shared/pricePresentation'
import {
  comparePublicModels,
  getPublicModel,
  listPublicModels,
  type PublicCompareResponse,
  type PublicCompareRow,
  type PublicModelDetail,
  type PublicModelSummary
} from '@/features/public/api'

const COMPARE_MESSAGES = {
  en: {
    eyebrow: 'COMPARE',
    title: 'Compare Models',
    subtitle:
      'Select 2 or 3 models to compare capabilities, pricing, estimated costs, and live performance side by side.',
    backToPlaza: '← Back to Models',
    loadingCatalog: 'Loading models',
    loadOptionsError: 'Could not load models',
    retry: 'Retry',
    emptyCatalogTitle: 'No models available to compare',
    emptyCatalogDesc: 'At least two models are needed for side-by-side comparison. Check back soon.',
    filterPlaceholder: 'Search models or vendors...',
    clearSelection: 'Clear all',
    slotLabel: 'Model',
    slotOptional: 'Optional',
    alreadySelected: 'Selected',
    removeModelAria: 'Remove model',
    noMatchingModels: 'No matching models',
    copyModelIdAria: 'Copy model ID',

    scenarioTitle: 'Cost Estimator',
    presetChat: 'Chat',
    presetAgent: 'Coding Agent',
    presetBatch: 'Batch Job',
    inputTokensLabel: 'Input tokens / request',
    cachedTokensLabel: 'Cached input / request',
    cachedTokensTooltip:
      'Input tokens served from prompt cache per request. This is a subset of total input tokens.',
    outputTokensLabel: 'Output tokens / request',
    requestCountLabel: 'Requests',
    cachedClampedHint: 'Cached input cannot exceed total input tokens.',

    loadingComparison: 'Loading comparison',
    comparisonFailed: 'Could not load comparison',
    tableAria: 'Model comparison table',
    colDimension: 'Feature',

    secCapabilities: 'Capabilities',
    secPricing: 'Pricing & Estimated Cost',
    secTelemetry: 'Live Performance (24h)',

    rowVendor: 'Vendor',
    rowAvailability: 'Status',
    rowModalities: 'Modalities',
    rowContext: 'Context window',
    rowTools: 'Tool calling',
    rowReasoning: 'Reasoning',
    rowPromptCaching: 'Prompt caching',
    rowStream: 'Streaming',
    rowInputRate: 'Input / 1M tokens',
    rowOutputRate: 'Output / 1M tokens',
    rowScenarioQuote: 'Estimated cost',
    rowScenarioQuoteTooltip:
      'Calculated from uncached input, cached input, and output tokens multiplied by your request count.',
    rowSuccessRate: 'Success rate',
    rowTtft: 'Time to first token',
    rowTtftTooltip:
      'Median (P50) time from sending a request to receiving the first token. Lower is faster.',
    rowThroughput: 'Output speed',
    rowThroughputTooltip: 'Average output generation speed in tokens per second (tokens/s).',

    supported: 'Supported',
    unsupported: 'Unsupported',
    loadMoreCandidates: 'Load more models',
    emptyResultTitle: 'No comparison data available',
    selectPromptTitle: 'Select 2 or 3 models to compare',
    selectPromptDesc: 'Choose models above to view a side-by-side comparison.'
  },
  zh: {
    eyebrow: '模型对比',
    title: '模型对比',
    subtitle: '选择 2 至 3 个模型，并排对比能力规格、单价、预估费用与实时性能。',
    backToPlaza: '← 返回模型广场',
    loadingCatalog: '正在加载模型列表',
    loadOptionsError: '模型列表加载失败',
    retry: '重试',
    emptyCatalogTitle: '暂无可对比的模型',
    emptyCatalogDesc: '至少需要两个可用模型才能进行并排对比，请稍后再试。',
    filterPlaceholder: '搜索模型名称或厂商…',
    clearSelection: '清空已选',
    slotLabel: '模型',
    slotOptional: '可选',
    alreadySelected: '已选',
    removeModelAria: '移除模型',
    noMatchingModels: '未找到匹配的模型',
    copyModelIdAria: '复制模型 ID',

    scenarioTitle: '费用估算',
    presetChat: '日常对话',
    presetAgent: '编码 Agent',
    presetBatch: '批量处理',
    inputTokensLabel: '输入 Token / 次',
    cachedTokensLabel: '缓存输入 / 次',
    cachedTokensTooltip: '单次请求中命中提示词缓存的输入 Token 数，包含在总输入 Token 内。',
    outputTokensLabel: '输出 Token / 次',
    requestCountLabel: '请求次数',
    cachedClampedHint: '缓存输入不能超过总输入 Token，已自动调整。',

    loadingComparison: '正在加载对比结果',
    comparisonFailed: '对比加载失败',
    tableAria: '模型对比表',
    colDimension: '对比项',

    secCapabilities: '能力与规格',
    secPricing: '价格与费用估算',
    secTelemetry: '实时性能（近 24 小时）',

    rowVendor: '厂商',
    rowAvailability: '状态',
    rowModalities: '支持模态',
    rowContext: '上下文窗口',
    rowTools: '工具调用',
    rowReasoning: '深度推理',
    rowPromptCaching: '提示词缓存',
    rowStream: '流式输出',
    rowInputRate: '输入 / 1M Tokens',
    rowOutputRate: '输出 / 1M Tokens',
    rowScenarioQuote: '预估总费用',
    rowScenarioQuoteTooltip: '按未缓存输入、缓存输入与输出 Token 分别计价后，乘以请求次数得出。',
    rowSuccessRate: '成功率',
    rowTtft: '首字延迟',
    rowTtftTooltip: '从发出请求到收到首个返回 Token 的中位耗时（P50），数值越低响应越快。',
    rowThroughput: '输出速度',
    rowThroughputTooltip: '模型生成回复的平均速度（每秒输出的 Token 数）。',

    supported: '支持',
    unsupported: '不支持',
    loadMoreCandidates: '加载更多模型',
    emptyResultTitle: '暂无对比数据',
    selectPromptTitle: '选择 2 至 3 个模型开始对比',
    selectPromptDesc: '在上方选择模型后，将自动展示并排对比结果。'
  }
} as const

type CompareKey = keyof typeof COMPARE_MESSAGES.en

function toMessageFunctions<T extends Record<string, string>>(dict: T) {
  return Object.fromEntries(
    Object.entries(dict).map(([k, v]) => [k, () => v])
  ) as Record<keyof T, () => string>
}

const { t, locale } = useI18n({
  useScope: 'local',
  messages: {
    en: toMessageFunctions(COMPARE_MESSAGES.en),
    zh: toMessageFunctions(COMPARE_MESSAGES.zh),
    'zh-CN': toMessageFunctions(COMPARE_MESSAGES.zh)
  }
})

function tr(key: CompareKey): string {
  const translated = t(key)
  if (translated && translated !== key) return translated
  const active = String(locale?.value || 'en').toLowerCase()
  const dict = active.startsWith('zh') ? COMPARE_MESSAGES.zh : COMPARE_MESSAGES.en
  return dict[key]
}

const activeLocaleCode = computed(() => String(locale?.value || 'en'))
const zhFlag = computed(() => activeLocaleCode.value.toLowerCase().startsWith('zh'))
const catalogCopy = computed(() => getCatalogCopy(zhFlag.value))

const route = useRoute()
const router = useRouter()
const options = ref<PublicModelSummary[]>([])
const detailsById = ref<Record<string, PublicModelDetail>>({})
const optionsNextCursor = ref<string | null>(null)
const loadingMoreOptions = ref(false)
const selected = ref<string[]>([])
const slotQueries = ref<[string, string, string]>(['', '', ''])
const openSlotIndex = ref<number | null>(null)
const slotsContainerRef = ref<HTMLElement | null>(null)
const result = ref<PublicCompareResponse | null>(null)
const loading = ref(false)
const loadingOptions = ref(true)
const error = ref<unknown>(null)
const optionsError = ref<unknown>(null)
let request = 0
let scenarioDebounceTimer: ReturnType<typeof setTimeout> | null = null
let skipScenarioDebounce = false

const SLOT_INDICES = [0, 1, 2] as const

const scenarioInputTokens = ref('10000')
const scenarioCachedTokens = ref('2000')
const scenarioOutputTokens = ref('2000')
const scenarioRequestCount = ref('100')

const scenarioPresets = computed(() => [
  { id: 'chat', label: tr('presetChat'), input: '4000', cached: '0', output: '1000', requests: '50' },
  { id: 'agent', label: tr('presetAgent'), input: '40000', cached: '30000', output: '4000', requests: '100' },
  { id: 'batch', label: tr('presetBatch'), input: '10000', cached: '2000', output: '2000', requests: '1000' }
])

const cachedWasClamped = computed(() => {
  const inputVal = parseNonNegativeInt(scenarioInputTokens.value, 0n)
  const cachedVal = parseNonNegativeInt(scenarioCachedTokens.value, 0n)
  return cachedVal > inputVal
})

const normalizedScenario = computed(() => {
  const inputVal = parseNonNegativeInt(scenarioInputTokens.value, 0n)
  const rawCached = parseNonNegativeInt(scenarioCachedTokens.value, 0n)
  const cachedVal = rawCached > inputVal ? inputVal : rawCached
  const outputVal = parseNonNegativeInt(scenarioOutputTokens.value, 0n)
  const rawReqs = parseNonNegativeInt(scenarioRequestCount.value, 1n)
  const reqs = rawReqs <= 0n ? 1n : rawReqs
  return {
    input_tokens: String(inputVal),
    cached_input_tokens: String(cachedVal),
    output_tokens: String(outputVal),
    requests: String(reqs)
  }
})

const canCompare = computed(() => selected.value.length >= 2 && selected.value.length <= 3)

function filterCandidates(query: string): PublicModelSummary[] {
  const q = query.trim().toLowerCase()
  if (!q) return options.value
  return options.value.filter((opt) => {
    const vendorSlug = resolveCatalogModelVendor(opt)
    const vendorLabelZh = formatVendorLabel(vendorSlug, true, '').toLowerCase()
    const vendorLabelEn = formatVendorLabel(vendorSlug, false, '').toLowerCase()
    return (
      opt.model.toLowerCase().includes(q) ||
      (opt.display_name || '').toLowerCase().includes(q) ||
      vendorSlug.includes(q) ||
      vendorLabelZh.includes(q) ||
      vendorLabelEn.includes(q)
    )
  })
}

function availabilityDotClass(model: PublicModelSummary | undefined): string {
  if (!model) return 'bg-oh-muted/60'
  const vm = toCatalogModelVM(model, detailsById.value[model.id], {
    isZh: zhFlag.value,
    perspective: 'public'
  })
  if (vm.availability.state === 'live') return 'bg-emerald-500'
  if (vm.availability.state === 'catalog_only') return 'bg-amber-500'
  if (vm.availability.state === 'unavailable') return 'bg-red-500/80'
  return 'bg-oh-muted/60'
}

function clearScenarioDebounce(): void {
  if (scenarioDebounceTimer !== null) {
    clearTimeout(scenarioDebounceTimer)
    scenarioDebounceTimer = null
  }
}

function syncQueryWithSelected(): void {
  void router.replace({ query: selected.value.length ? { ids: selected.value.join(',') } : {} })
}

function syncFromQuery(): void {
  const raw = String(route.query.ids ?? route.query.models ?? '')
  selected.value = raw ? [...new Set(raw.split(',').filter(Boolean))].slice(0, 3) : []
}

function normalizeSelectedWithCatalog(): void {
  if (!selected.value.length || !options.value.length) return
  const resolved = selected.value
    .map((token) => {
      const exact = options.value.find(
        (opt) =>
          opt.id === token ||
          opt.model === token ||
          Boolean(opt.provider && `${opt.provider}/${opt.model}` === token)
      )
      return exact ? exact.id : token
    })
    .filter((id, idx, arr) => Boolean(id) && arr.indexOf(id) === idx)
    .slice(0, 3)
  selected.value = resolved
}

function selectModelForSlot(slotIndex: number, modelId: string): void {
  if (selected.value.includes(modelId)) return
  if (selected.value.length >= 3) return
  selected.value = [...selected.value, modelId]
  slotQueries.value[slotIndex] = ''
  openSlotIndex.value = null
  syncQueryWithSelected()
  if (canCompare.value) {
    void run()
  } else {
    request++
    loading.value = false
    error.value = null
    result.value = null
  }
}

function removeSlotModel(slotIndex: number): void {
  const modelId = selected.value[slotIndex]
  if (!modelId) return
  selected.value = selected.value.filter((item) => item !== modelId)
  slotQueries.value = ['', '', '']
  openSlotIndex.value = null
  syncQueryWithSelected()
  if (canCompare.value) {
    void run()
  } else {
    request++
    loading.value = false
    error.value = null
    result.value = null
  }
}

function clearAllSelections(): void {
  clearScenarioDebounce()
  selected.value = []
  slotQueries.value = ['', '', '']
  openSlotIndex.value = null
  request++
  loading.value = false
  error.value = null
  result.value = null
  syncQueryWithSelected()
}

function applyScenarioPreset(preset: {
  input: string
  cached: string
  output: string
  requests: string
}): void {
  clearScenarioDebounce()
  skipScenarioDebounce = true
  scenarioInputTokens.value = preset.input
  scenarioCachedTokens.value = preset.cached
  scenarioOutputTokens.value = preset.output
  scenarioRequestCount.value = preset.requests
  void nextTick(() => {
    skipScenarioDebounce = false
  })
  if (canCompare.value) {
    void run()
  }
}

watch(
  [scenarioInputTokens, scenarioCachedTokens, scenarioOutputTokens, scenarioRequestCount],
  () => {
    if (skipScenarioDebounce) {
      skipScenarioDebounce = false
      return
    }
    if (!canCompare.value) return
    clearScenarioDebounce()
    scenarioDebounceTimer = setTimeout(() => {
      scenarioDebounceTimer = null
      if (canCompare.value) {
        void run()
      }
    }, 250)
  }
)

function onDocumentPointerDown(event: Event): void {
  if (openSlotIndex.value === null) return
  const target = event.target as Node | null
  if (target && slotsContainerRef.value?.contains(target)) return
  openSlotIndex.value = null
}

function onDocumentKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && openSlotIndex.value !== null) {
    openSlotIndex.value = null
  }
}

async function run(): Promise<void> {
  if (!canCompare.value) return
  clearScenarioDebounce()
  const currentRequest = ++request
  loading.value = true
  error.value = null
  try {
    const response = await comparePublicModels(selected.value, {
      scenario: normalizedScenario.value
    })
    if (currentRequest === request) {
      result.value = response
      void hydrateMissingSelectedOptions(true)
    }
  } catch (err) {
    if (currentRequest === request) error.value = err
  } finally {
    if (currentRequest === request) loading.value = false
  }
}

function findSummary(modelId: string): PublicModelSummary | undefined {
  return options.value.find(
    (item) =>
      item.id === modelId ||
      item.model === modelId ||
      Boolean(item.provider && `${item.provider}/${item.model}` === modelId)
  )
}

function formatMetric(value?: number | string | null, suffix = ''): string {
  if (value === null || value === undefined || value === '') {
    return '—'
  }
  const numeric = typeof value === 'number' ? value : Number(value)
  if (Number.isFinite(numeric)) {
    return `${numeric.toLocaleString()}${suffix}`
  }
  return `${value}${suffix}`
}

function supportText(val?: string | boolean | null): string {
  if (val === 'supported' || val === true) return tr('supported')
  if (val === 'unsupported' || val === false) return tr('unsupported')
  return '—'
}

function findSummaryVM(modelId: string): CatalogModelVM | null {
  const summary = findSummary(modelId)
  if (!summary) return null
  return toCatalogModelVM(summary, detailsById.value[summary.id], {
    isZh: zhFlag.value,
    perspective: 'public'
  })
}

function formatModalitiesCell(modelId: string): string {
  const summary = findSummary(modelId)
  if (!summary) return '—'
  const labels = extractDisplayModalities(summary)
    .map((mod) => modalityLabel(mod, zhFlag.value))
    .filter(Boolean)
  if (!labels.length) return '—'
  return labels.join(zhFlag.value ? '、' : ', ')
}

function formatReasoningCell(row: PublicCompareRow): string {
  const summary = findSummary(row.model_id)
  const detail = summary ? detailsById.value[summary.id] : detailsById.value[row.model_id]
  const factValue = detail?.common_facts?.reasoning ?? detail?.model_facts?.[0]?.reasoning
  if (factValue === true || factValue === false) {
    return supportText(factValue)
  }
  const tokens = [
    ...(summary?.modalities ?? []),
    ...(summary?.actions ?? [])
  ].map((token) => String(token).trim().toLowerCase())
  if (tokens.some((token) => token.includes('reasoning') || token.includes('thinking'))) {
    return tr('supported')
  }
  return '—'
}

function formatPromptCachingCell(row: PublicCompareRow): string {
  const summary = findSummary(row.model_id)
  const detail = summary ? detailsById.value[summary.id] : detailsById.value[row.model_id]
  const factValue = detail?.common_facts?.prompt_caching ?? detail?.model_facts?.[0]?.prompt_caching
  if (factValue === true || factValue === false) {
    return supportText(factValue)
  }
  const hasCacheRate = detail?.additional_rates?.some((band) => {
    const k = String(band.kind ?? '').trim().toLowerCase()
    return k === 'cache_read' || k === 'cached_input' || k === 'cache_write' || k === 'cache_write_1h'
  })
  if (hasCacheRate) return tr('supported')
  const hasCachedQuoteComponent = row.quote?.components?.some((comp) => {
    const k = String(comp.kind ?? '').trim().toLowerCase()
    return k === 'cached_input' || k === 'cache_read' || k === 'cache_write'
  })
  if (hasCachedQuoteComponent) return tr('supported')
  return '—'
}

function buildClientScenarioBreakdown(row: PublicCompareRow) {
  const summary = findSummary(row.model_id)
  const vm = summary
    ? toCatalogModelVM(summary, detailsById.value[summary.id], {
        isZh: zhFlag.value,
        perspective: 'public'
      })
    : null
  if (!vm || !vm.billing.isEstimatable) {
    return calculateExactScenarioBreakdown({
      inputRate: null,
      outputRate: null,
      priceState: vm?.billing.isFree ? 'free' : 'unpriced',
      inputTokens: normalizedScenario.value.input_tokens,
      cachedInputTokens: normalizedScenario.value.cached_input_tokens,
      outputTokens: normalizedScenario.value.output_tokens,
      requests: normalizedScenario.value.requests,
      locale: activeLocaleCode.value
    })
  }
  return calculateExactScenarioBreakdown({
    inputRate: vm.billing.inputRate,
    outputRate: vm.billing.outputRate,
    priceState: vm.billing.isFree ? 'free' : 'priced',
    inputTokens: normalizedScenario.value.input_tokens,
    cachedInputTokens: normalizedScenario.value.cached_input_tokens,
    outputTokens: normalizedScenario.value.output_tokens,
    requests: normalizedScenario.value.requests,
    locale: activeLocaleCode.value
  })
}

function formatBreakdownKindLabel(kind: string, isZh: boolean): string {
  const key = kind.trim().toLowerCase()
  switch (key) {
    case 'input':
    case 'uncached_input':
    case 'input_tokens':
    case 'prompt':
      return isZh ? '输入' : 'Input'
    case 'cached_input':
    case 'cache_read':
    case 'cached_input_tokens':
      return isZh ? '缓存' : 'Cached'
    case 'cache_write':
    case 'cache_write_1h':
      return isZh ? '缓存写入' : 'Cache write'
    case 'output':
    case 'output_tokens':
    case 'completion':
      return isZh ? '输出' : 'Output'
    case 'reasoning':
    case 'reasoning_tokens':
      return isZh ? '推理' : 'Reasoning'
    case 'request':
    case 'requests':
    case 'per_request':
      return isZh ? '请求' : 'Requests'
    default:
      return isZh ? '其他' : 'Other'
  }
}

function formatQuoteCell(row: PublicCompareRow): string {
  const billingCopy = catalogCopy.value.billing
  const vm = findSummaryVM(row.model_id)
  if (row.quote) {
    if (row.quote.billing_state === 'error') {
      return billingCopy.error
    }
    if (row.quote.billing_state === 'conflict') {
      return billingCopy.varies
    }
    if (row.quote.billing_state === 'partial') {
      return billingCopy.partial
    }
    if (row.quote.billing_state === 'conditional') {
      return billingCopy.tiered
    }
    if (row.quote.state === 'unpriced') {
      return billingCopy.unpriced
    }
    if (row.quote.state === 'free') {
      return billingCopy.free
    }
    const charge = row.quote.estimated_charge
    if (charge) {
      const parsed = parseNonNegativeDecimal(charge.amount)
      if (parsed) {
        return formatExactRationalCurrency(parsed, charge.currency, {
          minDecimals: 2,
          maxDecimals: 4,
          locale: activeLocaleCode.value,
          groupThousands: true
        })
      }
      return charge.currency === 'USD' ? `$${charge.amount}` : `${charge.currency} ${charge.amount}`
    }
    return billingCopy.unpriced
  }
  if (vm?.billing.isError) return billingCopy.error
  if (vm?.billing.isGroupVarying) return billingCopy.varies
  if (vm?.billing.isFree) return billingCopy.free
  if (!vm?.billing.isEstimatable) return billingCopy.unpriced
  const local = buildClientScenarioBreakdown(row)
  if (local.state === 'estimated' || local.state === 'free') {
    return local.totalDisplay
  }
  return billingCopy.unpriced
}

function formatQuoteBreakdownSubline(row: PublicCompareRow): string | null {
  const vm = findSummaryVM(row.model_id)
  if (row.quote) {
    if (
      row.quote.billing_state === 'error' ||
      row.quote.billing_state === 'conflict' ||
      row.quote.billing_state === 'partial' ||
      row.quote.billing_state === 'conditional' ||
      row.quote.state === 'unpriced' ||
      row.quote.state === 'free'
    ) {
      return null
    }
    const components = row.quote.components
    if (!components?.length) return null
    const currency = row.quote.estimated_charge?.currency || 'USD'
    const parts = components.map((comp) => {
      const parsed = parseNonNegativeDecimal(comp.raw_amount)
      const money = parsed
        ? formatExactRationalCurrency(parsed, currency, {
            minDecimals: 2,
            maxDecimals: 4,
            locale: activeLocaleCode.value,
            groupThousands: true
          })
        : comp.raw_amount
      return `${formatBreakdownKindLabel(comp.kind, zhFlag.value)} ${money}`
    })
    return parts.join(' · ')
  }
  if (vm?.billing.isError || vm?.billing.isGroupVarying || !vm?.billing.isEstimatable) {
    return null
  }
  const local = buildClientScenarioBreakdown(row)
  if (local.state !== 'estimated') return null
  const parts = [
    `${zhFlag.value ? '输入' : 'Input'} ${local.uncachedInputCost}`,
    ...(normalizedScenario.value.cached_input_tokens !== '0'
      ? [`${zhFlag.value ? '缓存' : 'Cached'} ${local.cachedInputCost}`]
      : []),
    `${zhFlag.value ? '输出' : 'Output'} ${local.outputCost}`
  ]
  return parts.join(' · ')
}

interface CompareRowItem {
  key: string
  label: string
  tooltip?: string
  cellKind?: 'text' | 'vendor' | 'availability' | 'price_input' | 'price_output' | 'quote'
  values: string[]
  subValues?: Array<string | null>
}

interface CompareSection {
  id: string
  title: string
  rows: CompareRowItem[]
}

const comparisonSections = computed<CompareSection[]>(() => {
  const rows = result.value?.rows ?? []
  return [
    {
      id: 'capabilities',
      title: tr('secCapabilities'),
      rows: [
        {
          key: 'vendor',
          label: tr('rowVendor'),
          cellKind: 'vendor',
          values: rows.map((row) => findSummaryVM(row.model_id)?.vendorLabel || '—')
        },
        {
          key: 'availability',
          label: tr('rowAvailability'),
          cellKind: 'availability',
          values: rows.map((row) => findSummaryVM(row.model_id)?.availability.badge?.label || '—')
        },
        {
          key: 'modalities',
          label: tr('rowModalities'),
          values: rows.map((row) => formatModalitiesCell(row.model_id))
        },
        {
          key: 'context',
          label: tr('rowContext'),
          values: rows.map((row) =>
            formatContextTokens(findSummary(row.model_id)?.context_tokens)
          )
        },
        {
          key: 'tools',
          label: tr('rowTools'),
          values: rows.map((row) => supportText(row.capabilities?.tools))
        },
        {
          key: 'reasoning',
          label: tr('rowReasoning'),
          values: rows.map((row) => formatReasoningCell(row))
        },
        {
          key: 'prompt-caching',
          label: tr('rowPromptCaching'),
          values: rows.map((row) => formatPromptCachingCell(row))
        },
        {
          key: 'stream',
          label: tr('rowStream'),
          values: rows.map((row) => supportText(row.capabilities?.stream))
        }
      ]
    },
    {
      id: 'pricing',
      title: tr('secPricing'),
      rows: [
        {
          key: 'input-rate',
          label: tr('rowInputRate'),
          cellKind: 'price_input',
          values: rows.map((row) => findSummaryVM(row.model_id)?.billing.inputDisplay ?? '—')
        },
        {
          key: 'output-rate',
          label: tr('rowOutputRate'),
          cellKind: 'price_output',
          values: rows.map((row) => findSummaryVM(row.model_id)?.billing.outputDisplay ?? '—')
        },
        {
          key: 'scenario-quote',
          label: tr('rowScenarioQuote'),
          tooltip: tr('rowScenarioQuoteTooltip'),
          cellKind: 'quote',
          values: rows.map((row) => formatQuoteCell(row)),
          subValues: rows.map((row) => formatQuoteBreakdownSubline(row))
        }
      ]
    },
    {
      id: 'telemetry',
      title: tr('secTelemetry'),
      rows: [
        {
          key: 'success-rate',
          label: tr('rowSuccessRate'),
          values: rows.map(({ metrics }) =>
            metrics?.success_rate == null ? '—' : `${(metrics.success_rate * 100).toFixed(2)}%`
          )
        },
        {
          key: 'ttft',
          label: tr('rowTtft'),
          tooltip: tr('rowTtftTooltip'),
          values: rows.map(({ metrics }) => formatMetric(metrics?.ttft_p50_ms, ' ms'))
        },
        {
          key: 'throughput',
          label: tr('rowThroughput'),
          tooltip: tr('rowThroughputTooltip'),
          values: rows.map(({ metrics }) =>
            metrics?.output_tokens_per_second == null
              ? '—'
              : `${metrics.output_tokens_per_second.toFixed(1)} t/s`
          )
        }
      ]
    }
  ]
})

function mergeCatalogOptions(items: PublicModelSummary[]): void {
  const byId = new Map<string, PublicModelSummary>()
  for (const item of options.value) {
    byId.set(item.id, item)
  }
  for (const item of items) {
    byId.set(item.id, item)
  }
  options.value = [...byId.values()]
}

async function hydrateMissingSelectedOptions(includeDetails = false): Promise<void> {
  const missing = selected.value.filter((token) => {
    const summary = findSummary(token)
    return !summary || (includeDetails && !detailsById.value[summary.id])
  })
  if (!missing.length) return
  const results = await Promise.allSettled(missing.map((token) => getPublicModel(token)))
  const hydrated: PublicModelSummary[] = []
  for (const settled of results) {
    if (settled.status !== 'fulfilled' || !settled.value?.model) continue
    detailsById.value[settled.value.model.id] = settled.value
    hydrated.push(settled.value.model)
  }
  if (hydrated.length) {
    mergeCatalogOptions(hydrated)
  }
}

async function loadMoreOptions(): Promise<void> {
  if (loadingOptions.value || loadingMoreOptions.value || !optionsNextCursor.value) return
  loadingMoreOptions.value = true
  try {
    const page = await listPublicModels({
      limit: 100,
      sort: 'availability',
      cursor: optionsNextCursor.value
    })
    mergeCatalogOptions(page.items ?? [])
    optionsNextCursor.value = page.next_cursor ?? null
    normalizeSelectedWithCatalog()
  } catch {
    // Preserve loaded options; user can retry or use search filter.
  } finally {
    loadingMoreOptions.value = false
  }
}

async function loadOptions(): Promise<void> {
  loadingOptions.value = true
  optionsError.value = null
  try {
    const page = await listPublicModels({ limit: 100, sort: 'availability' })
    options.value = page.items ?? []
    optionsNextCursor.value = page.next_cursor ?? null
  } catch (err) {
    optionsError.value = err
    return
  } finally {
    loadingOptions.value = false
  }
  await hydrateMissingSelectedOptions()
  normalizeSelectedWithCatalog()
  if (canCompare.value) void run()
}

onMounted(() => {
  syncFromQuery()
  void loadOptions()
  if (typeof document !== 'undefined') {
    document.addEventListener('pointerdown', onDocumentPointerDown, true)
    document.addEventListener('keydown', onDocumentKeydown)
  }
})

onBeforeUnmount(() => {
  clearScenarioDebounce()
  if (typeof document !== 'undefined') {
    document.removeEventListener('pointerdown', onDocumentPointerDown, true)
    document.removeEventListener('keydown', onDocumentKeydown)
  }
})
</script>

<template>
  <PublicShell>
    <header class="flex flex-wrap items-end justify-between gap-4 border-b border-oh-default pb-6">
      <div>
        <p class="font-mono text-xs uppercase tracking-[0.18em] text-oh-muted">
          {{ tr('eyebrow') }}
        </p>
        <h1 class="mt-3 text-3xl font-semibold tracking-tight text-oh-primary">
          {{ tr('title') }}
        </h1>
        <p class="mt-2 max-w-[65ch] text-sm text-oh-secondary">
          {{ tr('subtitle') }}
        </p>
      </div>
      <RouterLink
        to="/model-plaza"
        class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3.5 text-xs font-medium text-oh-secondary hover:border-oh-strong hover:text-oh-primary"
      >
        {{ tr('backToPlaza') }}
      </RouterLink>
    </header>

    <Skeleton v-if="loadingOptions" class="py-4" :lines="6" :label="tr('loadingCatalog')" />
    <ErrorState
      v-else-if="optionsError"
      :title="tr('loadOptionsError')"
      :message="zhFlag ? '请稍后重试。' : 'Please try again in a moment.'"
      :retry-label="tr('retry')"
      @retry="loadOptions"
    />
    <EmptyState
      v-else-if="!options.length"
      :title="tr('emptyCatalogTitle')"
      :description="tr('emptyCatalogDesc')"
    />
    <template v-else>
      <section ref="slotsContainerRef" class="py-5" data-testid="compare-model-slots">
        <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-3">
            <button
              v-if="selected.length > 0"
              type="button"
              data-testid="compare-clear-all"
              class="oh-focus-ring text-xs font-medium text-oh-muted hover:text-oh-primary hover:underline"
              @click="clearAllSelections"
            >
              {{ tr('clearSelection') }}
            </button>
          </div>
          <Button
            v-if="optionsNextCursor"
            variant="secondary"
            size="xs"
            :loading="loadingMoreOptions"
            @click="loadMoreOptions"
          >
            {{ tr('loadMoreCandidates') }}
          </Button>
        </div>

        <div class="grid gap-3 md:grid-cols-3">
          <div
            v-for="slotIndex in SLOT_INDICES"
            :key="slotIndex"
            class="relative rounded-oh-md border border-oh-default bg-oh-surface p-3.5"
            :data-testid="`compare-slot-${slotIndex}`"
          >
            <template v-if="selected[slotIndex]">
              <div class="flex items-start justify-between gap-2">
                <div class="min-w-0 flex-1">
                  <div class="flex items-center gap-2">
                    <span
                      class="h-2 w-2 shrink-0 rounded-full"
                      :class="availabilityDotClass(findSummary(selected[slotIndex]))"
                      aria-hidden="true"
                    />
                    <VendorIcon
                      v-if="findSummary(selected[slotIndex]) && resolveCatalogModelVendor(findSummary(selected[slotIndex])!)"
                      :vendor="resolveCatalogModelVendor(findSummary(selected[slotIndex])!)"
                      size="xs"
                    />
                    <span class="truncate text-sm font-medium text-oh-primary">
                      {{
                        findSummary(selected[slotIndex])?.display_name ||
                        findSummary(selected[slotIndex])?.model ||
                        selected[slotIndex]
                      }}
                    </span>
                  </div>
                  <p class="mt-1 truncate font-mono text-[11px] text-oh-muted">
                    {{ findSummary(selected[slotIndex])?.model || selected[slotIndex] }}
                  </p>
                </div>
                <button
                  type="button"
                  :aria-label="tr('removeModelAria')"
                  class="oh-focus-ring rounded-oh-xs p-1 text-oh-muted transition-colors hover:bg-oh-hover hover:text-oh-primary"
                  @click="removeSlotModel(slotIndex)"
                >
                  <svg class="h-3.5 w-3.5" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">
                    <path stroke-linecap="round" d="M4 4l8 8M12 4l-8 8" />
                  </svg>
                </button>
              </div>
            </template>

            <template v-else>
              <div class="mb-1.5 flex items-center justify-between text-[11px] text-oh-muted">
                <span class="font-medium">{{ `${tr('slotLabel')} ${slotIndex + 1}` }}</span>
                <span v-if="slotIndex === 2">{{ tr('slotOptional') }}</span>
              </div>
              <input
                v-model="slotQueries[slotIndex]"
                type="search"
                :placeholder="tr('filterPlaceholder')"
                class="oh-focus-ring h-9 w-full rounded-oh-sm border border-oh-default bg-oh-canvas px-2.5 text-xs text-oh-primary placeholder:text-oh-muted"
                @focus="openSlotIndex = slotIndex"
                @input="openSlotIndex = slotIndex"
              />

              <div
                v-if="openSlotIndex === slotIndex"
                class="mt-2 max-h-56 overflow-y-auto rounded-oh-sm border border-oh-default bg-oh-canvas py-1 shadow-sm"
              >
                <button
                  v-for="option in filterCandidates(slotQueries[slotIndex])"
                  :key="option.id"
                  type="button"
                  :disabled="selected.includes(option.id)"
                  class="oh-focus-ring flex w-full items-center justify-between gap-2 px-2.5 py-2 text-left text-xs transition-colors hover:bg-oh-hover disabled:cursor-not-allowed disabled:opacity-50"
                  @click="selectModelForSlot(slotIndex, option.id)"
                >
                  <span class="flex min-w-0 items-center gap-2">
                    <span
                      class="h-2 w-2 shrink-0 rounded-full"
                      :class="availabilityDotClass(option)"
                      aria-hidden="true"
                    />
                    <VendorIcon
                      v-if="resolveCatalogModelVendor(option)"
                      :vendor="resolveCatalogModelVendor(option)"
                      size="xs"
                    />
                    <span class="min-w-0">
                      <span class="block truncate font-medium text-oh-primary">
                        {{ option.display_name || option.model }}
                      </span>
                      <span class="block truncate font-mono text-[11px] text-oh-muted">
                        {{ option.model }}
                      </span>
                    </span>
                  </span>
                  <span
                    v-if="selected.includes(option.id)"
                    class="shrink-0 font-mono text-[10px] text-oh-muted"
                  >
                    {{ tr('alreadySelected') }}
                  </span>
                </button>
                <p
                  v-if="filterCandidates(slotQueries[slotIndex]).length === 0"
                  class="px-3 py-2 text-xs text-oh-muted"
                >
                  {{ tr('noMatchingModels') }}
                </p>
              </div>
            </template>
          </div>
        </div>
      </section>

      <section
        data-testid="compare-scenario-panel"
        class="mb-6 rounded-oh-md border border-oh-default bg-oh-surface p-4 sm:p-5"
      >
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-oh-subtle pb-3.5">
          <h2 class="text-sm font-semibold text-oh-primary">
            {{ tr('scenarioTitle') }}
          </h2>
          <div class="flex flex-wrap items-center gap-1.5">
            <button
              v-for="preset in scenarioPresets"
              :key="preset.id"
              type="button"
              :data-testid="`scenario-preset-${preset.id}`"
              class="oh-focus-ring rounded-full border border-oh-default bg-oh-subtle px-2.5 py-1 font-mono text-[11px] text-oh-secondary transition-colors hover:border-oh-strong hover:text-oh-primary"
              @click="applyScenarioPreset(preset)"
            >
              {{ preset.label }}
            </button>
          </div>
        </div>

        <div class="mt-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <label class="flex flex-col gap-1 text-xs text-oh-secondary">
            <span>{{ tr('inputTokensLabel') }}</span>
            <input
              v-model="scenarioInputTokens"
              data-testid="scenario-input-tokens"
              type="number"
              min="0"
              step="1000"
              class="oh-focus-ring h-9 rounded-oh-sm border border-oh-default bg-oh-canvas px-2.5 font-mono text-xs tabular-nums text-oh-primary"
            />
          </label>

          <label class="flex flex-col gap-1 text-xs text-oh-secondary">
            <span class="inline-flex items-center">
              <span>{{ tr('cachedTokensLabel') }}</span>
              <HelpTooltip :content="tr('cachedTokensTooltip')" />
            </span>
            <input
              v-model="scenarioCachedTokens"
              data-testid="scenario-cached-tokens"
              type="number"
              min="0"
              step="500"
              class="oh-focus-ring h-9 rounded-oh-sm border border-oh-default bg-oh-canvas px-2.5 font-mono text-xs tabular-nums text-oh-primary"
            />
          </label>

          <label class="flex flex-col gap-1 text-xs text-oh-secondary">
            <span>{{ tr('outputTokensLabel') }}</span>
            <input
              v-model="scenarioOutputTokens"
              data-testid="scenario-output-tokens"
              type="number"
              min="0"
              step="500"
              class="oh-focus-ring h-9 rounded-oh-sm border border-oh-default bg-oh-canvas px-2.5 font-mono text-xs tabular-nums text-oh-primary"
            />
          </label>

          <label class="flex flex-col gap-1 text-xs text-oh-secondary">
            <span>{{ tr('requestCountLabel') }}</span>
            <input
              v-model="scenarioRequestCount"
              data-testid="scenario-request-count"
              type="number"
              min="1"
              step="10"
              class="oh-focus-ring h-9 rounded-oh-sm border border-oh-default bg-oh-canvas px-2.5 font-mono text-xs tabular-nums text-oh-primary"
            />
          </label>
        </div>

        <p
          v-if="cachedWasClamped"
          class="mt-3 text-xs text-[var(--oh-warn-fg)]"
        >
          {{ tr('cachedClampedHint') }}
        </p>
      </section>

      <Skeleton v-if="loading" class="py-4" :lines="6" :label="tr('loadingComparison')" />
      <ErrorState
        v-else-if="error"
        :title="tr('comparisonFailed')"
        :message="zhFlag ? '请稍后重试。' : 'Please try again in a moment.'"
        :retry-label="tr('retry')"
        @retry="run"
      />

      <div
        v-else-if="result?.rows.length"
        data-testid="compare-results-table"
        class="oh-focus-ring overflow-x-auto rounded-oh-md border border-oh-default bg-oh-surface"
        tabindex="0"
        role="region"
        :aria-label="tr('tableAria')"
      >
        <table class="w-full min-w-[680px] table-fixed border-collapse text-sm">
          <thead>
            <tr class="border-b border-oh-default bg-oh-subtle text-left text-xs text-oh-muted">
              <th class="w-56 px-4 py-3 font-mono text-[11px] uppercase tracking-wider">
                {{ tr('colDimension') }}
              </th>
              <th
                v-for="row in result.rows"
                :key="row.model_id"
                class="px-4 py-3 text-right align-top"
              >
                <div class="flex flex-col items-end gap-1">
                  <RouterLink
                    :to="`/model-plaza/${encodeURIComponent(row.model_id)}`"
                    class="oh-focus-ring break-words text-sm font-semibold text-oh-primary hover:text-oh-accent-text"
                  >
                    {{ findSummary(row.model_id)?.display_name || findSummary(row.model_id)?.model || row.model_id }}
                  </RouterLink>
                  <span
                    v-if="findSummary(row.model_id)?.model"
                    class="inline-flex max-w-full items-center gap-1 font-mono text-[11px] font-normal text-oh-muted"
                  >
                    <span class="truncate">{{ findSummary(row.model_id)!.model }}</span>
                    <CopyButton
                      :value="findSummary(row.model_id)!.model"
                      variant="inline"
                      size="xs"
                      icon-only
                      :aria-label="tr('copyModelIdAria')"
                    />
                  </span>
                </div>
              </th>
            </tr>
          </thead>
          <tbody v-for="section in comparisonSections" :key="section.id">
            <tr class="border-y border-oh-default bg-oh-subtle/70">
              <th
                :colspan="result.rows.length + 1"
                scope="colgroup"
                class="px-4 py-2 text-left font-mono text-[11px] font-semibold uppercase tracking-wider text-oh-accent-text"
              >
                {{ section.title }}
              </th>
            </tr>
            <tr
              v-for="metric in section.rows"
              :key="metric.key"
              :data-metric-key="metric.key"
              class="border-b border-oh-subtle last:border-0 hover:bg-oh-hover"
            >
              <td class="px-4 py-2.5 text-xs text-oh-secondary">
                <span class="inline-flex items-center">
                  <span>{{ metric.label }}</span>
                  <HelpTooltip v-if="metric.tooltip" :content="metric.tooltip" />
                </span>
              </td>
              <td
                v-for="(value, index) in metric.values"
                :key="index"
                class="break-words px-4 py-2.5 text-right font-mono text-xs tabular-nums text-oh-primary"
              >
                <template v-if="metric.cellKind === 'vendor'">
                  <span class="inline-flex items-center justify-end gap-1.5" data-testid="compare-vendor-cell">
                    <VendorIcon
                      v-if="findSummaryVM(result.rows[index].model_id)?.vendor"
                      :vendor="findSummaryVM(result.rows[index].model_id)!.vendor"
                      size="xs"
                    />
                    <span>{{ value }}</span>
                  </span>
                </template>
                <template v-else-if="metric.cellKind === 'availability'">
                  <ModelStatusBadge
                    v-if="findSummaryVM(result.rows[index].model_id)?.availability.badge"
                    :badge="findSummaryVM(result.rows[index].model_id)!.availability.badge"
                  />
                  <span v-else class="text-oh-muted">{{ value }}</span>
                </template>
                <template v-else-if="metric.cellKind === 'price_input' && findSummaryVM(result.rows[index].model_id)">
                  <ModelPriceCell
                    :billing="findSummaryVM(result.rows[index].model_id)!.billing"
                    kind="input"
                    :is-zh="zhFlag"
                    :detail-to="`/model-plaza/${encodeURIComponent(result.rows[index].model_id)}`"
                    @retry="run"
                  />
                </template>
                <template v-else-if="metric.cellKind === 'price_output' && findSummaryVM(result.rows[index].model_id)">
                  <ModelPriceCell
                    :billing="findSummaryVM(result.rows[index].model_id)!.billing"
                    kind="output"
                    :is-zh="zhFlag"
                    :detail-to="`/model-plaza/${encodeURIComponent(result.rows[index].model_id)}`"
                    @retry="run"
                  />
                </template>
                <template
                  v-else-if="
                    metric.cellKind === 'quote' &&
                    result.rows[index].quote?.billing_state === 'error'
                  "
                >
                  <span class="inline-flex items-center justify-end gap-1.5">
                    <Badge tone="warning" size="xs" variant="subtle">{{ value }}</Badge>
                    <button
                      type="button"
                      data-testid="compare-quote-retry"
                      class="oh-focus-ring rounded-oh-xs font-mono text-[11px] font-medium text-oh-accent-text underline-offset-2 hover:underline"
                      @click="run"
                    >
                      {{ catalogCopy.billing.retryPricing }}
                    </button>
                  </span>
                </template>
                <template v-else-if="metric.cellKind === 'quote'">
                  <div>{{ value }}</div>
                  <div
                    v-if="metric.subValues?.[index]"
                    class="mt-0.5 text-[11px] font-normal text-oh-muted"
                  >
                    {{ metric.subValues[index] }}
                  </div>
                </template>
                <template v-else>
                  {{ value }}
                </template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <EmptyState
        v-else
        :title="result ? tr('emptyResultTitle') : tr('selectPromptTitle')"
        :description="result ? undefined : tr('selectPromptDesc')"
      />
    </template>
  </PublicShell>
</template>
