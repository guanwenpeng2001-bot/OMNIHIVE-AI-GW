import { formatDateTimeWithZone } from '@/utils/format'
import Pagination from '@/components/common/Pagination.vue'
import UsageTable from '@/components/admin/usage/UsageTable.vue'
import UsageStatsCards from '@/components/admin/usage/UsageStatsCards.vue'
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, ref } from 'vue'

import UsageView from '../UsageView.vue'

const { list, getStats, getSnapshotV2, getById, getModelStats, listErrorLogs, routeQuery, fetchUsageExportRows, downloadUsageCsv, xlsxToFile, writeXlsxFile, showError } = vi.hoisted(() => {
  vi.stubGlobal('localStorage', {
    getItem: vi.fn(() => null),
    setItem: vi.fn(),
    removeItem: vi.fn(),
  })

  return {
    list: vi.fn(),
    getStats: vi.fn(),
    getSnapshotV2: vi.fn(),
    getById: vi.fn(),
    getModelStats: vi.fn(),
    listErrorLogs: vi.fn(),
    routeQuery: {} as Record<string, string>,
    fetchUsageExportRows: vi.fn(),
    downloadUsageCsv: vi.fn(),
    showError: vi.fn(),
    xlsxToFile: vi.fn(),
    writeXlsxFile: vi.fn(() => ({ toFile: xlsxToFile, toBlob: vi.fn() })),
  }
})

const messages: Record<string, string> = {
  'admin.dashboard.timeRange': 'Time Range',
  'admin.dashboard.day': 'Day',
  'admin.dashboard.hour': 'Hour',
  'admin.usage.failedToLoadUser': 'Failed to load user',
	'admin.usage.requestId': 'Request ID',
	'admin.usage.upstreamRequestId': 'Upstream ID',
	'usage.requestedModel': 'Requested model',
	'usage.sentUpstreamModel': 'Sent upstream model',
	'usage.upstreamResponseModel': 'Upstream response model',
	'usage.upstreamModelMismatch': 'Upstream model mismatch',
	'common.yes': 'Yes',
	'common.no': 'No',
	'usage.exportFailed': 'Export failed',
	'usage.exportHistoryIncomplete': 'Usage history is incomplete',
	'dashboard.rawRetainedFrom': 'Raw records retained from: {time}',
}

const formatLocalDate = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

vi.mock('@/api/admin', () => ({
  adminAPI: {
    usage: {
      list,
      getStats,
    },
    dashboard: {
      getSnapshotV2,
      getModelStats,
    },
    users: {
      getById,
    },
  },
}))

// 导出统一走服务端：一次请求取回行/CSV，不再按页循环拉取。
vi.mock('@/utils/usageExport', () => ({
  ADMIN_USAGE_EXPORT_ENDPOINT: '/admin/usage/export',
  USER_USAGE_EXPORT_ENDPOINT: '/usage/export',
  fetchUsageExportRows,
  downloadUsageCsv,
  usageExportFileName: (start: string, end: string, extension: string) =>
    `usage_${start}_to_${end}.${extension}`,
}))

vi.mock('write-excel-file/browser', () => ({ default: writeXlsxFile }))

vi.mock('@/components/admin/usage/UsageSettlementStatus.vue', () => ({
  default: { template: '<div />' },
}))

vi.mock('@/api/admin/ops', () => ({
  listErrorLogs,
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showWarning: vi.fn(),
    showSuccess: vi.fn(),
    showInfo: vi.fn(),
  }),
}))

vi.mock('@/utils/format', async () => ({
  ...await vi.importActual<typeof import('@/utils/format')>('@/utils/format'),
  formatReasoningEffort: (value: string | null | undefined) => value ?? '-',
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

vi.mock('vue-router', () => ({
  useRoute: () => ({
    query: routeQuery
  })
}))

const AppLayoutStub = { template: '<div><slot /></div>' }
const UsageFiltersStub = defineComponent({
  setup(_, { expose }) {
    const userKeyword = ref('')
    let userSearchRevision = 0
    const setUserKeyword = (email: string) => {
      userSearchRevision += 1
      userKeyword.value = email
    }
    expose({
      getUserSearchRevision: () => userSearchRevision,
      setUserKeyword,
      simulateUserInput: setUserKeyword,
    })
    return { userKeyword }
  },
  template: '<div><span data-test="user-filter-label">{{ userKeyword }}</span><slot name="after-reset" /></div>',
})
const UsageTableStub = {
  props: ['columns'],
  emits: ['userClick'],
  template: '<div data-test="usage-table"><button class="user-click" @click="$emit(\'userClick\', 2)">user</button></div>',
}
const UserTokenRankingStub = {
  emits: ['select-user'],
  template: '<div data-test="ranking"><button class="pick-user" @click="$emit(\'select-user\', 5, \'rank@test.com\')">pick</button></div>',
}
const ModelDistributionChartStub = {
  props: ['metric'],
  emits: ['update:metric'],
  template: `
    <div data-test="model-chart">
      <span class="metric">{{ metric }}</span>
      <button class="switch-metric" @click="$emit('update:metric', 'actual_cost')">switch</button>
    </div>
  `,
}
const GroupDistributionChartStub = {
  props: ['metric'],
  emits: ['update:metric'],
  template: `
    <div data-test="group-chart">
      <span class="metric">{{ metric }}</span>
      <button class="switch-metric" @click="$emit('update:metric', 'actual_cost')">switch</button>
    </div>
  `,
}

const mountRouteFilteredUsageView = (timeZone?: string) => mount(UsageView, {
  props: { timeZone },
  global: { stubs: {
    AppLayout: AppLayoutStub, UsageStatsCards: false, UsageFilters: UsageFiltersStub,
    UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
    UserBalanceHistoryModal: true, Pagination: true, Select: true,
    DateRangePicker: true, Icon: true, TokenUsageTrend: true,
    ModelDistributionChart: true, GroupDistributionChart: true,
    EndpointDistributionChart: true, UserTokenRanking: true,
    OpsErrorLogTable: { template: '<div data-test="ops-error-table" />' },
    RouterLink: { template: '<a><slot /></a>' },
  } },
})

describe('admin UsageView route filters', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    Object.keys(routeQuery).forEach((key) => delete routeQuery[key])
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({
      total_requests: 0,
      total_input_tokens: 0,
      total_output_tokens: 0,
      total_cache_tokens: 0,
      total_tokens: 0,
      total_cost: 0,
      total_actual_cost: 0,
      average_duration_ms: 0,
    })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
    getById.mockReset()
  })

  afterEach(() => {
    Object.keys(routeQuery).forEach((key) => delete routeQuery[key])
    vi.useRealTimers()
  })

  it('keeps the usage snapshot across page changes and renews it for refresh, filters and sort', async () => {
    const initialID = '9007199254740993'
    const refreshedID = '9007199254741001'
    list.mockResolvedValue({ items: [], total: 40, snapshot_id: initialID })
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()

    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, snapshot: 'new' }), expect.anything())
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2, snapshot: initialID }), expect.anything())

    wrapper.getComponent(Pagination).vm.$emit('update:page', 1)
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, snapshot: initialID }), expect.anything())

    list.mockResolvedValue({ items: [], total: 40, snapshot_id: refreshedID })
    const controls = wrapper.getComponent(UsageFiltersStub)
    controls.vm.$emit('refresh')
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, snapshot: 'new' }), expect.anything())
    wrapper.getComponent(Pagination).vm.$emit('update:pageSize', 10)
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, page_size: 10, snapshot: refreshedID }), expect.anything())

    controls.vm.$emit('update:modelValue', { model: 'pi' })
    controls.vm.$emit('change')
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, model: 'pi', snapshot: 'new' }), expect.anything())

    wrapper.getComponent(UsageTable).vm.$emit('sort', 'model', 'asc')
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({
      page: 1, sort_by: 'model', sort_order: 'asc', snapshot: 'new'
    }), expect.anything())
    wrapper.unmount()
  })

  it('ignores a late page response after a new usage snapshot arrives', async () => {
    let resolveOld!: (value: unknown) => void
    list.mockReturnValueOnce(new Promise(resolve => { resolveOld = resolve }))
      .mockResolvedValue({ items: [], total: 40, snapshot_id: '102' })
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    wrapper.getComponent(UsageFiltersStub).vm.$emit('refresh')
    await flushPromises()
    resolveOld({ items: [], total: 80, snapshot_id: '101' })
    await flushPromises()
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2, snapshot: '102' }), expect.anything())
    wrapper.unmount()
  })

  it('restores cached model success and ignores a late failure from another source', async () => {
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const page = wrapper.vm as any
    getModelStats.mockRejectedValueOnce({ status: 409, reason: 'USAGE_HISTORY_INCOMPLETE' })
    await page.loadModelStats('upstream')
    expect(page.modelState).toBe('unknown')
    await page.loadModelStats('requested')
    expect(page.modelState).toBe('known')
    let rejectOld!: (error: unknown) => void
    getModelStats.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectOld = reject }))
    const oldRequest = page.loadModelStats('upstream')
    await page.loadModelStats('requested')
    rejectOld({ status: 500 })
    await oldRequest
    expect(page.modelState).toBe('known')
    expect(page.modelStatsLoading).toBe(false)
    wrapper.unmount()
  })

  it.each([
    [{ status: 409, reason: 'USAGE_HISTORY_INCOMPLETE' }, 'unknown'],
    [{ status: 409, reason: 'OTHER_CONFLICT' }, 'error'],
    [{ status: 401 }, 'error'], [{ status: 403 }, 'error'], [{ status: 500 }, 'error'],
  ])('clears stale records and distinguishes list failure %j', async (failure, expectedState) => {
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const page = wrapper.vm as any
    page.usageLogs = [{ id: 99 }]
    list.mockRejectedValueOnce(failure)
    await page.loadLogs()
    expect(page.logsState).toBe(expectedState)
    expect(page.usageLogs).toEqual([])
    expect(wrapper.findComponent({ name: 'UsageTable' }).exists()).toBe(false)
    list.mockResolvedValueOnce({ items: [], total: 0 })
    await page.loadLogs()
    expect(page.logsState).toBe('known')
    wrapper.unmount()
  })

  it('ignores a superseded list rejection after a newer successful empty response', async () => {
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const page = wrapper.vm as any
    let rejectOld!: (error: unknown) => void
    list.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectOld = reject }))
    const oldRequest = page.loadLogs()
    list.mockResolvedValueOnce({ items: [], total: 0 })
    await page.loadLogs()
    rejectOld({ status: 409, reason: 'USAGE_HISTORY_INCOMPLETE' })
    await oldRequest
    expect(page.logsState).toBe('known')
    expect(page.usageLogs).toEqual([])
    wrapper.unmount()
  })

  it('renders unknown on first stats failure and recovers to known zero', async () => {
    getStats.mockRejectedValueOnce({ status: 409, reason: 'USAGE_HISTORY_INCOMPLETE' })
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    const cards = wrapper.getComponent(UsageStatsCards)
    expect(cards.text()).toContain('—')
    expect(cards.text()).not.toContain('0ms')
    getStats.mockResolvedValueOnce({ total_requests: 0 })
    await (wrapper.vm as any).loadStats()
    expect(cards.text()).not.toContain('—')
    expect(cards.text()).toContain('0')
    wrapper.unmount()
  })

  it('clears prior range stats and ignores obsolete success and failure responses', async () => {
    getStats.mockResolvedValueOnce({ total_requests: 777 })
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    const page = wrapper.vm as any
    const cards = wrapper.getComponent(UsageStatsCards)
    expect(cards.text()).toContain('777')
    let resolveOld!: (value: unknown) => void
    getStats.mockImplementationOnce(() => new Promise(resolve => { resolveOld = resolve }))
    const old = page.loadStats()
    await flushPromises()
    expect(cards.text()).not.toContain('777')
    expect(cards.text()).toContain('common.loading')
    getStats.mockRejectedValueOnce({ status: 409, reason: 'USAGE_HISTORY_INCOMPLETE' })
    await page.loadStats()
    expect(cards.text()).toContain('—')
    resolveOld({ total_requests: 777 })
    await old
    expect(cards.text()).not.toContain('777')
    let rejectOld!: (error: unknown) => void
    getStats.mockImplementationOnce(() => new Promise((_, reject) => { rejectOld = reject }))
    const obsolete = page.loadStats()
    getStats.mockResolvedValueOnce({ total_requests: 123 })
    await page.loadStats()
    rejectOld(new Error('old failure'))
    await obsolete
    expect(cards.text()).toContain('123')
    getStats.mockRejectedValueOnce(new Error('network'))
    await page.loadStats()
    expect(cards.text()).toContain('usage.failedToLoad')
    expect(cards.text()).not.toContain('123')
    wrapper.unmount()
  })

  it('clears old chart data for a history gap and recovers on a valid range', async () => {
    getSnapshotV2.mockResolvedValueOnce({ trend: [{ date: '2026-03-01', requests: 7 }], groups: [{ name: 'old' }] })
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    const page = wrapper.vm as any
    expect(page.trendData).toHaveLength(1)
    getSnapshotV2.mockRejectedValueOnce({ status: 409, reason: 'USAGE_HISTORY_INCOMPLETE', metadata: { raw_retained_from: '2026-03-05T00:00:00Z' } })
    await page.loadChartData()
    expect(page.trendData).toEqual([])
    expect(page.groupStats).toEqual([])
    expect(wrapper.find('[data-testid="history-gap"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('—')
    getSnapshotV2.mockResolvedValueOnce({ trend: [], groups: [] })
    await page.loadChartData()
    expect(wrapper.find('[data-testid="history-gap"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('ignores an obsolete chart failure after a newer success', async () => {
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    const page = wrapper.vm as any
    let rejectOld!: (reason: unknown) => void
    getSnapshotV2.mockReturnValueOnce(new Promise((_resolve, reject) => { rejectOld = reject }))
    const oldRequest = page.loadChartData()
    getSnapshotV2.mockResolvedValueOnce({ trend: [{ date: '2026-03-06', requests: 9 }], groups: [] })
    await page.loadChartData()
    rejectOld({ status: 409, reason: 'USAGE_HISTORY_INCOMPLETE' })
    await oldRequest
    expect(page.trendData[0].requests).toBe(9)
    expect(wrapper.find('[data-testid="history-gap"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows the routed user while applying user_id to usage requests', async () => {
    routeQuery.user_id = '42'
    getById.mockResolvedValue({ id: 42, email: 'route-user@test.com' })

    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()

    expect(getById).toHaveBeenCalledWith(42, true)
    expect(list).toHaveBeenCalledWith(expect.objectContaining({ user_id: 42 }), expect.anything())
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('route-user@test.com')
  })

  it('does not apply a stale routed user label after user_id changes', async () => {
    routeQuery.user_id = '42'
    let resolveLookup!: (user: { id: number; email: string }) => void
    getById.mockReturnValue(new Promise((resolve) => { resolveLookup = resolve }))

    const wrapper = mountRouteFilteredUsageView()
    await wrapper.vm.$nextTick()
    ;(wrapper.vm as any).filters.user_id = 84
    ;(wrapper.findComponent(UsageFiltersStub).vm as any).setUserKeyword('current-user@test.com')

    resolveLookup({ id: 42, email: 'stale-user@test.com' })
    await flushPromises()

    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('current-user@test.com')
  })

  it('does not overwrite newer user input when the routed user lookup succeeds', async () => {
    routeQuery.user_id = '42'
    let resolveLookup!: (user: { id: number; email: string }) => void
    getById.mockReturnValue(new Promise((resolve) => { resolveLookup = resolve }))

    const wrapper = mountRouteFilteredUsageView()
    await wrapper.vm.$nextTick()
    ;(wrapper.findComponent(UsageFiltersStub).vm as any).simulateUserInput('new-search@test.com')

    resolveLookup({ id: 42, email: 'route-user@test.com' })
    await flushPromises()

    expect((wrapper.vm as any).filters.user_id).toBe(42)
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('new-search@test.com')
  })

  it('does not overwrite newer user input when the routed user lookup fails', async () => {
    routeQuery.user_id = '42'
    let rejectLookup!: (error: Error) => void
    getById.mockReturnValue(new Promise((_, reject) => { rejectLookup = reject }))

    const wrapper = mountRouteFilteredUsageView()
    await wrapper.vm.$nextTick()
    ;(wrapper.findComponent(UsageFiltersStub).vm as any).simulateUserInput('new-search@test.com')

    rejectLookup(new Error('lookup failed'))
    await flushPromises()

    expect((wrapper.vm as any).filters.user_id).toBe(42)
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('new-search@test.com')
  })

  it('shows the routed user ID when its label lookup fails', async () => {
    routeQuery.user_id = '42'
    getById.mockRejectedValue(new Error('lookup failed'))

    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()

    expect(list).toHaveBeenCalledWith(expect.objectContaining({ user_id: 42 }), expect.anything())
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('42')
  })
})

describe('admin UsageView native compaction filter', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({
      total_requests: 0,
      total_input_tokens: 0,
      total_output_tokens: 0,
      total_cache_tokens: 0,
      total_tokens: 0,
      total_cost: 0,
      total_actual_cost: 0,
      average_duration_ms: 0,
    })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it.each([true, false])('propagates compaction filter %s to list/stats/model/snapshot requests and clears it on reset', async nativeCompaction => {
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()

    list.mockClear()
    getStats.mockClear()
    getModelStats.mockClear()
    getSnapshotV2.mockClear()

    ;(wrapper.vm as any).filters.native_compaction_v2 = nativeCompaction
    ;(wrapper.vm as any).applyFilters()
    await flushPromises()

    expect((wrapper.vm as any).breakdownFilters.native_compaction_v2).toBe(nativeCompaction)
    expect(list).toHaveBeenCalledWith(
      expect.objectContaining({ native_compaction_v2: nativeCompaction }),
      expect.anything()
    )
    expect(getStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: nativeCompaction }))
    expect(getModelStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: nativeCompaction }))
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: nativeCompaction }))

    list.mockClear()
    getStats.mockClear()
    getModelStats.mockClear()
    getSnapshotV2.mockClear()

    ;(wrapper.vm as any).resetFilters()
    await flushPromises()

    expect((wrapper.vm as any).filters.native_compaction_v2).toBeNull()
    expect((wrapper.vm as any).breakdownFilters).not.toHaveProperty('native_compaction_v2')
    expect(list).toHaveBeenCalledWith(
      expect.objectContaining({ native_compaction_v2: null }),
      expect.anything()
    )
    expect(getStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
    expect(getModelStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
  })
})

describe('admin UsageView distribution metric toggles', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getById.mockReset()
    getModelStats.mockReset()

    list.mockResolvedValue({
      items: [],
      total: 0,
      pages: 0,
    })
    getStats.mockResolvedValue({
      total_requests: 0,
      total_input_tokens: 0,
      total_output_tokens: 0,
      total_cache_tokens: 0,
      total_tokens: 0,
      total_cost: 0,
      total_actual_cost: 0,
      average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({
      trend: [],
      models: [],
      groups: [],
    })
    getModelStats.mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('keeps previous model stats visible during refresh until new data arrives', async () => {
    // 首次加载返回 A
    getModelStats.mockResolvedValueOnce({ models: [{ model: 'A', total_tokens: 10 }] })

    const wrapper = mount(UsageView, {
      global: { stubs: {
        AppLayout: AppLayoutStub, UsageStatsCards: false, UsageFilters: UsageFiltersStub,
        UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
        UserBalanceHistoryModal: true, AuditLogModal: true, Pagination: true, Select: true,
        DateRangePicker: true, Icon: true, TokenUsageTrend: true,
        ModelDistributionChart: ModelDistributionChartStub, GroupDistributionChart: GroupDistributionChartStub,
        EndpointDistributionChart: true, UserTokenRanking: true,
        RouterLink: { template: '<a><slot /></a>' },
      } },
    })
    vi.advanceTimersByTime(120)
    await flushPromises()
    expect((wrapper.vm as any).requestedModelStats).toEqual([{ model: 'A', total_tokens: 10 }])

    // 刷新:让第二次 getModelStats 处于 pending,断言旧数据 A 仍在(不被清空成 [])
    let resolveSecond: (v: any) => void = () => {}
    getModelStats.mockReturnValueOnce(new Promise((res) => { resolveSecond = res }))
    ;(wrapper.vm as any).refreshData()
    await flushPromises()
    expect((wrapper.vm as any).requestedModelStats).toEqual([{ model: 'A', total_tokens: 10 }])

    // 新数据到达后替换为 B
    resolveSecond({ models: [{ model: 'B', total_tokens: 20 }] })
    await flushPromises()
    expect((wrapper.vm as any).requestedModelStats).toEqual([{ model: 'B', total_tokens: 20 }])
  })

  it('keeps model and group metric toggles independent without refetching chart data', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          UsageStatsCards: false,
          UsageFilters: UsageFiltersStub,
          UsageTable: true,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: ModelDistributionChartStub,
          GroupDistributionChart: GroupDistributionChartStub,
          UserTokenRanking: true,
        },
      },
    })

    vi.advanceTimersByTime(120)
    await flushPromises()

    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
    const now = new Date()
    const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000)
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({
      start_date: formatLocalDate(yesterday),
      end_date: formatLocalDate(now),
      granularity: 'hour'
    }))

    const modelChart = wrapper.find('[data-test="model-chart"]')
    const groupChart = wrapper.find('[data-test="group-chart"]')

    expect(modelChart.find('.metric').text()).toBe('tokens')
    expect(groupChart.find('.metric').text()).toBe('tokens')

    await modelChart.find('.switch-metric').trigger('click')
    await flushPromises()

    expect(modelChart.find('.metric').text()).toBe('actual_cost')
    expect(groupChart.find('.metric').text()).toBe('tokens')
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)

    await groupChart.find('.switch-metric').trigger('click')
    await flushPromises()

    expect(modelChart.find('.metric').text()).toBe('actual_cost')
    expect(groupChart.find('.metric').text()).toBe('actual_cost')
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
  })
})

describe('admin UsageView request ID column visibility', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.mocked(localStorage.getItem).mockReset().mockReturnValue(null)
    vi.mocked(localStorage.setItem).mockReset()
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('keeps request ID hidden by default and allows enabling it from column settings', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          UsageStatsCards: false,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })
    await wrapper.vm.$nextTick()

    const usageTable = wrapper.findComponent(UsageTableStub)
    expect(usageTable.props('columns')).not.toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'request_id' })]),
    )

    await wrapper.get('button[title="admin.users.columnSettings"]').trigger('click')
    const requestIdToggle = wrapper.findAll('button').find((button) => button.text() === 'Request ID')
    expect(requestIdToggle).toBeDefined()
    await requestIdToggle!.trigger('click')

    expect(usageTable.props('columns')).toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'request_id', label: 'Request ID' })]),
    )
    expect(localStorage.setItem).toHaveBeenCalledWith(
      'usage-hidden-columns-version',
      'upstream-request-id-hidden-by-default',
    )
  })

  it('keeps upstream ID hidden by default and allows enabling it from column settings', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          UsageStatsCards: false,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })
    await wrapper.vm.$nextTick()

    const usageTable = wrapper.findComponent(UsageTableStub)
    expect(usageTable.props('columns')).not.toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'upstream_request_id' })]),
    )

    await wrapper.get('button[title="admin.users.columnSettings"]').trigger('click')
    const upstreamToggle = wrapper.findAll('button').find((button) => button.text() === 'Upstream ID')
    expect(upstreamToggle).toBeDefined()
    await upstreamToggle!.trigger('click')

    expect(usageTable.props('columns')).toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'upstream_request_id', label: 'Upstream ID' })]),
    )
  })
})

describe('admin UsageView handleUserClick', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getById.mockReset()

    list.mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({ trend: [], models: [], groups: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('opens user via include_deleted when clicking a usage row user', async () => {
    getById.mockResolvedValue({ id: 2, email: 'd@test.com', deleted_at: '2026-05-28T00:00:00Z' })

    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          UsageStatsCards: false,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })

    vi.advanceTimersByTime(120)
    await flushPromises()

    await wrapper.find('[data-test="usage-table"] .user-click').trigger('click')
    await flushPromises()

    expect(getById).toHaveBeenCalledWith(2, true)
  })
})

describe('admin UsageView errors tab filter forwarding', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getModelStats.mockReset()
    listErrorLogs.mockReset()

    list.mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockResolvedValue({ models: [] })
    listErrorLogs.mockResolvedValue({ items: [], total: 0, pages: 0 })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('keeps the latest model and status results when an older request finishes last', async () => {
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    let finishFirst!: (value: unknown) => void
    listErrorLogs.mockImplementationOnce(() => new Promise(resolve => { finishFirst = resolve }))
    const tabs = wrapper.findAll('[data-testid="usage-detail-tab"]')
    await tabs[1].trigger('click')
    const vm = wrapper.vm as any
    vm.filters.model = 'kimi-k3.2-flash'
    vm.filters.status_code = 422
    const row = { id: 42, model: 'kimi-k3.2-flash' }
    listErrorLogs.mockResolvedValueOnce({ items: [row], total: 1 })
    wrapper.getComponent(UsageFiltersStub).vm.$emit('change')
    await flushPromises()
    expect(listErrorLogs).toHaveBeenLastCalledWith(expect.objectContaining({
      model: 'kimi-k3.2-flash', status_codes: '422', page: 1,
    }))
    finishFirst({ items: [{ id: 34 }], total: 99 })
    await flushPromises()
    expect(vm.errRows).toEqual([row])
    expect(vm.modelNameOptions).toContain(row.model)
    expect(vm.errTotal).toBe(1)
    expect(vm.errLoading).toBe(false)
    wrapper.unmount()
  })

  it('offers the requested model on mapped errors and falls back to the legacy name', async () => {
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    listErrorLogs.mockResolvedValueOnce({
      total: 4,
      items: [
        { model: 'internal-alias', requested_model: 'public-id' },
        { model: '', requested_model: 'request-only' },
        { model: 'legacy-id' },
        { model: 'blank-request', requested_model: '   ' },
      ],
    })
    await wrapper.findAll('[data-testid="usage-detail-tab"]')[1].trigger('click')
    await flushPromises()
    const models = (wrapper.vm as any).modelNameOptions
    expect(models).toEqual(expect.arrayContaining(['public-id', 'request-only', 'legacy-id', 'blank-request']))
    expect(models).not.toContain('internal-alias')
    wrapper.unmount()
  })

  it('discards an in-flight error query when leaving the tab and reloads on return', async () => {
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    let rejectFirst!: (reason: unknown) => void
    listErrorLogs.mockImplementationOnce(() => new Promise((_, reject) => { rejectFirst = reject }))
    const tabs = wrapper.findAll('[data-testid="usage-detail-tab"]')
    await tabs[1].trigger('click')
    await tabs[0].trigger('click')
    const vm = wrapper.vm as any
    expect(vm.errLoading).toBe(false)
    showError.mockClear()
    rejectFirst({ status: 500 })
    await flushPromises()
    expect(showError).not.toHaveBeenCalled()
    await tabs[1].trigger('click')
    await flushPromises()
    expect(listErrorLogs).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('forwards model/account_id/group_id to listErrorLogs on the errors tab', async () => {
    const wrapper = mount(UsageView, {
      global: { stubs: {
        AppLayout: AppLayoutStub, UsageStatsCards: false, UsageFilters: UsageFiltersStub,
        UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
        UserBalanceHistoryModal: true, AuditLogModal: true, Pagination: true, Select: true,
        DateRangePicker: true, Icon: true, TokenUsageTrend: true,
        ModelDistributionChart: true, GroupDistributionChart: true, EndpointDistributionChart: true,
        UserTokenRanking: true, OpsErrorLogTable: true, OpsErrorDetailModal: true,
        RouterLink: { template: '<a><slot /></a>' },
      } },
    })
    vi.advanceTimersByTime(120)
    await flushPromises()

    // 模拟用户在过滤器里选择了模型/账户/分组
    const vm = wrapper.vm as any
    vm.filters.model = 'gpt-5.3-codex'
    vm.filters.account_id = 7
    vm.filters.group_id = 3
    await flushPromises()

    // 切换到「错误请求」标签（第二个 tab 按钮）触发 loadAdminErrors
    const tabs = wrapper.findAll('[data-testid="usage-detail-tab"]')
    await tabs[1].trigger('click')
    await flushPromises()

    expect(listErrorLogs).toHaveBeenCalledWith(expect.objectContaining({
      view: 'all',
      model: 'gpt-5.3-codex',
      account_id: 7,
      group_id: 3,
    }))
  })
})

describe('admin UsageView ranking tab', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getModelStats.mockReset()

    list.mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('mounts ranking lazily and drill-down sets user filter then jumps back to usage tab', async () => {
    const wrapper = mount(UsageView, {
      global: { stubs: {
        AppLayout: AppLayoutStub, UsageStatsCards: false, UsageFilters: UsageFiltersStub,
        UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
        UserBalanceHistoryModal: true, Pagination: true, Select: true,
        DateRangePicker: true, Icon: true, TokenUsageTrend: true,
        ModelDistributionChart: true, GroupDistributionChart: true, EndpointDistributionChart: true,
        UserTokenRanking: UserTokenRankingStub, OpsErrorLogTable: true, OpsErrorDetailModal: true,
        RouterLink: { template: '<a><slot /></a>' },
      } },
    })
    vi.advanceTimersByTime(120)
    await flushPromises()

    // 懒挂载:切到排行 tab 前不渲染
    expect(wrapper.find('[data-test="ranking"]').exists()).toBe(false)

    const tabs = wrapper.findAll('[data-testid="usage-detail-tab"]')
    expect(tabs).toHaveLength(3)
    await tabs[2].trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-test="ranking"]').exists()).toBe(true)

    // 下钻:设置 user_id、切回用量明细 tab 并按新筛选重新拉取列表
    list.mockClear()
    await wrapper.find('[data-test="ranking"] .pick-user').trigger('click')
    await flushPromises()

    expect((wrapper.vm as any).activeTab).toBe('usage')
    expect((wrapper.vm as any).filters.user_id).toBe(5)
    expect(list).toHaveBeenCalledWith(expect.objectContaining({ user_id: 5 }), expect.anything())
  })
})

describe('admin UsageView model audit export', () => {
	beforeEach(() => {
		vi.useFakeTimers()
		list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
		fetchUsageExportRows.mockReset().mockResolvedValue([{
			id: 1,
			created_at: '2026-08-04T00:00:00Z',
			model: 'gpt-5.6-sol',
			upstream_model: 'gpt-5.5',
			upstream_response_model: 'gpt-5.4',
			upstream_model_mismatch: true,
			request_type: 'sync',
			input_tokens: 1,
			output_tokens: 1,
			cache_read_tokens: 0,
			cache_creation_tokens: 0,
			duration_ms: 10,
		}])
		downloadUsageCsv.mockReset().mockResolvedValue(undefined)
		getStats.mockReset().mockResolvedValue({
			total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
			total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
		})
		getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
		getModelStats.mockReset().mockResolvedValue({ models: [] })
		writeXlsxFile.mockClear()
		xlsxToFile.mockClear()
	})

	afterEach(() => {
		vi.useRealTimers()
	})

	it('exports requested, sent, response, and mismatch as separate admin columns', async () => {
		const wrapper = mountRouteFilteredUsageView()
		vi.advanceTimersByTime(120)
		await flushPromises()
		;(wrapper.vm as any).filters.native_compaction_v2 = true

		await (wrapper.vm as any).exportToExcel()
		await flushPromises()

		expect(fetchUsageExportRows).toHaveBeenCalledTimes(1)
		expect(fetchUsageExportRows).toHaveBeenCalledWith(expect.objectContaining({
			endpoint: '/admin/usage/export',
			params: expect.objectContaining({ native_compaction_v2: true }),
		}))

		const sheet = writeXlsxFile.mock.calls[0][0] as string[][]
		expect(sheet[0].slice(4, 8)).toEqual([
			'Requested model',
			'Sent upstream model',
			'Upstream response model',
			'Upstream model mismatch',
		])
		expect(sheet[1].slice(4, 8)).toEqual(['gpt-5.6-sol', 'gpt-5.5', 'gpt-5.4', 'Yes'])
		expect(xlsxToFile).toHaveBeenCalledTimes(1)
	})
})


describe('ledger export formatting', () => {
  it.each([0, 1e-8, -1e-8, null])('exports exact %s and leaves counts and model IDs intact', async amount => {
    vi.useFakeTimers()
    list.mockResolvedValue({ items: [], total: 0, pages: 0 })
    fetchUsageExportRows.mockResolvedValue([{ model: 'model-original-ID', input_tokens: 23,
      actual_cost: amount, total_cost: amount, account_rate_multiplier: 1,
      created_at: '2026-11-01T05:30:00Z' }])
    writeXlsxFile.mockClear()
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    await (wrapper.vm as any).exportToExcel()
    const row = (writeXlsxFile.mock.calls[0][0] as unknown[][])[1]
    expect(row[0]).toBe(formatDateTimeWithZone('2026-11-01T05:30:00Z'))
    expect(row[4]).toBe('model-original-ID')
    expect(row[14]).toBe(23)
    expect(row.slice(24, 27)).toEqual(Array(3).fill(amount == null ? '-' : amount.toFixed(8)))
    wrapper.unmount()
    vi.useRealTimers()
  })
})

 it('filters the table, the totals and every chart by the same billing mode', async () => {
    list.mockResolvedValue({ items: [], total: 0 })
    getStats.mockResolvedValue({ total_requests: 0, total_tokens: 0, total_cost: 0 })
    getSnapshotV2.mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockResolvedValue({ models: [] })
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()

    ;(wrapper.vm as any).filters.billing_mode = 'image'
    ;(wrapper.vm as any).applyFilters()
    await flushPromises()

    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ billing_mode: 'image' }), expect.anything())
    expect(getStats).toHaveBeenLastCalledWith(expect.objectContaining({ billing_mode: 'image' }))
    expect(getSnapshotV2).toHaveBeenLastCalledWith(expect.objectContaining({ billing_mode: 'image' }))
    expect(getModelStats).toHaveBeenLastCalledWith(expect.objectContaining({ billing_mode: 'image' }))
    wrapper.unmount()
  })

 it.each(['Asia/Shanghai', 'UTC', 'America/Los_Angeles'])('admin report passes explicit %s to all reads and export', async timeZone => {
    list.mockResolvedValue({ items: [], total: 0 })
    fetchUsageExportRows.mockResolvedValue([{ created_at: '2026-11-01T09:30:00Z', model: 'model' }])
    const wrapper = mountRouteFilteredUsageView(timeZone)
    await flushPromises()
    await (wrapper.vm as any).loadChartData()
    await (wrapper.vm as any).loadModelStats()
    await (wrapper.vm as any).loadStats()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ timezone: timeZone }), expect.anything())
    expect(getStats).toHaveBeenLastCalledWith(expect.objectContaining({ timezone: timeZone }))
    expect(getSnapshotV2).toHaveBeenLastCalledWith(expect.objectContaining({ timezone: timeZone }))
    expect(getModelStats).toHaveBeenLastCalledWith(expect.objectContaining({ timezone: timeZone }))
    await (wrapper.vm as any).exportToExcel()
    expect(fetchUsageExportRows).toHaveBeenLastCalledWith(expect.objectContaining({
      params: expect.objectContaining({ timezone: timeZone }),
    }))
    const lastSheet = writeXlsxFile.mock.calls.at(-1)![0] as unknown[][]
    expect(lastSheet[1][0]).toBe(formatDateTimeWithZone('2026-11-01T09:30:00Z', timeZone))
    expect(wrapper.findComponent({ name: 'UsageTable' }).props('timeZone')).toBe(timeZone)
    wrapper.unmount()
  })

describe('admin UsageView ops-disabled error tab', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    Object.keys(routeQuery).forEach((key) => delete routeQuery[key])
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({ total_requests: 0 })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
    getById.mockReset()
    listErrorLogs.mockReset()
  })

  afterEach(() => {
    Object.keys(routeQuery).forEach((key) => delete routeQuery[key])
    vi.useRealTimers()
  })

  it('shows the OPS_DISABLED reason instead of an empty error table', async () => {
    listErrorLogs.mockRejectedValue({ status: 404, reason: 'OPS_DISABLED', message: 'Ops monitoring is disabled' })
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()

    await (wrapper.vm as any).switchTab('errors')
    await flushPromises()

    expect(wrapper.find('[data-test="usage-errors-ops-disabled"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="ops-error-table"]').exists()).toBe(false)
    // 用量明细不受运维监控开关影响：列表照常加载
    expect(list).toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps the error table when ops is available', async () => {
    listErrorLogs.mockResolvedValue({ items: [], total: 0 })
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()

    await (wrapper.vm as any).switchTab('errors')
    await flushPromises()

    expect(wrapper.find('[data-test="usage-errors-ops-disabled"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="ops-error-table"]').exists()).toBe(true)
    wrapper.unmount()
  })
})

describe('admin UsageView CSV export failures', () => {
	beforeEach(() => {
		vi.useFakeTimers()
		list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
		downloadUsageCsv.mockReset()
		showError.mockReset()
	})

	afterEach(() => {
		vi.useRealTimers()
	})

	it('uses the generic export failure without downloading or revealing coverage', async () => {
		downloadUsageCsv.mockRejectedValue({
			status: 409,
			code: 409,
			reason: 'USAGE_HISTORY_INCOMPLETE',
			message: 'Usage history is incomplete: raw history or a verified archive is unavailable',
			metadata: { raw_retained_from: '2026-03-05T00:00:00Z' },
		})
		const wrapper = mountRouteFilteredUsageView()
		vi.advanceTimersByTime(120)
		await flushPromises()

		await (wrapper.vm as any).exportToCsv()
		await flushPromises()

		expect(showError).toHaveBeenCalledWith(messages['usage.exportFailed'])
		expect(showError).toHaveBeenCalledTimes(1)
		expect(showError).not.toHaveBeenCalledWith(expect.stringContaining('2026-03-05'))
		wrapper.unmount()
	})

	it('keeps the generic export failure for errors that are not a history gap', async () => {
		downloadUsageCsv.mockRejectedValue({ status: 500, reason: 'INTERNAL_ERROR', message: 'boom', metadata: {} })
		const wrapper = mountRouteFilteredUsageView()
		vi.advanceTimersByTime(120)
		await flushPromises()

		await (wrapper.vm as any).exportToCsv()
		await flushPromises()

		expect(showError).toHaveBeenCalledWith('Export failed')
		wrapper.unmount()
	})
})
