import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import PlatformIcon from '../PlatformIcon.vue'
import VendorIcon from '../VendorIcon.vue'

describe('VendorIcon', () => {
  it.each([
    ['openai', 'openai'],
    ['anthropic', 'anthropic'],
    ['google', 'gemini'],
    ['xai', 'grok'],
    ['moonshot', 'kimi'],
    ['zhipu', 'zhipu'],
    ['minimax', 'minimax'],
    ['alibaba', 'qianwen'],
    ['deepseek', 'deepseek'],
    ['baidu', 'qianfan'],
    ['tencent', 'hunyuan'],
    ['mistral', 'mistral'],
    ['bytedance', 'volcengine'],
    ['amazon', 'bedrock']
  ] as const)('reuses PlatformIcon glyph for %s via %s', (vendor, platform) => {
    const wrapper = mount(VendorIcon, { props: { vendor, size: 'xs' } })
    const expected = mount(PlatformIcon, { props: { platform, size: 'xs' } })
    const fallback = mount(PlatformIcon, { props: { size: 'xs' } })

    expect(wrapper.html()).toBe(expected.html())
    expect(wrapper.html()).not.toBe(fallback.html())
    expect(wrapper.get('svg').attributes('aria-hidden')).toBe('true')
  })

  it.each([
    'nvidia',
    'xiaomi',
    'stepfun',
    'ant',
    'inclusionai',
    'meituan',
    'nous-research'
  ])('reuses local providerIcons artwork for %s', (vendor) => {
    const wrapper = mount(VendorIcon, { props: { vendor, size: 'sm' } })
    const image = wrapper.find('svg image')
    expect(image.exists()).toBe(true)
    expect(image.attributes('href')).toBeTruthy()
    expect(wrapper.get('svg').attributes('aria-hidden')).toBe('true')
  })

  it.each([
    ['meta', 'ME'],
    ['cohere', 'CO'],
    ['perplexity', 'PX'],
    ['omnihive', 'OH'],
    ['custom-lab', 'CU']
  ])('renders monogram %s -> %s when no verified logo asset exists', (vendor, expectedText) => {
    const wrapper = mount(VendorIcon, { props: { vendor, size: 'sm' } })
    expect(wrapper.get('svg text').text()).toBe(expectedText)
    expect(wrapper.get('svg').attributes('aria-hidden')).toBe('true')
  })
})
