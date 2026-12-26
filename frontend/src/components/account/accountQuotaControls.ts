import type { Account } from '@/types'

export function accountQuotaState(account?: Account) {
  const windowCostEnabled = (account?.window_cost_limit ?? 0) > 0
  const sessionLimitEnabled = (account?.max_sessions ?? 0) > 0
  const rpmLimitEnabled = (account?.base_rpm ?? 0) > 0
  return {
    windowCostEnabled,
    windowCostLimit: windowCostEnabled ? account?.window_cost_limit ?? null : null,
    windowCostStickyReserve: windowCostEnabled ? account?.window_cost_sticky_reserve ?? 10 : null,
    sessionLimitEnabled,
    maxSessions: sessionLimitEnabled ? account?.max_sessions ?? null : null,
    sessionIdleTimeout: sessionLimitEnabled ? account?.session_idle_timeout_minutes ?? 5 : null,
    rpmLimitEnabled,
    baseRpm: rpmLimitEnabled ? account?.base_rpm ?? null : null,
    rpmStrategy: (rpmLimitEnabled && account?.rpm_strategy || 'tiered') as 'tiered' | 'sticky_exempt',
    rpmStickyBuffer: rpmLimitEnabled ? account?.rpm_sticky_buffer ?? null : null
  }
}

export type AccountQuotaState = ReturnType<typeof accountQuotaState>

export function writeAccountQuotaSettings(
  extra: Record<string, unknown>,
  state: AccountQuotaState,
  mode: 'create' | 'update'
) {
  // Vue number inputs return an empty string when cleared.
  if (state.windowCostEnabled && state.windowCostLimit != null && state.windowCostLimit > 0) {
    extra.window_cost_limit = state.windowCostLimit
    extra.window_cost_sticky_reserve = typeof state.windowCostStickyReserve === 'number'
      ? state.windowCostStickyReserve
      : 10
  } else if (mode === 'update') {
    delete extra.window_cost_limit
    delete extra.window_cost_sticky_reserve
  }

  if (state.sessionLimitEnabled && state.maxSessions != null && state.maxSessions > 0) {
    extra.max_sessions = state.maxSessions
    extra.session_idle_timeout_minutes = typeof state.sessionIdleTimeout === 'number'
      ? state.sessionIdleTimeout
      : 5
  } else if (mode === 'update') {
    delete extra.max_sessions
    delete extra.session_idle_timeout_minutes
  }

  if (state.rpmLimitEnabled) {
    extra.base_rpm = state.baseRpm != null && state.baseRpm > 0 ? state.baseRpm : 15
    extra.rpm_strategy = state.rpmStrategy
    if (state.rpmStickyBuffer != null && state.rpmStickyBuffer > 0) {
      extra.rpm_sticky_buffer = state.rpmStickyBuffer
    } else if (mode === 'update') {
      delete extra.rpm_sticky_buffer
    }
  } else if (mode === 'update') {
    delete extra.base_rpm
    delete extra.rpm_strategy
    delete extra.rpm_sticky_buffer
  }
}
