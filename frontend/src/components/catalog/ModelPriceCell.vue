<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import Badge from '@/components/ui/Badge.vue'
import Tooltip from '@/components/ui/Tooltip.vue'
import { getCatalogCopy } from '@/features/catalog/copy'
import type { CatalogModelVM } from '@/features/catalog/viewModel'

const props = withDefaults(
  defineProps<{
    billing: CatalogModelVM['billing']
    kind?: 'input' | 'output' | 'pair'
    isZh?: boolean
    detailTo?: string
    seeDetailTestId?: string
    /** @deprecated Reference price lines are removed from customer views. */
    referenceTestId?: string
    compact?: boolean
  }>(),
  {
    kind: 'input',
    isZh: false,
    detailTo: '',
    seeDetailTestId: '',
    referenceTestId: '',
    compact: false
  }
)

const emit = defineEmits<{
  (e: 'retry'): void
}>()

const copy = computed(() => getCatalogCopy(props.isZh))

const isUnpricedOrUnknown = computed(
  () => props.billing.state === 'unpriced' || props.billing.state === 'unknown'
)

const isTieredOrPerRequestOrPartial = computed(() => {
  const rawState = String(props.billing.state)
  return (
    rawState === 'tiered' ||
    rawState === 'per_request' ||
    rawState === 'conditional' ||
    rawState === 'partial' ||
    props.billing.pricingMode === 'tiered' ||
    props.billing.pricingMode === 'per_request' ||
    props.billing.pricingMode === 'conditional' ||
    props.billing.pricingMode === 'partial'
  )
})

const hasRateForKind = computed(() => {
  if (props.kind === 'output') return Boolean(props.billing.outputRate)
  if (props.kind === 'pair') return Boolean(props.billing.inputRate || props.billing.outputRate)
  return Boolean(props.billing.inputRate)
})

const variesLabel = computed(() => {
  if (props.kind === 'output' && props.billing.outputRate) {
    return props.billing.outputDisplay
  }
  if (props.kind === 'input' && props.billing.inputRate) {
    return props.billing.inputDisplay
  }
  return props.billing.modeBadge?.label ?? copy.value.billing.varies
})

const detailBadgeLabel = computed(() => {
  const rawState = String(props.billing.state)
  if (
    rawState === 'tiered' ||
    rawState === 'conditional' ||
    props.billing.pricingMode === 'tiered' ||
    props.billing.pricingMode === 'conditional'
  ) {
    return copy.value.billing.tiered
  }
  if (rawState === 'per_request' || props.billing.pricingMode === 'per_request') {
    return copy.value.billing.perRequest
  }
  return copy.value.billing.seeDetail
})

const showDetailPricingBadge = computed(() => {
  if (props.billing.isFree || props.billing.isError || props.billing.isGroupVarying) return false
  if (isUnpricedOrUnknown.value) return false
  return !hasRateForKind.value && isTieredOrPerRequestOrPartial.value
})

const primarySaleRateText = computed(() => {
  if (isUnpricedOrUnknown.value) {
    return props.compact ? '—' : copy.value.billing.unpriced
  }
  if (props.kind === 'output') return props.billing.outputDisplay
  if (props.kind === 'pair') {
    if (props.billing.isFree) return copy.value.billing.free
    if (props.billing.isError) return copy.value.billing.error
    if (props.billing.state === 'conflict') return copy.value.billing.varies
    return `${props.billing.inputDisplay} / ${props.billing.outputDisplay}`
  }
  return props.billing.inputDisplay
})

const showInlineModeBadge = computed(() => {
  if (props.compact || props.kind === 'output' || !hasRateForKind.value) return false
  if (!props.billing.modeBadge) return false
  return (
    props.billing.pricingMode === 'tiered' ||
    props.billing.pricingMode === 'per_request'
  )
})
</script>

<template>
  <div class="inline-flex min-w-0 max-w-full flex-col items-end gap-0.5 text-right">
    <div v-if="billing.isError" class="inline-flex flex-wrap items-center justify-end gap-1.5">
      <Tooltip :content="copy.billing.errorFull" placement="left">
        <Badge data-testid="price-cell-error" tone="warning" size="xs" variant="subtle">
          {{ copy.billing.error }}
        </Badge>
      </Tooltip>
      <button
        type="button"
        data-testid="price-cell-retry"
        class="oh-focus-ring rounded-oh-xs font-mono text-[11px] font-medium text-oh-accent-text underline-offset-2 hover:underline"
        @click.stop="emit('retry')"
      >
        {{ copy.billing.retryPricing }}
      </button>
    </div>

    <span
      v-else-if="billing.isFree"
      data-testid="price-cell-free"
      class="font-mono font-semibold text-emerald-600 dark:text-emerald-400"
    >
      {{ copy.billing.free }}
    </span>

    <div
      v-else-if="billing.isGroupVarying"
      class="inline-flex flex-wrap items-center justify-end gap-1.5"
    >
      <Tooltip :content="billing.reasonLabel || copy.billing.variesFull" placement="left">
        <RouterLink
          v-if="detailTo"
          :to="detailTo"
          data-testid="price-cell-varies"
          class="oh-focus-ring inline-flex items-center gap-1 rounded-oh-xs"
        >
          <Badge tone="warning" size="xs" variant="subtle">
            {{ variesLabel }}
          </Badge>
        </RouterLink>
        <span v-else data-testid="price-cell-varies" class="inline-flex items-center gap-1">
          <Badge tone="warning" size="xs" variant="subtle">
            {{ variesLabel }}
          </Badge>
        </span>
      </Tooltip>
    </div>

    <div
      v-else-if="showDetailPricingBadge"
      class="inline-flex flex-wrap items-center justify-end gap-1.5"
    >
      <Tooltip v-if="detailTo" :content="copy.billing.seeDetailTooltip" placement="left">
        <RouterLink
          :to="detailTo"
          :data-testid="seeDetailTestId || undefined"
          class="oh-focus-ring inline-flex rounded-oh-xs"
        >
          <Badge tone="info" size="xs" variant="subtle">
            {{ detailBadgeLabel }}
          </Badge>
        </RouterLink>
      </Tooltip>
      <span v-else :data-testid="seeDetailTestId || undefined" class="inline-flex">
        <Badge tone="info" size="xs" variant="subtle">
          {{ detailBadgeLabel }}
        </Badge>
      </span>
    </div>

    <div v-else class="inline-flex flex-wrap items-baseline justify-end gap-1.5">
      <span
        data-testid="price-cell-primary"
        class="font-mono tabular-nums"
        :class="
          hasRateForKind && !isUnpricedOrUnknown
            ? 'font-medium text-oh-primary'
            : 'text-oh-muted'
        "
      >
        {{ primarySaleRateText }}
      </span>
      <Badge
        v-if="showInlineModeBadge"
        tone="info"
        size="xs"
        variant="outline"
      >
        {{ billing.modeBadge?.label }}
      </Badge>
    </div>
  </div>
</template>
