<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import Input from '@/components/ui/Input.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import VendorIcon from '@/components/common/VendorIcon.vue'
import { getCatalogCopy } from '@/features/catalog/copy'
import { formatVendorLabel } from '@/features/catalog/vendors'
import {
  MODALITY_FILTER_PILLS,
  type ModalityFilterKey
} from '@/features/catalog/statusPresentation'
import {
  type CatalogCompatibilityFilters,
  parseModalityPill,
  type BrowserAvailabilityFilter,
  type BrowserBillingFilter,
  type CatalogSortKey
} from '@/composables/useCatalogBrowser'

const props = withDefaults(
  defineProps<{
    isZh: boolean
    query: string
    availabilityState?: BrowserAvailabilityFilter
    billingFilter?: BrowserBillingFilter
    activeModalityPill: ModalityFilterKey
    selectedProtocols?: string[]
    selectedRegions?: string[]
    selectedRetentions?: string[]
    selectedVendors?: string[]
    vendorOptions?: string[]
    discoveredRegions?: string[]
    sort: CatalogSortKey
    viewMode: 'table' | 'cards'
    onlyFavorites?: boolean
    showFavoritesToggle?: boolean
    showViewModeToggle?: boolean
    favoriteCount?: number
    showExtendedFilters?: boolean
    showGovernanceFilters?: boolean
    activeFilters: boolean
    compatibilityFilters?: CatalogCompatibilityFilters
  }>(),
  {
    availabilityState: 'all',
    billingFilter: 'all',
    selectedProtocols: () => [],
    selectedRegions: () => [],
    selectedRetentions: () => [],
    selectedVendors: () => [],
    vendorOptions: () => [],
    discoveredRegions: () => [],
    onlyFavorites: false,
    showFavoritesToggle: false,
    showViewModeToggle: true,
    favoriteCount: 0,
    showExtendedFilters: true,
    showGovernanceFilters: true
  }
)

const emit = defineEmits<{
  (e: 'update:query', val: string): void
  (e: 'update:sort', val: CatalogSortKey): void
  (e: 'update:viewMode', val: 'table' | 'cards'): void
  (e: 'update:onlyFavorites', val: boolean): void
  (e: 'selectAvailability', val: BrowserAvailabilityFilter | 'connected' | 'connection-off'): void
  (e: 'selectBilling', val: BrowserBillingFilter): void
  (e: 'selectModalityPill', val: ModalityFilterKey): void
  (e: 'toggleFilter', kind: 'modality' | 'protocol' | 'vendor' | 'region' | 'retention', value: string): void
  (e: 'search'): void
  (e: 'reset'): void
}>()

const searchContainerRef = ref<HTMLElement | null>(null)
const moreFiltersContainerRef = ref<HTMLElement | null>(null)
const moreFiltersOpen = ref(false)
const copy = computed(() => getCatalogCopy(props.isZh))

const vendorsExpanded = ref(false)
const vendorQuery = ref('')
const featuredVendors = ['openai', 'anthropic', 'google', 'deepseek', 'moonshot', 'zhipu', 'alibaba', 'xai']
const allVendors = computed(() => {
  const seen = new Set<string>(props.vendorOptions)
  for (const selected of props.selectedVendors) {
    if (selected) seen.add(selected)
  }
  return [...seen].sort()
})
const displayedVendorOptions = computed(() => {
  if (allVendors.value.length <= 12) return allVendors.value
  if (!vendorsExpanded.value) {
    const featured = featuredVendors.filter((vendor) => allVendors.value.includes(vendor))
    const initial = [...new Set([...featured, ...allVendors.value])].slice(0, 8)
    return [...new Set([...initial, ...props.selectedVendors])]
  }
  const query = vendorQuery.value.toLowerCase().trim()
  return allVendors.value.filter((vendor) =>
    [vendor, formatVendorLabel(vendor, true), formatVendorLabel(vendor, false)].some((value) => value.toLowerCase().includes(query))
  )
})
function toggleVendorList() {
  vendorsExpanded.value = !vendorsExpanded.value
  vendorQuery.value = ''
}

const protocolChips = [
  { value: 'openai_chat', label: 'OpenAI Chat' },
  { value: 'openai_responses', label: 'OpenAI Responses' },
  { value: 'anthropic_messages', label: 'Anthropic' },
  { value: 'gemini_generate', label: 'Gemini' }
]

const selectedModalityPills = computed(() => {
  const modalities = props.compatibilityFilters?.modalities ?? []
  return modalities.length > 1
    ? modalities.map(parseModalityPill).filter((value) => value !== 'all')
    : [props.activeModalityPill]
})
const compatibilitySummary = computed(() => {
  const filters = props.compatibilityFilters
  if (!filters) return ''
  const parts: string[] = []
  if (filters.providers.length) parts.push((props.isZh ? '提供方: ' : 'Provider: ') + filters.providers.join(', '))
  if (filters.billing !== 'all' && filters.billing !== 'free') {
    parts.push((props.isZh ? '计费: ' : 'Billing: ') + filters.billing)
  }
  if (filters.actions.length) parts.push((props.isZh ? '操作: ' : 'Actions: ') + filters.actions.join(', '))
  const protocols = props.showExtendedFilters
    ? props.selectedProtocols.filter((value) => !protocolChips.some((chip) => chip.value === value))
    : props.selectedProtocols
  if (protocols.length) parts.push((props.isZh ? 'API 格式: ' : 'API formats: ') + protocols.join(', '))
  if (filters.modalities.length > 1 ||
      (filters.modalities.length === 1 && filters.modalities[0] !== props.activeModalityPill)) {
    parts.push((props.isZh ? '能力: ' : 'Capabilities: ') + filters.modalities.join(', '))
  }
  if (filters.availability !== 'all' &&
      (filters.availability !== filters.defaultAvailability || filters.explicitAvailabilityState)) {
    parts.push((props.isZh ? '状态: ' : 'Availability: ') + filters.availability)
  }
  if (filters.availabilityAxis) {
    parts.push((props.isZh ? '可用性 ' : 'Availability ') + filters.availabilityAxis)
  }
  if (filters.connected === false) parts.push(props.isZh ? '未接入' : 'Not connected')
  const regions = props.showGovernanceFilters ? [] : filters.regions
  const retentions = props.showGovernanceFilters
    ? filters.retentions.filter((value) => value !== 'zero')
    : filters.retentions
  if (regions.length) parts.push((props.isZh ? '地区: ' : 'Regions: ') + regions.join(', '))
  if (retentions.length) parts.push((props.isZh ? '留存: ' : 'Retention: ') + retentions.join(', '))
  return parts.join(' · ')
})

const isFreeOnly = computed(() => props.billingFilter === 'free')
const isOnlyConnected = computed(() => props.availabilityState === 'live')
const isZeroRetention = computed(() => props.selectedRetentions.includes('zero'))

const regionChips = computed(() => {
  const knownLabels: Record<string, string> = {
    us: copy.value.filters.regionUs,
    eu: copy.value.filters.regionEu,
    apac: copy.value.filters.regionApac,
    global: copy.value.filters.regionGlobal
  }
  const present = new Set<string>()
  for (const reg of props.discoveredRegions) {
    const cleaned = reg?.trim().toLowerCase()
    if (cleaned && cleaned !== 'unknown') present.add(cleaned)
  }
  for (const reg of props.selectedRegions) {
    const cleaned = reg?.trim().toLowerCase()
    if (cleaned && cleaned !== 'unknown') present.add(cleaned)
  }
  const orderedKnown = ['us', 'eu', 'apac', 'global'].filter((key) => present.has(key))
  const extras = [...present]
    .filter((key) => !(key in knownLabels))
    .sort()
  return [...orderedKnown, ...extras].map((value) => ({
    value,
    label: knownLabels[value] ?? value.toUpperCase()
  }))
})

const moreFiltersCount = computed(() => {
  let count = 0
  if (props.showExtendedFilters) {
    count += props.selectedProtocols.length
  }
  if (props.showGovernanceFilters) {
    count += props.selectedRegions.length
    if (isZeroRetention.value) count += 1
  }
  return count
})

const protocolTooltip = computed(() =>
  props.isZh
    ? '按兼容的 API 格式筛选，所有格式共用同一网关地址。'
    : 'Filter by compatible API format. All formats use the same gateway endpoint.'
)

const zeroRetentionTooltip = computed(() =>
  props.isZh
    ? '仅显示支持零数据留存策略的模型，请求与响应内容在处理后不会被留存。'
    : 'Only show models with a zero data retention policy. Prompts and responses are not retained after processing.'
)

function onDocumentClick(event: MouseEvent): void {
  if (!moreFiltersOpen.value) return
  const target = event.target as Node | null
  if (!target) return
  if (moreFiltersContainerRef.value?.contains(target)) return
  moreFiltersOpen.value = false
}

function onDocumentKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && moreFiltersOpen.value) {
    moreFiltersOpen.value = false
  }
}

onMounted(() => {
  if (typeof document === 'undefined') return
  document.addEventListener('click', onDocumentClick)
  document.addEventListener('keydown', onDocumentKeydown)
})

onBeforeUnmount(() => {
  if (typeof document === 'undefined') return
  document.removeEventListener('click', onDocumentClick)
  document.removeEventListener('keydown', onDocumentKeydown)
})

defineExpose({
  focusSearch: () => {
    searchContainerRef.value?.querySelector('input')?.focus()
  }
})
</script>

<template>
  <section ref="moreFiltersContainerRef" class="min-w-0 max-w-full space-y-3 py-5">
    <!-- Tier 1: Primary toolbar -->
    <div class="flex flex-wrap items-center gap-2.5">
      <div ref="searchContainerRef" class="min-w-0 basis-full sm:min-w-[16rem] sm:basis-auto sm:flex-1">
        <Input
          :model-value="query"
          :placeholder="copy.filters.searchPlaceholder"
          type="search"
          clearable
          @update:model-value="emit('update:query', String($event))"
          @clear="emit('search')"
          @keydown.enter="emit('search')"
        />
      </div>

      <button
        type="button"
        data-testid="filter-only-connected"
        class="oh-focus-ring inline-flex h-9 items-center gap-1.5 rounded-oh-md border px-3 text-xs font-medium transition-colors"
        :class="
          isOnlyConnected
            ? 'border-oh-accent bg-oh-accent-subtle text-oh-accent-text'
            : 'border-oh-default bg-oh-surface text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
        "
        :aria-pressed="isOnlyConnected"
        @click="emit('selectAvailability', isOnlyConnected ? 'connection-off' : 'connected')"
      >
        <span>{{ copy.filters.onlyConnected }}</span>
      </button>

      <button
        type="button"
        data-testid="filter-free-only"
        class="oh-focus-ring inline-flex h-9 items-center gap-1.5 rounded-oh-md border px-3 text-xs font-medium transition-colors"
        :class="
          isFreeOnly
            ? 'border-oh-accent bg-oh-accent-subtle text-oh-accent-text'
            : 'border-oh-default bg-oh-surface text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
        "
        :aria-pressed="isFreeOnly"
        @click="emit('selectBilling', isFreeOnly ? 'all' : 'free')"
      >
        <span>{{ copy.filters.billingFree }}</span>
      </button>

      <button
        v-if="showFavoritesToggle"
        type="button"
        data-testid="filter-favorites-only"
        class="oh-focus-ring inline-flex h-9 items-center gap-1.5 rounded-oh-md border px-3 text-xs font-medium transition-colors"
        :class="
          onlyFavorites
            ? 'border-oh-accent bg-oh-accent-subtle text-oh-accent-text'
            : 'border-oh-default bg-oh-surface text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
        "
        :aria-pressed="onlyFavorites"
        @click="emit('update:onlyFavorites', !onlyFavorites)"
      >
        <span>★</span>
        <span>{{ copy.filters.favoritesOnly }}</span>
        <span v-if="favoriteCount > 0" class="font-mono text-[11px] opacity-80">({{ favoriteCount }})</span>
      </button>

      <button
        type="button"
        data-testid="filter-more-toggle"
        class="oh-focus-ring inline-flex h-9 items-center gap-1.5 rounded-oh-md border px-3 text-xs font-medium transition-colors"
        :class="
          moreFiltersOpen || moreFiltersCount > 0
            ? 'border-oh-accent bg-oh-accent-subtle text-oh-accent-text'
            : 'border-oh-default bg-oh-surface text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
        "
        :aria-expanded="moreFiltersOpen ? 'true' : 'false'"
        @click.stop="moreFiltersOpen = !moreFiltersOpen"
      >
        <span>{{ copy.filters.moreFilters }}</span>
        <span
          v-if="moreFiltersCount > 0"
          data-testid="filter-more-count"
          class="inline-flex h-4 min-w-[1rem] items-center justify-center rounded-full bg-oh-accent px-1 font-mono text-[10px] font-semibold text-white"
        >
          {{ moreFiltersCount }}
        </span>
      </button>

      <select
        :value="sort"
        :aria-label="isZh ? '排序方式' : 'Sort models'"
        class="oh-focus-ring h-9 min-w-0 max-w-full truncate rounded-oh-md border border-oh-default bg-oh-surface px-3 text-sm text-oh-primary hover:border-oh-strong"
        @change="emit('update:sort', ($event.target as HTMLSelectElement).value as CatalogSortKey)"
      >
        <option value="availability">{{ isZh ? '默认排序' : 'Recommended' }}</option>
        <option value="price_input">{{ isZh ? '价格从低到高' : 'Price: Low to high' }}</option>
        <option value="context">{{ isZh ? '上下文从大到小' : 'Context: Largest' }}</option>
        <option value="ttft">{{ isZh ? '响应最快' : 'Fastest response' }}</option>
        <option value="name">{{ isZh ? '名称 A–Z' : 'Name (A–Z)' }}</option>
      </select>

      <SegmentedControl
        v-if="showViewModeToggle"
        :model-value="viewMode"
        :options="[
          { value: 'table', label: isZh ? '表格' : 'Table' },
          { value: 'cards', label: isZh ? '卡片' : 'Cards' }
        ]"
        @update:model-value="emit('update:viewMode', $event as 'table' | 'cards')"
      />
    </div>

    <!-- Tier 2: More filters collapsible panel -->
    <div
      v-if="moreFiltersOpen"
      data-testid="filter-more-popover"
      class="space-y-3 rounded-oh-lg border border-oh-default bg-oh-surface p-4 shadow-sm"
    >
      <div v-if="showExtendedFilters" class="flex flex-wrap items-center gap-2">
        <span class="inline-flex items-center font-mono text-[11px] uppercase tracking-wider text-oh-muted">
          {{ copy.filters.protocolLabel }}
          <HelpTooltip :content="protocolTooltip" />
        </span>
        <div class="inline-flex min-w-0 max-w-full flex-wrap items-center gap-1.5" data-testid="filter-protocol-group">
          <button
            v-for="chip in protocolChips"
            :key="chip.value"
            type="button"
            :data-testid="`filter-protocol-${chip.value}`"
            class="oh-focus-ring rounded-full border px-2.5 py-1 font-mono text-xs transition-colors"
            :class="
              selectedProtocols.includes(chip.value)
                ? 'border-oh-accent bg-oh-accent-subtle font-medium text-oh-accent-text'
                : 'border-oh-default text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
            "
            :aria-pressed="selectedProtocols.includes(chip.value)"
            @click="emit('toggleFilter', 'protocol', chip.value)"
          >
            {{ chip.label }}
          </button>
        </div>
      </div>

      <div
        v-if="showGovernanceFilters && regionChips.length > 0"
        class="flex flex-wrap items-center gap-2"
      >
        <span class="font-mono text-[11px] uppercase tracking-wider text-oh-muted">
          {{ copy.filters.regionLabel }}
        </span>
        <div class="inline-flex min-w-0 max-w-full flex-wrap items-center gap-1.5" data-testid="filter-region-group">
          <button
            v-for="chip in regionChips"
            :key="chip.value"
            type="button"
            :data-testid="`filter-region-${chip.value}`"
            class="oh-focus-ring max-w-full break-all rounded-full border px-2.5 py-1 text-xs transition-colors"
            :class="
              selectedRegions.includes(chip.value)
                ? 'border-oh-accent bg-oh-accent-subtle font-medium text-oh-accent-text'
                : 'border-oh-default text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
            "
            :aria-pressed="selectedRegions.includes(chip.value)"
            @click="emit('toggleFilter', 'region', chip.value)"
          >
            {{ chip.label }}
          </button>
        </div>
      </div>

      <div v-if="showGovernanceFilters" class="flex flex-wrap items-center gap-3 pt-1">
        <div class="inline-flex items-center gap-1">
          <button
            type="button"
            data-testid="filter-retention-zero"
            class="oh-focus-ring inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors"
            :class="
              isZeroRetention
                ? 'border-oh-accent bg-oh-accent-subtle text-oh-accent-text'
                : 'border-oh-default text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
            "
            :aria-pressed="isZeroRetention"
            @click="emit('toggleFilter', 'retention', 'zero')"
          >
            <span>{{ copy.filters.retentionZero }}</span>
          </button>
          <HelpTooltip :content="zeroRetentionTooltip" />
        </div>
      </div>
    </div>

    <!-- Capabilities unified pill row -->
    <div class="flex flex-wrap items-center gap-1.5" data-testid="modality-filter-pills-row">
      <span class="mr-1 font-mono text-[11px] uppercase tracking-wider text-oh-muted">
        {{ copy.filters.capabilitiesLabel }}
      </span>
      <button
        v-for="pill in MODALITY_FILTER_PILLS"
        :key="pill.key"
        type="button"
        :data-testid="`modality-pill-${pill.key}`"
        class="oh-focus-ring rounded-full border px-3 py-1 text-xs font-medium transition-colors"
        :class="
          selectedModalityPills.includes(pill.key)
            ? 'border-oh-accent bg-oh-accent-subtle text-oh-accent-text'
            : 'border-oh-default text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
        "
        :aria-pressed="selectedModalityPills.includes(pill.key)"
        @click="emit('selectModalityPill', pill.key)"
      >
        {{ isZh ? pill.labelZh : pill.labelEn }}
      </button>
    </div>

    <!-- Vendor chip row + Clear filters -->
    <div v-if="allVendors.length > 0 || activeFilters" class="flex flex-wrap items-center gap-1.5">
      <template v-if="allVendors.length > 0">
        <span class="mr-1 font-mono text-[11px] uppercase tracking-wider text-oh-muted">
          {{ copy.filters.vendorLabel }}
        </span>
        <input
          v-if="vendorsExpanded && allVendors.length > 12"
          v-model="vendorQuery"
          type="search"
          class="oh-focus-ring min-w-0 rounded-oh-sm border border-oh-default bg-transparent px-2 py-1 text-xs text-oh-primary"
          :aria-label="isZh ? '搜索厂商' : 'Search vendors'"
          :placeholder="isZh ? '搜索厂商' : 'Search vendors'"
          @keydown.esc="toggleVendorList"
        />
        <div class="inline-flex min-w-0 max-w-full flex-wrap items-center gap-1.5" data-testid="filter-vendor-group">
          <span v-if="displayedVendorOptions.length === 0" class="text-xs text-oh-secondary">
            {{ isZh ? '没有匹配的厂商' : 'No matching vendors' }}
          </span>
          <button
            v-for="vendor in displayedVendorOptions"
            :key="vendor"
            type="button"
            :data-testid="`filter-vendor-${vendor}`"
            class="oh-focus-ring inline-flex max-w-full items-center gap-1.5 break-all rounded-full border px-2.5 py-1 text-xs transition-colors"
            :class="
              selectedVendors.includes(vendor)
                ? 'border-oh-accent bg-oh-accent-subtle font-medium text-oh-accent-text'
                : 'border-oh-default text-oh-secondary hover:border-oh-strong hover:text-oh-primary'
            "
            :aria-pressed="selectedVendors.includes(vendor)"
            @click="emit('toggleFilter', 'vendor', vendor)"
          >
            <VendorIcon :vendor="vendor" size="xs" />
            <span>{{ formatVendorLabel(vendor, isZh) }}</span>
          </button>
          <button v-if="allVendors.length > 12" type="button" data-testid="filter-vendors-expand"
            class="oh-focus-ring rounded-oh-sm px-2 py-1 text-xs font-medium text-oh-accent-text"
            :aria-expanded="vendorsExpanded" @click="toggleVendorList">
            {{ vendorsExpanded ? (isZh ? '收起' : 'Show less') : (isZh ? `全部厂商 (${allVendors.length})` : `All vendors (${allVendors.length})`) }}
          </button>
        </div>
      </template>
      <span
        v-if="compatibilitySummary"
        data-testid="filter-compatibility-summary"
        class="min-w-0 max-w-full break-all text-xs text-oh-secondary"
      >{{ compatibilitySummary }}</span>
      <button
        v-if="activeFilters"
        type="button"
        data-testid="filter-reset"
        class="oh-focus-ring ml-1 rounded-oh-sm text-xs font-medium text-oh-accent-text underline-offset-2 hover:underline"
        @click="emit('reset')"
      >
        {{ copy.filters.resetFilters }}
      </button>
    </div>
  </section>
</template>
