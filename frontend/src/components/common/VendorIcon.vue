<template>
  <PlatformIcon v-if="mappedPlatform" :platform="mappedPlatform" :size="size" />
  <svg
    v-else-if="providerAsset"
    viewBox="0 0 24 24"
    :class="[sizeClass, providerAsset.monochrome ? 'rounded-sm bg-white dark:invert' : 'rounded-sm bg-white']"
    aria-hidden="true"
    focusable="false"
  >
    <image :href="providerAsset.src" width="24" height="24" preserveAspectRatio="xMidYMid meet" />
  </svg>
  <svg
    v-else
    :class="sizeClass"
    aria-hidden="true"
    focusable="false"
    fill="currentColor"
    viewBox="0 0 24 24"
  >
    <rect
      x="1.5"
      y="1.5"
      width="21"
      height="21"
      rx="5"
      fill="none"
      stroke="currentColor"
      stroke-width="1.5"
      opacity="0.35"
    />
    <text
      x="12"
      y="16"
      text-anchor="middle"
      font-family="sans-serif"
      :font-size="monogram.length > 2 ? 9 : 11"
      font-weight="700"
    >
      {{ monogram }}
    </text>
  </svg>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import PlatformIcon from './PlatformIcon.vue'
import { compatibleProviderIcon } from './providerIcons'
import { formatVendorLabel, normalizeVendorSlug } from '@/features/catalog/vendors'
import type { GroupPlatform } from '@/types'

const VENDOR_TO_PLATFORM: Record<string, GroupPlatform> = {
  openai: 'openai',
  anthropic: 'anthropic',
  google: 'gemini',
  xai: 'grok',
  moonshot: 'kimi',
  zhipu: 'zhipu',
  minimax: 'minimax',
  alibaba: 'qianwen',
  deepseek: 'deepseek',
  baidu: 'qianfan',
  tencent: 'hunyuan',
  mistral: 'mistral',
  bytedance: 'volcengine',
  amazon: 'bedrock'
}

const VENDOR_TO_PROVIDER_ICON: Record<string, string> = {
  nvidia: 'nvidia',
  xiaomi: 'mimo',
  stepfun: 'stepfun_api',
  ant: 'bailing',
  meituan: 'longcat',
  'nous-research': 'nous_research'
}

const VENDOR_MONOGRAMS: Record<string, string> = {
  meta: 'ME',
  cohere: 'CO',
  perplexity: 'PX',
  upstage: 'UP',
  inception: 'IN',
  arcee: 'AR',
  liquid: 'LQ',
  sakana: 'SK',
  ibm: 'IBM',
  reka: 'RK',
  'thinking-machines': 'TM',
  writer: 'WR',
  omnihive: 'OH'
}

interface Props {
  vendor?: string | null
  size?: 'xs' | 'sm' | 'md' | 'lg'
}

const props = withDefaults(defineProps<Props>(), {
  vendor: '',
  size: 'sm'
})

const normalizedVendor = computed(() => normalizeVendorSlug(props.vendor))

const mappedPlatform = computed<GroupPlatform | undefined>(() => {
  const slug = normalizedVendor.value
  if (!slug) return undefined
  return Object.prototype.hasOwnProperty.call(VENDOR_TO_PLATFORM, slug)
    ? VENDOR_TO_PLATFORM[slug]
    : undefined
})

const providerAsset = computed(() => {
  if (mappedPlatform.value) return undefined
  const slug = normalizedVendor.value
  if (!slug || !Object.prototype.hasOwnProperty.call(VENDOR_TO_PROVIDER_ICON, slug)) {
    return undefined
  }
  const iconId = VENDOR_TO_PROVIDER_ICON[slug]!
  const icon = compatibleProviderIcon(iconId, formatVendorLabel(slug, false, slug))
  return icon.kind === 'asset' ? icon : undefined
})

const monogram = computed(() => {
  const slug = normalizedVendor.value
  if (!slug) return 'AI'
  if (Object.prototype.hasOwnProperty.call(VENDOR_MONOGRAMS, slug)) {
    return VENDOR_MONOGRAMS[slug]!
  }
  const label = formatVendorLabel(slug, false, slug)
  const cleaned = label.replace(/[^a-z0-9]/gi, '').slice(0, 2).toUpperCase()
  return cleaned || 'AI'
})

const sizeClass = computed(() => {
  const sizes = {
    xs: 'w-3 h-3',
    sm: 'w-3.5 h-3.5',
    md: 'w-4 h-4',
    lg: 'w-5 h-5'
  }
  return sizes[props.size] + ' flex-shrink-0 align-middle'
})
</script>
