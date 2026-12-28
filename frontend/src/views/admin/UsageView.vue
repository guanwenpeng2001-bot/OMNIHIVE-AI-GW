<template>
  <AppLayout>
    <section class="mb-3 flex w-full flex-wrap items-center gap-3 rounded-lg border border-[var(--border)] bg-[var(--card)] px-4 py-3">
      <h1 class="text-sm font-semibold text-[var(--foreground)]">{{ t('usage.title') }}</h1>
      <span class="inline-flex items-center gap-2 rounded-full border border-[var(--border)] px-2.5 py-1 text-xs text-[var(--muted-foreground)]" role="status">
        <span class="pulse-dot" :class="loading || errLoading ? 'pulse-warn' : logsState === 'error' ? 'pulse-bad' : 'bg-[var(--muted-foreground)]'" aria-hidden="true"></span>
        {{ loading || errLoading ? t('common.loading') : logsState === 'error' ? t('common.error') : t('common.view') }}
      </span>
      <span v-if="activeTab !== 'ranking'" class="ml-auto flex items-center gap-2 text-xs text-[var(--muted-foreground)]">
        {{ t('common.total') }}
        <strong class="font-mono tabular-nums text-[var(--foreground)]">{{ (activeTab === 'errors' ? errLoading : loading) ? '—' : activeTab === 'errors' ? errTotal : pagination.total }}</strong>
      </span>
    </section>
    <ReportTimeContext :time-zone="reportTimeZone" class="mb-3" />
    <div class="usage-workbench w-full min-w-0 space-y-4">
      <UsageStatsCards :stats="usageStats" :loading="endpointStatsLoading" :error="statsError" :history-gap="statsHistoryGap" />
      <UsageSettlementStatus />
      <!-- Charts Section -->
      <div class="space-y-4">
        <div class="card rounded-lg p-3 shadow-none">
          <div class="flex flex-wrap items-center gap-4">
            <div class="flex items-center gap-2">
              <span class="text-sm font-medium text-[var(--foreground)]">{{ t('admin.dashboard.timeRange') }}:</span>
              <DateRangePicker
                v-model:start-date="startDate"
                v-model:end-date="endDate"
                @change="onDateRangeChange"
              />
            </div>
            <div class="ml-auto flex items-center gap-2">
              <span class="text-sm font-medium text-[var(--foreground)]">{{ t('admin.dashboard.granularity') }}:</span>
              <div class="w-28">
                <Select v-model="granularity" :options="granularityOptions" @change="loadChartData" />
              </div>
            </div>
          </div>
        </div>
        <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
          <ModelDistributionChart :model-unknown="modelState === 'unknown'" :model-error="modelState === 'error'"
            v-model:source="modelDistributionSource"
            v-model:metric="modelDistributionMetric"
            :model-stats="requestedModelStats"
            :upstream-model-stats="upstreamModelStats"
            :mapping-model-stats="mappingModelStats"
            :loading="modelStatsLoading"
            :show-source-toggle="true"
            :show-metric-toggle="true"
            :start-date="startDate"
            :end-date="endDate"
            :filters="breakdownFilters"
          />
          <UsageStatsState :state="historyGap ? 'unknown' : chartError ? 'error' : 'known'">
            <GroupDistributionChart
              v-model:metric="groupDistributionMetric"
              :group-stats="groupStats"
              :loading="chartsLoading"
              :show-metric-toggle="true"
              :start-date="startDate"
              :end-date="endDate"
              :filters="breakdownFilters"
            />
          </UsageStatsState>
        </div>
        <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
          <UsageStatsState :state="statsHistoryGap ? 'unknown' : statsError ? 'error' : 'known'">
            <EndpointDistributionChart
              v-model:source="endpointDistributionSource"
              v-model:metric="endpointDistributionMetric"
              :endpoint-stats="inboundEndpointStats"
              :upstream-endpoint-stats="upstreamEndpointStats"
              :endpoint-path-stats="endpointPathStats"
              :loading="endpointStatsLoading"
              :show-source-toggle="true"
              :show-metric-toggle="true"
              :title="t('usage.endpointDistribution')"
              :start-date="startDate"
              :end-date="endDate"
              :filters="breakdownFilters"
            />
          </UsageStatsState>
          <UsageStatsState :state="historyGap ? 'unknown' : chartError ? 'error' : 'known'">
            <TokenUsageTrend :time-zone="reportTimeZone" :trend-data="trendData" :loading="chartsLoading" />
          </UsageStatsState>
        </div>
      </div>
      <!-- 明细区：tab 栏 + 筛选 + 内容收进同一张卡片，消除割裂感 -->
      <div class="card rounded-lg shadow-none">
        <div class="flex flex-wrap items-center border-b border-[var(--border)] px-2 sm:px-4">
          <button
            v-for="tab in detailTabs"
            :key="tab.key"
            type="button"
            data-testid="usage-detail-tab"
            class="-mb-px inline-flex items-center gap-1.5 border-b-2 px-3 py-3 text-sm font-medium transition-colors sm:px-4"
            :class="activeTab === tab.key
              ? 'border-[var(--brand)] text-[var(--foreground)]'
              : 'border-transparent text-[var(--muted-foreground)] hover:border-[var(--border)] hover:text-[var(--foreground)]'"
            @click="switchTab(tab.key)"
          >
            <Icon :name="tab.icon" size="sm" />
            {{ tab.label }}
          </button>
        </div>

        <UsageFilters v-model="filters" ref="usageFiltersRef" flat :mode="activeTab" class="usage-filter-panel border-b border-[var(--border)]" :start-date="startDate" :end-date="endDate" :exporting="exporting" :model-options="modelNameOptions" @change="applyFilters" @refresh="refreshData" @reset="resetFilters" @cleanup="openCleanupDialog" @export="exportToExcel" @exportCsv="exportToCsv">
          <template #after-reset>
            <div v-if="activeTab !== 'ranking'" class="relative" ref="columnDropdownRef">
              <button
                data-testid="usage-column-settings"
                @click="showColumnDropdown = !showColumnDropdown"
                class="btn btn-secondary px-2 md:px-3"
                :title="t('admin.users.columnSettings')"
              >
                <svg class="h-4 w-4 md:mr-1.5" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="1.5">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M9 4.5v15m6-15v15m-10.875 0h15.75c.621 0 1.125-.504 1.125-1.125V5.625c0-.621-.504-1.125-1.125-1.125H4.125C3.504 4.5 3 5.004 3 5.625v12.75c0 .621.504 1.125 1.125 1.125z" />
                </svg>
                <span class="hidden md:inline">{{ t('admin.users.columnSettings') }}</span>
              </button>
              <div
                v-if="showColumnDropdown"
                class="absolute right-0 top-full z-50 mt-1 max-h-80 w-48 overflow-y-auto rounded-lg border border-[var(--border)] bg-[var(--card)] py-1 shadow-lg"
              >
                <button
                  v-for="col in currentToggleableColumns"
                  :key="col.key"
                  :data-testid="`usage-column-toggle-${col.key}`"
                  @click="toggleCurrentColumn(col.key)"
                  class="flex w-full items-center justify-between px-4 py-2 text-left text-sm text-[var(--foreground)] hover:bg-[var(--surface-2)]"
                >
                  <span>{{ col.label }}</span>
                  <Icon
                    v-if="isCurrentColumnVisible(col.key)"
                    name="check"
                    size="sm"
                    class="text-[var(--brand-text)]"
                    :stroke-width="2"
                  />
                </button>
              </div>
            </div>
          </template>
        </UsageFilters>

        <div v-show="activeTab === 'usage'" class="overflow-hidden rounded-b-lg">
          <UsageStatsState :state="logsState">
            <UsageTable :time-zone="reportTimeZone"
              flat
              :data="usageLogs"
              :loading="loading"
              :columns="visibleColumns"
              :server-side-sort="true"
              :default-sort-key="'created_at'"
              :default-sort-order="'desc'"
              @sort="handleSort"
              @userClick="handleUserClick"
              @ipGeoBatchFailed="handleIpGeoBatchFailed"
            />
          </UsageStatsState>
          <Pagination v-if="pagination.total > 0" :page="pagination.page" :total="pagination.total" :page-size="pagination.page_size" @update:page="handlePageChange" @update:pageSize="handlePageSizeChange" />
        </div>
        <div v-show="activeTab === 'errors'" class="overflow-hidden rounded-b-lg">
          <!-- Ops 关闭：展示真实原因与配置入口，而不是空表格 + 泛化 toast。 -->
          <div
            v-if="opsDisabled"
            data-test="usage-errors-ops-disabled"
            class="m-3 rounded-lg border border-[var(--border)] bg-[var(--accent)] px-4 py-3 text-sm text-[var(--accent-foreground)]"
            role="status"
          >
            <p class="font-medium">{{ t('usage.errors.opsDisabledTitle') }}</p>
            <p class="mt-1 text-xs leading-relaxed">{{ t('usage.errors.opsDisabled') }}</p>
            <router-link class="mt-2 inline-block text-xs font-medium underline" to="/admin/settings">
              {{ t('usage.errors.openOpsSettings') }}
            </router-link>
          </div>
          <OpsErrorLogTable
            v-else
            flat
            :rows="errRows" :total="errTotal" :loading="errLoading"
            :page="errPage" :page-size="errPageSize"
            :visible-column-keys="errVisibleColumnKeys"
            user-clickable
            @userClick="handleUserClick"
            @openErrorDetail="openError"
            @sort="onErrSort"
            @update:page="onErrPage"
            @update:pageSize="onErrPageSize"
            @ipGeoBatchFailed="handleIpGeoBatchFailed" />
        </div>
        <!-- 懒挂载：首次切到该 tab 才请求排行数据，之后随筛选自动刷新 -->
        <div v-if="rankingMounted" v-show="activeTab === 'ranking'" class="overflow-hidden rounded-b-lg">
          <UserTokenRanking
            ref="rankingRef"
            :start-date="startDate"
            :end-date="endDate"
            :filters="breakdownFilters"
            :model="filters.model"
            @select-user="handleRankingSelectUser"
          />
        </div>
      </div>
      <OpsErrorDetailModal v-model:show="showErrorModal" :error-id="selectedErrorId" :error-type="'request'" />
    </div>
  </AppLayout>
  <UsageExportProgress :show="exportProgress.show" :progress="exportProgress.progress" :current="exportProgress.current" :total="exportProgress.total" :estimated-time="exportProgress.estimatedTime" @cancel="cancelExport" />
  <UsageCleanupDialog
    :show="cleanupDialogVisible"
    :filters="filters"
    :start-date="startDate"
    :end-date="endDate"
    @close="cleanupDialogVisible = false"
  />
  <!-- Balance history modal triggered from usage table user click -->
  <UserBalanceHistoryModal
    :show="showBalanceHistoryModal"
    :user="balanceHistoryUser"
    :hide-actions="true"
    @close="showBalanceHistoryModal = false; balanceHistoryUser = null"
  />
</template>

<script setup lang="ts">
import { resolveReportTimeZone, formatReportDateInput, formatDateTimeWithZone } from '@/utils/format'
import ReportTimeContext from '@/components/charts/ReportTimeContext.vue'
const reportProps = defineProps<{ timeZone?: string }>()
const reportTimeZone = resolveReportTimeZone(reportProps.timeZone)
const reportQueryContext = { timezone: reportTimeZone }

import UsageStatsState from '@/components/common/UsageStatsState.vue'
import { historyGapFromError, usageExportFailureMessage, withTrendGaps, type HistoryGap } from '@/views/trendGaps'
import { extractApiErrorCode } from '@/utils/apiError'
import { billingEvidenceFields, billingExplanationValues } from '@/utils/usageBillingExplanation'
import { ref, reactive, computed, onMounted, onUnmounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useAppStore } from '@/stores/app'; import { adminAPI } from '@/api/admin'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { formatLedgerAmount, accountBilledAmount } from '@/utils/money'
import { ADMIN_USAGE_EXPORT_ENDPOINT, downloadUsageCsv, fetchUsageExportRows, usageExportFileName } from '@/utils/usageExport'
import writeXlsxFile from 'write-excel-file/browser'
import { formatReasoningEffort } from '@/utils/format'
import { resolveUsageRequestType, requestTypeToLegacyStream } from '@/utils/usageRequestType'
import AppLayout from '@/components/layout/AppLayout.vue'; import Pagination from '@/components/common/Pagination.vue'; import Select from '@/components/common/Select.vue'; import DateRangePicker from '@/components/common/DateRangePicker.vue'
import UsageStatsCards from '@/components/admin/usage/UsageStatsCards.vue'; import UsageFilters from '@/components/admin/usage/UsageFilters.vue'
import UsageTable from '@/components/admin/usage/UsageTable.vue'; import UsageExportProgress from '@/components/admin/usage/UsageExportProgress.vue'
import UserTokenRanking from '@/components/admin/usage/UserTokenRanking.vue'
import UsageCleanupDialog from '@/components/admin/usage/UsageCleanupDialog.vue'
import UsageSettlementStatus from '@/components/admin/usage/UsageSettlementStatus.vue'
import UserBalanceHistoryModal from '@/components/admin/user/UserBalanceHistoryModal.vue'
import OpsErrorLogTable from '@/views/admin/ops/components/OpsErrorLogTable.vue'
import OpsErrorDetailModal from '@/views/admin/ops/components/OpsErrorDetailModal.vue'
import { listErrorLogs } from '@/api/admin/ops'
import type { OpsErrorLog } from '@/api/admin/ops'
import ModelDistributionChart from '@/components/charts/ModelDistributionChart.vue'; import GroupDistributionChart from '@/components/charts/GroupDistributionChart.vue'; import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import EndpointDistributionChart from '@/components/charts/EndpointDistributionChart.vue'
import Icon from '@/components/icons/Icon.vue'
import type { AdminUsageLog, TrendDataPoint, ModelStat, GroupStat, EndpointStat, AdminUser } from '@/types'; import type { AdminUsageStatsResponse, AdminUsageQueryParams } from '@/api/admin/usage'

const { t } = useI18n()
const historyGap = ref<HistoryGap | null>(null)
const statsError = ref(false)
const chartError = ref(false)
const modelState = ref<'known' | 'unknown' | 'error'>('known')
const logsState = ref<'known' | 'unknown' | 'error'>('known')
const statsHistoryGap = ref<HistoryGap | null>(null)
const appStore = useAppStore()
type DistributionMetric = 'tokens' | 'actual_cost'
type EndpointSource = 'inbound' | 'upstream' | 'path'
type ModelDistributionSource = 'requested' | 'upstream' | 'mapping'
const route = useRoute()
const usageStats = ref<AdminUsageStatsResponse | null>(null); const usageLogs = ref<AdminUsageLog[]>([]); const loading = ref(false); const exporting = ref(false)
const trendData = ref<TrendDataPoint[]>([]); const requestedModelStats = ref<ModelStat[]>([]); const upstreamModelStats = ref<ModelStat[]>([]); const mappingModelStats = ref<ModelStat[]>([]); const groupStats = ref<GroupStat[]>([]); const chartsLoading = ref(false); const modelStatsLoading = ref(false); const granularity = ref<'day' | 'hour'>('hour')
const modelDistributionMetric = ref<DistributionMetric>('tokens')
const modelDistributionSource = ref<ModelDistributionSource>('requested')
const loadedModelSources = reactive<Record<ModelDistributionSource, boolean>>({
  requested: false,
  upstream: false,
  mapping: false,
})
const groupDistributionMetric = ref<DistributionMetric>('tokens')
const endpointDistributionMetric = ref<DistributionMetric>('tokens')
const endpointDistributionSource = ref<EndpointSource>('inbound')
const inboundEndpointStats = ref<EndpointStat[]>([])
const upstreamEndpointStats = ref<EndpointStat[]>([])
const endpointPathStats = ref<EndpointStat[]>([])
const endpointStatsLoading = ref(false)
let abortController: AbortController | null = null; let exportAbortController: AbortController | null = null
let chartReqSeq = 0
let statsReqSeq = 0
let modelStatsReqSeq = 0
let errorReqSeq = 0
const exportProgress = reactive({ show: false, progress: 0, current: 0, total: 0, estimatedTime: '' })
const cleanupDialogVisible = ref(false)
// Balance history modal state
const showBalanceHistoryModal = ref(false)
const balanceHistoryUser = ref<AdminUser | null>(null)

const breakdownFilters = computed(() => {
  const breakdownQuery: Record<string, any> = { ...reportQueryContext }
  if (filters.value.user_id) breakdownQuery.user_id = filters.value.user_id
  if (filters.value.api_key_id) breakdownQuery.api_key_id = filters.value.api_key_id
  if (filters.value.account_id) breakdownQuery.account_id = filters.value.account_id
  if (filters.value.group_id) breakdownQuery.group_id = filters.value.group_id
  if (filters.value.request_type != null) breakdownQuery.request_type = filters.value.request_type
  if (filters.value.native_compaction_v2 != null) breakdownQuery.native_compaction_v2 = filters.value.native_compaction_v2
  if (filters.value.billing_type != null) breakdownQuery.billing_type = filters.value.billing_type
  if (filters.value.billing_mode) breakdownQuery.billing_mode = filters.value.billing_mode
  return breakdownQuery
})

const modelNameOptions = computed(() => {
  const names = requestedModelStats.value.map(row => row.model)
  if (activeTab.value === 'errors') names.push(...errRows.value.map(row => row.requested_model?.trim() || row.model))
  return Array.from(new Set(names.filter(Boolean))).sort()
})

const handleUserClick = async (userId: number) => {
  try {
    const user = await adminAPI.users.getById(userId, true)
    balanceHistoryUser.value = user
    showBalanceHistoryModal.value = true
  } catch {
    appStore.showError(t('admin.usage.failedToLoadUser'))
  }
}

// Drill down from the per-user token ranking: scope the whole usage view to
// that user and jump to the usage-detail tab so the drill-down is visible.
const handleRankingSelectUser = (userId: number, email: string) => {
  filters.value = { ...filters.value, user_id: userId }
  usageFiltersRef.value?.setUserKeyword?.(email || '')
  activeTab.value = 'usage'
  applyFilters()
}

const granularityOptions = computed(() => [{ value: 'day', label: t('admin.dashboard.day') }, { value: 'hour', label: t('admin.dashboard.hour') }])
// Use local timezone to avoid UTC timezone issues
const formatLD = (date: Date) => formatReportDateInput(date, reportTimeZone)
const getLast24HoursRangeDates = (): { start: string; end: string } => {
  const end = new Date()
  const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
  return {
    start: formatLD(start),
    end: formatLD(end)
  }
}
const getGranularityForRange = (start: string, end: string): 'day' | 'hour' => {
  const startTime = new Date(`${start}T00:00:00`).getTime()
  const endTime = new Date(`${end}T00:00:00`).getTime()
  const daysDiff = Math.ceil((endTime - startTime) / (1000 * 60 * 60 * 24))
  return daysDiff <= 1 ? 'hour' : 'day'
}
const defaultRange = getLast24HoursRangeDates()
const startDate = ref(defaultRange.start); const endDate = ref(defaultRange.end)
const filters = ref<AdminUsageQueryParams>({ user_id: undefined, model: undefined, group_id: undefined, request_type: undefined, native_compaction_v2: null, billing_type: null, ...reportQueryContext, start_date: startDate.value, end_date: endDate.value })
const pagination = reactive({ page: 1, page_size: getPersistedPageSize(), total: 0 })
let usageSnapshotID: string | undefined
const sortState = reactive({
  sort_by: 'created_at',
  sort_order: 'desc' as 'asc' | 'desc'
})

const getSingleQueryValue = (value: string | null | Array<string | null> | undefined): string | undefined => {
  if (Array.isArray(value)) return value.find((item): item is string => typeof item === 'string' && item.length > 0)
  return typeof value === 'string' && value.length > 0 ? value : undefined
}

const getNumericQueryValue = (value: string | null | Array<string | null> | undefined): number | undefined => {
  const raw = getSingleQueryValue(value)
  if (!raw) return undefined
  const parsed = Number(raw)
  return Number.isFinite(parsed) ? parsed : undefined
}

const applyRouteQueryFilters = () => {
  const queryStartDate = getSingleQueryValue(route.query.start_date)
  const queryEndDate = getSingleQueryValue(route.query.end_date)
  const queryUserId = getNumericQueryValue(route.query.user_id)

  if (queryStartDate) {
    startDate.value = queryStartDate
  }
  if (queryEndDate) {
    endDate.value = queryEndDate
  }

  filters.value = {
    ...filters.value,
    user_id: queryUserId,
    ...reportQueryContext, start_date: startDate.value,
    end_date: endDate.value
  }
  granularity.value = getGranularityForRange(startDate.value, endDate.value)
}

const loadRouteUserFilterLabel = async () => {
  const requestedUserId = filters.value.user_id
  if (!requestedUserId) return
  const userSearchRevision = usageFiltersRef.value?.getUserSearchRevision?.()

  const routeUserFilterIsCurrent = () => (
    filters.value.user_id === requestedUserId
    && usageFiltersRef.value?.getUserSearchRevision?.() === userSearchRevision
  )

  try {
    const user = await adminAPI.users.getById(requestedUserId, true)
    if (!routeUserFilterIsCurrent()) return
    usageFiltersRef.value?.setUserKeyword?.(user.email || String(requestedUserId))
  } catch {
    if (!routeUserFilterIsCurrent()) return
    usageFiltersRef.value?.setUserKeyword?.(String(requestedUserId))
  }
}

const onDateRangeChange = (range: { startDate: string; endDate: string; preset: string | null }) => {
  startDate.value = range.startDate
  endDate.value = range.endDate
  filters.value = {
    ...filters.value,
    start_date: range.startDate,
    end_date: range.endDate
  }
  granularity.value = getGranularityForRange(range.startDate, range.endDate)
  applyFilters()
}

const buildUsageListParams = (
  page: number,
  pageSize: number,
  exactTotal: boolean
): AdminUsageQueryParams => {
  const requestType = filters.value.request_type
  const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
  return {
    page,
    page_size: pageSize,
    exact_total: exactTotal,
    ...filters.value,
    timezone: reportTimeZone,
    stream: legacyStream === null ? undefined : legacyStream,
    sort_by: sortState.sort_by,
    sort_order: sortState.sort_order
  }
}

const loadLogs = async (renewSnapshot = false) => {
  if (renewSnapshot) usageSnapshotID = undefined
  abortController?.abort()
  const controller = new AbortController()
  abortController = controller
  loading.value = true
  logsState.value = 'known'
  usageLogs.value = []
  pagination.total = 0
  try {
    const response = await adminAPI.usage.list({
      ...buildUsageListParams(pagination.page, pagination.page_size, false),
      snapshot: usageSnapshotID ?? 'new'
    }, { signal: controller.signal })
    if (controller.signal.aborted || abortController !== controller) return
    usageSnapshotID = response.snapshot_id
    usageLogs.value = response.items
    pagination.total = response.total
  } catch (error: any) {
    if (controller.signal.aborted || abortController !== controller || error?.name === 'AbortError' || error?.code === 'ERR_CANCELED') return
    logsState.value = historyGapFromError(error) ? 'unknown' : 'error'
    if (logsState.value === 'error') appStore.showError(t('usage.failedToLoad'))
  } finally {
    if (abortController === controller) loading.value = false
  }
}

const loadStats = async (force = false) => {
  const seq = ++statsReqSeq
  usageStats.value = null
  statsError.value = false
  statsHistoryGap.value = null
  endpointStatsLoading.value = true
  try {
    const requestType = filters.value.request_type
    const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
    const s = await adminAPI.usage.getStats({
      ...filters.value,
      timezone: reportTimeZone,
      stream: legacyStream === null ? undefined : legacyStream,
      ...(force ? { nocache: 1 } : {}),
    })
    if (seq !== statsReqSeq) return
    usageStats.value = s
    inboundEndpointStats.value = s.endpoints || []
    upstreamEndpointStats.value = s.upstream_endpoints || []
    endpointPathStats.value = s.endpoint_paths || []
  } catch (error) {
    if (seq !== statsReqSeq) return
    usageStats.value = null
    statsError.value = true
    statsHistoryGap.value = historyGapFromError(error)
    console.error('Failed to load usage stats:', error)
    inboundEndpointStats.value = []
    upstreamEndpointStats.value = []
    endpointPathStats.value = []
  } finally {
    if (seq === statsReqSeq) endpointStatsLoading.value = false
  }
}

// 失效模型统计缓存:仅标记需要重取,保留旧数据直到新数据到达(避免刷新时图表闪空)。
const invalidateModelStatsCache = () => {
  loadedModelSources.requested = false
  loadedModelSources.upstream = false
  loadedModelSources.mapping = false
}

const loadModelStats = async (source: ModelDistributionSource, force = false) => {
  const seq = ++modelStatsReqSeq
  if (!force && loadedModelSources[source]) {
    modelState.value = 'known'
    modelStatsLoading.value = false
    return
  }
  modelStatsLoading.value = true
  modelState.value = 'known'
  try {
    const requestType = filters.value.request_type
    const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
    const baseParams = {
      ...reportQueryContext, start_date: filters.value.start_date || startDate.value,
      end_date: filters.value.end_date || endDate.value,
      user_id: filters.value.user_id,
      model: filters.value.model,
      api_key_id: filters.value.api_key_id,
      account_id: filters.value.account_id,
      group_id: filters.value.group_id,
      request_type: requestType,
      stream: legacyStream === null ? undefined : legacyStream,
      native_compaction_v2: filters.value.native_compaction_v2,
      billing_type: filters.value.billing_type,
      billing_mode: filters.value.billing_mode,
	  upstream_model_mismatch: filters.value.upstream_model_mismatch,
    }

    const response = await adminAPI.dashboard.getModelStats({ ...baseParams, model_source: source })

    if (seq !== modelStatsReqSeq) return

    const models = response.models || []
    if (source === 'requested') {
      requestedModelStats.value = models
    } else if (source === 'upstream') {
      upstreamModelStats.value = models
    } else {
      mappingModelStats.value = models
    }
    loadedModelSources[source] = true
  } catch (error) {
    if (seq !== modelStatsReqSeq) return
    modelState.value = historyGapFromError(error) ? 'unknown' : 'error'
    console.error('Failed to load model stats:', error)
    if (source === 'requested') {
      requestedModelStats.value = []
    } else if (source === 'upstream') {
      upstreamModelStats.value = []
    } else {
      mappingModelStats.value = []
    }
    loadedModelSources[source] = false
  } finally {
    if (seq === modelStatsReqSeq) modelStatsLoading.value = false
  }
}

const loadChartData = async () => {
  const seq = ++chartReqSeq
  chartsLoading.value = true
  chartError.value = false
  historyGap.value = null
  try {
    const requestType = filters.value.request_type
    const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
    const snapshot = await adminAPI.dashboard.getSnapshotV2({
      ...reportQueryContext, start_date: filters.value.start_date || startDate.value,
      end_date: filters.value.end_date || endDate.value,
      granularity: granularity.value,
      user_id: filters.value.user_id,
      model: filters.value.model,
      api_key_id: filters.value.api_key_id,
      account_id: filters.value.account_id,
      group_id: filters.value.group_id,
      request_type: requestType,
      stream: legacyStream === null ? undefined : legacyStream,
      native_compaction_v2: filters.value.native_compaction_v2,
      billing_type: filters.value.billing_type,
      billing_mode: filters.value.billing_mode,
	  upstream_model_mismatch: filters.value.upstream_model_mismatch,
      include_stats: false,
      include_trend: true,
      include_model_stats: false,
      include_group_stats: true,
      include_users_trend: false
    })
    if (seq !== chartReqSeq) return
    historyGap.value = null
    trendData.value = withTrendGaps(snapshot.trend || [], granularity.value)
    groupStats.value = snapshot.groups || []
  } catch (error) {
    if (seq !== chartReqSeq) return
    historyGap.value = historyGapFromError(error)
    chartError.value = !historyGap.value
    trendData.value = []
    groupStats.value = []
    console.error('Failed to load chart data:', error)
  } finally { if (seq === chartReqSeq) chartsLoading.value = false }
}
const applyFilters = () => {
  pagination.page = 1
  invalidateModelStatsCache()
  loadLogs(true)
  loadStats()
  loadModelStats(modelDistributionSource.value, true)
  loadChartData()
  errPage.value = 1
  if (activeTab.value === 'errors') {
    loadAdminErrors()
  } else {
    clearErrorResults()
  }
}
const refreshData = () => {
  invalidateModelStatsCache()
  loadLogs(true)
  loadStats(true)
  loadModelStats(modelDistributionSource.value, true)
  loadChartData()
  if (activeTab.value === 'errors') loadAdminErrors()
  if (rankingMounted.value) rankingRef.value?.reload()
}
const resetFilters = () => {
  const range = getLast24HoursRangeDates()
  startDate.value = range.start
  endDate.value = range.end
  filters.value = { ...reportQueryContext, start_date: startDate.value, end_date: endDate.value, request_type: undefined, native_compaction_v2: null, billing_type: null, billing_mode: undefined }
  granularity.value = getGranularityForRange(startDate.value, endDate.value)
  applyFilters()
}
const handlePageChange = (p: number) => { pagination.page = p; loadLogs() }
const handlePageSizeChange = (s: number) => { pagination.page_size = s; pagination.page = 1; loadLogs() }
const handleSort = (key: string, order: 'asc' | 'desc') => {
  sortState.sort_by = key
  sortState.sort_order = order
  pagination.page = 1
  loadLogs(true)
}

const handleIpGeoBatchFailed = () => {
  appStore.showError(t('usage.ipGeo.batchFailed'))
}
const cancelExport = () => exportAbortController?.abort()
const openCleanupDialog = () => { cleanupDialogVisible.value = true }
const getRequestTypeLabel = (log: AdminUsageLog): string => {
  const requestType = resolveUsageRequestType(log)
  if (requestType === 'cyber') return t('usage.cyber')
  if (requestType === 'live') return t('usage.live')
  if (requestType === 'ws_v2') return t('usage.ws')
  if (requestType === 'stream') return t('usage.stream')
  if (requestType === 'sync') return t('usage.sync')
  return t('usage.unknown')
}

// 导出表头即界面语言的列名；服务端负责列顺序，这里只提供标签。
const usageExportHeaders = (): string[] => [
  t('usage.time'), t('admin.usage.user'), t('usage.apiKeyFilter'),
  t('admin.usage.account'), t('usage.requestedModel'), t('usage.sentUpstreamModel'), t('usage.upstreamResponseModel'), t('usage.upstreamModelMismatch'), t('usage.requestedReasoningEffort'), t('usage.reasoningEffort'), t('admin.usage.group'),
  t('usage.inboundEndpoint'), t('usage.upstreamEndpoint'),
  t('usage.type'),
  t('admin.usage.inputTokens'), t('admin.usage.outputTokens'),
  t('admin.usage.cacheReadTokens'), t('admin.usage.cacheCreationTokens'),
  t('admin.usage.inputCost') + ' (USD)', t('admin.usage.outputCost') + ' (USD)',
  t('admin.usage.cacheReadCost') + ' (USD)', t('admin.usage.cacheCreationCost') + ' (USD)',
  t('usage.rate'), t('usage.accountMultiplier'), t('usage.original') + ' (USD)', t('usage.userBilled') + ' (USD)', t('usage.accountBilled') + ' (USD)',
  t('usage.firstToken'), t('usage.duration'),
  t('admin.usage.requestId'), t('admin.usage.upstreamRequestId'), t('usage.userAgent'), t('admin.usage.ipAddress'),
  ...billingEvidenceFields.map(field => t(`usage.evidence.${field}`))
]

const usageExportRows = (logs: AdminUsageLog[], exportTimeZone: string): unknown[][] =>
  logs.map((log) => [
    formatDateTimeWithZone(log.created_at, exportTimeZone), log.user?.email || '', log.api_key?.name || '', log.account?.name || '', log.model,
    log.upstream_model || log.model, log.upstream_response_model || '', log.upstream_model_mismatch == null ? '' : t(log.upstream_model_mismatch ? 'common.yes' : 'common.no'), formatReasoningEffort(log.reasoning_effort), formatReasoningEffort(log.upstream_reasoning_effort || log.reasoning_effort), log.group?.name || '',
    log.inbound_endpoint || '', log.upstream_endpoint || '', getRequestTypeLabel(log),
    log.input_tokens, log.output_tokens, log.cache_read_tokens, log.cache_creation_tokens,
    formatLedgerAmount(log.input_cost), formatLedgerAmount(log.output_cost),
    formatLedgerAmount(log.cache_read_cost), formatLedgerAmount(log.cache_creation_cost),
    log.rate_multiplier?.toPrecision(4) || '1.00', (log.account_rate_multiplier ?? 1).toPrecision(4),
    formatLedgerAmount(log.total_cost), formatLedgerAmount(log.actual_cost),
    formatLedgerAmount(accountBilledAmount(log)), log.first_token_ms ?? '', log.duration_ms,
    log.request_id || '', log.upstream_request_id || '', log.user_agent || '', log.ip_address || '',
    ...billingExplanationValues(log, t)
  ])

const exportRangeName = () => ({
  start: filters.value.start_date || startDate.value,
  end: filters.value.end_date || endDate.value,
})

// Excel 导出：一次请求取回全部行（服务端游标读取），再用维护中的写库生成 xlsx。
const exportToExcel = async () => {
  if (exporting.value) return
  exporting.value = true
  exportProgress.show = true
  exportProgress.progress = 0
  exportProgress.current = 0
  exportProgress.total = 0
  const c = new AbortController(); exportAbortController = c
  const exportTimeZone = reportTimeZone
  try {
    const logs = await fetchUsageExportRows<AdminUsageLog>({
      endpoint: ADMIN_USAGE_EXPORT_ENDPOINT,
      params: buildUsageListParams(1, 100, true),
      signal: c.signal,
    })
    if (c.signal.aborted) return
    exportProgress.total = logs.length
    exportProgress.current = logs.length
    const rows = [usageExportHeaders(), ...usageExportRows(logs, exportTimeZone)]
    const range = exportRangeName()
    await writeXlsxFile(rows as (string | number)[][], { sheet: 'Usage' }).toFile(usageExportFileName(range.start, range.end, 'xlsx'))
    appStore.showSuccess(t('usage.exportExcelSuccess'))
  } catch (error) {
    if (!c.signal.aborted) { console.error('Failed to export:', error); appStore.showError(t('usage.exportExcelFailed')) }
  } finally {
    if (exportAbortController === c) { exportAbortController = null; exporting.value = false; exportProgress.show = false }
  }
}

// CSV 导出：服务端流式产出，浏览器只发一次请求；表头替换为界面语言。
const exportToCsv = async () => {
  if (exporting.value) return
  exporting.value = true
  exportProgress.show = true
  exportProgress.progress = 0
  exportProgress.current = 0
  exportProgress.total = 0
  const c = new AbortController(); exportAbortController = c
  try {
    const range = exportRangeName()
    await downloadUsageCsv({
      endpoint: ADMIN_USAGE_EXPORT_ENDPOINT,
      params: buildUsageListParams(1, 100, true),
      labels: usageExportHeaders(),
      fileName: usageExportFileName(range.start, range.end, 'csv'),
      signal: c.signal,
    })
    if (!c.signal.aborted) appStore.showSuccess(t('usage.exportSuccess'))
  } catch (error) {
    if (!c.signal.aborted) {
      console.error('Failed to export CSV:', error)
      appStore.showError(usageExportFailureMessage(error, t) ?? t('usage.exportFailed'))
    }
  } finally {
    if (exportAbortController === c) { exportAbortController = null; exporting.value = false; exportProgress.show = false }
  }
}

// Column visibility
const ALWAYS_VISIBLE = ['user', 'created_at']
const DEFAULT_HIDDEN_COLUMNS = ['reasoning_effort', 'request_id', 'upstream_request_id', 'user_agent']
const HIDDEN_COLUMNS_KEY = 'usage-hidden-columns'
const HIDDEN_COLUMNS_VERSION_KEY = 'usage-hidden-columns-version'
// 隐藏列版本链：每级只把当级新增列加入隐藏集，不重置用户已显式打开的列。
const HIDDEN_COLUMNS_PREV_VERSION = 'request-id-hidden-by-default'
const HIDDEN_COLUMNS_CURRENT_VERSION = 'upstream-request-id-hidden-by-default'

const allColumns = computed(() => [
  { key: 'user', label: t('admin.usage.user'), sortable: false },
  { key: 'api_key', label: t('usage.apiKeyFilter'), sortable: false },
  { key: 'account', label: t('admin.usage.account'), sortable: false },
  { key: 'model', label: t('usage.model'), sortable: true },
  { key: 'reasoning_effort', label: t('usage.reasoningEffort'), sortable: false },
  { key: 'endpoint', label: t('usage.endpoint'), sortable: false },
  { key: 'group', label: t('admin.usage.group'), sortable: false },
  { key: 'stream', label: t('usage.type'), sortable: false },
  { key: 'billing_mode', label: t('admin.usage.billingMode'), sortable: false },
  { key: 'tokens', label: t('usage.tokens'), sortable: false, class: 'font-mono tabular-nums' },
  { key: 'cost', label: t('usage.cost'), sortable: false, class: 'font-mono tabular-nums' },
  { key: 'latency', label: t('usage.latency'), sortable: false, class: 'font-mono tabular-nums' },
  { key: 'created_at', label: t('usage.time'), sortable: true, class: 'font-mono tabular-nums' },
  { key: 'request_id', label: t('admin.usage.requestId'), sortable: false },
  { key: 'upstream_request_id', label: t('admin.usage.upstreamRequestId'), sortable: false },
  { key: 'user_agent', label: t('usage.userAgent'), sortable: false },
  { key: 'ip_address', label: t('admin.usage.ipAddress'), sortable: false }
])

const hiddenColumns = reactive<Set<string>>(new Set())

const toggleableColumns = computed(() =>
  allColumns.value.filter(col => !ALWAYS_VISIBLE.includes(col.key))
)

const visibleColumns = computed(() =>
  allColumns.value.filter(col =>
    ALWAYS_VISIBLE.includes(col.key) || !hiddenColumns.has(col.key)
  )
)

const isColumnVisible = (key: string) => !hiddenColumns.has(key)

const toggleColumn = (key: string) => {
  if (hiddenColumns.has(key)) {
    hiddenColumns.delete(key)
  } else {
    hiddenColumns.add(key)
  }
  try {
    localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
    localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
  } catch (e) {
    console.error('Failed to save columns:', e)
  }
}

// ---- 错误请求 tab 列设置(与用量明细同机制,独立存储) ----
const ERR_ALWAYS_VISIBLE = ['user', 'status', 'created_at', 'actions']
const ERR_DEFAULT_HIDDEN_COLUMNS = ['user_agent']
const ERR_HIDDEN_COLUMNS_KEY = 'usage-error-hidden-columns'

// key 集合须与 OpsErrorLogTable 内部 allColumns 一致
const errAllColumns = computed(() => [
  { key: 'user', label: t('admin.ops.errorLog.user') },
  { key: 'api_key', label: t('admin.ops.errorLog.apiKey') },
  { key: 'account', label: t('admin.ops.errorLog.account') },
  { key: 'platform', label: t('admin.ops.errorLog.platform') },
  { key: 'model', label: t('admin.ops.errorLog.model') },
  { key: 'endpoint', label: t('admin.ops.errorLog.endpoint') },
  { key: 'group', label: t('admin.ops.errorLog.group') },
  { key: 'type', label: t('admin.ops.errorLog.type') },
  { key: 'category', label: t('usage.errors.category') },
  { key: 'status', label: t('admin.ops.errorLog.status') },
  { key: 'message', label: t('admin.ops.errorLog.message') },
  { key: 'created_at', label: t('admin.ops.errorLog.time') },
  { key: 'user_agent', label: t('usage.userAgent') },
  { key: 'client_ip', label: t('admin.ops.errorLog.ip') },
  { key: 'actions', label: t('admin.ops.errorLog.action') },
])

const errHiddenColumns = reactive<Set<string>>(new Set())

const errToggleableColumns = computed(() =>
  errAllColumns.value.filter(col => !ERR_ALWAYS_VISIBLE.includes(col.key))
)

const errVisibleColumnKeys = computed(() =>
  errAllColumns.value
    .filter(col => ERR_ALWAYS_VISIBLE.includes(col.key) || !errHiddenColumns.has(col.key))
    .map(col => col.key)
)

const toggleErrColumn = (key: string) => {
  if (errHiddenColumns.has(key)) {
    errHiddenColumns.delete(key)
  } else {
    errHiddenColumns.add(key)
  }
  try {
    localStorage.setItem(ERR_HIDDEN_COLUMNS_KEY, JSON.stringify([...errHiddenColumns]))
  } catch (e) {
    console.error('Failed to save error columns:', e)
  }
}

const loadSavedErrColumns = () => {
  try {
    const saved = localStorage.getItem(ERR_HIDDEN_COLUMNS_KEY)
    const keys = saved ? (JSON.parse(saved) as string[]) : ERR_DEFAULT_HIDDEN_COLUMNS
    keys.forEach((key) => errHiddenColumns.add(key))
  } catch {
    ERR_DEFAULT_HIDDEN_COLUMNS.forEach((key) => errHiddenColumns.add(key))
  }
}

// 列设置下拉按当前 tab 分发
const currentToggleableColumns = computed(() =>
  activeTab.value === 'errors' ? errToggleableColumns.value : toggleableColumns.value
)
const isCurrentColumnVisible = (key: string) =>
  activeTab.value === 'errors' ? !errHiddenColumns.has(key) : isColumnVisible(key)
const toggleCurrentColumn = (key: string) =>
  activeTab.value === 'errors' ? toggleErrColumn(key) : toggleColumn(key)

const loadSavedColumns = () => {
  try {
    const saved = localStorage.getItem(HIDDEN_COLUMNS_KEY)
    if (saved) {
      (JSON.parse(saved) as string[]).forEach((key) => {
        hiddenColumns.add(key)
      })
      const savedVersion = localStorage.getItem(HIDDEN_COLUMNS_VERSION_KEY)
      if (savedVersion !== HIDDEN_COLUMNS_CURRENT_VERSION) {
        if (savedVersion !== HIDDEN_COLUMNS_PREV_VERSION) {
          hiddenColumns.add('request_id')
        }
        hiddenColumns.add('upstream_request_id')
        localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
        localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
      }
    } else {
      DEFAULT_HIDDEN_COLUMNS.forEach((key) => {
        hiddenColumns.add(key)
      })
      localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
    }
  } catch {
    DEFAULT_HIDDEN_COLUMNS.forEach((key) => {
      hiddenColumns.add(key)
    })
  }
}

// Detail tabs
type DetailTab = 'usage' | 'errors' | 'ranking'
const activeTab = ref<DetailTab>('usage')
const detailTabs = computed(() => [
  { key: 'usage' as const, label: t('usage.tabs.usage'), icon: 'document' as const },
  { key: 'errors' as const, label: t('usage.tabs.errors'), icon: 'exclamationTriangle' as const },
  { key: 'ranking' as const, label: t('usage.tabs.ranking'), icon: 'chart' as const },
])
const usageFiltersRef = ref<InstanceType<typeof UsageFilters> | null>(null)
const rankingMounted = ref(false)
const rankingRef = ref<InstanceType<typeof UserTokenRanking> | null>(null)

const switchTab = (tab: DetailTab) => {
  if (tab !== 'errors' && errLoading.value) clearErrorResults()
  activeTab.value = tab
  if (tab === 'errors' && errRows.value.length === 0 && !opsDisabled.value) loadAdminErrors()
  if (tab === 'ranking') rankingMounted.value = true
}

// Error tab state
const errRows = ref<OpsErrorLog[]>([])
const errLoading = ref(false)
const errPage = ref(1)
const errPageSize = ref(20)
const errTotal = ref(0)
const errSortBy = ref('created_at')
const errSortOrder = ref<'asc' | 'desc'>('desc')
const showErrorModal = ref(false)
const selectedErrorId = ref<number | null>(null)
// 错误请求页签依赖运维监控；OPS_DISABLED 时展示真实原因与配置入口（用量明细不受影响）。
const opsDisabled = ref(false)

const clearErrorResults = () => {
  errorReqSeq++
  errLoading.value = false
  errRows.value = []
  errTotal.value = 0
}

// 注意：'YYYY-MM-DDT00:00:00' 无时区后缀，按本地时区解析后再转 UTC——与页面其它日期处理语义一致，刻意如此，勿改成 'T00:00:00Z'
const toRFC3339 = (d: string | undefined, endOfDay = false): string | undefined =>
  d ? new Date(d + (endOfDay ? 'T23:59:59.999' : 'T00:00:00')).toISOString() : undefined

const loadAdminErrors = async () => {
  const seq = ++errorReqSeq
  errLoading.value = true
  try {
    const resp = await listErrorLogs({
      page: errPage.value,
      page_size: errPageSize.value,
      view: 'all',
      start_time: toRFC3339(filters.value.start_date),
      end_time: toRFC3339(filters.value.end_date, true),
      user_id: filters.value.user_id ?? undefined,
      api_key_id: filters.value.api_key_id ?? undefined,
      account_id: filters.value.account_id ?? undefined,
      group_id: filters.value.group_id ?? undefined,
      model: filters.value.model || undefined,
      phase: filters.value.error_phase || undefined,
      category: filters.value.error_category || undefined,
      status_codes: filters.value.status_code != null ? String(filters.value.status_code) : undefined,
      sort_by: errSortBy.value,
      sort_order: errSortOrder.value,
    })
    if (seq !== errorReqSeq) return
    errRows.value = resp.items
    errTotal.value = resp.total
    opsDisabled.value = false
  } catch (error) {
    if (seq !== errorReqSeq) return
    if (extractApiErrorCode(error) === 'OPS_DISABLED') {
      opsDisabled.value = true
      errRows.value = []
      errTotal.value = 0
      return
    }
    console.error('Failed to load admin errors:', error)
    appStore.showError(t('usage.errors.failedToLoad'))
  } finally {
    if (seq === errorReqSeq) errLoading.value = false
  }
}

const onErrSort = (sortBy: string, sortOrder: 'asc' | 'desc') => {
  errSortBy.value = sortBy
  errSortOrder.value = sortOrder
  errPage.value = 1
  loadAdminErrors()
}
const onErrPage = (p: number) => { errPage.value = p; loadAdminErrors() }
const onErrPageSize = (s: number) => { errPageSize.value = s; errPage.value = 1; loadAdminErrors() }
const openError = (id: number) => { selectedErrorId.value = id; showErrorModal.value = true }

const showColumnDropdown = ref(false)
const columnDropdownRef = ref<HTMLElement | null>(null)

const handleColumnClickOutside = (event: MouseEvent) => {
  if (columnDropdownRef.value && !columnDropdownRef.value.contains(event.target as HTMLElement)) {
    showColumnDropdown.value = false
  }
}

onMounted(() => {
  applyRouteQueryFilters()
  void loadRouteUserFilterLabel()
  loadLogs()
  loadStats()
  loadModelStats(modelDistributionSource.value, true)
  window.setTimeout(() => {
    void loadChartData()
  }, 120)
  loadSavedColumns()
  loadSavedErrColumns()
  document.addEventListener('click', handleColumnClickOutside)
})
onUnmounted(() => {
  errorReqSeq++
  chartReqSeq++
  statsReqSeq++
  modelStatsReqSeq++
  abortController?.abort()
  exportAbortController?.abort()
  document.removeEventListener('click', handleColumnClickOutside)
})

watch(modelDistributionSource, (source) => {
  void loadModelStats(source)
})

defineExpose({ requestedModelStats, refreshData })
</script>

<style scoped>
.usage-filter-panel {
  padding: 12px;
  background: var(--card);
}
.usage-filter-panel :deep(.gap-4) {
  gap: 8px;
}
.usage-filter-panel :deep(.input-label) {
  font-size: 11px;
  color: var(--muted-foreground);
}
.usage-filter-panel :deep(.btn),
.usage-workbench .btn {
  padding: 6px 10px;
  border-radius: var(--radius-sm);
  background-image: none;
  box-shadow: none;
  font-size: 12px;
}
.usage-filter-panel :deep(.btn-primary) {
  background: var(--primary);
  color: var(--primary-foreground);
}
.usage-filter-panel :deep(.btn-secondary),
.usage-workbench .btn-secondary {
  background: var(--card);
  border-color: var(--border);
  color: var(--foreground);
}
.usage-filter-panel :deep(.btn-danger) {
  background: color-mix(in srgb, var(--bad) 8%, var(--card));
  color: var(--bad-text);
}
.usage-workbench :deep(.tabular-nums) {
  font-family: var(--font-mono);
  font-variant-numeric: tabular-nums;
}
@media (prefers-reduced-motion: reduce) {
  .pulse-dot {
    animation: none;
  }
}
</style>
