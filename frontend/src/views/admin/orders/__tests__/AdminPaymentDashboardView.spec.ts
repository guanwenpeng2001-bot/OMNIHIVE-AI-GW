import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import AdminPaymentDashboardView from '../AdminPaymentDashboardView.vue'

const { getDashboard } = vi.hoisted(() => ({ getDashboard: vi.fn() }))

vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: { getDashboard }, default: { getDashboard } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn() }) }))
vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

describe('admin payment dashboard', () => {
  beforeEach(() => getDashboard.mockReset())

  it('renders method amounts and the top-user leaderboard, then refreshes their empty states', async () => {
    getDashboard
      .mockResolvedValueOnce({
        data: {
          total_count: 4,
          payment_methods: [
            { type: 'stripe', count: 3, amount: { USD: 120 } },
            { type: 'alipay', count: 1, amount: { CNY: 210 } }
          ],
          top_users: {
            USD: [
              { user_id: 1, email: 'first@example.test', amount: 80 },
              { user_id: 2, email: 'second@example.test', amount: 20 }
            ]
          },
          daily_series: []
        }
      })
      .mockResolvedValueOnce({
        data: { total_count: 0, payment_methods: [], top_users: {}, daily_series: [] }
      })

    const wrapper = mount(AdminPaymentDashboardView, {
      global: {
        stubs: {
          AppLayout: { template: '<main><slot /></main>' },
          OrderStatsCards: true,
          DailyRevenueChart: true,
          LoadingSpinner: true,
          Icon: true
        }
      }
    })
    await flushPromises()

    expect(getDashboard).toHaveBeenCalledWith(30)
    expect(wrapper.text()).toContain('payment.methods.stripe')
    expect(wrapper.text()).toContain('payment.methods.alipay')
    expect(wrapper.text()).toContain(new Intl.NumberFormat(undefined, { style: 'currency', currency: 'USD' }).format(120))
    expect(wrapper.text()).toContain(new Intl.NumberFormat(undefined, { style: 'currency', currency: 'CNY' }).format(210))
    expect(wrapper.text()).toContain('first@example.test')
    expect(wrapper.text()).toContain('second@example.test')
    expect(wrapper.text()).toContain('75%')
    expect(wrapper.findAll('.meter span').map((span) => span.attributes('style'))).toEqual([
      'width: 75%;', 'width: 25%;', 'width: 100%;', 'width: 25%;'
    ])

    const sevenDays = wrapper.findAll('button').find((button) => button.text().startsWith('7payment.admin.daySuffix'))
    expect(sevenDays).toBeTruthy()
    await sevenDays!.trigger('click')
    await flushPromises()

    expect(getDashboard).toHaveBeenLastCalledWith(7)
    expect(wrapper.text()).not.toContain('first@example.test')
    expect(wrapper.text().match(/payment\.admin\.noData/g)).toHaveLength(2)
    wrapper.unmount()
  })
})
