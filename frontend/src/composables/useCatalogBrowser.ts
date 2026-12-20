import { computed, onBeforeUnmount, ref, type ComputedRef } from 'vue'
import { useRoute, useRouter, type LocationQueryRaw } from 'vue-router'
import {
  isCatalogAbortError,
  isSnapshotExpiredError,
  listPublicModels
} from '@/api/catalog'
import type { CatalogModelSummary } from '@/features/catalog/contract'
import { MODALITY_FILTER_PILLS, type ModalityFilterKey } from '@/features/catalog/statusPresentation'
import { normalizeVendorSlug, resolveCatalogModelVendor } from '@/features/catalog/vendors'
import { toCatalogModelVM, type CatalogModelVM } from '@/features/catalog/viewModel'

export type BrowserAvailabilityFilter = 'all' | 'live' | 'catalog_only'
export type BrowserBillingFilter = 'all' | 'free'
export type CatalogSortKey = 'name' | 'price_input' | 'context' | 'ttft' | 'availability'
export type CatalogViewMode = 'table' | 'cards'

export interface UseCatalogBrowserOptions {
  isZh: ComputedRef<boolean>
  defaultSort?: CatalogSortKey
  defaultAvailability?: BrowserAvailabilityFilter
  pageLimit?: number
  syncQuery?: boolean
}

const FAVORITES_STORAGE_KEY = 'omnihive:public:favorite-models'
const COMPARE_STORAGE_KEY = 'omnihive:public:compare-models'
const MAX_SNAPSHOT_RESET_ATTEMPTS = 3

const VALID_MODALITY_PILLS = new Set(MODALITY_FILTER_PILLS.map((pill) => pill.key))

function parseQueryString(val: unknown): string {
  if (Array.isArray(val)) return String(val[0] ?? '').trim()
  return typeof val === 'string' ? val.trim() : ''
}

function parseQueryArray(val: unknown): string[] {
  if (Array.isArray(val)) {
    return val.map((item) => String(item ?? '').trim()).filter(Boolean)
  }
  if (typeof val === 'string' && val.trim()) {
    return val
      .split(',')
      .map((item) => item.trim())
      .filter(Boolean)
  }
  return []
}

function parseModalityPill(val: string): ModalityFilterKey {
  const normalized = val.trim().toLowerCase()
  if (normalized === 'embeddings') return 'embedding'
  if (normalized === 'speech') return 'speech_synthesis'
  if (normalized === 'image') return 'image_generation'
  if (normalized === 'video') return 'video_generation'
  if (normalized === 'audio') return 'audio_generation'
  return VALID_MODALITY_PILLS.has(normalized as ModalityFilterKey)
    ? (normalized as ModalityFilterKey)
    : 'all'
}

function matchesBillingFilter(vm: CatalogModelVM, filter: BrowserBillingFilter): boolean {
  if (filter === 'free') {
    return vm.billing.state === 'free'
  }
  return true
}

function matchesAvailabilityFilter(
  vm: CatalogModelVM,
  filter: BrowserAvailabilityFilter
): boolean {
  switch (filter) {
    case 'all':
      return true
    case 'live':
      return vm.availability.state === 'live'
    case 'catalog_only':
      return vm.availability.state === 'catalog_only'
  }
}

export function useCatalogBrowser(options: UseCatalogBrowserOptions) {
  const route = useRoute()
  const router = useRouter()
  const defaultSort = options.defaultSort ?? 'availability'
  const defaultAvailability = options.defaultAvailability ?? 'all'
  const pageLimit = options.pageLimit ?? 100
  const syncQuery = options.syncQuery ?? true

  const initialAvailabilityRaw = parseQueryString(
    route.query.availability_state || route.query.availability
  )
  const initialAvailability: BrowserAvailabilityFilter =
    initialAvailabilityRaw === 'all' ||
    initialAvailabilityRaw === 'live' ||
    initialAvailabilityRaw === 'catalog_only'
      ? initialAvailabilityRaw
      : defaultAvailability

  const initialBillingRaw = parseQueryString(route.query.billing)
  const initialBilling: BrowserBillingFilter = initialBillingRaw === 'free' ? 'free' : 'all'

  const initialChannelRaw = parseQueryString(route.query.channel || route.query.modality_pill)
  const initialModalityRaw = parseQueryString(route.query.modality)
  const initialModalityPill: ModalityFilterKey =
    parseModalityPill(initialModalityRaw || initialChannelRaw)

  const initialSortRaw = parseQueryString(route.query.sort)
  const initialSort: CatalogSortKey =
    initialSortRaw === 'name' ||
    initialSortRaw === 'price_input' ||
    initialSortRaw === 'context' ||
    initialSortRaw === 'ttft' ||
    initialSortRaw === 'availability'
      ? initialSortRaw
      : defaultSort

  const initialViewRaw = parseQueryString(route.query.view)
  const viewMode = ref<CatalogViewMode>(initialViewRaw === 'cards' ? 'cards' : 'table')

  const models = ref<CatalogModelSummary[]>([])
  const nextCursor = ref<string | null>(null)
  const asOf = ref<string | null>(null)
  const loading = ref(true)
  const loadingMore = ref(false)
  const error = ref<unknown>(null)
  const paginationError = ref<unknown>(null)
  const paginationSnapshotExpired = ref(false)
  const snapshotResetAttempts = ref(0)

  const query = ref(parseQueryString(route.query.q))
  const sort = ref<CatalogSortKey>(initialSort)
  const availabilityState = ref<BrowserAvailabilityFilter>(initialAvailability)
  const billingFilter = ref<BrowserBillingFilter>(initialBilling)
  const activeModalityPill = ref<ModalityFilterKey>(initialModalityPill)
  const selectedActions = ref<string[]>(parseQueryArray(route.query.action))
  const selectedProtocols = ref<string[]>(parseQueryArray(route.query.protocol))
  const selectedRegions = ref<string[]>(parseQueryArray(route.query.region))
  const selectedRetentions = ref<string[]>(
    parseQueryArray(route.query.retention).filter((item) => item === 'zero')
  )
  const initialVendors = [
    ...new Set(parseQueryArray(route.query.vendor).map(normalizeVendorSlug).filter(Boolean))
  ]
  const vendors = ref<string[]>(initialVendors)
  const vendorOptions = ref<string[]>([...initialVendors].sort())
  const discoveredRegions = ref<string[]>([])

  // Deprecated compatibility refs for un-migrated public views (never read/write URL or API).
  const originFilter = ref<string>('all')
  const providers = ref<string[]>([])
  const selectedModalities = computed<string[]>(() =>
    activeModalityPill.value === 'all' ? [] : [activeModalityPill.value]
  )

  const favoriteIds = ref<string[]>([])
  const onlyFavorites = ref(false)
  const compareIds = ref<string[]>([])
  const compareLabelCache = ref<Record<string, string>>({})

  let requestSeq = 0
  let appliedQuery = query.value.trim()
  let activeAbortController: AbortController | null = null

  function loadPersistedBrowserState(): void {
    if (typeof window === 'undefined') return
    try {
      const rawFavs = window.localStorage.getItem(FAVORITES_STORAGE_KEY)
      if (rawFavs) {
        const parsed = JSON.parse(rawFavs)
        if (Array.isArray(parsed)) {
          favoriteIds.value = parsed.map(String).filter(Boolean)
        }
      }
    } catch {
      // Ignore storage read errors in sandboxed contexts
    }
    try {
      const rawCompare = window.sessionStorage.getItem(COMPARE_STORAGE_KEY)
      if (rawCompare) {
        const parsed = JSON.parse(rawCompare)
        if (Array.isArray(parsed)) {
          compareIds.value = parsed.map(String).filter(Boolean).slice(0, 3)
        }
      }
    } catch {
      // Ignore storage read errors
    }
  }

  function persistFavorites(): void {
    if (typeof window === 'undefined') return
    try {
      window.localStorage.setItem(FAVORITES_STORAGE_KEY, JSON.stringify(favoriteIds.value))
    } catch {
      // Ignore storage write errors
    }
  }

  function persistCompareIds(): void {
    if (typeof window === 'undefined') return
    try {
      window.sessionStorage.setItem(COMPARE_STORAGE_KEY, JSON.stringify(compareIds.value))
    } catch {
      // Ignore storage write errors
    }
  }

  function syncUrlQuery(): void {
    if (!syncQuery || typeof router?.replace !== 'function') return
    const nextQuery: LocationQueryRaw = {}
    if (query.value.trim()) nextQuery.q = query.value.trim()
    if (availabilityState.value !== defaultAvailability) {
      nextQuery.availability_state = availabilityState.value
    }
    if (billingFilter.value !== 'all') nextQuery.billing = billingFilter.value
    if (activeModalityPill.value !== 'all') nextQuery.modality = activeModalityPill.value
    if (selectedProtocols.value.length) nextQuery.protocol = selectedProtocols.value
    if (selectedRegions.value.length) nextQuery.region = selectedRegions.value
    if (selectedRetentions.value.length) nextQuery.retention = selectedRetentions.value
    if (vendors.value.length) nextQuery.vendor = vendors.value
    if (sort.value !== defaultSort) nextQuery.sort = sort.value
    if (viewMode.value !== 'table') nextQuery.view = viewMode.value
    void Promise.resolve(router.replace({ query: nextQuery })).catch(() => {})
  }

  const favoriteSet = computed(() => new Set(favoriteIds.value))
  const compareSet = computed(() => new Set(compareIds.value))

  const filterByConnection = defaultAvailability === 'all'
  const onlyConnected = computed(() => availabilityState.value === 'live')
  const freeOnly = computed(() => billingFilter.value === 'free')
  const zeroRetentionOnly = computed(() => selectedRetentions.value.includes('zero'))

  function toggleFavorite(id: string): void {
    if (favoriteSet.value.has(id)) {
      favoriteIds.value = favoriteIds.value.filter((item) => item !== id)
    } else {
      favoriteIds.value = [...favoriteIds.value, id]
    }
    persistFavorites()
  }

  function toggleCompare(id: string): void {
    if (compareSet.value.has(id)) {
      compareIds.value = compareIds.value.filter((item) => item !== id)
    } else if (compareIds.value.length < 3) {
      const match = models.value.find((item) => item.id === id)
      if (match) {
        compareLabelCache.value = {
          ...compareLabelCache.value,
          [id]: match.display_name || match.model || id
        }
      }
      compareIds.value = [...compareIds.value, id]
    }
    persistCompareIds()
  }

  function clearCompare(): void {
    compareIds.value = []
    persistCompareIds()
  }

  function compareLabel(id: string): string {
    const cached = compareLabelCache.value[id]
    if (cached) return cached
    const match = models.value.find((item) => item.id === id)
    return match?.display_name || match?.model || id
  }

  const viewModels = computed<CatalogModelVM[]>(() =>
    models.value.map((item) =>
      toCatalogModelVM(item, null, { isZh: options.isZh.value, perspective: 'public' })
    )
  )

  const displayedViewModels = computed<CatalogModelVM[]>(() => {
    let list = viewModels.value
    if (availabilityState.value !== 'all') {
      const filteredByAvail = list.filter((vm) =>
        filterByConnection && typeof vm.raw.connected === 'boolean'
          ? vm.raw.connected === (availabilityState.value === 'live')
          : matchesAvailabilityFilter(vm, availabilityState.value)
      )
      const anyHasExplicitAvailability = list.some((vm) => vm.availability.state !== 'unknown')
      if (anyHasExplicitAvailability) {
        list = filteredByAvail
      }
    }
    if (billingFilter.value !== 'all') {
      list = list.filter((vm) => matchesBillingFilter(vm, billingFilter.value))
    }
    if (onlyFavorites.value) {
      list = list.filter((vm) => favoriteSet.value.has(vm.id))
    }
    return list
  })

  const hasClientSideFilter = computed(
    () => onlyFavorites.value || billingFilter.value !== 'all'
  )

  const activeFilters = computed(
    () =>
      availabilityState.value !== defaultAvailability ||
      billingFilter.value !== 'all' ||
      activeModalityPill.value !== 'all' ||
      vendors.value.length > 0 ||
      selectedActions.value.length > 0 ||
      selectedProtocols.value.length > 0 ||
      selectedRegions.value.length > 0 ||
      selectedRetentions.value.length > 0 ||
      onlyFavorites.value ||
      query.value.trim().length > 0
  )

  async function load(
    reset = true,
    loadOptions: { preserveSnapshotAttempts?: boolean } = {}
  ): Promise<void> {
    if (!reset && (loading.value || loadingMore.value || !nextCursor.value)) return
    const currentRequest = ++requestSeq
    if (reset) {
      activeAbortController?.abort()
    }
    const controller = new AbortController()
    activeAbortController = controller

    paginationError.value = null
    paginationSnapshotExpired.value = false
    if (reset) {
      appliedQuery = query.value.trim()
      loadingMore.value = false
      loading.value = true
      error.value = null
    } else {
      loadingMore.value = true
    }
    try {
      const backendModalities =
        activeModalityPill.value !== 'all' ? [activeModalityPill.value] : undefined
      const page = await listPublicModels(
        {
          q: appliedQuery || undefined,
          vendor: vendors.value.length ? vendors.value : undefined,
          action: selectedActions.value.length ? selectedActions.value : undefined,
          modality: backendModalities,
          protocol: selectedProtocols.value.length ? selectedProtocols.value : undefined,
          region: selectedRegions.value.length ? selectedRegions.value : undefined,
          retention: selectedRetentions.value.length ? selectedRetentions.value : undefined,
          connected: filterByConnection && availabilityState.value !== 'all' ? availabilityState.value === 'live' : undefined,
          availability_state:
            !filterByConnection && (availabilityState.value === 'live' || availabilityState.value === 'catalog_only')
              ? availabilityState.value
              : undefined,
          billing: billingFilter.value === 'free' ? 'free' : undefined,
          sort: sort.value,
          cursor: reset ? undefined : nextCursor.value ?? undefined,
          limit: pageLimit
        },
        { signal: controller.signal }
      )
      if (currentRequest !== requestSeq) return

      const incoming = page.items ?? []
      if (page.vendors) {
        vendorOptions.value = [
          ...new Set([...page.vendors.map(normalizeVendorSlug).filter(Boolean), ...vendors.value])
        ].sort()
      }
      if (selectedRegions.value.length === 0) {
        const seenRegions = new Set(discoveredRegions.value)
        for (const model of incoming) {
          for (const reg of model.regions ?? []) {
            const cleaned = reg?.trim().toLowerCase()
            if (cleaned && cleaned !== 'unknown') seenRegions.add(cleaned)
          }
        }
        discoveredRegions.value = [...seenRegions].sort()
      }
      if (
        !appliedQuery &&
        activeModalityPill.value === 'all' &&
        !vendors.value.length &&
        !selectedActions.value.length &&
        !selectedProtocols.value.length &&
        !selectedRegions.value.length &&
        !selectedRetentions.value.length
      ) {
        const seenVendors = new Set(vendorOptions.value)
        for (const model of incoming) {
          const vendor = resolveCatalogModelVendor(model)
          if (vendor) seenVendors.add(vendor)
        }
        vendorOptions.value = [...seenVendors].sort()
      }

      if (incoming.length) {
        const nextCache = { ...compareLabelCache.value }
        for (const item of incoming) {
          nextCache[item.id] = item.display_name || item.model || item.id
        }
        compareLabelCache.value = nextCache
      }
      models.value = reset ? incoming : [...models.value, ...incoming]
      nextCursor.value = page.next_cursor ?? null
      asOf.value = page.as_of ?? null
      if (reset && !loadOptions.preserveSnapshotAttempts) {
        snapshotResetAttempts.value = 0
      }
    } catch (err) {
      if (currentRequest === requestSeq && !isCatalogAbortError(err)) {
        if (reset) {
          error.value = err
        } else if (isSnapshotExpiredError(err)) {
          nextCursor.value = null
          if (snapshotResetAttempts.value < 1) {
            snapshotResetAttempts.value += 1
            void load(true, { preserveSnapshotAttempts: true })
            return
          }
          paginationError.value = err
          paginationSnapshotExpired.value = true
        } else {
          paginationError.value = err
        }
      }
    } finally {
      if (currentRequest === requestSeq) {
        loading.value = false
        loadingMore.value = false
      }
    }
  }

  function retryPagination(): void {
    if (paginationSnapshotExpired.value) {
      if (snapshotResetAttempts.value >= MAX_SNAPSHOT_RESET_ATTEMPTS) return
      snapshotResetAttempts.value += 1
      void load(true, { preserveSnapshotAttempts: true })
      return
    }
    void load(false)
  }

  function toggleFilterByKey(
    kind: 'action' | 'modality' | 'protocol' | 'provider' | 'vendor' | 'region' | 'retention',
    item: string
  ): void {
    if (kind === 'provider') return
    snapshotResetAttempts.value = 0
    if (kind === 'modality') {
      const pill = parseModalityPill(item)
      activeModalityPill.value = activeModalityPill.value === pill ? 'all' : pill
      syncUrlQuery()
      void load(true)
      return
    }
    const map = {
      action: selectedActions,
      protocol: selectedProtocols,
      vendor: vendors,
      region: selectedRegions,
      retention: selectedRetentions
    }
    const target = map[kind]
    const value = kind === 'vendor' ? normalizeVendorSlug(item) : item
    if (!value) return
    if (kind === 'retention' && value !== 'zero') return
    target.value = target.value.includes(value)
      ? target.value.filter((entry) => entry !== value)
      : [...target.value, value]
    syncUrlQuery()
    void load(true)
  }

  function selectAvailabilityState(next: BrowserAvailabilityFilter): void {
    snapshotResetAttempts.value = 0
    availabilityState.value = next
    syncUrlQuery()
    void load(true)
  }

  function setOnlyConnected(enabled: boolean): void {
    selectAvailabilityState(enabled ? 'live' : 'all')
  }

  function selectBillingFilter(next: BrowserBillingFilter): void {
    snapshotResetAttempts.value = 0
    billingFilter.value = next === 'free' ? 'free' : 'all'
    syncUrlQuery()
    void load(true)
  }

  function setFreeOnly(enabled: boolean): void {
    selectBillingFilter(enabled ? 'free' : 'all')
  }

  function setZeroRetentionOnly(enabled: boolean): void {
    snapshotResetAttempts.value = 0
    selectedRetentions.value = enabled ? ['zero'] : []
    syncUrlQuery()
    void load(true)
  }

  /** @deprecated Origin filtering is removed from customer UI. */
  function selectOriginFilter(_next?: string): void {
    // No-op retained temporarily for un-migrated public views.
  }

  function selectModalityPill(next: ModalityFilterKey): void {
    snapshotResetAttempts.value = 0
    activeModalityPill.value = next
    syncUrlQuery()
    void load(true)
  }

  function setSort(next: CatalogSortKey): void {
    sort.value = next
    syncUrlQuery()
    void load(true)
  }

  function setViewMode(next: CatalogViewMode): void {
    viewMode.value = next
    syncUrlQuery()
  }

  function submitSearch(): void {
    snapshotResetAttempts.value = 0
    syncUrlQuery()
    void load(true)
  }

  function resetFilters(): void {
    snapshotResetAttempts.value = 0
    query.value = ''
    availabilityState.value = defaultAvailability
    billingFilter.value = 'all'
    activeModalityPill.value = 'all'
    vendors.value = []
    selectedActions.value = []
    selectedProtocols.value = []
    selectedRegions.value = []
    selectedRetentions.value = []
    onlyFavorites.value = false
    sort.value = defaultSort
    syncUrlQuery()
    void load(true)
  }

  function clearAllFiltersIncludingAvailability(): void {
    snapshotResetAttempts.value = 0
    query.value = ''
    availabilityState.value = 'all'
    billingFilter.value = 'all'
    activeModalityPill.value = 'all'
    vendors.value = []
    selectedActions.value = []
    selectedProtocols.value = []
    selectedRegions.value = []
    selectedRetentions.value = []
    onlyFavorites.value = false
    sort.value = defaultSort
    syncUrlQuery()
    void load(true)
  }

  onBeforeUnmount(() => {
    requestSeq++
    activeAbortController?.abort()
    activeAbortController = null
  })

  return {
    MAX_SNAPSHOT_RESET_ATTEMPTS,
    models,
    viewModels,
    displayedViewModels,
    nextCursor,
    asOf,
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
    originFilter,
    activeModalityPill,
    viewMode,
    onlyConnected,
    freeOnly,
    zeroRetentionOnly,
    selectedActions,
    selectedModalities,
    selectedProtocols,
    selectedRegions,
    selectedRetentions,
    providers,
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
    setOnlyConnected,
    selectBillingFilter,
    setFreeOnly,
    setZeroRetentionOnly,
    selectOriginFilter,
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
  }
}
