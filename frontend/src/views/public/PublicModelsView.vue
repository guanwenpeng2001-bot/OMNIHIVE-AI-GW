<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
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
import { useCatalogBrowser } from '@/composables/useCatalogBrowser'
import {
  formatCompareBarCounter,
  formatCompareBarCta,
  getCatalogCopy
} from '@/features/catalog/copy'
import type { AvailabilityBadgeVM, CatalogModelVM } from '@/features/catalog/viewModel'
import {
  formatProtocolLabel,
  modalityLabel,
  modalityTone
} from '@/features/catalog/statusPresentation'

const { locale } = useI18n()
const isZh = computed(() => String(locale?.value ?? '').startsWith('zh'))
const copy = computed(() => getCatalogCopy(isZh.value))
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
  selectedProtocols,
  selectedRegions,
  selectedRetentions,
  vendors,
  vendorOptions,
  discoveredRegions,
  favoriteIds,
  favoriteSet,
  onlyFavorites,
  compareIds,
  compareSet,
  hasClientSideFilter,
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
  toggleFavorite,
  toggleCompare,
  clearCompare,
  compareLabel
} = useCatalogBrowser({
  isZh,
  defaultSort: 'availability',
  defaultAvailability: 'all',
  pageLimit: 100
})

const vendorGroups = computed(() => {
  const groups = new Map<
    string,
    { key: string; vendor: string; label: string; items: CatalogModelVM[] }
  >()
  for (const vm of displayedViewModels.value) {
    const key = vm.vendor || 'other'
    const existing = groups.get(key)
    if (existing) {
      existing.items.push(vm)
    } else {
      groups.set(key, {
        key,
        vendor: vm.vendor,
        label: vm.vendorLabel,
        items: [vm]
      })
    }
  }
  return [...groups.values()]
})

const hasAnyTtft = computed(() =>
  displayedViewModels.value.some((vm) => vm.metrics?.ttft_p50_ms != null)
)

const tableColspan = computed(() => (hasAnyTtft.value ? 7 : 6))

const hasNonAvailabilityFilter = computed(
  () =>
    Boolean(query.value.trim()) ||
    billingFilter.value !== 'all' ||
    activeModalityPill.value !== 'all' ||
    vendors.value.length > 0 ||
    selectedProtocols.value.length > 0 ||
    selectedRegions.value.length > 0 ||
    selectedRetentions.value.length > 0 ||
    onlyFavorites.value
)

const isUnfilteredEmpty = computed(
  () => availabilityState.value === 'all' && !hasNonAvailabilityFilter.value
)

function plazaAvailabilityBadge(vm: CatalogModelVM): AvailabilityBadgeVM | null {
  if (typeof vm.raw.connected === 'boolean') {
    return vm.raw.connected
      ? { state: 'live', tone: 'success', label: isZh.value ? '已接入' : 'Connected' }
      : { state: 'catalog_only', tone: 'neutral', label: isZh.value ? '未接入' : 'Not connected' }
  }
  const badge = vm.availability.badge
  if (vm.raw.availability_state === 'catalog_only' || badge?.state === 'catalog_only') {
    return { state: 'catalog_only', tone: 'neutral', label: isZh.value ? '未接入' : 'Not connected' }
  }
  if (!badge) return null
  if (badge.state === 'live') {
    return {
      ...badge,
      label: isZh.value ? '已接入' : 'Connected'
    }
  }
  return badge
}

function visibleModalities(vm: CatalogModelVM, max: number): Array<{ key: string; label: string }> {
  const result: Array<{ key: string; label: string }> = []
  for (const mod of vm.displayModalities) {
    const label = modalityLabel(mod, isZh.value)
    if (!label) continue
    result.push({ key: mod, label })
    if (result.length >= max) break
  }
  return result
}

function visibleProtocols(vm: CatalogModelVM, max: number): string[] {
  const seen = new Set<string>()
  const result: string[] = []
  for (const proto of vm.protocols) {
    const label = formatProtocolLabel(proto)
    if (!label || seen.has(label)) continue
    seen.add(label)
    result.push(label)
    if (result.length >= max) break
  }
  return result
}

function handleToggleFilter(
  kind: 'modality' | 'protocol' | 'vendor' | 'region' | 'retention',
  value: string
): void {
  toggleFilterByKey(kind, value)
}

function handleEmptyClearFilters(): void {
  if (hasNonAvailabilityFilter.value) {
    resetFilters()
    return
  }
  clearAllFiltersIncludingAvailability()
}

function handleGlobalShortcut(event: KeyboardEvent): void {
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
    window.addEventListener('keydown', handleGlobalShortcut)
  }
  void load(true)
})

onBeforeUnmount(() => {
  if (typeof window !== 'undefined') {
    window.removeEventListener('keydown', handleGlobalShortcut)
  }
})
</script>

<template>
  <PublicShell>
    <section class="flex flex-wrap items-end justify-between gap-4 border-b border-oh-default pb-6">
      <div class="min-w-0">
        <h1 class="text-3xl font-semibold tracking-tight text-oh-primary sm:text-4xl">
          {{ isZh ? '模型广场' : 'Models' }}
        </h1>
        <p class="mt-2 max-w-[68ch] text-sm text-oh-secondary">
          {{
            isZh
              ? '浏览所有支持的 AI 模型，按能力、上下文长度与价格快速选型。'
              : 'Browse supported AI models by capability, context window, and pricing.'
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
          to="/pricing"
          class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3.5 text-xs font-medium text-oh-secondary hover:border-oh-strong hover:text-oh-primary"
        >
          {{ isZh ? '价格' : 'Pricing' }}
        </RouterLink>
      </div>
    </section>

    <CatalogFilterBar
      ref="filterBarRef"
      :is-zh="isZh"
      :query="query"
      :availability-state="availabilityState"
      :billing-filter="billingFilter"
      :active-modality-pill="activeModalityPill"
      :selected-protocols="selectedProtocols"
      :selected-regions="selectedRegions"
      :selected-retentions="selectedRetentions"
      :selected-vendors="vendors"
      :vendor-options="vendorOptions"
      :discovered-regions="discoveredRegions"
      :sort="sort"
      :view-mode="viewMode"
      :only-favorites="onlyFavorites"
      :show-favorites-toggle="true"
      :favorite-count="favoriteIds.length"
      :show-extended-filters="true"
      :show-governance-filters="true"
      :active-filters="activeFilters"
      @update:query="query = $event"
      @update:sort="setSort"
      @update:view-mode="setViewMode"
      @update:only-favorites="onlyFavorites = $event"
      @select-availability="selectAvailabilityState"
      @select-billing="selectBillingFilter"
      @select-modality-pill="selectModalityPill"
      @toggle-filter="handleToggleFilter"
      @search="submitSearch"
      @reset="resetFilters"
    />

    <Skeleton v-if="loading" class="py-4" :lines="8" :label="isZh ? '正在加载模型列表' : 'Loading models'" />
    <ErrorState
      v-else-if="error"
      :title="isZh ? '暂时无法加载模型列表' : 'Unable to load models'"
      :message="isZh ? '请稍后重试。' : 'Please try again in a moment.'"
      :retry-label="isZh ? '重试' : 'Retry'"
      @retry="load(true)"
    />
    <template v-else-if="displayedViewModels.length === 0">
      <EmptyState
        :variant="isUnfilteredEmpty ? 'empty' : 'filtered'"
        :title="
          onlyFavorites
            ? (isZh ? '暂无收藏的模型' : 'No favorite models yet')
            : availabilityState === 'live'
              ? copy.empty.liveNoMatchesTitle
              : isUnfilteredEmpty
                ? (isZh ? '暂无可用模型' : 'No models available yet')
                : (isZh ? '没有符合筛选条件的模型' : 'No models match your filters')
        "
        :description="
          nextCursor && hasClientSideFilter
            ? (isZh
                ? '没有找到匹配模型，请调整筛选条件或加载更多。'
                : 'Try adjusting your filters or load more models.')
            : availabilityState === 'live' && !onlyFavorites
              ? copy.empty.liveNoMatchesDesc
              : isUnfilteredEmpty
                ? (isZh
                    ? '模型列表正在准备中，请稍后再试。'
                    : 'Models are being configured. Please check back shortly.')
                : (isZh
                    ? '请尝试清除筛选条件或更换搜索关键词。'
                    : 'Try clearing your filters or searching for another term.')
        "
        :clear-filter-label="isZh ? '清除筛选' : 'Clear filters'"
        @clear-filters="handleEmptyClearFilters"
      >
        <template v-if="availabilityState === 'live' && !onlyFavorites" #actions>
          <div class="flex flex-wrap items-center justify-center gap-2 pt-1">
            <Button variant="secondary" @click="handleEmptyClearFilters">
              {{ copy.filters.resetFilters }}
            </Button>
            <Button
              data-testid="empty-state-view-catalog-only"
              variant="primary"
              @click="selectAvailabilityState('all')"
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
      </EmptyState>

      <ErrorState
        v-if="paginationError"
        compact
        class="mt-4"
        :title="
          paginationSnapshotExpired
            ? (isZh ? '模型列表已更新' : 'Model list updated')
            : (isZh ? '加载更多模型失败' : 'Could not load more models')
        "
        :message="
          paginationSnapshotExpired
            ? (isZh
                ? '模型信息刚刚更新，刷新后即可继续浏览。'
                : 'Model details were just updated. Refresh to continue.')
            : (isZh ? '请稍后重试。' : 'Please try again in a moment.')
        "
        :retryable="!paginationSnapshotExpired || snapshotResetAttempts < MAX_SNAPSHOT_RESET_ATTEMPTS"
        :retry-label="
          paginationSnapshotExpired
            ? (isZh ? '刷新列表' : 'Refresh')
            : (isZh ? '重试' : 'Retry')
        "
        @retry="retryPagination()"
      />
      <div v-if="nextCursor && !paginationError" class="flex flex-col items-center gap-2 py-4">
        <p role="status" class="text-xs text-oh-muted">
          {{
            isZh
              ? '没有找到匹配模型，请调整筛选条件或加载更多。'
              : 'Try adjusting your filters or load more models.'
          }}
        </p>
        <Button
          data-testid="empty-state-load-more"
          variant="secondary"
          :loading="loadingMore"
          @click="load(false)"
        >
          {{ isZh ? '加载更多模型' : 'Load more models' }}
        </Button>
      </div>
    </template>

    <template v-else>
      <div
        v-if="viewMode === 'table'"
        class="oh-focus-ring min-w-0 max-w-full overflow-x-auto rounded-oh-md border border-oh-default bg-oh-surface"
        tabindex="0"
        role="region"
        :aria-label="isZh ? '模型列表' : 'Models table'"
      >
        <table class="w-full min-w-[760px] border-collapse text-sm">
          <thead>
            <tr class="border-b border-oh-default bg-oh-subtle text-left font-mono text-[11px] uppercase tracking-wider text-oh-muted">
              <th class="px-4 py-2.5">{{ isZh ? '模型' : 'Model' }}</th>
              <th class="px-4 py-2.5">{{ isZh ? '能力与接口' : 'Capabilities' }}</th>
              <th class="px-4 py-2.5 text-right">
                <span class="inline-flex items-center justify-end gap-0.5">
                  <span>{{ isZh ? '上下文' : 'Context' }}</span>
                  <HelpTooltip
                    :content="
                      isZh
                        ? '单次请求支持的最大输入与输出总长度（按 Token 计算）。'
                        : 'Maximum total tokens (input + output) supported in a single request.'
                    "
                    :aria-label="isZh ? '上下文说明' : 'About context'"
                  />
                </span>
              </th>
              <th class="px-4 py-2.5 text-right">
                <span class="inline-flex items-center justify-end gap-0.5">
                  <span>{{ isZh ? '输入 / 1M' : 'Input / 1M' }}</span>
                  <HelpTooltip
                    :content="
                      isZh
                        ? '每 100 万个 Token 的价格。点击模型可查看提示词缓存与阶梯费率。'
                        : 'Price per 1 million tokens. Open a model to view prompt caching and tiered rates.'
                    "
                    :aria-label="isZh ? '输入价格说明' : 'About input pricing'"
                  />
                </span>
              </th>
              <th class="px-4 py-2.5 text-right">{{ isZh ? '输出 / 1M' : 'Output / 1M' }}</th>
              <th v-if="hasAnyTtft" class="px-4 py-2.5 text-right">
                <span class="inline-flex items-center justify-end gap-0.5">
                  <span>{{ isZh ? '首字延迟' : 'TTFT' }}</span>
                  <HelpTooltip
                    :content="
                      isZh
                        ? '从发出请求到收到首个返回 Token 的中位耗时（P50），数值越低响应越快。'
                        : 'Median (P50) time from sending a request to receiving the first token. Lower is faster.'
                    "
                    :aria-label="isZh ? '首字延迟说明' : 'About time to first token'"
                  />
                </span>
              </th>
              <th class="px-4 py-2.5 text-right">{{ isZh ? '操作' : 'Actions' }}</th>
            </tr>
          </thead>
          <tbody
            v-for="group in vendorGroups"
            :key="group.key"
            :data-testid="`vendor-group-${group.key}`"
          >
            <tr class="border-b border-oh-default bg-oh-subtle/60">
              <th :colspan="tableColspan" scope="colgroup" class="px-4 py-2 text-left">
                <div class="inline-flex items-center gap-2 text-xs font-semibold text-oh-primary">
                  <VendorIcon v-if="group.vendor" :vendor="group.vendor" size="sm" />
                  <span>{{ group.label }}</span>
                  <Badge tone="neutral" size="xs" variant="subtle" mono>
                    {{ group.items.length }}
                  </Badge>
                </div>
              </th>
            </tr>
            <tr v-for="vm in group.items" :key="vm.id" class="border-b border-oh-subtle last:border-0 hover:bg-oh-hover">
              <td class="max-w-[18rem] break-all px-4 py-3 xl:max-w-[24rem]">
                <div class="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    class="oh-focus-ring shrink-0 rounded-oh-xs px-0.5 text-sm leading-none transition-colors"
                    :class="favoriteSet.has(vm.id) ? 'text-amber-500' : 'text-oh-muted hover:text-amber-500'"
                    :aria-pressed="favoriteSet.has(vm.id)"
                    :aria-label="
                      favoriteSet.has(vm.id)
                        ? (isZh ? `取消收藏 ${vm.displayName}` : `Remove ${vm.displayName} from favorites`)
                        : (isZh ? `收藏 ${vm.displayName}` : `Favorite ${vm.displayName}`)
                    "
                    @click="toggleFavorite(vm.id)"
                  >
                    {{ favoriteSet.has(vm.id) ? '★' : '☆' }}
                  </button>
                  <RouterLink
                    :to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                    class="oh-focus-ring break-all rounded-oh-xs font-medium text-oh-primary hover:text-oh-accent-text"
                  >
                    {{ vm.displayName }}
                  </RouterLink>
                  <ModelStatusBadge :badge="plazaAvailabilityBadge(vm)" />
                </div>
                <div class="mt-0.5 flex min-w-0 items-center gap-1.5 font-mono text-[11px] text-oh-muted">
                  <span class="min-w-0 truncate">{{ vm.model }}</span>
                  <CopyButton :value="vm.model" size="xs" :aria-label="isZh ? '复制模型 ID' : 'Copy model ID'" />
                </div>
                <p
                  v-if="vm.description"
                  class="mt-1 line-clamp-2 text-xs text-oh-secondary"
                  data-testid="model-row-description"
                >
                  {{ vm.description }}
                </p>
              </td>
              <td class="px-4 py-3">
                <div
                  v-if="visibleModalities(vm, 4).length || visibleProtocols(vm, 3).length"
                  class="flex flex-wrap gap-1"
                >
                  <Badge
                    v-for="mod in visibleModalities(vm, 4)"
                    :key="mod.key"
                    :tone="modalityTone(mod.key)"
                    size="xs"
                    variant="subtle"
                    :data-testid="`modality-badge-${mod.key}`"
                  >
                    {{ mod.label }}
                  </Badge>
                  <Badge
                    v-for="proto in visibleProtocols(vm, 3)"
                    :key="proto"
                    tone="neutral"
                    size="xs"
                    variant="outline"
                  >
                    {{ proto }}
                  </Badge>
                </div>
                <span v-else class="font-mono text-xs text-oh-muted">—</span>
              </td>
              <td class="px-4 py-3 text-right font-mono tabular-nums text-oh-primary">
                {{ vm.contextDisplay }}
              </td>
              <td class="px-4 py-3 text-right">
                <ModelPriceCell
                  :billing="vm.billing"
                  kind="input"
                  :is-zh="isZh"
                  :detail-to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                  compact
                  @retry="load(true)"
                />
              </td>
              <td class="px-4 py-3 text-right">
                <ModelPriceCell
                  :billing="vm.billing"
                  kind="output"
                  :is-zh="isZh"
                  :detail-to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                  compact
                  @retry="load(true)"
                />
              </td>
              <td v-if="hasAnyTtft" class="px-4 py-3 text-right font-mono tabular-nums text-oh-secondary">
                {{ vm.metrics?.ttft_p50_ms != null ? `${vm.metrics.ttft_p50_ms} ms` : '—' }}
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
                  {{ compareSet.has(vm.id) ? (isZh ? '已选对比' : 'Selected') : (isZh ? '对比' : 'Compare') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else class="space-y-6">
        <section
          v-for="group in vendorGroups"
          :key="group.key"
          :data-testid="`vendor-group-${group.key}`"
          class="space-y-3"
        >
          <div class="flex items-center gap-2 border-b border-oh-subtle pb-2">
            <VendorIcon v-if="group.vendor" :vendor="group.vendor" size="sm" />
            <h2 class="text-sm font-semibold text-oh-primary">{{ group.label }}</h2>
            <Badge tone="neutral" size="xs" variant="subtle" mono>
              {{ group.items.length }}
            </Badge>
          </div>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <div
              v-for="vm in group.items"
              :key="vm.id"
              class="flex min-w-0 flex-col justify-between rounded-oh-md border border-oh-default bg-oh-surface p-4 transition-colors hover:border-oh-strong"
            >
              <div class="min-w-0">
                <div class="flex items-start justify-between gap-2">
                  <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <RouterLink
                        :to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                        class="oh-focus-ring min-w-0 truncate font-medium text-oh-primary hover:text-oh-accent-text"
                      >
                        {{ vm.displayName }}
                      </RouterLink>
                      <ModelStatusBadge
                        :badge="plazaAvailabilityBadge(vm)"
                        test-id-prefix="card-availability-badge"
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
                    <p
                      class="mt-0.5 flex items-center gap-1.5 truncate font-mono text-[11px] text-oh-muted"
                      data-testid="model-card-vendor-label"
                    >
                      <VendorIcon v-if="vm.vendor" :vendor="vm.vendor" size="xs" />
                      <span class="truncate">{{ vm.vendorLabel }} · {{ vm.contextDisplay }}<template v-if="vm.maxOutputTokens"> · {{ isZh ? '输出' : 'Out' }} {{ vm.maxOutputDisplay }}</template></span>
                    </p>
                    <p
                      v-if="vm.description"
                      class="mt-1.5 line-clamp-2 text-xs leading-relaxed text-oh-secondary"
                      data-testid="model-card-description"
                    >
                      {{ vm.description }}
                    </p>
                  </div>
                  <button
                    type="button"
                    class="oh-focus-ring shrink-0 rounded-oh-xs px-1 text-sm leading-none transition-colors"
                    :class="favoriteSet.has(vm.id) ? 'text-amber-500' : 'text-oh-muted hover:text-amber-500'"
                    :aria-pressed="favoriteSet.has(vm.id)"
                    :aria-label="
                      favoriteSet.has(vm.id)
                        ? (isZh ? `取消收藏 ${vm.displayName}` : `Remove ${vm.displayName} from favorites`)
                        : (isZh ? `收藏 ${vm.displayName}` : `Favorite ${vm.displayName}`)
                    "
                    @click="toggleFavorite(vm.id)"
                  >
                    {{ favoriteSet.has(vm.id) ? '★' : '☆' }}
                  </button>
                </div>
                <div v-if="visibleModalities(vm, 3).length" class="mt-2 flex flex-wrap gap-1.5">
                  <Badge
                    v-for="mod in visibleModalities(vm, 3)"
                    :key="mod.key"
                    :tone="modalityTone(mod.key)"
                    size="xs"
                    variant="subtle"
                  >
                    {{ mod.label }}
                  </Badge>
                </div>
              </div>
              <div class="mt-4 flex min-w-0 flex-wrap items-end justify-between gap-2 border-t border-oh-subtle pt-3">
                <ModelPriceCell
                  :billing="vm.billing"
                  kind="pair"
                  :is-zh="isZh"
                  :detail-to="`/model-plaza/${encodeURIComponent(vm.id)}`"
                  @retry="load(true)"
                />
                <button
                  type="button"
                  class="oh-focus-ring shrink-0 rounded-oh-sm border px-2.5 py-1 text-xs transition-colors disabled:opacity-40"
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
        </section>
      </div>

      <ErrorState
        v-if="paginationError"
        compact
        class="mt-4"
        :title="
          paginationSnapshotExpired
            ? (isZh ? '模型列表已更新' : 'Model list updated')
            : (isZh ? '加载更多模型失败' : 'Could not load more models')
        "
        :message="
          paginationSnapshotExpired
            ? (isZh
                ? '模型信息刚刚更新，刷新后即可继续浏览。'
                : 'Model details were just updated. Refresh to continue.')
            : (isZh ? '请稍后重试。' : 'Please try again in a moment.')
        "
        :retryable="!paginationSnapshotExpired || snapshotResetAttempts < MAX_SNAPSHOT_RESET_ATTEMPTS"
        :retry-label="
          paginationSnapshotExpired
            ? (isZh ? '刷新列表' : 'Refresh')
            : (isZh ? '重试' : 'Retry')
        "
        @retry="retryPagination()"
      />
      <div class="flex flex-col items-center gap-2 py-8">
        <p role="status" class="text-xs text-oh-muted">
          {{
            isZh
              ? `共显示 ${displayedViewModels.length} 个模型`
              : `Showing ${displayedViewModels.length} models`
          }}
        </p>
        <Button v-if="nextCursor && !paginationError" variant="secondary" :loading="loadingMore" @click="load(false)">
          {{ isZh ? '加载更多' : 'Load more' }}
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
