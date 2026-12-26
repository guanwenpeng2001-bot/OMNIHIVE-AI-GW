<template>
  <!-- Window Cost Limit -->
  <div class="rounded-lg border p-4 border-[var(--border)]">
    <div class="mb-3 flex items-center justify-between">
      <div>
        <label class="input-label mb-0">{{ t('admin.accounts.quotaControl.windowCost.label') }}</label>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.quotaControl.windowCost.hint') }}
        </p>
      </div>
      <button
        type="button"
        @click="windowCostEnabled = !windowCostEnabled"
        :class="[
          'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
          windowCostEnabled ? 'bg-primary-600' : 'bg-[var(--surface-2)]'
        ]"
      >
        <span
          :class="[
            'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
            windowCostEnabled ? 'translate-x-5' : 'translate-x-0'
          ]"
        />
      </button>
    </div>

    <div v-if="windowCostEnabled" class="grid grid-cols-2 gap-4">
      <div>
        <label class="input-label">{{ t('admin.accounts.quotaControl.windowCost.limit') }}</label>
        <div class="relative">
          <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500 dark:text-gray-400">$</span>
          <input
            v-model.number="windowCostLimit"
            type="number"
            min="0"
            step="1"
            class="input pl-7"
            :placeholder="t('admin.accounts.quotaControl.windowCost.limitPlaceholder')"
          />
        </div>
        <p class="input-hint">{{ t('admin.accounts.quotaControl.windowCost.limitHint') }}</p>
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.quotaControl.windowCost.stickyReserve') }}</label>
        <div class="relative">
          <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500 dark:text-gray-400">$</span>
          <input
            v-model.number="windowCostStickyReserve"
            type="number"
            min="0"
            step="1"
            class="input pl-7"
            :placeholder="t('admin.accounts.quotaControl.windowCost.stickyReservePlaceholder')"
          />
        </div>
        <p class="input-hint">{{ t('admin.accounts.quotaControl.windowCost.stickyReserveHint') }}</p>
      </div>
    </div>
  </div>

  <!-- Session Limit -->
  <div class="rounded-lg border p-4 border-[var(--border)]">
    <div class="mb-3 flex items-center justify-between">
      <div>
        <label class="input-label mb-0">{{ t('admin.accounts.quotaControl.sessionLimit.label') }}</label>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.quotaControl.sessionLimit.hint') }}
        </p>
      </div>
      <button
        type="button"
        @click="sessionLimitEnabled = !sessionLimitEnabled"
        :class="[
          'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
          sessionLimitEnabled ? 'bg-primary-600' : 'bg-[var(--surface-2)]'
        ]"
      >
        <span
          :class="[
            'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
            sessionLimitEnabled ? 'translate-x-5' : 'translate-x-0'
          ]"
        />
      </button>
    </div>

    <div v-if="sessionLimitEnabled" class="grid grid-cols-2 gap-4">
      <div>
        <label class="input-label">{{ t('admin.accounts.quotaControl.sessionLimit.maxSessions') }}</label>
        <input
          v-model.number="maxSessions"
          type="number"
          min="1"
          step="1"
          class="input"
          :placeholder="t('admin.accounts.quotaControl.sessionLimit.maxSessionsPlaceholder')"
        />
        <p class="input-hint">{{ t('admin.accounts.quotaControl.sessionLimit.maxSessionsHint') }}</p>
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.quotaControl.sessionLimit.idleTimeout') }}</label>
        <div class="relative">
          <input
            v-model.number="sessionIdleTimeout"
            type="number"
            min="1"
            step="1"
            class="input pr-12"
            :placeholder="t('admin.accounts.quotaControl.sessionLimit.idleTimeoutPlaceholder')"
          />
          <span class="absolute right-3 top-1/2 -translate-y-1/2 text-gray-500 dark:text-gray-400">{{ t('common.minutes') }}</span>
        </div>
        <p class="input-hint">{{ t('admin.accounts.quotaControl.sessionLimit.idleTimeoutHint') }}</p>
      </div>
    </div>
  </div>

  <!-- RPM Limit -->
  <div class="rounded-lg border p-4 border-[var(--border)]">
    <div class="mb-3 flex items-center justify-between">
      <div>
        <label class="input-label mb-0">{{ t('admin.accounts.quotaControl.rpmLimit.label') }}</label>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.quotaControl.rpmLimit.hint') }}
        </p>
      </div>
      <button
        type="button"
        @click="rpmLimitEnabled = !rpmLimitEnabled"
        :class="[
          'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
          rpmLimitEnabled ? 'bg-primary-600' : 'bg-[var(--surface-2)]'
        ]"
      >
        <span
          :class="[
            'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
            rpmLimitEnabled ? 'translate-x-5' : 'translate-x-0'
          ]"
        />
      </button>
    </div>

    <div v-if="rpmLimitEnabled" class="space-y-4">
      <div>
        <label class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.baseRpm') }}</label>
        <input
          v-model.number="baseRpm"
          type="number"
          min="1"
          max="1000"
          step="1"
          class="input"
          :placeholder="t('admin.accounts.quotaControl.rpmLimit.baseRpmPlaceholder')"
        />
        <p class="input-hint">{{ t('admin.accounts.quotaControl.rpmLimit.baseRpmHint') }}</p>
      </div>

      <div>
        <label class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.strategy') }}</label>
        <div class="flex gap-2" role="radiogroup" :aria-label="t('admin.accounts.quotaControl.rpmLimit.strategy')" @keydown="navigateAccountChoices">
          <button
            type="button"
            @click="rpmStrategy = 'tiered'"
            :class="[
              'flex-1 rounded-lg px-3 py-2 text-sm font-medium transition-all',
              rpmStrategy === 'tiered'
                ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                : 'text-gray-600 bg-[var(--surface-2)] dark:text-gray-400 hover:bg-[var(--surface-2)]'
            ]" role="radio" :aria-checked="rpmStrategy === 'tiered'" :tabindex="rpmStrategy === 'tiered' ? 0 : -1"
          >
            <div class="text-center">
              <div>{{ t('admin.accounts.quotaControl.rpmLimit.strategyTiered') }}</div>
              <div class="mt-0.5 text-[10px] opacity-70">{{ t('admin.accounts.quotaControl.rpmLimit.strategyTieredHint') }}</div>
            </div>
          </button>
          <button
            type="button"
            @click="rpmStrategy = 'sticky_exempt'"
            :class="[
              'flex-1 rounded-lg px-3 py-2 text-sm font-medium transition-all',
              rpmStrategy === 'sticky_exempt'
                ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                : 'text-gray-600 bg-[var(--surface-2)] dark:text-gray-400 hover:bg-[var(--surface-2)]'
            ]" role="radio" :aria-checked="rpmStrategy === 'sticky_exempt'" :tabindex="rpmStrategy === 'sticky_exempt' ? 0 : -1"
          >
            <div class="text-center">
              <div>{{ t('admin.accounts.quotaControl.rpmLimit.strategyStickyExempt') }}</div>
              <div class="mt-0.5 text-[10px] opacity-70">{{ t('admin.accounts.quotaControl.rpmLimit.strategyStickyExemptHint') }}</div>
            </div>
          </button>
        </div>
      </div>

      <div v-if="rpmStrategy === 'tiered'">
        <label class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.stickyBuffer') }}</label>
        <input
          v-model.number="rpmStickyBuffer"
          type="number"
          min="1"
          step="1"
          class="input"
          :placeholder="t('admin.accounts.quotaControl.rpmLimit.stickyBufferPlaceholder')"
        />
        <p class="input-hint">{{ t('admin.accounts.quotaControl.rpmLimit.stickyBufferHint') }}</p>
      </div>

    </div>

    <slot name="user-message-queue" />
  </div>
</template>

<script setup lang="ts">
import { toRefs } from 'vue'
import type { AccountQuotaState } from './accountQuotaControls'
import { useI18n } from 'vue-i18n'
import { navigateAccountChoices } from './accountChoiceNavigation'

const props = defineProps<{ state: AccountQuotaState }>()

const {
  windowCostEnabled, windowCostLimit, windowCostStickyReserve,
  sessionLimitEnabled, maxSessions, sessionIdleTimeout,
  rpmLimitEnabled, baseRpm, rpmStrategy, rpmStickyBuffer
} = toRefs(props.state)

const { t } = useI18n()
</script>
