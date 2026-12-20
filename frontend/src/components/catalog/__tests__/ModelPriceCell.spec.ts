import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ModelPriceCell from '../ModelPriceCell.vue'
import { toCatalogModelVM } from '@/features/catalog/viewModel'

async function mountCell(
  summary: Record<string, unknown>,
  options: { isZh?: boolean; compact?: boolean; seeDetailTestId?: string } = {}
) {
  const { isZh = true, compact = false, seeDetailTestId = '' } = options
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }]
  })
  await router.push('/')
  const vm = toCatalogModelVM(summary as any, null, { isZh })
  return mount(ModelPriceCell, {
    props: {
      billing: vm.billing,
      kind: 'input',
      isZh,
      compact,
      detailTo: '/model-plaza/m_1',
      seeDetailTestId
    },
    global: { plugins: [router] }
  })
}

describe('ModelPriceCell', () => {
  it('renders sale price primary and completely suppresses third-party reference price in customer view', async () => {
    const wrapper = await mountCell({
      id: 'm_1',
      model: 'claude-sonnet-4-5',
      billing: {
        state: 'priced',
        sale_price: {
          input_rate: { currency: 'USD', amount: '3', per: '1000000', unit: 'input_token' }
        },
        reference_price: {
          source: 'pi-ai',
          input_rate: { currency: 'USD', amount: '5', per: '1000000', unit: 'input_token' }
        }
      }
    })

    expect(wrapper.get('[data-testid="price-cell-primary"]').text()).toBe('$3.00')
    expect(wrapper.find('[data-testid="reference-price-secondary-input"]').exists()).toBe(false)
    const text = wrapper.text()
    expect(text).not.toContain('参考价')
    expect(text).not.toContain('5.00')
    expect(text).not.toContain('社区')
    expect(text).not.toContain('非结算')
    expect(text).not.toContain('pi')
  })

  it('never places reference_price into primary slot when unpriced and shows Pricing TBD or compact dash', async () => {
    const unpricedSummary = {
      id: 'm_unpriced',
      model: 'gpt-image-1',
      billing: {
        state: 'unpriced',
        reference_price: {
          source: 'pi-ai',
          input_rate: { currency: 'USD', amount: '5', per: '1000000', unit: 'input_token' }
        }
      }
    }

    const wrapperZh = await mountCell(unpricedSummary, { isZh: true })
    expect(wrapperZh.get('[data-testid="price-cell-primary"]').text()).toBe('价格待公布')
    expect(wrapperZh.find('[data-testid="reference-price-secondary-input"]').exists()).toBe(false)
    expect(wrapperZh.text()).not.toContain('$5.00')
    expect(wrapperZh.text()).not.toContain('查看价格')
    expect(wrapperZh.text()).not.toContain('pi')
    expect(wrapperZh.text()).not.toContain('社区')

    const wrapperCompact = await mountCell(unpricedSummary, { isZh: false, compact: true })
    expect(wrapperCompact.get('[data-testid="price-cell-primary"]').text()).toBe('—')

    const wrapperEn = await mountCell(unpricedSummary, { isZh: false })
    expect(wrapperEn.get('[data-testid="price-cell-primary"]').text()).toBe('Pricing TBD')
  })

  it('renders plan-varying, tiered/partial detail links, and retryable error badges distinctly', async () => {
    const variesWrapper = await mountCell({
      id: 'm_varies',
      model: 'deepseek-v4',
      billing: {
        state: 'conflict'
      }
    })
    expect(variesWrapper.get('[data-testid="price-cell-varies"]').text()).toContain('按方案计价')
    expect(variesWrapper.get('[data-testid="price-cell-varies"]').text()).not.toContain('按分组')
    expect(variesWrapper.get('[data-testid="price-cell-varies"]').text()).not.toContain('$')

    const tieredWrapper = await mountCell(
      {
        id: 'm_tiered',
        model: 'gpt-5-tiered',
        billing: { state: 'conditional' }
      },
      { isZh: false, seeDetailTestId: 'price-see-detail-input' }
    )
    const detailLink = tieredWrapper.get('[data-testid="price-see-detail-input"]')
    expect(detailLink.text()).toBe('Tiered')
    expect(detailLink.attributes('href')).toBe('/model-plaza/m_1')

    const errorWrapper = await mountCell({
      id: 'm_err',
      model: 'gpt-5',
      billing: { state: 'error', reason: 'price_read_failed' }
    })
    expect(errorWrapper.get('[data-testid="price-cell-error"]').text()).toBe('价格加载失败')
    await errorWrapper.get('[data-testid="price-cell-retry"]').trigger('click')
    expect(errorWrapper.emitted('retry')).toHaveLength(1)
  })
})
