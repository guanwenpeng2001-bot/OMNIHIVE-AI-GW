<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import PublicShell from '@/components/layout/PublicShell.vue'
import CatalogFilterBar from '@/components/catalog/CatalogFilterBar.vue'
import ModelPriceCell from '@/components/catalog/ModelPriceCell.vue'
import ModelStatusBadge from '@/components/catalog/ModelStatusBadge.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import VendorIcon from '@/components/common/VendorIcon.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import CopyButton from '@/components/ui/CopyButton.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import ErrorState from '@/components/ui/ErrorState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useCatalogBrowser } from '@/composables/useCatalogBrowser'
import {
  formatCompareBarCounter,
  formatCompareBarCta,
  getCatalogCopy
} from '@/features/catalog/copy'
import { modalityLabel, modalityTone } from '@/features/catalog/statusPresentation'
import type { CatalogModelVM } from '@/features/catalog/viewModel'
import {
  addRationals,
  currencyPrefixFor,
  formatExactRationalCurrency,
  parseNonNegativeDecimal,
  reduceRational,
  scaleRateToPerMillion,
  type ExactRational
} from '@/features/shared/pricePresentation'
import { extractApiErrorMessage } from '@/utils/apiError'

const { locale } = useI18n()
const isZh = computed(() => String(locale?.value ?? '').startsWith('zh'))
const copy = computed(() => getCatalogCopy(isZh.value))
const authStore = useAuthStore()
const filterBarRef = ref<InstanceType<typeof CatalogFilterBar> | null>(null)

const {
  MAX_SNAPSHOT_RESET_ATTEMPTS,
  displayedViewModels,
  nextCursor,
  loading,
  loadingMore,
  error,
  paginationError,
  paginationSnapshotExpired,
  snapshotResetAttempts,
  query,
  sort,
  availabilityState,
  billingFilter,
  activeModalityPill,
  viewMode,
  selectedActions,
  selectedProtocols,
  selectedRegions,
  selectedRetentions,
  vendors,
  vendorOptions,
  compareIds,
  compareSet,
  activeFilters,
  loadPersistedBrowserState,
  load,
  retryPagination,
  toggleFilterByKey,
  selectAvailabilityState,
  selectBillingFilter,
  selectModalityPill,
  setSort,
  setViewMode,
  submitSearch,
  resetFilters,
  clearAllFiltersIncludingAvailability,
  toggleCompare,
  clearCompare,
  compareLabel
} = useCatalogBrowser({
  isZh,
  defaultSort: 'price_input',
  defaultAvailability: 'live',
  pageLimit: 100
})

const estimatorModelId = ref('')
const estimatorInputMillions = ref(10)
const estimatorOutputMillions = ref(3)
const estimatorRunsPerMonth = ref(30)

const estimatorPresets = computed(() => [
  {
    id: 'starter',
    label: isZh.value ? '原型验证' : 'Prototype',
    inputM: 1,
    outputM: 0.5,
    runs: 30
  },
  {
    id: 'team',
    label: isZh.value ? '团队日常' : 'Team',
    inputM: 10,
    outputM: 3,
    runs: 30
  },
  {
    id: 'production',
    label: isZh.value ? '生产环境' : 'Production',
    inputM: 50,
    outputM: 15,
    runs: 30
  }
])

interface BillingModeHighlight {
  text: string
  tooltip?: string
  tooltipLabel?: string
}

interface BillingModeCard {
  id: string
  badge: string
  tone: 'info' | 'accent' | 'success'
  title: string
  titleTooltip?: string
  summary: string
  highlights: BillingModeHighlight[]
}

const billingModeCards = computed<BillingModeCard[]>(() => [
  {
    id: 'payg',
    badge: isZh.value ? '按量计费' : 'Pay as you go',
    tone: 'info',
    title: isZh.value ? '按量计费' : 'Pay as you go',
    summary: isZh.value
      ? '按实际输入与输出 Token 用量计费，无最低消费，用多少付多少。'
      : 'Pay only for the input and output tokens you use, with no minimum commitment.',
    highlights: isZh.value
      ? [
          { text: '每次调用均提供清晰费用明细' },
          { text: '支持为项目与 API 密钥设置消费上限' },
          { text: '适合原型验证与弹性业务流量' }
        ]
      : [
          { text: 'Detailed cost breakdown for every request' },
          { text: 'Spend limits per project and API key' },
          { text: 'Flexible for prototyping and variable traffic' }
        ]
  },
  {
    id: 'subscription',
    badge: isZh.value ? '订阅制' : 'Subscription',
    tone: 'accent',
    title: isZh.value ? '订阅套餐' : 'Subscription Plans',
    summary: isZh.value
      ? '按月或按周期购买固定额度，享阶梯折扣，轻松锁定团队预算。'
      : 'Predictable monthly or recurring quotas with volume discounts for steady team usage.',
    highlights: isZh.value
      ? [
          { text: '适配 Claude Code、Codex CLI、Cursor 等高频开发场景' },
          {
            text: '支持滚动周期额度刷新与多套餐叠加',
            tooltip: '套餐额度按滚动周期（如每 5 小时、每日或每周）自动刷新，保障团队持续使用。',
            tooltipLabel: '滚动周期额度说明'
          },
          { text: '支持兑换码激活与在线自助续订' }
        ]
      : [
          { text: 'Ideal for Claude Code, Codex CLI, and Cursor workflows' },
          {
            text: 'Rolling quota refreshes with stackable plans',
            tooltip: 'Quotas refresh automatically on a rolling schedule (e.g., every 5 hours, daily, or weekly) for steady team usage.',
            tooltipLabel: 'Rolling quotas help'
          },
          { text: 'Supports redemption codes and self-serve billing' }
        ]
  },
  {
    id: 'byok',
    badge: isZh.value ? '自带密钥' : 'BYOK',
    tone: 'success',
    title: isZh.value ? '自带厂商密钥 (BYOK)' : 'Bring Your Own Key (BYOK)',
    titleTooltip: isZh.value
      ? '接入您已有的模型厂商 API 密钥，通过 OmniHive 统一调用并管理用量，模型费用直接结算至您的厂商账户。'
      : 'Use your existing provider API keys through OmniHive for unified access and usage tracking; model usage is billed directly by your provider.',
    summary: isZh.value
      ? '接入您自己的模型厂商 API 密钥，使用统一接口、用量统计与故障切换。'
      : 'Connect your own provider API keys while getting a unified API, usage analytics, and automatic failover.',
    highlights: isZh.value
      ? [
          { text: '模型费用直接结算至您的厂商账户' },
          { text: '工作空间独立加密管理密钥与权限' },
          { text: '支持数据区域与零留存合规设置' }
        ]
      : [
          { text: 'Model usage is billed directly by your provider' },
          { text: 'Encrypted workspace-level key isolation and access control' },
          { text: 'Supports regional compliance and zero-data-retention policies' }
        ]
  }
])

function visibleModalities(vm: CatalogModelVM): string[] {
  return vm.displayModalities.filter((mod) => Boolean(modalityLabel(mod, isZh.value))).slice(0, 4)
}

const estimatableModels = computed(() =>
  displayedViewModels.value.filter(
    (vm) =>
      vm.billing.isEstimatable &&
      (vm.billing.isFree ||
        scaleRateToPerMillion(vm.billing.inputRate) !== null ||
        scaleRateToPerMillion(vm.billing.outputRate) !== null)
  )
)

watch(
  estimatableModels,
  (list) => {
    if (!list.length) return
    if (!list.some((vm) => vm.id === estimatorModelId.value)) {
      const firstPriced = list.find((vm) => !vm.billing.isFree) ?? list[0]
      estimatorModelId.value = firstPriced.id
    }
  },
  { immediate: true }
)

const selectedEstimatorModel = computed(
  () => estimatableModels.value.find((vm) => vm.id === estimatorModelId.value) ?? null
)

const sanitizedInputMillions = computed(() => {
  const numeric = Number(estimatorInputMillions.value)
  return Number.isFinite(numeric) && numeric >= 0 ? numeric : 0
})

const sanitizedOutputMillions = computed(() => {
  const numeric = Number(estimatorOutputMillions.value)
  return Number.isFinite(numeric) && numeric >= 0 ? numeric : 0
})

const sanitizedRunsPerMonth = computed(() => {
  const numeric = Number(estimatorRunsPerMonth.value)
  return Number.isFinite(numeric) && numeric >= 1 ? Math.min(365, Math.round(numeric)) : 1
})

const estimatorBreakdown = computed(() => {
  const target = selectedEstimatorModel.value
  const zeroRational: ExactRational = { num: 0n, den: 1n }
  if (!target) {
    return {
      state: 'unpriced' as const,
      currency: 'USD',
      currencyPrefix: '$',
      isFree: false,
      inputCost: zeroRational,
      outputCost: zeroRational,
      singleTotal: zeroRational,
      monthlyTotal: zeroRational
    }
  }
  const currency =
    target.billing.inputRate?.currency || target.billing.outputRate?.currency || 'USD'
  const currencyPrefix = currencyPrefixFor(currency)
  if (target.billing.isFree) {
    return {
      state: 'free' as const,
      currency,
      currencyPrefix,
      isFree: true,
      inputCost: zeroRational,
      outputCost: zeroRational,
      singleTotal: zeroRational,
      monthlyTotal: zeroRational
    }
  }
  if (!target.billing.isEstimatable || target.billing.isError || target.billing.isGroupVarying) {
    return {
      state: 'unpriced' as const,
      currency,
      currencyPrefix,
      isFree: false,
      inputCost: zeroRational,
      outputCost: zeroRational,
      singleTotal: zeroRational,
      monthlyTotal: zeroRational
    }
  }
  const inputMillions = parseNonNegativeDecimal(sanitizedInputMillions.value) ?? zeroRational
  const outputMillions = parseNonNegativeDecimal(sanitizedOutputMillions.value) ?? zeroRational
  const inputScaledRaw = scaleRateToPerMillion(target.billing.inputRate)
  const outputScaledRaw = scaleRateToPerMillion(target.billing.outputRate)
  const activeCurrencies = new Set<string>()
  if (inputMillions.num > 0n && inputScaledRaw?.currency) {
    activeCurrencies.add(inputScaledRaw.currency.trim().toUpperCase())
  }
  if (outputMillions.num > 0n && outputScaledRaw?.currency) {
    activeCurrencies.add(outputScaledRaw.currency.trim().toUpperCase())
  }
  const missingRequiredRate =
    (inputMillions.num > 0n && !inputScaledRaw) ||
    (outputMillions.num > 0n && !outputScaledRaw) ||
    (inputMillions.num === 0n && outputMillions.num === 0n && !inputScaledRaw && !outputScaledRaw) ||
    activeCurrencies.size > 1
  if (missingRequiredRate) {
    return {
      state: 'unpriced' as const,
      currency,
      currencyPrefix,
      isFree: false,
      inputCost: zeroRational,
      outputCost: zeroRational,
      singleTotal: zeroRational,
      monthlyTotal: zeroRational
    }
  }
  const inputScaled = inputScaledRaw ?? { ...zeroRational, currency }
  const outputScaled = outputScaledRaw ?? { ...zeroRational, currency }
  const inputCost = reduceRational(
    inputMillions.num * inputScaled.num,
    inputMillions.den * inputScaled.den
  )
  const outputCost = reduceRational(
    outputMillions.num * outputScaled.num,
    outputMillions.den * outputScaled.den
  )
  const singleTotal = addRationals(inputCost, outputCost)
  const monthlyTotal = reduceRational(
    singleTotal.num * BigInt(sanitizedRunsPerMonth.value),
    singleTotal.den
  )
  return {
    state: 'estimated' as const,
    currency,
    currencyPrefix,
    isFree: false,
    inputCost,
    outputCost,
    singleTotal,
    monthlyTotal
  }
})

function formatMoneyAmount(value: ExactRational): string {
  return formatExactRationalCurrency(value, estimatorBreakdown.value.currency, {
    minDecimals: 2,
    maxDecimals: 4,
    zeroAsFree: false,
    groupThousands: true
  })
}

function applyEstimatorPreset(preset: { inputM: number; outputM: number; runs: number }): void {
  estimatorInputMillions.value = preset.inputM
  estimatorOutputMillions.value = preset.outputM
  estimatorRunsPerMonth.value = preset.runs
}

function handleToggleFilter(
  kind: 'modality' | 'protocol' | 'vendor' | 'region' | 'retention',
  value: string
): void {
  toggleFilterByKey(kind, value)
}

function handleEmptyClearFilters(): void {
  if (
    query.value.trim() ||
    billingFilter.value !== 'all' ||
    activeModalityPill.value !== 'all' ||
    vendors.value.length > 0 ||
    selectedActions.value.length > 0 ||
    selectedProtocols.value.length > 0 ||
    selectedRegions.value.length > 0 ||
    selectedRetentions.value.length > 0
  ) {
    resetFilters()
    return
  }
  clearAllFiltersIncludingAvailability()
}

function handleShortcut(event: KeyboardEvent): void {
  if (event.defaultPrevented) return
  if (!event.metaKey && !event.ctrlKey && !event.altKey && event.key === '/') {
    const activeEl = document.activeElement as HTMLElement | null
    const tag = activeEl?.tagName
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || activeEl?.isContentEditable) {
      return
    }
    event.preventDefault()
    filterBarRef.value?.focusSearch()
  }
}

onMounted(() => {
  loadPersistedBrowserState()
  if (typeof window !== 'undefined') {
    window.addEventListener('keydown', handleShortcut)
  }
  void load(true)
})

onBeforeUnmount(() => {
  if (typeof window !== 'undefined') {
    window.removeEventListener('keydown', handleShortcut)
  }
})
</script>

<template>
  <PublicShell>
    <header class="flex flex-wrap items-end justify-between gap-4 border-b border-oh-default pb-6">
      <div class="min-w-0">
        <p class="font-mono text-xs uppercase tracking-[0.18em] text-oh-muted">
          {{ isZh ? '模型定价' : 'PRICING' }}
        </p>
        <h1 class="mt-3 text-3xl font-semibold tracking-tight text-oh-primary sm:text-4xl">
          {{ isZh ? '定价方案' : 'Pricing' }}
        </h1>
        <p class="mt-2 max-w-[68ch] text-sm text-oh-secondary">
          {{
            isZh
              ? '按每百万 Token 清晰计价，支持按量付费、订阅套餐与自带密钥。'
              : 'Simple per-million-token pricing across all supported models. Pay as you go, subscribe, or bring your own keys.'
          }}
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <RouterLink
          :to="
            compareIds.length
              ? { path: '/model-plaza/compare', query: { ids: compareIds.join(',') } }
              : '/model-plaza/compare'
          "
          class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3.5 text-xs font-medium text-oh-primary hover:border-oh-strong hover:bg-oh-hover"
        >
          {{
            compareIds.length
              ? (isZh ? `对比 (${compareIds.length})` : `Compare (${compareIds.length})`)
              : (isZh ? '对比模型' : 'Compare models')
          }}
        </RouterLink>
        <RouterLink
          to="/model-plaza"
          class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3.5 text-xs font-medium text-oh-secondary hover:border-oh-strong hover:text-oh-primary"
        >
          {{ isZh ? '浏览模型广场' : 'Browse models' }}
        </RouterLink>
        <RouterLink
          :to="authStore.isAuthenticated ? '/purchase' : '/register'"
          class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md bg-[var(--oh-accent,#f59e0b)] px-4 text-xs font-semibold text-slate-950 hover:opacity-90"
        >
          {{ authStore.isAuthenticated ? (isZh ? '充值 / 购买套餐' : 'Top up') : (isZh ? '免费注册' : 'Get started') }}
        </RouterLink>
      </div>
    </header>

    <section class="grid gap-4 py-6 lg:grid-cols-3" :aria-label="isZh ? '计费模式对比' : 'Billing modes'">
      <article
        v-for="card in billingModeCards"
        :key="card.id"
        class="flex min-w-0 flex-col justify-between rounded-oh-md border border-oh-default bg-oh-surface p-5"
      >
        <div>
          <Badge :tone="card.tone" size="xs" variant="subtle">{{ card.badge }}</Badge>
          <h2 class="mt-3 flex items-center gap-1.5 text-base font-semibold text-oh-primary">
            <span>{{ card.title }}</span>
            <HelpTooltip
              v-if="card.titleTooltip"
              :content="card.titleTooltip"
              :aria-label="card.title"
            />
          </h2>
          <p class="mt-2 text-xs leading-relaxed text-oh-secondary">{{ card.summary }}</p>
        </div>
        <ul class="mt-4 space-y-1.5 border-t border-oh-subtle pt-3 text-xs text-oh-secondary">
          <li v-for="point in card.highlights" :key="point.text" class="flex items-start gap-2">
            <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--oh-accent,#f59e0b)]" />
            <span class="inline-flex flex-wrap items-center gap-1">
              <span>{{ point.text }}</span>
              <HelpTooltip
                v-if="point.tooltip"
                :content="point.tooltip"
                :aria-label="point.tooltipLabel || point.text"
              />
            </span>
          </li>
        </ul>
      </article>
    </section>

    <section
      class="min-w-0 max-w-full rounded-oh-md border border-oh-default bg-oh-surface p-5"
      data-testid="pricing-estimator"
      :aria-label="isZh ? '月度费用估算' : 'Monthly Cost Estimator'"
    >
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-oh-subtle pb-4">
        <div>
          <p class="font-mono text-[11px] uppercase tracking-wider text-oh-muted">
            {{ isZh ? '成本估算' : 'COST ESTIMATOR' }}
          </p>
          <h2 class="mt-1 text-base font-semibold text-oh-primary">
            {{ isZh ? '月度费用估算' : 'Monthly Cost Estimator' }}
          </h2>
        </div>
        <div class="flex flex-wrap items-center gap-1.5">
          <span class="mr-1 font-mono text-[11px] text-oh-muted">
            {{ isZh ? '预设场景：' : 'Presets:' }}
          </span>
          <button
            v-for="preset in estimatorPresets"
            :key="preset.id"
            type="button"
            class="oh-focus-ring rounded-full border border-oh-default px-2.5 py-1 text-xs text-oh-secondary transition-colors hover:border-oh-strong hover:text-oh-primary"
            @click="applyEstimatorPreset(preset)"
          >
            {{ preset.label }}
          </button>
        </div>
      </div>

      <div v-if="estimatableModels.length > 0" class="mt-4 grid min-w-0 grid-cols-1 gap-6 lg:grid-cols-12">
        <div class="grid min-w-0 grid-cols-1 gap-4 sm:grid-cols-2 lg:col-span-7">
          <label class="flex min-w-0 flex-col gap-1.5 sm:col-span-2">
            <span class="font-mono text-[11px] uppercase tracking-wider text-oh-muted">
              {{ isZh ? '选择模型' : 'Model' }}
            </span>
            <select
              v-model="estimatorModelId"
              data-testid="pricing-estimator-model-select"
              class="oh-focus-ring h-9 w-full min-w-0 max-w-full truncate rounded-oh-md border border-oh-default bg-oh-canvas px-3 text-sm text-oh-primary hover:border-oh-strong"
            >
              <option v-for="item in estimatableModels" :key="item.id" :value="item.id">
                {{ item.displayName }} ({{ item.vendorLabel }})
              </option>
            </select>
          </label>

          <label class="flex min-w-0 flex-col gap-1.5">
            <span class="font-mono text-[11px] uppercase tracking-wider text-oh-muted">
              {{ isZh ? '每日输入 (百万 Token)' : 'Daily input (M tokens)' }}
            </span>
            <input
              v-model.number="estimatorInputMillions"
              type="number"
              min="0"
              step="0.5"
              class="oh-focus-ring h-9 w-full min-w-0 max-w-full rounded-oh-md border border-oh-default bg-oh-canvas px-3 font-mono text-sm tabular-nums text-oh-primary"
            />
          </label>

          <label class="flex min-w-0 flex-col gap-1.5">
            <span class="font-mono text-[11px] uppercase tracking-wider text-oh-muted">
              {{ isZh ? '每日输出 (百万 Token)' : 'Daily output (M tokens)' }}
            </span>
            <input
              v-model.number="estimatorOutputMillions"
              type="number"
              min="0"
              step="0.5"
              class="oh-focus-ring h-9 w-full min-w-0 max-w-full rounded-oh-md border border-oh-default bg-oh-canvas px-3 font-mono text-sm tabular-nums text-oh-primary"
            />
          </label>

          <label class="flex min-w-0 flex-col gap-1.5 sm:col-span-2">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-mono text-[11px] uppercase tracking-wider text-oh-muted">
                {{ isZh ? '每月使用天数' : 'Active days per month' }}
              </span>
              <span class="font-mono text-xs font-semibold tabular-nums text-oh-primary">
                {{ isZh ? `${sanitizedRunsPerMonth} 天` : `${sanitizedRunsPerMonth} days` }}
              </span>
            </div>
            <input
              v-model.number="estimatorRunsPerMonth"
              type="range"
              min="1"
              max="31"
              class="w-full min-w-0 max-w-full accent-[var(--oh-accent,#f59e0b)]"
            />
          </label>
        </div>

        <div class="flex min-w-0 flex-col justify-between rounded-oh-md border border-oh-default bg-oh-subtle p-4 lg:col-span-5">
          <div class="space-y-3">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="inline-flex items-center gap-1 font-mono text-[11px] uppercase tracking-wider text-oh-muted">
                <span>{{ isZh ? '预估费用' : 'Estimated Cost' }}</span>
                <HelpTooltip
                  :content="
                    isZh
                      ? '按当前标准单价估算。若命中提示词缓存或享受套餐折扣，实际费用可能更低。'
                      : 'Estimated using standard token rates. Prompt caching or subscription discounts may lower your actual bill.'
                  "
                  :aria-label="isZh ? '预估费用说明' : 'Estimated cost help'"
                />
              </span>
              <Badge v-if="estimatorBreakdown.isFree" tone="success" size="xs" variant="subtle">
                {{ isZh ? '免费' : 'Free' }}
              </Badge>
              <Badge v-else-if="estimatorBreakdown.state === 'unpriced'" tone="unknown" size="xs" variant="subtle">
                {{ isZh ? '价格待公布' : 'Pricing TBD' }}
              </Badge>
              <Badge v-else tone="info" size="xs" variant="subtle" mono>
                {{
                  isZh
                    ? `输入 ${sanitizedInputMillions}M · 输出 ${sanitizedOutputMillions}M`
                    : `${sanitizedInputMillions}M In · ${sanitizedOutputMillions}M Out`
                }}
              </Badge>
            </div>

            <div class="grid grid-cols-2 gap-3">
              <div class="min-w-0 rounded-oh-sm border border-oh-subtle bg-oh-surface p-3">
                <p class="font-mono text-[10px] uppercase text-oh-muted">
                  {{ isZh ? '每日预估' : 'Daily estimate' }}
                </p>
                <p class="mt-1 break-words font-mono text-xl font-semibold tabular-nums text-oh-primary">
                  {{ estimatorBreakdown.state === 'unpriced' ? '—' : formatMoneyAmount(estimatorBreakdown.singleTotal) }}
                </p>
              </div>
              <div class="min-w-0 rounded-oh-sm border border-oh-accent/40 bg-oh-accent-subtle/40 p-3">
                <p class="font-mono text-[10px] uppercase text-oh-accent-text">
                  {{ isZh ? '月度预估' : 'Monthly estimate' }}
                </p>
                <p class="mt-1 break-words font-mono text-xl font-semibold tabular-nums text-oh-primary">
                  {{ estimatorBreakdown.state === 'unpriced' ? '—' : formatMoneyAmount(estimatorBreakdown.monthlyTotal) }}
                </p>
              </div>
            </div>

            <dl class="space-y-1.5 border-t border-oh-subtle pt-3 font-mono text-xs tabular-nums">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <dt class="text-oh-secondary">{{ isZh ? '输入费用' : 'Input cost' }}</dt>
                <dd class="text-oh-primary">{{ estimatorBreakdown.state === 'unpriced' ? '—' : formatMoneyAmount(estimatorBreakdown.inputCost) }}</dd>
              </div>
              <div class="flex flex-wrap items-center justify-between gap-2">
                <dt class="text-oh-secondary">{{ isZh ? '输出费用' : 'Output cost' }}</dt>
                <dd class="text-oh-primary">{{ estimatorBreakdown.state === 'unpriced' ? '—' : formatMoneyAmount(estimatorBreakdown.outputCost) }}</dd>
              </div>
            </dl>
          </div>
        </div>
      </div>

      <p v-else class="mt-4 text-xs text-oh-muted">
        {{
          loading
            ? (isZh ? '正在加载模型价格…' : 'Loading model pricing…')
            : (isZh ? '当前筛选下暂无可估算的模型，请清除下方筛选条件。' : 'No priced models match the current filters. Clear filters below to estimate costs.')
        }}
      </p>
    </section>

    <CatalogFilterBar
      ref="filterBarRef"
      :is-zh="isZh"
      :query="query"
      :availability-state="availabilityState"
      :billing-filter="billingFilter"
      :active-modality-pill="activeModalityPill"
      :selected-protocols="selectedProtocols"
      :selected-vendors="vendors"
      :vendor-options="vendorOptions"
      :sort="sort"
      :view-mode="viewMode"
      :show-favorites-toggle="false"
      :show-extended-filters="true"
      :show-governance-filters="false"
      :active-filters="activeFilters"
      @update:query="query = $event"
      @update:sort="setSort"
      @update:view-mode="setViewMode"
      @select-availability="selectAvailabilityState"
      @select-billing="selectBillingFilter"
      @select-modality-pill="selectModalityPill"
      @toggle-filter="handleToggleFilter"
      @search="submitSearch"
      @reset="resetFilters"
    />

    <Skeleton v-if="loading" class="py-4" :lines="10" :label="isZh ? '正在加载模型价格' : 'Loading pricing'" />
    <ErrorState
      v-else-if="error"
      :title="isZh ? '无法加载价格列表' : 'Could not load pricing'"
      :message="extractApiErrorMessage(error, '')"
      :retry-label="isZh ? '重试' : 'Retry'"
      @retry="load(true)"
    />
    <template v-else-if="!displayedViewModels.length">
      <EmptyState
        :variant="activeFilters || availabilityState === 'live' ? 'filtered' : 'empty'"
        :title="
          availabilityState === 'live'
            ? copy.empty.liveNoMatchesTitle
            : activeFilters
              ? (isZh ? '没有符合筛选条件的模型' : 'No models match these filters')
              : (isZh ? '暂无模型定价信息' : 'Pricing coming soon')
        "
        :description="
          availabilityState === 'live'
            ? copy.empty.liveNoMatchesDesc
            : activeFilters
              ? (isZh ? '请尝试清除筛选条件或调整搜索关键词。' : 'Try clearing filters or broadening your search.')
              : (isZh
                  ? '模型价格信息正在更新中，请稍后再试或联系我们获取报价。'
                  : 'Model pricing is currently being updated. Please check back shortly or contact us for details.')
        "
        :clear-filter-label="isZh ? '清除筛选' : 'Clear filters'"
        @clear-filters="handleEmptyClearFilters"
      >
        <template v-if="availabilityState === 'live'" #actions>
          <div class="flex flex-wrap items-center justify-center gap-2 pt-1">
            <Button variant="secondary" @click="handleEmptyClearFilters">
              {{ copy.filters.resetFilters }}
            </Button>
            <Button
              data-testid="pricing-empty-view-catalog-only"
              variant="primary"
              @click="selectAvailabilityState('catalog_only')"
            >
              {{ copy.empty.viewCatalogOnly }}
            </Button>
            <RouterLink
              to="/docs#support"
              class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3 text-xs font-medium text-oh-secondary hover:border-oh-strong hover:text-oh-primary"
            >
              {{ copy.empty.contactSupport }}
            </RouterLink>
          </div>
        </template>
        <template v-else-if="!activeFilters" #actions>
          <div class="flex flex-wrap items-center justify-center gap-2 pt-1">
            <RouterLink
              to="/docs#support"
              class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3.5 text-xs font-medium text-oh-primary hover:border-oh-strong hover:bg-oh-hover"
            >
              {{ isZh ? '联系我们' : 'Contact us' }}
            </RouterLink>
          </div>
        </template>
      </EmptyState>
    </template>

    <template v-else>
      <div
        v-if="viewMode === 'table'"
        class="oh-focus-ring min-w-0 max-w-full overflow-x-auto rounded-oh-md border border-oh-default bg-oh-surface"
        tabindex="0"
        role="region"
        :aria-label="isZh ? '模型价格表' : 'Model pricing table'"
      >
        <table class="w-full min-w-[820px] border-collapse text-sm">
          <thead>
            <tr class="border-b border-oh-default bg-oh-subtle text-left font-mono text-[11px] uppercase tracking-wider text-oh-muted">
              <th class="px-4 py-2.5">{{ isZh ? '模型' : 'Model' }}</th>
              <th class="px-4 py-2.5">{{ isZh ? '厂商' : 'Vendor' }}</th>
              <th class="px-4 py-2.5">{{ isZh ? '能力' : 'Capabilities' }}</th>
              <th class="px-4 py-2.5 text-right">{{ isZh ? '上下文' : 'Context' }}</th>
              <th class="px-4 py-2.5 text-right">
                <span class="inline-flex items-center justify-end gap-1">
                  <span>{{ isZh ? '输入 / 1M' : 'Input / 1M' }}</span>
                  <HelpTooltip
                    :content="
                      isZh
                        ? '每 100 万个 Token 的价格。点击模型可查看提示词缓存与阶梯费率。'
                        : 'Price per 1 million tokens. Open a model to view prompt caching and tiered rates.'
                    "
                    :aria-label="isZh ? '输入单价说明' : 'Input pricing help'"
                  />
                </span>
              </th>
              <th class="px-4 py-2.5 text-right">{{ isZh ? '输出 / 1M' : 'Output / 1M' }}</th>
              <th class="px-4 py-2.5 text-right">{{ isZh ? '对比' : 'Compare' }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="vm in displayedViewModels" :key="vm.id" class="border-b border-oh-subtle last:border-0 hover:bg-oh-hover">
              <td class="max-w-[18rem] break-all px-4 py-3 xl:max-w-[24rem]">
                <div class="flex flex-wrap items-center gap-2">
                  <RouterLink
                    :to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                    class="oh-focus-ring break-all rounded-oh-xs font-medium text-oh-primary hover:text-oh-accent-text"
                  >
                    {{ vm.displayName }}
                  </RouterLink>
                  <ModelStatusBadge
                    :badge="vm.availability.badge"
                    test-id-prefix="pricing-availability-badge"
                  />
                </div>
                <div class="mt-0.5 flex min-w-0 items-center gap-1.5 font-mono text-[11px] text-oh-muted">
                  <span class="min-w-0 truncate">{{ vm.model }}</span>
                  <CopyButton
                    :value="vm.model"
                    size="xs"
                    :aria-label="isZh ? '复制模型 ID' : 'Copy model ID'"
                  />
                </div>
              </td>
              <td class="px-4 py-3 text-xs text-oh-secondary">
                <span class="inline-flex items-center gap-1.5" data-testid="pricing-vendor-label">
                  <VendorIcon v-if="vm.vendor" :vendor="vm.vendor" size="xs" />
                  <span>{{ vm.vendorLabel }}</span>
                </span>
              </td>
              <td class="px-4 py-3">
                <div v-if="visibleModalities(vm).length" class="flex flex-wrap gap-1">
                  <Badge
                    v-for="mod in visibleModalities(vm)"
                    :key="mod"
                    :tone="modalityTone(mod)"
                    size="xs"
                    variant="subtle"
                    :data-testid="`pricing-modality-badge-${mod}`"
                  >
                    {{ modalityLabel(mod, isZh) }}
                  </Badge>
                </div>
                <span v-else class="font-mono text-xs text-oh-muted">—</span>
              </td>
              <td class="px-4 py-3 text-right font-mono text-xs tabular-nums text-oh-secondary">
                {{ vm.contextDisplay }}
              </td>
              <td class="px-4 py-3 text-right">
                <ModelPriceCell
                  :billing="vm.billing"
                  kind="input"
                  :is-zh="isZh"
                  :detail-to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                  see-detail-test-id="pricing-see-detail-input"
                  @retry="load(true)"
                />
              </td>
              <td class="px-4 py-3 text-right">
                <ModelPriceCell
                  :billing="vm.billing"
                  kind="output"
                  :is-zh="isZh"
                  :detail-to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                  see-detail-test-id="pricing-see-detail-output"
                  @retry="load(true)"
                />
              </td>
              <td class="px-4 py-3 text-right">
                <button
                  type="button"
                  class="oh-focus-ring rounded-oh-sm border px-2.5 py-1 text-xs transition-colors disabled:opacity-40"
                  :class="
                    compareSet.has(vm.id)
                      ? 'border-oh-accent bg-oh-accent-subtle font-medium text-oh-accent-text'
                      : 'border-oh-default text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
                  "
                  :disabled="!compareSet.has(vm.id) && compareIds.length >= 3"
                  :aria-pressed="compareSet.has(vm.id)"
                  @click="toggleCompare(vm.id)"
                >
                  {{ compareSet.has(vm.id) ? (isZh ? '已加入对比' : 'In compare') : (isZh ? '+ 加入对比' : '+ Compare') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <div
          v-for="vm in displayedViewModels"
          :key="vm.id"
          class="flex min-w-0 flex-col justify-between rounded-oh-md border border-oh-default bg-oh-surface p-4 transition-colors hover:border-oh-strong"
        >
          <div class="flex min-w-0 flex-col gap-2">
            <div class="min-w-0">
              <RouterLink
                :to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                class="oh-focus-ring block truncate font-medium text-oh-primary hover:text-oh-accent-text"
              >
                {{ vm.displayName }}
              </RouterLink>
              <div class="mt-0.5 flex min-w-0 items-center gap-1.5 font-mono text-[11px] text-oh-muted">
                <span class="min-w-0 truncate">{{ vm.model }}</span>
                <CopyButton
                  :value="vm.model"
                  size="xs"
                  :aria-label="isZh ? '复制模型 ID' : 'Copy model ID'"
                />
              </div>
              <p class="mt-0.5 flex items-center gap-1.5 truncate font-mono text-[11px] text-oh-muted" data-testid="pricing-card-vendor-label">
                <VendorIcon v-if="vm.vendor" :vendor="vm.vendor" size="xs" />
                <span class="truncate">{{ vm.vendorLabel }} · {{ vm.contextDisplay }}</span>
              </p>
            </div>
            <div class="flex flex-wrap items-center gap-1.5">
              <ModelStatusBadge
                :badge="vm.availability.badge"
                test-id-prefix="pricing-card-availability-badge"
              />
              <Badge
                v-for="mod in visibleModalities(vm)"
                :key="mod"
                :tone="modalityTone(mod)"
                size="xs"
                variant="subtle"
              >
                {{ modalityLabel(mod, isZh) }}
              </Badge>
            </div>
          </div>
          <div class="mt-4 grid grid-cols-2 gap-3 border-t border-oh-subtle pt-3">
            <div class="min-w-0">
              <p class="font-mono text-[10px] uppercase text-oh-muted">{{ isZh ? '输入 / 1M' : 'Input / 1M' }}</p>
              <div class="mt-1 flex min-w-0 justify-start">
                <ModelPriceCell
                  :billing="vm.billing"
                  kind="input"
                  :is-zh="isZh"
                  :detail-to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                  compact
                  @retry="load(true)"
                />
              </div>
            </div>
            <div class="min-w-0">
              <p class="font-mono text-[10px] uppercase text-oh-muted">{{ isZh ? '输出 / 1M' : 'Output / 1M' }}</p>
              <div class="mt-1 flex min-w-0 justify-start">
                <ModelPriceCell
                  :billing="vm.billing"
                  kind="output"
                  :is-zh="isZh"
                  :detail-to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                  compact
                  @retry="load(true)"
                />
              </div>
            </div>
          </div>
          <div class="mt-3 flex justify-end border-t border-oh-subtle pt-2.5">
            <button
              type="button"
              class="oh-focus-ring rounded-oh-sm border px-2.5 py-1 text-xs transition-colors disabled:opacity-40"
              :class="
                compareSet.has(vm.id)
                  ? 'border-oh-accent bg-oh-accent-subtle font-medium text-oh-accent-text'
                  : 'border-oh-default text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
              "
              :disabled="!compareSet.has(vm.id) && compareIds.length >= 3"
              :aria-pressed="compareSet.has(vm.id)"
              @click="toggleCompare(vm.id)"
            >
              {{ compareSet.has(vm.id) ? (isZh ? '已选对比' : 'Selected') : (isZh ? '对比' : 'Compare') }}
            </button>
          </div>
        </div>
      </div>

    </template>

    <template v-if="!loading && !error">
      <ErrorState
        v-if="paginationError"
        compact
        class="mt-4"
        :title="
          paginationSnapshotExpired
            ? (isZh ? '列表已更新' : 'List updated')
            : (isZh ? '加载更多模型失败' : 'Could not load more models')
        "
        :message="
          paginationSnapshotExpired
            ? (isZh
                ? '模型价格已更新，请刷新查看最新列表。'
                : 'Model pricing has been updated. Refresh to view the latest list.')
            : extractApiErrorMessage(
                paginationError,
                isZh ? '加载更多模型失败，请重试。' : 'Could not load more models. Please retry.'
              )
        "
        :retryable="!paginationSnapshotExpired || snapshotResetAttempts < MAX_SNAPSHOT_RESET_ATTEMPTS"
        :retry-label="
          paginationSnapshotExpired
            ? (isZh ? '刷新列表' : 'Refresh list')
            : (isZh ? '重试' : 'Retry')
        "
        @retry="retryPagination()"
      />
      <div v-if="nextCursor && !paginationError" class="mt-6 flex justify-center">
        <Button variant="secondary" :loading="loadingMore" @click="load(false)">
          {{ isZh ? '加载更多模型' : 'Load more models' }}
        </Button>
      </div>
    </template>

    <section
      v-if="compareIds.length > 0"
      data-testid="models-compare-tray"
      class="sticky bottom-4 z-20 mt-4 flex flex-wrap items-center justify-between gap-3 rounded-oh-md border border-oh-accent/50 bg-oh-surface/95 px-4 py-2.5 shadow-lg backdrop-blur"
      role="region"
      :aria-label="copy.compareBar.regionLabel"
    >
      <div class="flex min-w-0 flex-wrap items-center gap-2 text-xs">
        <span class="font-mono font-semibold text-oh-accent-text">
          {{ formatCompareBarCounter(compareIds.length, isZh) }}
        </span>
        <span
          v-for="selectedId in compareIds"
          :key="selectedId"
          class="inline-flex max-w-full items-center gap-1.5 rounded-full border border-oh-default bg-oh-surface px-2.5 py-0.5 text-xs text-oh-primary"
        >
          <span class="max-w-[12rem] truncate">{{ compareLabel(selectedId) }}</span>
          <button
            type="button"
            class="oh-focus-ring rounded-full px-0.5 font-mono text-oh-muted hover:text-oh-primary"
            :aria-label="isZh ? `从对比移除 ${compareLabel(selectedId)}` : `Remove ${compareLabel(selectedId)} from comparison`"
            @click="toggleCompare(selectedId)"
          >
            ×
          </button>
        </span>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="oh-focus-ring rounded-oh-xs text-xs text-oh-secondary hover:text-oh-primary hover:underline"
          @click="clearCompare"
        >
          {{ copy.compareBar.clear }}
        </button>
        <RouterLink
          :to="{ path: '/model-plaza/compare', query: { ids: compareIds.join(',') } }"
          class="oh-focus-ring inline-flex h-8 items-center rounded-oh-md bg-[var(--oh-accent,#f59e0b)] px-3 text-xs font-semibold text-slate-950 transition-opacity hover:opacity-90"
        >
          {{ formatCompareBarCta(compareIds.length, isZh) }}
        </RouterLink>
      </div>
    </section>
  </PublicShell>
</template>
