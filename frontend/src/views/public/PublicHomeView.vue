<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import PublicShell from '@/components/layout/PublicShell.vue'
import CopyButton from '@/components/ui/CopyButton.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Badge from '@/components/ui/Badge.vue'
import { useAppStore, useAuthStore } from '@/stores'
import {
  matchesModalityFilter,
  statusStateLabel,
  statusStateTone
} from '@/features/public/format'
import { toCatalogModelVM } from '@/features/catalog/viewModel'
import { resolveCatalogModelVendor } from '@/features/catalog/vendors'
import {
  listPublicModels,
  getPublicStatus,
  type PublicModelSummary,
  type PublicStatusResponse
} from '@/features/public/api'

const { locale } = useI18n()
const isZh = computed(() => String(locale?.value ?? '').startsWith('zh'))
const authStore = useAuthStore()
let appStore: ReturnType<typeof useAppStore> | null = null
try {
  appStore = useAppStore()
} catch {
  appStore = null
}
const modelPlazaVisible = computed(
  () => appStore?.cachedPublicSettings?.model_plaza_enabled !== false
)
const modelCountText = ref<string | null>(null)
const vendorCountText = ref<string | null>(null)
const sampleModelId = ref('gpt-4o')
const status = ref<PublicStatusResponse | null>(null)
const snippetTab = ref<'curl' | 'openai' | 'anthropic'>('curl')

const loadingCatalog = ref(true)
const loadingStatus = ref(true)

const gatewayOrigin = computed(() => {
  if (typeof window !== 'undefined' && window.location?.origin) {
    return window.location.origin
  }
  return 'https://api.omnihive.dev'
})

const snippetCode = computed(() => {
  const model = sampleModelId.value
  if (snippetTab.value === 'openai') {
    return `import OpenAI from 'openai'

const client = new OpenAI({
  baseURL: '${gatewayOrigin.value}/v1',
  apiKey: process.env.OMNIHIVE_KEY
})

const res = await client.chat.completions.create({
  model: '${model}',
  messages: [{ role: 'user', content: 'hello' }]
})`
  }
  if (snippetTab.value === 'anthropic') {
    return `curl ${gatewayOrigin.value}/v1/messages \\
  -H "x-api-key: $OMNIHIVE_KEY" \\
  -H "anthropic-version: 2023-06-01" \\
  -H "content-type: application/json" \\
  -d '{"model":"${model}","max_tokens":1024,"messages":[{"role":"user","content":"hello"}]}'`
  }
  return `curl ${gatewayOrigin.value}/v1/chat/completions \\
  -H "Authorization: Bearer $OMNIHIVE_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{"model":"${model}",
       "messages":[{"role":"user",
                    "content":"hello"}]}'`
})

const features = computed(() => [
  {
    title: isZh.value ? '透明计费与自带密钥' : 'Clear billing & BYOK',
    body: isZh.value
      ? '按实际 Token 用量清晰计费，每次调用均可查看费用明细；也支持接入您自己的厂商 API 密钥。'
      : 'Pay only for actual token usage with per-request cost breakdowns, or connect your own provider API keys.'
  },
  {
    title: isZh.value ? '高可用与实时监控' : 'High availability & live monitoring',
    body: isZh.value
      ? '支持自动故障切换，助力业务稳定运行，在仪表盘随时查看响应延迟、成功率与用量趋势。'
      : 'Automatic failover keeps your apps online, with clear request latency, success rate, and usage analytics in your dashboard.'
  },
  {
    title: isZh.value ? '兼容主流 SDK，无缝接入' : 'Standard SDK compatibility',
    body: isZh.value
      ? '原生兼容 OpenAI、Anthropic 与 Gemini 标准接口，无需重构代码即可调用多家顶尖模型。'
      : 'Use existing OpenAI, Anthropic, and Gemini SDKs to call leading models from a single endpoint with minimal code changes.'
  }
])

const steps = computed(() =>
  isZh.value
    ? ['创建 API 密钥（或接入您自己的厂商密钥）', '使用标准 OpenAI、Anthropic 或 Gemini SDK 发起调用', '在仪表盘实时查看调用日志、响应延迟与费用明细']
    : ['Create an API key or connect your own provider key', 'Call any model with standard OpenAI, Anthropic, or Gemini SDKs', 'Monitor usage logs, latency, and costs in your dashboard']
)

const requests = new AbortController()
onBeforeUnmount(() => requests.abort())

onMounted(() => {
  const requestOptions = { signal: requests.signal }
  if (modelPlazaVisible.value) {
    void (async () => {
      const page = await listPublicModels({ limit: 100, sort: 'availability' }, requestOptions)
        .catch(() => null)
      if (requests.signal.aborted) return

      const catalogItems = page?.items ?? []
      const isLive = (m: PublicModelSummary) => toCatalogModelVM(m).availability.state === 'live'
      const hasText = (m: PublicModelSummary) => matchesModalityFilter(m, 'text')
      const summarySample = catalogItems.find((m) => isLive(m) && hasText(m))
      // The server filters before collapsing vendor offers; a non-text live card may hide a text offer.
      const canReuseSummary = page?.next_cursor === null && summarySample && catalogItems.every((m) => {
        if (m.availability_state === 'live') {
          return m.connected === true && isLive(m) && (hasText(m) || m.capability_tags?.includes('text'))
        }
        return m.availability_state === 'catalog_only' && m.availability?.state !== 'live'
      })

      let liveTextItems: PublicModelSummary[] = []
      if (!canReuseSummary) {
        const liveTextPage = await listPublicModels(
          { availability_state: 'live', modality: ['text'], limit: 10, sort: 'name' },
          requestOptions
        ).catch(() => null)
        if (requests.signal.aborted) return
        liveTextItems = liveTextPage?.items ?? []
      }

      const preferredLive =
        liveTextItems.find((m) => isLive(m) && hasText(m)) ??
        summarySample ??
        liveTextItems.find((m) => isLive(m)) ??
        catalogItems.find((m) => isLive(m)) ??
        catalogItems.find((m) => hasText(m)) ??
        liveTextItems[0] ??
        catalogItems[0]
      if (preferredLive?.model) {
        sampleModelId.value = preferredLive.model
      }
      if (page) {
        modelCountText.value = page.next_cursor ? `${catalogItems.length}+` : String(catalogItems.length)
        const vendors = new Set(page.vendors ?? catalogItems.map(resolveCatalogModelVendor).filter(Boolean))
        vendorCountText.value =
          !page.vendors && page.next_cursor && vendors.size > 0 ? `${vendors.size}+` : String(vendors.size)
      }
    })().finally(() => {
      if (!requests.signal.aborted) loadingCatalog.value = false
    })
  } else {
    loadingCatalog.value = false
  }

  void getPublicStatus(undefined, requestOptions).then((response) => {
    if (!requests.signal.aborted) status.value = response
  }).catch(() => {}).finally(() => {
    if (!requests.signal.aborted) loadingStatus.value = false
  })
})

const ctaTarget = () => (authStore.isAuthenticated ? '/dashboard' : '/login')
</script>

<template>
  <PublicShell>
    <section class="relative overflow-hidden border-b border-oh-default">
      <div class="pointer-events-none absolute inset-y-0 right-0 hidden w-1/2 lg:block" aria-hidden="true">
        <svg viewBox="0 0 400 400" class="h-full w-full text-oh-accent opacity-10">
          <defs>
            <pattern id="comb" width="40" height="34" patternUnits="userSpaceOnUse">
              <path d="M20 1 39 12v22L20 45 1 34V12Z" fill="none" stroke="currentColor" stroke-width="1" />
            </pattern>
          </defs>
          <rect width="400" height="400" fill="url(#comb)" />
        </svg>
      </div>
      <div class="relative grid items-center gap-10 py-14 lg:grid-cols-12 lg:gap-12 lg:py-20 xl:gap-16 xl:py-24">
        <div class="min-w-0 lg:col-span-6">
          <p class="font-mono text-xs uppercase tracking-[0.22em] text-oh-muted">
            {{ isZh ? 'OMNIHIVE · AI API 网关' : 'OMNIHIVE · AI API GATEWAY' }}
          </p>
          <h1 class="mt-4 max-w-[18ch] text-4xl font-semibold tracking-tight text-oh-primary sm:text-5xl xl:text-[3.25rem] xl:leading-[1.12]">
            {{ isZh ? '一个 API，连接全球顶尖 AI 模型' : 'One API for every leading AI model.' }}
          </h1>
          <p class="mt-5 max-w-[60ch] text-base leading-relaxed text-oh-secondary">
            {{
              isZh
                ? '兼容 OpenAI、Anthropic 与 Gemini 标准接口。定价清晰、支持自动故障切换，随时掌控每一次调用的用量与成本。'
                : 'Access top models through standard OpenAI, Anthropic, and Gemini APIs—with clear token pricing, automatic failover, and real-time usage tracking.'
            }}
          </p>
          <div class="mt-8 flex flex-wrap items-center gap-3">
            <RouterLink :to="ctaTarget()" class="oh-focus-ring inline-flex h-10 items-center rounded-oh-md bg-oh-accent px-4 text-sm font-semibold text-oh-accent-ink hover:bg-oh-accent-hover active:bg-oh-accent-active">
              {{ authStore.isAuthenticated ? (isZh ? '进入仪表盘' : 'Open Dashboard') : (isZh ? '立即开始' : 'Get started') }}
            </RouterLink>
            <RouterLink
              v-if="modelPlazaVisible"
              to="/model-plaza"
              class="oh-focus-ring inline-flex h-10 items-center rounded-oh-md border border-oh-default bg-oh-surface px-4 text-sm font-medium text-oh-primary hover:border-oh-strong hover:bg-oh-hover"
            >
              {{ isZh ? '浏览模型广场' : 'Browse models' }}
            </RouterLink>
            <RouterLink
              v-if="modelPlazaVisible"
              to="/pricing"
              class="oh-focus-ring inline-flex h-10 items-center rounded-oh-md border border-transparent px-3 text-sm font-medium text-oh-secondary hover:text-oh-primary"
            >
              {{ isZh ? '查看定价 →' : 'View pricing →' }}
            </RouterLink>
          </div>
          <dl class="mt-10 flex flex-wrap gap-8 font-mono text-sm xl:gap-12">
            <div>
              <dt class="text-[11px] uppercase tracking-wider text-oh-muted">{{ isZh ? '支持模型' : 'Models' }}</dt>
              <dd class="mt-1 text-2xl tabular-nums text-oh-primary">
                <Skeleton v-if="loadingCatalog" :label="isZh ? '正在加载模型数量' : 'Loading model count'" />
                <template v-else>{{ modelCountText ?? '—' }}</template>
              </dd>
            </div>
            <div>
              <dt class="text-[11px] uppercase tracking-wider text-oh-muted">{{ isZh ? '接入厂商' : 'Vendors' }}</dt>
              <dd class="mt-1 text-2xl tabular-nums text-oh-primary" data-testid="home-vendor-count">
                <Skeleton v-if="loadingCatalog" :label="isZh ? '正在加载厂商数量' : 'Loading vendor count'" />
                <template v-else>{{ vendorCountText ?? '—' }}</template>
              </dd>
            </div>
            <div>
              <dt class="text-[11px] uppercase tracking-wider text-oh-muted">{{ isZh ? '服务状态' : 'Service Status' }}</dt>
              <dd class="mt-2">
                <Skeleton v-if="loadingStatus" :label="isZh ? '正在加载服务状态' : 'Loading service status'" />
                <RouterLink v-else to="/status" class="oh-focus-ring inline-flex rounded-oh-sm">
                  <Badge :tone="statusStateTone(status?.overall)" variant="subtle" dot>
                    {{ statusStateLabel(status?.overall, isZh) }}
                  </Badge>
                </RouterLink>
              </dd>
            </div>
          </dl>
        </div>
        <div class="min-w-0 items-center lg:col-span-6 lg:flex lg:justify-end">
          <div class="w-full max-w-xl border border-oh-default bg-oh-surface p-4 font-mono text-xs sm:p-5 xl:max-w-2xl xl:p-6 xl:text-[13px]">
            <div class="mb-3 flex flex-wrap items-center justify-between gap-3 border-b border-oh-subtle pb-3">
              <div class="flex items-center gap-1" role="tablist" :aria-label="isZh ? '调用协议示例' : 'API request examples'">
                <button
                  v-for="tab in [
                    { id: 'curl', label: 'cURL' },
                    { id: 'openai', label: 'OpenAI SDK' },
                    { id: 'anthropic', label: 'Anthropic' }
                  ]"
                  :key="tab.id"
                  type="button"
                  role="tab"
                  :aria-selected="snippetTab === tab.id"
                  :class="[
                    'oh-focus-ring rounded-oh-xs px-2 py-1 font-mono text-[11px] transition-colors',
                    snippetTab === tab.id
                      ? 'bg-oh-accent-subtle font-semibold text-oh-accent-text'
                      : 'text-oh-muted hover:text-oh-primary'
                  ]"
                  @click="snippetTab = tab.id as 'curl' | 'openai' | 'anthropic'"
                >
                  {{ tab.label }}
                </button>
              </div>
              <CopyButton :value="snippetCode" variant="secondary" :aria-label="isZh ? '复制调用示例' : 'Copy API request'" />
            </div>
            <pre class="oh-focus-ring overflow-x-auto leading-6 text-oh-secondary" tabindex="0" :aria-label="isZh ? 'API 调用请求示例' : 'Example API request'"><code>{{ snippetCode }}

<span class="text-oh-accent-text">HTTP/2 200 OK</span>
{
  "id": "chatcmpl-01j8x9k2",
  "model": "{{ sampleModelId }}",
  "choices": [
    {
      "message": {
        "role": "assistant",
        "content": "Hello! How can I help today?"
      }
    }
  ]
}</code></pre>
          </div>
        </div>
      </div>
    </section>

    <section class="grid gap-px border-b border-oh-default bg-oh-default sm:grid-cols-3">
      <div v-for="feature in features" :key="feature.title" class="bg-oh-canvas p-6 xl:p-8">
        <h2 class="text-sm font-semibold text-oh-primary">{{ feature.title }}</h2>
        <p class="mt-2 max-w-[48ch] text-sm leading-relaxed text-oh-secondary">{{ feature.body }}</p>
      </div>
    </section>

    <section class="py-12">
      <div class="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 class="text-2xl font-semibold text-oh-primary">
            {{ isZh ? '三步快速接入' : 'Get started in three steps' }}
          </h2>
          <p class="mt-2 max-w-[62ch] text-sm text-oh-secondary">
            {{
              isZh
                ? '创建 API 密钥，通过标准接口发起调用，并在仪表盘实时查看用量与费用。'
                : 'Create an API key, send requests through standard endpoints, and track usage and spend in real time.'
            }}
          </p>
        </div>
        <RouterLink
          v-if="modelPlazaVisible"
          to="/model-plaza"
          class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-4 text-sm font-medium text-oh-primary hover:border-oh-strong hover:bg-oh-hover"
        >
          {{ isZh ? '查看全部模型' : 'See all models' }}
        </RouterLink>
      </div>
      <ol class="mt-8 grid gap-4 sm:grid-cols-3 xl:gap-6">
        <li v-for="(step, index) in steps" :key="step" class="border border-oh-default p-5 xl:p-6">
          <span class="font-mono text-xs text-oh-muted">0{{ index + 1 }}</span>
          <p class="mt-3 text-sm text-oh-primary">{{ step }}</p>
        </li>
      </ol>
    </section>
  </PublicShell>
</template>
