import { computed, onBeforeUnmount, ref, type ComputedRef } from 'vue'
import { useRoute, useRouter, type LocationQueryRaw } from 'vue-router'
import {
  isCatalogAbortError,
  isSnapshotExpiredError,
  listPublicModels
} from '@/api/catalog'
import type { CatalogBillingState, CatalogListParams, CatalogModelSummary } from '@/features/catalog/contract'
import { MODALITY_FILTER_PILLS, type ModalityFilterKey } from '@/features/catalog/statusPresentation'
import { normalizeVendorSlug, resolveCatalogModelVendor } from '@/features/catalog/vendors'
import { toCatalogModelVM, type CatalogModelVM } from '@/features/catalog/viewModel'

export type BrowserAvailabilityFilter = 'all' | 'live' | 'catalog_only' | 'unavailable'
export type BrowserBillingFilter = 'all' | 'varies' | CatalogBillingState
export type CatalogSortKey = 'name' | 'price_input' | 'context' | 'ttft' | 'availability'
export type CatalogViewMode = 'table' | 'cards'
type CatalogAvailabilityAxis = NonNullable<CatalogListParams['availability']>

export interface CatalogCompatibilityFilters {
  availability: BrowserAvailabilityFilter
  availabilityAxis: CatalogAvailabilityAxis | undefined
  explicitAvailabilityState: boolean
  defaultAvailability: BrowserAvailabilityFilter
  connected: boolean | undefined
  billing: BrowserBillingFilter
  providers: string[]
  actions: string[]
  modalities: string[]
  regions: string[]
  retentions: string[]
}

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
const VALID_BILLING_FILTERS = new Set<string>([
  'priced', 'free', 'conditional', 'partial', 'conflict', 'unpriced', 'error', 'unknown', 'varies'
])

function parseQueryString(val: unknown): string {
  if (Array.isArray(val)) return String(val[0] ?? '').trim()
  return typeof val === 'string' ? val.trim() : ''
}

function parseQueryArray(val: unknown): string[] {
  const values = Array.isArray(val) ? val : [val]
  return values.flatMap((item) =>
    typeof item === 'string' ? item.split(',').map((part) => part.trim()).filter(Boolean) : []
  )
}

export function parseModalityPill(val: string): ModalityFilterKey {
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
  if (filter === 'all') return true
  if (filter === 'priced') return ['priced', 'conditional', 'partial'].includes(vm.billing.state)
  if (filter === 'varies') return vm.billing.isGroupVarying
  return vm.billing.state === filter
}

function supportsInput(model: CatalogModelSummary, input: string): boolean {
  const name = input.toLowerCase()
  const modalities = (model.modalities ?? []).map((value) => value.trim().toLowerCase())
  if (modalities.includes(name)) return true
  if (name === 'audio') return modalities.includes('speech')
  return name === 'embedding' && (
    modalities.includes('embeddings') ||
    (model.actions ?? []).some((action) => action.toLowerCase().includes('embedding'))
  )
}

function isAvailabilityFilter(value: string): value is BrowserAvailabilityFilter {
  return value === 'all' || value === 'live' || value === 'catalog_only' || value === 'unavailable'
}

function matchesAvailabilityFilter(
  vm: CatalogModelVM,
  filter: BrowserAvailabilityFilter
): boolean {
  if (filter === 'all') return true
  if (filter === 'unavailable') {
    if (vm.raw.availability?.state) return vm.raw.availability.state === 'unavailable'
    return vm.availability.state === 'unavailable' || vm.availability.state === 'listed_unrouted'
  }
  const rawState = vm.raw.availability_state
  return (rawState === 'live' || rawState === 'catalog_only' ? rawState : vm.availability.state) === filter
}

export function useCatalogBrowser(options: UseCatalogBrowserOptions) {
  const route = useRoute()
  const router = useRouter()
  const defaultSort = options.defaultSort ?? 'availability'
  const defaultAvailability = options.defaultAvailability ?? 'all'
  const pageLimit = options.pageLimit ?? 100
  const syncQuery = options.syncQuery ?? true

  const initialConnectionRaw = parseQueryString(route.query.connected)
  const initialConnection =
    initialConnectionRaw === 'true' ? true : initialConnectionRaw === 'false' ? false : undefined
  const initialAvailabilityStateRaw = parseQueryString(route.query.availability_state)
  const initialAvailabilityAxisRaw = parseQueryString(route.query.availability)
  const initialAvailabilityRaw = initialAvailabilityStateRaw || initialAvailabilityAxisRaw
  const initialIndependentAvailability =
    ['live', 'unavailable', 'requires_scope', 'unknown'].includes(initialAvailabilityAxisRaw) &&
    (['all', 'live', 'catalog_only'].includes(initialAvailabilityStateRaw) ||
      (!initialAvailabilityStateRaw && ['requires_scope', 'unknown'].includes(initialAvailabilityAxisRaw)))
      ? initialAvailabilityAxisRaw as CatalogAvailabilityAxis
      : undefined
  const initialAvailability = isAvailabilityFilter(initialAvailabilityRaw)
    ? initialAvailabilityRaw
    : initialConnection === undefined ? defaultAvailability : 'all'

  const initialBillingRaw = parseQueryString(route.query.billing)
  const initialBilling: BrowserBillingFilter = VALID_BILLING_FILTERS.has(initialBillingRaw)
    ? initialBillingRaw as BrowserBillingFilter
    : 'all'

  const initialChannelRaw = parseQueryString(route.query.channel || route.query.modality_pill)
  const initialModalities = parseQueryArray(route.query.modality).filter((value) => value !== 'all')
  const legacyChannel = parseModalityPill(initialChannelRaw)
  // Older links used channel for the server query and modality for an additional input filter.
  const inputModalities = ref(legacyChannel === 'all' ? [] : initialModalities)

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
  const selectedAvailabilityState = ref<BrowserAvailabilityFilter>(initialAvailability)
  const availabilityAxis = ref<CatalogAvailabilityAxis | undefined>(initialIndependentAvailability)
  const connectionFilter = ref<boolean | undefined>(initialConnection)
  const connectionBookmark = ref(initialConnection !== undefined)
  const explicitAvailabilityState = ref(isAvailabilityFilter(initialAvailabilityRaw))
  // Pricing toggles publication by default. An explicit connection query is independent.
  const availabilityState = computed<BrowserAvailabilityFilter>(() => {
    if (connectionFilter.value === true) return 'live'
    if (selectedAvailabilityState.value === 'live' &&
        (connectionFilter.value !== undefined || explicitAvailabilityState.value || defaultAvailability !== 'live')) {
      return 'all'
    }
    return selectedAvailabilityState.value
  })
  const billingFilter = ref<BrowserBillingFilter>(initialBilling)
  const selectedModalities = ref<string[]>(
    legacyChannel === 'all' ? initialModalities : [legacyChannel]
  )
  const activeModalityPill = computed(() => parseModalityPill(selectedModalities.value[0] ?? ''))
  const selectedActions = ref<string[]>(parseQueryArray(route.query.action))
  const selectedProtocols = ref<string[]>(parseQueryArray(route.query.protocol))
  const selectedRegions = ref<string[]>(parseQueryArray(route.query.region))
  const selectedRetentions = ref<string[]>(parseQueryArray(route.query.retention))
  const providers = ref<string[]>(parseQueryArray(route.query.provider))
  const initialVendors = [
    ...new Set(parseQueryArray(route.query.vendor).map(normalizeVendorSlug).filter(Boolean))
  ]
  const vendors = ref<string[]>(initialVendors)
  const vendorOptions = ref<string[]>([...initialVendors].sort())
  const discoveredRegions = ref<string[]>([])

  const compatibilityFilters = computed<CatalogCompatibilityFilters>(() => ({
    availability: selectedAvailabilityState.value,
    availabilityAxis: availabilityAxis.value,
    explicitAvailabilityState: explicitAvailabilityState.value,
    defaultAvailability,
    connected: connectionFilter.value,
    billing: billingFilter.value,
    providers: providers.value,
    actions: selectedActions.value,
    modalities: [...selectedModalities.value, ...inputModalities.value],
    regions: selectedRegions.value,
    retentions: selectedRetentions.value
  }))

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
    const nextQuery: LocationQueryRaw = { ...route.query }
    for (const key of [
      'q', 'availability_state', 'connected', 'billing', 'channel', 'modality_pill', 'origin',
      'modality', 'action', 'protocol', 'region', 'retention', 'provider', 'vendor', 'sort', 'view'
    ]) {
      delete nextQuery[key]
    }
    const availability = parseQueryString(route.query.availability)
    if (isAvailabilityFilter(availability) || availability === 'requires_scope' || availability === 'unknown') {
      delete nextQuery.availability
    }
    if (query.value.trim()) nextQuery.q = query.value.trim()
    if (selectedAvailabilityState.value !== defaultAvailability ||
        (availabilityAxis.value !== undefined && selectedAvailabilityState.value === 'all') ||
        ((connectionFilter.value !== undefined || explicitAvailabilityState.value) &&
          selectedAvailabilityState.value !== 'all')) {
      if (selectedAvailabilityState.value === 'unavailable') {
        nextQuery.availability = 'unavailable'
      } else {
        nextQuery.availability_state = selectedAvailabilityState.value
      }
    }
    if (availabilityAxis.value !== undefined) nextQuery.availability = availabilityAxis.value
    if (connectionFilter.value !== undefined) nextQuery.connected = String(connectionFilter.value)
    if (billingFilter.value !== 'all') nextQuery.billing = billingFilter.value
    if (inputModalities.value.length) {
      nextQuery.channel = activeModalityPill.value
      nextQuery.modality = inputModalities.value
    } else if (selectedModalities.value.length) {
      nextQuery.modality = selectedModalities.value.length === 1
        ? selectedModalities.value[0]
        : selectedModalities.value
    }
    if (selectedActions.value.length) nextQuery.action = selectedActions.value
    if (selectedProtocols.value.length) nextQuery.protocol = selectedProtocols.value
    if (selectedRegions.value.length) nextQuery.region = selectedRegions.value
    if (selectedRetentions.value.length) nextQuery.retention = selectedRetentions.value
    if (providers.value.length) nextQuery.provider = providers.value
    if (vendors.value.length) nextQuery.vendor = vendors.value
    if (sort.value !== defaultSort) nextQuery.sort = sort.value
    if (viewMode.value !== 'table') nextQuery.view = viewMode.value
    void Promise.resolve(router.replace({ query: nextQuery, hash: route.hash })).catch(() => {})
  }

  const favoriteSet = computed(() => new Set(favoriteIds.value))
  const compareSet = computed(() => new Set(compareIds.value))

  const onlyConnected = computed(() => connectionFilter.value === true)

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
    if (selectedAvailabilityState.value !== 'all') {
      const anyHasExplicitAvailability = list.some(
        (vm) => Boolean(vm.raw.availability_state) || vm.availability.state !== 'unknown'
      )
      if (anyHasExplicitAvailability) {
        list = list.filter((vm) => matchesAvailabilityFilter(vm, selectedAvailabilityState.value))
      }
    }
    if (availabilityAxis.value !== undefined) {
      list = list.filter(
        (vm) => !vm.raw.availability?.state || vm.raw.availability.state === availabilityAxis.value
      )
    }
    if (connectionFilter.value !== undefined) {
      list = list.filter(
        (vm) => typeof vm.raw.connected !== 'boolean' || vm.raw.connected === connectionFilter.value
      )
    }
    if (billingFilter.value !== 'all') {
      list = list.filter((vm) => matchesBillingFilter(vm, billingFilter.value))
    }
    if (onlyFavorites.value) {
      list = list.filter((vm) => favoriteSet.value.has(vm.id))
    }
    if (inputModalities.value.length) {
      list = list.filter((vm) => inputModalities.value.some((input) => supportsInput(vm.raw, input)))
    }
    return list
  })

  const hasClientSideFilter = computed(
    () => onlyFavorites.value || billingFilter.value !== 'all' || inputModalities.value.length > 0
  )

  const hasNonAvailabilityFilter = computed(
    () =>
      billingFilter.value !== 'all' ||
      selectedModalities.value.length > 0 ||
      providers.value.length > 0 ||
      vendors.value.length > 0 ||
      selectedActions.value.length > 0 ||
      selectedProtocols.value.length > 0 ||
      selectedRegions.value.length > 0 ||
      selectedRetentions.value.length > 0 ||
      onlyFavorites.value ||
      query.value.trim().length > 0
  )
  const activeFilters = computed(
    () =>
      selectedAvailabilityState.value !== defaultAvailability ||
      (explicitAvailabilityState.value && selectedAvailabilityState.value !== 'all') ||
      availabilityAxis.value !== undefined ||
      connectionFilter.value !== undefined ||
      hasNonAvailabilityFilter.value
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
      const backendModalities = selectedModalities.value.length ? selectedModalities.value : undefined
      const page = await listPublicModels(
        {
          q: appliedQuery || undefined,
          vendor: vendors.value.length ? vendors.value : undefined,
          provider: providers.value.length ? providers.value : undefined,
          action: selectedActions.value.length ? selectedActions.value : undefined,
          modality: backendModalities,
          protocol: selectedProtocols.value.length ? selectedProtocols.value : undefined,
          region: selectedRegions.value.length ? selectedRegions.value : undefined,
          retention: selectedRetentions.value.length ? selectedRetentions.value : undefined,
          connected: connectionFilter.value,
          availability_state:
            selectedAvailabilityState.value === 'live' || selectedAvailabilityState.value === 'catalog_only'
              ? selectedAvailabilityState.value
              : undefined,
          availability: selectedAvailabilityState.value === 'unavailable'
            ? 'unavailable'
            : availabilityAxis.value,
          billing:
            billingFilter.value === 'all'
              ? undefined
              : billingFilter.value === 'varies' ? 'conflict' : billingFilter.value,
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
        !selectedModalities.value.length &&
        !vendors.value.length &&
        !providers.value.length &&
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
    snapshotResetAttempts.value = 0
    if (kind === 'modality') {
      const pill = parseModalityPill(item)
      selectModalityPill(activeModalityPill.value === pill ? 'all' : pill)
      return
    }
    const map = {
      action: selectedActions,
      protocol: selectedProtocols,
      provider: providers,
      vendor: vendors,
      region: selectedRegions,
      retention: selectedRetentions
    }
    const target = map[kind]
    const value = kind === 'vendor' ? normalizeVendorSlug(item) : item
    if (!value) return
    target.value = target.value.includes(value)
      ? target.value.filter((entry) => entry !== value)
      : [...target.value, value]
    syncUrlQuery()
    void load(true)
  }

  function selectAvailabilityState(next: BrowserAvailabilityFilter | 'connected' | 'connection-off'): void {
    snapshotResetAttempts.value = 0
    if (next === 'connected' || next === 'connection-off') {
      const usePricingDefault = defaultAvailability === 'live' &&
        !connectionBookmark.value &&
        (!explicitAvailabilityState.value || selectedAvailabilityState.value === 'all')
      if (usePricingDefault) {
        selectedAvailabilityState.value = next === 'connected' ? 'live' : 'all'
        explicitAvailabilityState.value = false
      } else {
        connectionFilter.value = next === 'connected' ? true : undefined
      }
    } else {
      selectedAvailabilityState.value = next
      explicitAvailabilityState.value = next !== 'all'
      availabilityAxis.value = undefined
      connectionFilter.value = undefined
      connectionBookmark.value = false
    }
    syncUrlQuery()
    void load(true)
  }

  function setOnlyConnected(enabled: boolean): void {
    selectAvailabilityState(enabled ? 'connected' : 'connection-off')
  }

  function selectBillingFilter(next: BrowserBillingFilter): void {
    snapshotResetAttempts.value = 0
    billingFilter.value = next
    syncUrlQuery()
    void load(true)
  }

  function setZeroRetentionOnly(enabled: boolean): void {
    snapshotResetAttempts.value = 0
    selectedRetentions.value = enabled
      ? [...new Set([...selectedRetentions.value, 'zero'])]
      : selectedRetentions.value.filter((value) => value !== 'zero')
    syncUrlQuery()
    void load(true)
  }

  function selectModalityPill(next: ModalityFilterKey): void {
    snapshotResetAttempts.value = 0
    inputModalities.value = []
    selectedModalities.value = next === 'all' ? [] : [next]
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

  function clearFilters(availability: BrowserAvailabilityFilter): void {
    snapshotResetAttempts.value = 0
    query.value = ''
    selectedAvailabilityState.value = availability
    explicitAvailabilityState.value = false
    availabilityAxis.value = undefined
    connectionFilter.value = undefined
    connectionBookmark.value = false
    billingFilter.value = 'all'
    inputModalities.value = []
    selectedModalities.value = []
    providers.value = []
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

  function resetFilters(): void {
    clearFilters(defaultAvailability)
  }

  function clearEmptyStateFilters(): void {
    clearFilters(hasNonAvailabilityFilter.value ? defaultAvailability : 'all')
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
    compatibilityFilters,
    activeModalityPill,
    viewMode,
    onlyConnected,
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
    setZeroRetentionOnly,
    selectModalityPill,
    setSort,
    setViewMode,
    submitSearch,
    resetFilters,
    clearEmptyStateFilters,
    toggleFavorite,
    toggleCompare,
    clearCompare,
    compareLabel
  }
}
