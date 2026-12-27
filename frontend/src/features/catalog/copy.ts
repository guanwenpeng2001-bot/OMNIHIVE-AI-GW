export interface CatalogUiCopy {
  availability: {
    live: string
    listedUnrouted: string
    requiresScope: string
    catalogOnly: string
    unavailable: string
    sentences: {
      live: string
      listedUnrouted: string
      requiresScope: string
      catalogOnly: string
      catalogOnlyPlatform: string
      catalogOnlyDiscovered: string
      catalogOnlyDefault: string
      unavailable: string
      unknown: string
    }
  }
  billing: {
    perToken: string
    routeNote: string
    tiered: string
    perRequest: string
    priced: string
    free: string
    varies: string
    variesFull: string
    conflict: string
    conditional: string
    partial: string
    unpriced: string
    error: string
    errorFull: string
    unknown: string
    retryPricing: string
    seeDetail: string
    seeDetailTooltip: string
    unpricedHint: string
    reasons: {
      no_sale_tariff: string
      missing_price: string
      billing_provider_undetermined: string
      required_dimension_missing: string
      offer_price_missing: string
      partial_price: string
      offers_disagree: string
      conflicting_prices: string
      scenario_required: string
      price_read_failed: string
    }
  }
  filters: {
    searchPlaceholder: string
    capabilitiesLabel: string
    availabilityLabel: string
    availabilityAll: string
    availabilityLive: string
    availabilityUnavailable: string
    availabilityCatalogOnly: string
    onlyConnected: string
    billingLabel: string
    billingAll: string
    billingFree: string
    regionLabel: string
    regionUs: string
    regionEu: string
    regionApac: string
    regionGlobal: string
    retentionLabel: string
    retentionZero: string
    retentionLimited: string
    retentionStandard: string
    protocolLabel: string
    modalityInputLabel: string
    vendorLabel: string
    moreFilters: string
    resetFilters: string
    favoritesOnly: string
  }
  empty: {
    liveNoMatchesTitle: string
    liveNoMatchesDesc: string
    viewCatalogOnly: string
    contactSupport: string
    catalogOnlyQuickstartBanner: string
  }
  compareBar: {
    regionLabel: string
    clear: string
    openCompare: string
  }
}

const ZH_CATALOG_ONLY_SENTENCE = '该模型尚未开放调用。'
const EN_CATALOG_ONLY_SENTENCE = 'This model is not available for API calls.'

const ZH_COPY: CatalogUiCopy = {
  availability: {
    live: '可用',
    listedUnrouted: '暂不可用',
    requiresScope: '需开通权限',
    catalogOnly: '未开放',
    unavailable: '暂不可用',
    sentences: {
      live: '可使用 API 密钥直接调用。',
      listedUnrouted: '该模型暂时不可用，请稍后再试。',
      requiresScope: '当前账号暂未开启该模型权限。',
      catalogOnly: ZH_CATALOG_ONLY_SENTENCE,
      catalogOnlyPlatform: ZH_CATALOG_ONLY_SENTENCE,
      catalogOnlyDiscovered: ZH_CATALOG_ONLY_SENTENCE,
      catalogOnlyDefault: ZH_CATALOG_ONLY_SENTENCE,
      unavailable: '该模型暂时不可用，请稍后再试。',
      unknown: '暂时无法获取该模型的状态，请稍后刷新。'
    }
  },
  billing: {
    perToken: '按量计费',
    routeNote: '实际单价取决于 API 密钥的分组和本次请求使用的线路。',
    tiered: '阶梯计价',
    perRequest: '按次计费',
    priced: '已定价',
    free: '免费',
    varies: '按方案计价',
    variesFull: '不同方案价格不同，点击查看详情',
    conflict: '按方案计价',
    conditional: '阶梯计价',
    partial: '查看价格',
    unpriced: '价格待公布',
    error: '价格加载失败',
    errorFull: '价格加载失败，请重试',
    unknown: '价格待公布',
    retryPricing: '重试',
    seeDetail: '查看价格',
    seeDetailTooltip: '该模型按档位或按次计费，点击查看完整价格。',
    unpricedHint: '该模型暂未公布公开单价，详情请联系我们。',
    reasons: {
      no_sale_tariff: '价格待公布',
      missing_price: '价格待公布',
      billing_provider_undetermined: '价格待公布',
      required_dimension_missing: '价格取决于具体用量',
      offer_price_missing: '部分方案价格待公布',
      partial_price: '部分方案价格待公布',
      offers_disagree: '价格因方案而异',
      conflicting_prices: '价格因方案而异',
      scenario_required: '价格取决于上下文长度或输出规格',
      price_read_failed: '价格加载失败，请重试'
    }
  },
  filters: {
    searchPlaceholder: '搜索模型或厂商（按 / 快速搜索）',
    capabilitiesLabel: '能力',
    availabilityLabel: '状态',
    availabilityAll: '全部',
    availabilityLive: '可用',
    availabilityUnavailable: '暂不可用',
    availabilityCatalogOnly: '未开放',
    onlyConnected: '仅看已接入',
    billingLabel: '价格',
    billingAll: '全部',
    billingFree: '仅看免费',
    regionLabel: '部署区域',
    regionUs: '北美',
    regionEu: '欧洲',
    regionApac: '亚太',
    regionGlobal: '全球',
    retentionLabel: '数据留存',
    retentionZero: '零数据留存',
    retentionLimited: '有限留存',
    retentionStandard: '标准留存',
    protocolLabel: 'API 格式',
    modalityInputLabel: '输入类型',
    vendorLabel: '厂商',
    moreFilters: '更多筛选',
    resetFilters: '清除筛选',
    favoritesOnly: '只看收藏'
  },
  empty: {
    liveNoMatchesTitle: '没有符合条件的可用模型',
    liveNoMatchesDesc: '试试清除筛选条件，或查看全部模型。',
    viewCatalogOnly: '查看全部模型',
    contactSupport: '联系我们',
    catalogOnlyQuickstartBanner: '该模型尚未开放调用。以下示例可用于提前完成接入。'
  },
  compareBar: {
    regionLabel: '模型对比栏',
    clear: '清空',
    openCompare: '进入对比页 →'
  }
}

const EN_COPY: CatalogUiCopy = {
  availability: {
    live: 'Available',
    listedUnrouted: 'Unavailable',
    requiresScope: 'Access required',
    catalogOnly: 'Not available',
    unavailable: 'Unavailable',
    sentences: {
      live: 'Ready to call with your API key.',
      listedUnrouted: 'This model is temporarily unavailable. Please try again later.',
      requiresScope: 'This model is not enabled for your account.',
      catalogOnly: EN_CATALOG_ONLY_SENTENCE,
      catalogOnlyPlatform: EN_CATALOG_ONLY_SENTENCE,
      catalogOnlyDiscovered: EN_CATALOG_ONLY_SENTENCE,
      catalogOnlyDefault: EN_CATALOG_ONLY_SENTENCE,
      unavailable: 'This model is temporarily unavailable. Please try again later.',
      unknown: 'Status is temporarily unavailable. Please refresh later.'
    }
  },
  billing: {
    perToken: 'Pay as you go',
    routeNote: 'Your rate depends on your API key’s group and the route used for each request.',
    tiered: 'Tiered',
    perRequest: 'Per request',
    priced: 'Priced',
    free: 'Free',
    varies: 'Varies by plan',
    variesFull: 'Pricing varies by plan. Click for details.',
    conflict: 'Varies by plan',
    conditional: 'Tiered',
    partial: 'View pricing',
    unpriced: 'Pricing TBD',
    error: 'Pricing unavailable',
    errorFull: 'Could not load pricing. Please retry.',
    unknown: 'Pricing TBD',
    retryPricing: 'Retry',
    seeDetail: 'View pricing',
    seeDetailTooltip: 'Billed by tier or per request. Click to view full rates.',
    unpricedHint: 'Public pricing has not been published for this model yet.',
    reasons: {
      no_sale_tariff: 'Pricing TBD',
      missing_price: 'Pricing TBD',
      billing_provider_undetermined: 'Pricing TBD',
      required_dimension_missing: 'Price depends on usage',
      offer_price_missing: 'Pricing TBD for some plans',
      partial_price: 'Pricing TBD for some plans',
      offers_disagree: 'Pricing varies by plan',
      conflicting_prices: 'Pricing varies by plan',
      scenario_required: 'Price depends on context length or output size',
      price_read_failed: 'Could not load pricing. Please retry.'
    }
  },
  filters: {
    searchPlaceholder: 'Search models or vendors (press /)',
    capabilitiesLabel: 'Capabilities',
    availabilityLabel: 'Status',
    availabilityAll: 'All',
    availabilityLive: 'Available',
    availabilityUnavailable: 'Unavailable',
    availabilityCatalogOnly: 'Not available',
    onlyConnected: 'Connected only',
    billingLabel: 'Pricing',
    billingAll: 'All',
    billingFree: 'Free only',
    regionLabel: 'Region',
    regionUs: 'North America',
    regionEu: 'Europe',
    regionApac: 'Asia Pacific',
    regionGlobal: 'Global',
    retentionLabel: 'Data retention',
    retentionZero: 'Zero data retention',
    retentionLimited: 'Limited',
    retentionStandard: 'Standard',
    protocolLabel: 'API Format',
    modalityInputLabel: 'Input',
    vendorLabel: 'Vendor',
    moreFilters: 'More filters',
    resetFilters: 'Clear filters',
    favoritesOnly: 'Favorites only'
  },
  empty: {
    liveNoMatchesTitle: 'No available models match your filters',
    liveNoMatchesDesc: 'Try clearing filters, or browse all models.',
    viewCatalogOnly: 'Browse all models',
    contactSupport: 'Contact us',
    catalogOnlyQuickstartBanner: 'This model is not available for API calls. The examples below help you prepare your integration.'
  },
  compareBar: {
    regionLabel: 'Model comparison bar',
    clear: 'Clear',
    openCompare: 'Open compare →'
  }
}

export function getCatalogCopy(isZh: boolean): CatalogUiCopy {
  return isZh ? ZH_COPY : EN_COPY
}

export function formatCompareBarCounter(count: number, isZh: boolean, max = 3): string {
  return isZh ? `已选对比 (${count}/${max})` : `Selected (${count}/${max})`
}

export function formatCompareBarCta(count: number, isZh: boolean): string {
  if (count >= 2) {
    return isZh ? `开始对比 (${count}) →` : `Compare (${count}) →`
  }
  return getCatalogCopy(isZh).compareBar.openCompare
}

export function catalogLocaleMessages(isZh: boolean) {
  const copy = getCatalogCopy(isZh)
  const { sentences } = copy.availability
  return {
    reason: {
      platform: sentences.catalogOnly,
      discovered: sentences.catalogOnly,
      unrouted: sentences.listedUnrouted
    },
    price: { varies: copy.billing.variesFull, error: copy.billing.errorFull },
    empty: { liveFilter: copy.empty.liveNoMatchesDesc }
  }
}
