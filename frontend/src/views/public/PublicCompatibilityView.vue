<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import PublicShell from '@/components/layout/PublicShell.vue'
import Badge from '@/components/ui/Badge.vue'
import CopyButton from '@/components/ui/CopyButton.vue'
import type { UiTone } from '@/components/ui/types'

const COMPAT_MESSAGES = {
  en: {
    eyebrow: 'API COMPATIBILITY',
    title: 'API Compatibility & Changelog',
    subtitle:
      'Supported API protocols, endpoints, and features across OpenAI, Anthropic, and Google Gemini SDKs.',
    ctaDocs: 'API Docs →',
    ctaModels: 'Browse Models',
    ctaStatus: 'Service Status',

    matrixEyebrow: 'SUPPORTED PROTOCOLS',
    matrixTitle: 'Supported API Protocols',
    matrixDesc:
      'Call OpenAI, Anthropic, or Gemini endpoints with a single OmniHive API key. Unsupported parameters return a clear 4xx error instead of being silently ignored.',
    colProtocol: 'Protocol',
    colEndpoint: 'Endpoint',
    colMaturity: 'Status',
    colCapabilities: 'Supported Features',
    colBoundary: 'Notes',
    quickstartLink: 'Quickstart →',
    copyEndpointAria: 'Copy endpoint path',

    maturityStable: 'Stable',

    protoOpenAIChatName: 'OpenAI Chat Completions',
    protoOpenAIChatCap: 'Streaming · Tool calling · Reasoning · Vision & Audio',
    protoOpenAIChatNote:
      'Drop-in compatible with OpenAI SDKs. Unsupported provider-specific tools return an explicit error instead of dropping tool_choice.',

    protoOpenAIResponsesName: 'OpenAI Responses API',
    protoOpenAIResponsesCap: 'Structured SSE · Tool calling · Reasoning summaries',
    protoOpenAIResponsesNote:
      'Works directly with Codex CLI and multi-turn agent workflows.',

    protoAnthropicName: 'Anthropic Messages API',
    protoAnthropicCap: 'Streaming · Tool calling · Extended thinking · Prompt caching',
    protoAnthropicNote:
      'Compatible with Claude Code and Anthropic SDKs, including prompt caching (cache_control) and multi-turn tool use.',

    protoGeminiName: 'Google Gemini API',
    protoGeminiCap: 'Streaming · Tool calling · Multimodal',
    protoGeminiNote:
      'Works with Google Gemini SDKs using your OmniHive API key, including system instructions and multimodal inputs.',

    protoMediaName: 'Embeddings, Rerank & Media',
    protoMediaCap: 'Embeddings · Rerank · Image, Audio & Video',
    protoMediaNote:
      'Supports synchronous embeddings/rerank and asynchronous image, audio, and video generation tasks.',

    changelogEyebrow: 'CHANGELOG',
    changelogTitle: 'API Changelog',
    changelogV210Version: 'v2.1.0',
    changelogV210Date: '2026-11-20',
    changelogV210Summary:
      'Added Model Plaza, side-by-side model comparison, and /v1/images/generations + /v1/images/edits endpoints.',
    changelogV210Migration:
      'Model catalog is available at /model-plaza (/models redirects automatically).'
  },
  zh: {
    eyebrow: '接口兼容',
    title: 'API 协议兼容与更新日志',
    subtitle: '查看 OmniHive 支持的 API 协议、接口路径、核心能力及版本更新。',
    ctaDocs: '接入文档 →',
    ctaModels: '浏览模型广场',
    ctaStatus: '服务状态',

    matrixEyebrow: '支持的协议',
    matrixTitle: 'API 协议兼容一览',
    matrixDesc:
      '使用同一个 OmniHive API 密钥即可调用以下全部接口。传入所选模型不支持的参数时，接口会直接返回明确的 4xx 错误，而非静默忽略。',
    colProtocol: '协议',
    colEndpoint: '接口路径',
    colMaturity: '状态',
    colCapabilities: '支持能力',
    colBoundary: '说明',
    quickstartLink: '接入示例 →',
    copyEndpointAria: '复制接口路径',

    maturityStable: '稳定',

    protoOpenAIChatName: 'OpenAI Chat Completions',
    protoOpenAIChatCap: '流式输出 · 工具调用 · 深度推理 · 视觉与音频',
    protoOpenAIChatNote:
      '兼容 OpenAI 官方 SDK。所选模型不支持特定服务端工具时直接返回明确错误，不会静默忽略 tool_choice。',

    protoOpenAIResponsesName: 'OpenAI Responses API',
    protoOpenAIResponsesCap: '结构化流式事件 · 工具调用 · 推理摘要',
    protoOpenAIResponsesNote: '原生支持 Codex CLI 与多轮 Agent 工作流。',

    protoAnthropicName: 'Anthropic Messages API',
    protoAnthropicCap: '流式输出 · 工具调用 · 扩展思考 · 提示词缓存',
    protoAnthropicNote:
      '兼容 Claude Code 与 Anthropic 官方 SDK，完整支持提示词缓存（cache_control）与多轮工具调用。',

    protoGeminiName: 'Google Gemini API',
    protoGeminiCap: '流式输出 · 工具调用 · 多模态',
    protoGeminiNote:
      '使用 OmniHive API 密钥即可对接 Gemini 原生接口，支持系统指令与多模态输入。',

    protoMediaName: '向量、重排与媒体生成',
    protoMediaCap: '向量嵌入 · 检索重排 · 图片、音频与视频生成',
    protoMediaNote: '支持同步向量嵌入与重排接口，以及图片、音频和视频异步生成任务。',

    changelogEyebrow: '更新日志',
    changelogTitle: 'API 更新日志',
    changelogV210Version: 'v2.1.0',
    changelogV210Date: '2026-11-20',
    changelogV210Summary:
      '上线模型广场、多模型对比工具，以及 /v1/images/generations 与 /v1/images/edits 图像生成接口。',
    changelogV210Migration: '模型列表入口已更新为 /model-plaza（访问 /models 会自动跳转）。'
  }
} as const

type CompatKey = keyof typeof COMPAT_MESSAGES.en

function toMessageFunctions<T extends Record<string, string>>(dict: T) {
  return Object.fromEntries(
    Object.entries(dict).map(([k, v]) => [k, () => v])
  ) as Record<keyof T, () => string>
}

const { t, locale } = useI18n({
  useScope: 'local',
  messages: {
    en: toMessageFunctions(COMPAT_MESSAGES.en),
    zh: toMessageFunctions(COMPAT_MESSAGES.zh),
    'zh-CN': toMessageFunctions(COMPAT_MESSAGES.zh)
  }
})

function tr(key: CompatKey): string {
  const translated = t(key)
  if (translated && translated !== key) return translated
  const active = String(locale?.value || 'en').toLowerCase()
  const dict = active.startsWith('zh') ? COMPAT_MESSAGES.zh : COMPAT_MESSAGES.en
  return dict[key]
}

interface ProtocolMatrixRow {
  id: string
  nameKey: CompatKey
  endpoint: string
  copyValue: string
  docsTo: string
  maturityTone: UiTone
  maturityKey: CompatKey
  capabilitiesKey: CompatKey
  noteKey: CompatKey
}

const protocolRows: readonly ProtocolMatrixRow[] = [
  {
    id: 'openai-chat',
    nameKey: 'protoOpenAIChatName',
    endpoint: 'POST /v1/chat/completions',
    copyValue: '/v1/chat/completions',
    docsTo: '/docs#chat',
    maturityTone: 'success',
    maturityKey: 'maturityStable',
    capabilitiesKey: 'protoOpenAIChatCap',
    noteKey: 'protoOpenAIChatNote'
  },
  {
    id: 'openai-responses',
    nameKey: 'protoOpenAIResponsesName',
    endpoint: 'POST /v1/responses',
    copyValue: '/v1/responses',
    docsTo: '/docs#responses',
    maturityTone: 'success',
    maturityKey: 'maturityStable',
    capabilitiesKey: 'protoOpenAIResponsesCap',
    noteKey: 'protoOpenAIResponsesNote'
  },
  {
    id: 'anthropic-messages',
    nameKey: 'protoAnthropicName',
    endpoint: 'POST /v1/messages',
    copyValue: '/v1/messages',
    docsTo: '/docs#messages',
    maturityTone: 'success',
    maturityKey: 'maturityStable',
    capabilitiesKey: 'protoAnthropicCap',
    noteKey: 'protoAnthropicNote'
  },
  {
    id: 'google-gemini',
    nameKey: 'protoGeminiName',
    endpoint: 'POST /v1beta/models/{model}:generateContent',
    copyValue: '/v1beta/models/{model}:generateContent',
    docsTo: '/docs#gemini',
    maturityTone: 'success',
    maturityKey: 'maturityStable',
    capabilitiesKey: 'protoGeminiCap',
    noteKey: 'protoGeminiNote'
  },
  {
    id: 'retrieval-media',
    nameKey: 'protoMediaName',
    endpoint: 'POST /v1/embeddings · /v1/rerank · /v1/images/generations · /v1/audio/*',
    copyValue: '/v1/embeddings\n/v1/rerank\n/v1/images/generations\n/v1/audio/*',
    docsTo: '/docs#retrieval',
    maturityTone: 'success',
    maturityKey: 'maturityStable',
    capabilitiesKey: 'protoMediaCap',
    noteKey: 'protoMediaNote'
  }
]

const changelogEntries = computed(() => [
  {
    version: tr('changelogV210Version'),
    date: tr('changelogV210Date'),
    summary: tr('changelogV210Summary'),
    migration: tr('changelogV210Migration')
  }
])
</script>

<template>
  <PublicShell>
    <div data-testid="public-compatibility-view" class="space-y-10">
      <header class="flex flex-wrap items-end justify-between gap-6 border-b border-oh-default pb-7">
        <div class="min-w-0 max-w-[74ch]">
          <p class="font-mono text-xs uppercase tracking-[0.18em] text-oh-accent-text">
            {{ tr('eyebrow') }}
          </p>
          <h1 class="mt-3 text-3xl font-semibold tracking-tight text-oh-primary sm:text-4xl">
            {{ tr('title') }}
          </h1>
          <p class="mt-3 text-sm leading-7 text-oh-secondary">
            {{ tr('subtitle') }}
          </p>
        </div>

        <div class="flex flex-wrap items-center gap-2.5">
          <RouterLink
            to="/docs"
            class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md bg-oh-accent px-3.5 text-xs font-semibold text-oh-accent-ink transition-colors hover:bg-oh-accent-hover"
          >
            {{ tr('ctaDocs') }}
          </RouterLink>
          <RouterLink
            to="/model-plaza"
            class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3.5 text-xs font-medium text-oh-primary transition-colors hover:border-oh-strong hover:bg-oh-hover"
          >
            {{ tr('ctaModels') }}
          </RouterLink>
          <RouterLink
            to="/status"
            class="oh-focus-ring inline-flex h-9 items-center rounded-oh-md border border-oh-default bg-oh-surface px-3.5 text-xs font-medium text-oh-secondary transition-colors hover:border-oh-strong hover:text-oh-primary"
          >
            {{ tr('ctaStatus') }}
          </RouterLink>
        </div>
      </header>

      <!-- 1. Supported API Protocols -->
      <section aria-labelledby="compat-matrix-heading" class="space-y-4">
        <div>
          <p class="font-mono text-[11px] uppercase tracking-wider text-oh-muted">
            {{ tr('matrixEyebrow') }}
          </p>
          <h2 id="compat-matrix-heading" class="mt-1 text-xl font-semibold text-oh-primary">
            {{ tr('matrixTitle') }}
          </h2>
          <p class="mt-1.5 max-w-[78ch] text-sm text-oh-secondary">
            {{ tr('matrixDesc') }}
          </p>
        </div>

        <div
          class="oh-focus-ring overflow-x-auto rounded-oh-md border border-oh-default bg-oh-surface"
          tabindex="0"
          role="region"
          aria-labelledby="compat-matrix-heading"
        >
          <table class="w-full min-w-[760px] border-collapse text-left text-sm">
            <thead>
              <tr class="border-b border-oh-default bg-oh-subtle font-mono text-[11px] uppercase tracking-wider text-oh-muted">
                <th scope="col" class="px-4 py-3">{{ tr('colProtocol') }}</th>
                <th scope="col" class="px-4 py-3">{{ tr('colEndpoint') }}</th>
                <th scope="col" class="px-4 py-3">{{ tr('colMaturity') }}</th>
                <th scope="col" class="px-4 py-3">{{ tr('colCapabilities') }}</th>
                <th scope="col" class="px-4 py-3">{{ tr('colBoundary') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="row in protocolRows"
                :key="row.id"
                class="border-b border-oh-subtle align-top last:border-0 hover:bg-oh-hover"
              >
                <th scope="row" class="px-4 py-3.5 font-medium text-oh-primary">
                  <div class="flex flex-col gap-1">
                    <span>{{ tr(row.nameKey) }}</span>
                    <RouterLink
                      :to="row.docsTo"
                      class="oh-focus-ring w-fit text-[11px] font-medium text-oh-accent-text hover:underline"
                    >
                      {{ tr('quickstartLink') }}
                    </RouterLink>
                  </div>
                </th>
                <td class="px-4 py-3.5 font-mono text-xs text-oh-accent-text">
                  <div class="inline-flex items-start gap-1.5">
                    <code class="leading-6">{{ row.endpoint }}</code>
                    <CopyButton
                      :value="row.copyValue"
                      variant="inline"
                      size="xs"
                      icon-only
                      :aria-label="tr('copyEndpointAria')"
                    />
                  </div>
                </td>
                <td class="px-4 py-3.5">
                  <Badge :tone="row.maturityTone" variant="subtle">
                    {{ tr(row.maturityKey) }}
                  </Badge>
                </td>
                <td class="px-4 py-3.5 text-xs leading-6 text-oh-secondary">
                  {{ tr(row.capabilitiesKey) }}
                </td>
                <td class="max-w-md px-4 py-3.5 text-xs leading-6 text-oh-secondary">
                  {{ tr(row.noteKey) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- 2. API Changelog -->
      <section
        v-if="changelogEntries.length"
        data-testid="compatibility-changelog"
        aria-labelledby="compat-changelog-heading"
        class="space-y-4"
      >
        <div>
          <p class="font-mono text-[11px] uppercase tracking-wider text-oh-muted">
            {{ tr('changelogEyebrow') }}
          </p>
          <h2 id="compat-changelog-heading" class="mt-1 text-xl font-semibold text-oh-primary">
            {{ tr('changelogTitle') }}
          </h2>
        </div>
        <div class="space-y-3">
          <article
            v-for="entry in changelogEntries"
            :key="entry.version"
            class="rounded-oh-md border border-oh-default bg-oh-surface p-4 sm:p-5"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-mono text-sm font-semibold text-oh-primary">{{ entry.version }}</span>
              <span class="font-mono text-xs text-oh-muted">{{ entry.date }}</span>
            </div>
            <p class="mt-2 text-xs leading-6 text-oh-secondary">{{ entry.summary }}</p>
            <p class="mt-2 border-t border-oh-subtle pt-2 text-xs text-oh-muted">{{ entry.migration }}</p>
          </article>
        </div>
      </section>
    </div>
  </PublicShell>
</template>
