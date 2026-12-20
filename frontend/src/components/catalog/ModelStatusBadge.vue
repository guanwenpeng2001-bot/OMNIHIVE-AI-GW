<script setup lang="ts">
import Badge from '@/components/ui/Badge.vue'
import type { AvailabilityBadgeVM } from '@/features/catalog/viewModel'

withDefaults(
  defineProps<{
    badge: AvailabilityBadgeVM | null
    size?: 'xs' | 'sm' | 'md'
    testIdPrefix?: string
    hideLive?: boolean
  }>(),
  {
    size: 'xs',
    testIdPrefix: 'availability-badge',
    hideLive: false
  }
)
</script>

<template>
  <Badge
    v-if="badge && !(hideLive && badge.state === 'live')"
    :data-testid="`${testIdPrefix}-${badge.state}`"
    :tone="badge.tone"
    :size="size"
    variant="subtle"
    dot
  >
    {{ badge.label }}
  </Badge>
</template>
