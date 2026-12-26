<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import PublicShell from '@/components/layout/PublicShell.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Drawer from '@/components/ui/Drawer.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import ErrorState from '@/components/ui/ErrorState.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import {
  componentDisplayName,
  formatPublicTimestamp,
  incidentSeverityLabel,
  incidentStateLabel,
  statusStateLabel,
  statusStateTone
} from '@/features/public/format'
import {
  getPublicIncident,
  getPublicStatus,
  listPublicIncidents,
  type PublicStatusIncident,
  type PublicStatusIncidentSummary,
  type PublicStatusResponse,
  type PublicStatusWindow
} from '@/features/public/api'

const { locale } = useI18n()
const isZh = computed(() => String(locale?.value ?? '').startsWith('zh'))

const windowRange = ref<PublicStatusWindow>('24h')
const status = ref<PublicStatusResponse | null>(null)
const incidentItems = ref<PublicStatusIncidentSummary[]>([])
const loading = ref(true)
const error = ref<unknown>(null)

const detailOpen = ref(false)
const detailLoading = ref(false)
const detailError = ref<unknown>(null)
const activeIncidentDetail = ref<PublicStatusIncident | null>(null)
const selectedIncidentSummary = ref<PublicStatusIncidentSummary | null>(null)
const compactHistoryViewport = ref(typeof window !== 'undefined' ? window.innerWidth < 640 : false)
let statusRequestSeq = 0
let statusAbortController: AbortController | null = null
let detailRequestSeq = 0
let detailAbortController: AbortController | null = null

function isAbortError(err: unknown): boolean {
  if (!err || typeof err !== 'object') return false
  const candidate = err as { name?: string; code?: string }
  return candidate.name === 'AbortError' || candidate.name === 'CanceledError' || candidate.code === 'ERR_CANCELED'
}

const components = computed(() => status.value?.components ?? [])
const isOverallUnknown = computed(() => !status.value?.overall || status.value.overall === 'unknown')
const lowTraffic = computed(() =>
  components.value.some((component) => component.id === 'inference' && component.reason === 'INSUFFICIENT_SAMPLES')
)

const ttftTooltip = computed(() =>
  isZh.value
    ? '从发出请求到收到首个 Token 的耗时。P50 为中位数，P95 覆盖 95% 的请求。'
    : 'Time to first token. P50 is median latency; P95 covers 95% of requests.'
)

function validTimestamp(iso?: string | null): string | null {
  const formatted = formatPublicTimestamp(iso)
  return formatted && formatted !== '—' ? formatted : null
}

function formatAffectedServices(componentIds?: string[] | null): string {
  if (!componentIds?.length) return ''
  return componentIds
    .map((id) => componentDisplayName(id, undefined, isZh.value))
    .join(isZh.value ? '、' : ', ')
}

const activeIncidentDescription = computed(() => {
  const started = validTimestamp(
    activeIncidentDetail.value?.started_at ?? selectedIncidentSummary.value?.started_at
  )
  if (!started) return undefined
  return isZh.value ? `发生于 ${started}` : `Started ${started}`
})

function updateViewportMode(): void {
  if (typeof window === 'undefined') return
  compactHistoryViewport.value = window.innerWidth < 640
}

function visibleHistoryDays<T>(history?: T[] | null): T[] {
  if (!history?.length) return []
  const maxBars = compactHistoryViewport.value ? 30 : 90
  return history.length > maxBars ? history.slice(-maxBars) : history
}

const mergedIncidents = computed<PublicStatusIncidentSummary[]>(() => {
  const byId = new Map<string, PublicStatusIncidentSummary>()
  for (const item of status.value?.incidents ?? []) {
    byId.set(item.id, item)
  }
  for (const item of incidentItems.value) {
    if (!byId.has(item.id)) byId.set(item.id, item)
  }
  return [...byId.values()].sort((a, b) => b.started_at.localeCompare(a.started_at))
})

function severityTone(severity?: string): 'danger' | 'warning' | 'info' {
  if (severity === 'outage') return 'danger'
  if (severity === 'degraded') return 'warning'
  return 'info'
}

function formatPercent(val?: number | null): string {
  if (val === null || val === undefined || !Number.isFinite(val)) return '—'
  const normalized = val <= 1 && val >= 0 ? val * 100 : val
  return `${normalized.toFixed(2)}%`
}

async function load(): Promise<void> {
  const seq = ++statusRequestSeq
  statusAbortController?.abort()
  const controller = new AbortController()
  statusAbortController = controller
  loading.value = true
  error.value = null
  try {
    const [statusResp, incidentsResp] = await Promise.all([
      getPublicStatus(windowRange.value, { signal: controller.signal }),
      listPublicIncidents({ limit: 20 }, { signal: controller.signal }).catch(() => ({ items: [] }))
    ])
    if (seq !== statusRequestSeq) return
    status.value = statusResp
    incidentItems.value = incidentsResp.items ?? []
  } catch (err) {
    if (seq !== statusRequestSeq || isAbortError(err)) return
    error.value = err
  } finally {
    if (seq === statusRequestSeq) {
      loading.value = false
    }
  }
}

function onWindowChange(next: string): void {
  windowRange.value = next as PublicStatusWindow
  void load()
}

async function inspectIncident(summary: PublicStatusIncidentSummary): Promise<void> {
  const seq = ++detailRequestSeq
  detailAbortController?.abort()
  const controller = new AbortController()
  detailAbortController = controller
  selectedIncidentSummary.value = summary
  activeIncidentDetail.value = null
  detailError.value = null
  detailOpen.value = true
  detailLoading.value = true
  try {
    const detail = await getPublicIncident(summary.id, { signal: controller.signal })
    if (seq !== detailRequestSeq) return
    activeIncidentDetail.value = detail
  } catch (err) {
    if (seq !== detailRequestSeq || isAbortError(err)) return
    detailError.value = err
  } finally {
    if (seq === detailRequestSeq) {
      detailLoading.value = false
    }
  }
}

onMounted(() => {
  updateViewportMode()
  if (typeof window !== 'undefined') {
    window.addEventListener('resize', updateViewportMode, { passive: true })
  }
  void load()
})

onBeforeUnmount(() => {
  statusRequestSeq++
  detailRequestSeq++
  statusAbortController?.abort()
  detailAbortController?.abort()
  statusAbortController = null
  detailAbortController = null
  if (typeof window !== 'undefined') {
    window.removeEventListener('resize', updateViewportMode)
  }
})
</script>

<template>
  <PublicShell>
    <header class="flex flex-wrap items-end justify-between gap-4 border-b border-oh-default pb-6">
      <div>
        <p class="font-mono text-xs uppercase tracking-[0.18em] text-oh-muted">
          {{ isZh ? '服务状态' : 'SERVICE STATUS' }}
        </p>
        <h1 class="mt-3 text-3xl font-semibold tracking-tight text-oh-primary">
          {{ isZh ? '服务状态' : 'Service Status' }}
        </h1>
        <p class="mt-2 max-w-[68ch] text-sm text-oh-secondary">
          {{
            isZh
              ? '查看 OmniHive 各 API 服务的实时可用性与响应表现。'
              : 'Real-time availability and response performance across OmniHive API services.'
          }}
        </p>
      </div>
      <div class="flex items-center gap-2">
        <SegmentedControl
          :model-value="windowRange"
          :options="[
            { value: '1h', label: '1H' },
            { value: '24h', label: '24H' },
            { value: '7d', label: '7D' },
            { value: '30d', label: '30D' }
          ]"
          @update:model-value="onWindowChange"
        />
        <Button variant="secondary" size="sm" :loading="loading" @click="load">
          {{ isZh ? '刷新' : 'Refresh' }}
        </Button>
      </div>
    </header>

    <Skeleton
      v-if="loading"
      class="py-6"
      :lines="6"
      :label="isZh ? '正在加载服务状态' : 'Loading service status'"
    />
    <ErrorState
      v-else-if="error"
      :title="isZh ? '服务状态加载失败' : 'Unable to load service status'"
      :message="isZh ? '请稍后重试。' : 'Please try again in a moment.'"
      :retry-label="isZh ? '重试' : 'Retry'"
      @retry="load"
    />

    <template v-else>
      <section class="my-6 flex flex-wrap items-center justify-between gap-4 rounded-oh-md border border-oh-default bg-oh-surface p-4 sm:p-5">
        <div class="flex flex-wrap items-center gap-3">
          <Badge :tone="statusStateTone(status?.overall)" size="md" variant="subtle" dot>
            {{ statusStateLabel(status?.overall, isZh) }}
          </Badge>
          <span class="text-sm font-medium text-oh-primary">
            {{
              status?.active_incident_count && status.active_incident_count !== '0'
                ? (isZh ? `当前有 ${status.active_incident_count} 起处理中的事件` : `${status.active_incident_count} active incident(s)`)
                : (isZh ? '当前无服务异常' : 'No active incidents')
            }}
          </span>
        </div>
        <div
          v-if="validTimestamp(status?.as_of)"
          class="font-mono text-[11px] text-oh-muted"
        >
          {{ isZh ? `更新于 ${validTimestamp(status?.as_of)}` : `Updated ${validTimestamp(status?.as_of)}` }}
        </div>
      </section>

      <section
        v-if="isOverallUnknown"
        role="status"
        class="mb-6 rounded-oh-md border border-oh-accent/30 bg-oh-accent-subtle/50 px-4 py-3.5 text-xs text-oh-primary"
      >
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="min-w-0 space-y-1">
            <p v-if="lowTraffic" class="font-semibold text-oh-primary">
              {{ isZh ? '当前时间范围流量较少' : 'Low traffic in selected range' }}
            </p>
            <p v-else class="font-semibold text-oh-primary">
              {{ isZh ? '当前时段的服务状态待确认' : 'Service status pending for this period' }}
            </p>
            <p class="leading-relaxed text-oh-secondary">
              {{
                isZh
                  ? '可切换至 7D 或 30D 查看历史表现。'
                  : 'Choose 7D or 30D to view historical performance.'
              }}
            </p>
          </div>
          <div class="flex shrink-0 items-center gap-1.5">
            <Button
              variant="secondary"
              size="xs"
              :disabled="windowRange === '7d'"
              @click="onWindowChange('7d')"
            >
              7D
            </Button>
            <Button
              variant="secondary"
              size="xs"
              :disabled="windowRange === '30d'"
              @click="onWindowChange('30d')"
            >
              30D
            </Button>
          </div>
        </div>
      </section>

      <section aria-labelledby="status-components-heading">
        <h2 id="status-components-heading" class="mb-3 text-sm font-semibold text-oh-primary">
          {{ isZh ? '服务模块' : 'API Services' }}
        </h2>

        <div v-if="components.length > 0" class="min-w-0 overflow-hidden divide-y divide-oh-subtle rounded-oh-md border border-oh-default bg-oh-surface">
          <div v-for="component in components" :key="component.id" class="min-w-0 space-y-2.5 px-4 py-4">
            <div class="flex min-w-0 flex-wrap items-start justify-between gap-3">
              <div class="min-w-0">
                <p class="text-sm font-medium text-oh-primary">
                  {{ componentDisplayName(component.id, component.name, isZh) }}
                </p>
                <p
                  v-if="validTimestamp(component.last_success)"
                  class="mt-1 font-mono text-[11px] text-oh-muted"
                >
                  {{ isZh ? '最近正常响应：' : 'Last response: ' }}{{ validTimestamp(component.last_success) }}
                </p>
              </div>

              <div class="flex flex-wrap items-center gap-x-5 gap-y-2 font-mono text-xs tabular-nums">
                <div class="text-right">
                  <span class="block font-sans text-[11px] text-oh-muted">
                    {{ isZh ? '成功率' : 'Success rate' }}
                  </span>
                  <span class="text-oh-primary">{{ formatPercent(component.success_rate) }}</span>
                </div>
                <div class="text-right">
                  <span class="inline-flex items-center justify-end font-sans text-[11px] text-oh-muted">
                    <span>{{ isZh ? '首字延迟 (P50 / P95)' : 'TTFT (P50 / P95)' }}</span>
                    <HelpTooltip :content="ttftTooltip" />
                  </span>
                  <span class="block text-oh-primary">
                    {{ component.ttft_p50_ms != null ? `${component.ttft_p50_ms}ms` : '—' }}
                    /
                    {{ component.ttft_p95_ms != null ? `${component.ttft_p95_ms}ms` : '—' }}
                  </span>
                </div>
                <Badge :tone="statusStateTone(component.state ?? component.observed_state)" variant="subtle" dot>
                  {{ statusStateLabel(component.state ?? component.observed_state, isZh) }}
                </Badge>
              </div>
            </div>

            <div v-if="component.history?.length" class="min-w-0 space-y-1 pt-1">
              <div
                class="flex min-w-0 max-w-full items-center gap-0.5 overflow-hidden sm:gap-1"
                :aria-label="isZh ? '每日服务状态历史' : 'Daily status history'"
              >
                <span
                  v-for="day in visibleHistoryDays(component.history)"
                  :key="day.date"
                  :title="`${day.date} · ${statusStateLabel(day.state, isZh)}`"
                  :class="[
                    'h-2.5 min-w-0 flex-1 rounded-[2px]',
                    day.state === 'operational'
                      ? 'bg-emerald-500/80'
                      : day.state === 'outage'
                        ? 'bg-red-500/80'
                        : day.state === 'degraded' || day.state === 'maintenance'
                          ? 'bg-amber-500/80'
                          : 'bg-oh-default/40 sm:border sm:border-oh-default sm:bg-oh-subtle'
                  ]"
                />
              </div>
              <div class="flex items-center justify-between font-mono text-[10px] text-oh-muted">
                <span>{{ visibleHistoryDays(component.history)[0]?.date }}</span>
                <span>
                  {{
                    isZh
                      ? `近 ${visibleHistoryDays(component.history).length} 天`
                      : `Last ${visibleHistoryDays(component.history).length} days`
                  }}
                </span>
                <span>{{ visibleHistoryDays(component.history)[visibleHistoryDays(component.history).length - 1]?.date }}</span>
              </div>
            </div>
          </div>
        </div>

        <EmptyState
          v-else
          compact
          :title="isZh ? '暂无服务状态数据' : 'No service metrics yet'"
          :description="isZh ? '产生请求流量后将自动展示各服务模块的运行状态。' : 'Status metrics appear automatically as requests are processed.'"
        />
      </section>

      <section class="mt-8" aria-labelledby="status-incidents-heading">
        <div class="mb-3 flex items-center justify-between gap-2">
          <h2 id="status-incidents-heading" class="text-sm font-semibold text-oh-primary">
            {{ isZh ? '事件与维护记录' : 'Incidents & Maintenance' }}
          </h2>
          <span class="font-mono text-xs text-oh-muted">
            {{ isZh ? `共 ${mergedIncidents.length} 条记录` : `${mergedIncidents.length} record(s)` }}
          </span>
        </div>

        <div
          v-if="mergedIncidents.length > 0"
          class="divide-y divide-oh-subtle rounded-oh-md border border-oh-default bg-oh-surface"
        >
          <div
            v-for="inc in mergedIncidents"
            :key="inc.id"
            class="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5 hover:bg-oh-hover"
          >
            <div class="min-w-0 space-y-1">
              <div class="flex flex-wrap items-center gap-2">
                <Badge :tone="severityTone(inc.severity)" size="xs" variant="subtle">
                  {{ incidentSeverityLabel(inc.severity, isZh) }}
                </Badge>
                <Badge :tone="inc.state === 'resolved' ? 'success' : 'warning'" size="xs" variant="outline">
                  {{ incidentStateLabel(inc.state, isZh) }}
                </Badge>
                <span class="font-medium text-oh-primary">{{ inc.title }}</span>
              </div>
              <div class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-oh-muted">
                <span v-if="validTimestamp(inc.started_at)">
                  {{ isZh ? '发生于' : 'Started' }} {{ validTimestamp(inc.started_at) }}
                </span>
                <span v-if="validTimestamp(inc.resolved_at)">
                  · {{ isZh ? '恢复于' : 'Resolved' }} {{ validTimestamp(inc.resolved_at) }}
                </span>
                <span v-if="inc.component_ids?.length" class="font-sans">
                  · {{ isZh ? '受影响服务：' : 'Affected services: ' }}{{ formatAffectedServices(inc.component_ids) }}
                </span>
              </div>
            </div>
            <Button variant="secondary" size="xs" @click="inspectIncident(inc)">
              {{ isZh ? '查看进展' : 'Timeline' }}
            </Button>
          </div>
        </div>
        <EmptyState
          v-else
          compact
          :title="isZh ? '近期无服务异常或计划维护记录' : 'No incidents or maintenance events recorded'"
        />
      </section>
    </template>

    <Drawer
      :open="detailOpen"
      :title="activeIncidentDetail?.title || (isZh ? '事件进展时间线' : 'Incident Timeline')"
      :description="activeIncidentDescription"
      size="md"
      @update:open="detailOpen = $event"
    >
      <Skeleton v-if="detailLoading" :lines="5" :label="isZh ? '正在加载事件详情' : 'Loading incident updates'" />
      <ErrorState
        v-else-if="detailError"
        compact
        :title="isZh ? '事件时间线加载失败' : 'Failed to load incident updates'"
        :message="isZh ? '请稍后重试。' : 'Please try again in a moment.'"
        :retry-label="isZh ? '重试' : 'Retry'"
        @retry="selectedIncidentSummary ? inspectIncident(selectedIncidentSummary) : (detailOpen = false)"
      />
      <div v-else-if="activeIncidentDetail" class="space-y-4">
        <div class="flex flex-wrap items-center gap-2">
          <Badge :tone="severityTone(activeIncidentDetail.severity)" variant="subtle">
            {{ incidentSeverityLabel(activeIncidentDetail.severity, isZh) }}
          </Badge>
          <Badge :tone="activeIncidentDetail.state === 'resolved' ? 'success' : 'warning'" variant="outline">
            {{ incidentStateLabel(activeIncidentDetail.state, isZh) }}
          </Badge>
        </div>

        <div v-if="activeIncidentDetail.component_ids?.length" class="text-xs text-oh-secondary">
          {{ isZh ? '受影响服务：' : 'Affected services: ' }}
          <span class="font-medium text-oh-primary">{{ formatAffectedServices(activeIncidentDetail.component_ids) }}</span>
        </div>

        <ol class="space-y-3 border-l border-oh-default pl-4">
          <li
            v-for="(upd, idx) in activeIncidentDetail.updates ?? []"
            :key="`${upd.at}-${idx}`"
            class="space-y-1"
          >
            <div class="flex items-center gap-2 font-mono text-[11px] text-oh-muted">
              <Badge tone="neutral" size="xs" variant="subtle">
                {{ incidentStateLabel(upd.state, isZh) }}
              </Badge>
              <span v-if="validTimestamp(upd.at)">{{ validTimestamp(upd.at) }}</span>
            </div>
            <p class="text-sm leading-relaxed text-oh-primary">{{ upd.message }}</p>
          </li>
        </ol>
      </div>
    </Drawer>
  </PublicShell>
</template>
