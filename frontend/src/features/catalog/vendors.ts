export interface VendorDisplayLabel {
  zh: string
  en: string
}

export const VENDOR_LABELS: Record<string, VendorDisplayLabel> = {
  openai: { zh: 'OpenAI', en: 'OpenAI' },
  anthropic: { zh: 'Anthropic', en: 'Anthropic' },
  google: { zh: 'Google', en: 'Google' },
  xai: { zh: 'xAI', en: 'xAI' },
  deepseek: { zh: 'DeepSeek', en: 'DeepSeek' },
  moonshot: { zh: 'Moonshot AI (Kimi)', en: 'Moonshot AI (Kimi)' },
  zhipu: { zh: '智谱 GLM', en: 'Zhipu GLM' },
  alibaba: { zh: '阿里通义 Qwen', en: 'Alibaba Qwen' },
  minimax: { zh: 'MiniMax', en: 'MiniMax' },
  mistral: { zh: 'Mistral', en: 'Mistral' },
  tencent: { zh: '腾讯混元', en: 'Tencent Hunyuan' },
  bytedance: { zh: '字节豆包', en: 'ByteDance' },
  baidu: { zh: '百度文心', en: 'Baidu ERNIE' },
  xiaomi: { zh: '小米 MiMo', en: 'Xiaomi MiMo' },
  stepfun: { zh: '阶跃星辰 StepFun', en: 'StepFun' },
  nvidia: { zh: 'NVIDIA', en: 'NVIDIA' },
  ant: { zh: '蚂蚁百灵', en: 'Ant Ling' },
  meituan: { zh: '美团 LongCat', en: 'Meituan LongCat' },
  amazon: { zh: 'Amazon', en: 'Amazon' },
  meta: { zh: 'Meta', en: 'Meta' },
  cohere: { zh: 'Cohere', en: 'Cohere' },
  perplexity: { zh: 'Perplexity', en: 'Perplexity' },
  upstage: { zh: 'Upstage', en: 'Upstage' },
  inception: { zh: 'Inception', en: 'Inception' },
  arcee: { zh: 'Arcee', en: 'Arcee' },
  liquid: { zh: 'Liquid AI', en: 'Liquid AI' },
  sakana: { zh: 'Sakana AI', en: 'Sakana AI' },
  ibm: { zh: 'IBM', en: 'IBM' },
  'nous-research': { zh: 'Nous Research', en: 'Nous Research' },
  reka: { zh: 'Reka', en: 'Reka' },
  'thinking-machines': { zh: 'Thinking Machines', en: 'Thinking Machines' },
  writer: { zh: 'WRITER', en: 'WRITER' },
  'baseten': { zh: 'Baseten', en: 'Baseten' },
  'canopylabs': { zh: 'Canopy Labs', en: 'Canopy Labs' },
  'celeris': { zh: 'Celeris', en: 'Celeris' },
  'cloudflare': { zh: 'Cloudflare', en: 'Cloudflare' },
  'cognitivecomputations': { zh: 'Cognitive Computations', en: 'Cognitive Computations' },
  'gryphe': { zh: 'Gryphe', en: 'Gryphe' },
  'hexgrad': { zh: 'Hexgrad', en: 'Hexgrad' },
  'intfloat': { zh: 'intfloat', en: 'intfloat' },
  'jaredpalmer': { zh: 'Jared Palmer', en: 'Jared Palmer' },
  'krea': { zh: 'Krea', en: 'Krea' },
  'langchain': { zh: 'LangChain', en: 'LangChain' },
  'levanto': { zh: 'Levanto', en: 'Levanto' },
  'mongodb': { zh: 'MongoDB', en: 'MongoDB' },
  'moondream': { zh: 'Moondream', en: 'Moondream' },
  'nace-ai': { zh: 'Nace AI', en: 'Nace AI' },
  'ornith': { zh: 'Ornith', en: 'Ornith' },
  'parallel': { zh: 'Parallel', en: 'Parallel' },
  'recursive': { zh: 'Recursive', en: 'Recursive' },
  'respan': { zh: 'Respan', en: 'Respan' },
  'sao10k': { zh: 'Sao10K', en: 'Sao10K' },
  'sentence-transformers': { zh: 'Sentence Transformers', en: 'Sentence Transformers' },
  'sesame': { zh: 'Sesame', en: 'Sesame' },
  'sourceful': { zh: 'Sourceful', en: 'Sourceful' },
  'speechify': { zh: 'Speechify', en: 'Speechify' },
  'subquadratic': { zh: 'Subquadratic', en: 'Subquadratic' },
  'tbc': { zh: 'TBC', en: 'TBC' },
  'thedrummer': { zh: 'TheDrummer', en: 'TheDrummer' },
  'thenlper': { zh: 'thenlper', en: 'thenlper' },
  'tngtech': { zh: 'TNG Technology', en: 'TNG Technology' },
  'togethercomputer': { zh: 'Together AI', en: 'Together AI' },
  'typesafe': { zh: 'TypeSafe', en: 'TypeSafe' },
  'aion-labs': { zh: 'Aion Labs', en: 'Aion Labs' },
  assemblyai: { zh: 'AssemblyAI', en: 'AssemblyAI' },
  baai: { zh: '智源 BAAI', en: 'BAAI' },
  'black-forest-labs': { zh: 'Black Forest Labs', en: 'Black Forest Labs' },
  deepgram: { zh: 'Deepgram', en: 'Deepgram' },
  elevenlabs: { zh: 'ElevenLabs', en: 'ElevenLabs' },
  elorian: { zh: 'Elorian', en: 'Elorian' },
  fireworks: { zh: 'Fireworks AI', en: 'Fireworks AI' },
  'fish-audio': { zh: 'Fish Audio', en: 'Fish Audio' },
  heygen: { zh: 'HeyGen', en: 'HeyGen' },
  'inference-net': { zh: 'Inference.net', en: 'Inference.net' },
  juice: { zh: 'Juice', en: 'Juice' },
  klingai: { zh: '可灵 Kling AI', en: 'Kling AI' },
  kt: { zh: 'KT', en: 'KT' },
  microsoft: { zh: 'Microsoft', en: 'Microsoft' },
  morph: { zh: 'Morph', en: 'Morph' },
  'motif-technologies': { zh: 'Motif Technologies', en: 'Motif Technologies' },
  'nex-agi': { zh: 'Nex AGI', en: 'Nex AGI' },
  'particle-ai': { zh: 'Particle AI', en: 'Particle AI' },
  perceptron: { zh: 'Perceptron', en: 'Perceptron' },
  'prime-intellect': { zh: 'Prime Intellect', en: 'Prime Intellect' },
  'prism-ml': { zh: 'Prism ML', en: 'Prism ML' },
  radixark: { zh: 'RadixArk', en: 'RadixArk' },
  recraft: { zh: 'Recraft', en: 'Recraft' },
  reflection: { zh: 'Reflection AI', en: 'Reflection AI' },
  relace: { zh: 'Relace', en: 'Relace' },
  ricursiveai: { zh: 'Ricursive Intelligence', en: 'Ricursive Intelligence' },
  runway: { zh: 'Runway', en: 'Runway' },
  scaledown: { zh: 'ScaleDown', en: 'ScaleDown' },
  omnihive: { zh: 'OmniHive', en: 'OmniHive' }
}

const VENDOR_SLUG_ALIASES: Record<string, string> = {
  claude: 'anthropic',
  chatgpt: 'openai',
  gemini: 'google',
  'google-ai-studio': 'google',
  grok: 'xai',
  'x-ai': 'xai',
  kimi: 'moonshot',
  moonshotai: 'moonshot',
  glm: 'zhipu',
  bigmodel: 'zhipu',
  zhipuai: 'zhipu',
  zai: 'zhipu',
  'z-ai': 'zhipu',
  'zai-org': 'zhipu',
  qianwen: 'alibaba',
  dashscope: 'alibaba',
  qwen: 'alibaba',
  qwencloud: 'alibaba',
  qwencloud_maas_token: 'alibaba',
  qwencloud_token: 'alibaba',
  hunyuan: 'tencent',
  tokenhub: 'tencent',
  qianfan: 'baidu',
  ernie: 'baidu',
  volcengine: 'bytedance',
  doubao: 'bytedance',
  ark: 'bytedance',
  byteplus: 'bytedance',
  'bytedance-seed': 'bytedance',
  mistralai: 'mistral',
  'minimax-ai': 'minimax',
  minimaxai: 'minimax',
  hailuo: 'minimax',
  mimo: 'xiaomi',
  mimo_token_cn: 'xiaomi',
  mimo_token_sg: 'xiaomi',
  mimo_token_eu: 'xiaomi',
  stepfun_api: 'stepfun',
  stepfun_api_intl: 'stepfun',
  stepfun_plan: 'stepfun',
  stepfun_plan_intl: 'stepfun',
  'stepfun-ai': 'stepfun',
  bailing: 'ant',
  inclusionai: 'ant',
  antdigital: 'ant',
  longcat: 'meituan',
  'meta-llama': 'meta',
  'arcee-ai': 'arcee',
  'ibm-granite': 'ibm',
  nousresearch: 'nous-research',
  nous_research: 'nous-research',
  rekaai: 'reka',
  thinkingmachines: 'thinking-machines'
}

const RELAY_PLATFORMS = new Set([
  'cursor',
  'workbuddy',
  'commandcode',
  'openrouter',
  'antigravity',
  'composite',
  'kilo',
  'opencode_go',
  'bedrock',
  'azure_openai',
  'siliconflow_cn',
  'siliconflow_global',
  'aihubmix',
  'together',
  'novita',
  'modelscope'
])

function hasAnyPrefix(name: string, prefixes: readonly string[]): boolean {
  return prefixes.some((prefix) => name.startsWith(prefix))
}

function hasOpenAISeriesName(name: string): boolean {
  for (const series of ['o1', 'o3', 'o4', 'o5']) {
    if (name === series || name.startsWith(`${series}-`)) {
      return true
    }
  }
  return false
}

function hasQwenFamilyName(name: string): boolean {
  if (hasAnyPrefix(name, ['qwq-', 'qvq-'])) return true
  if (name === 'qwen' || name.startsWith('qwen-') || name.startsWith('qwen.')) return true
  if (name.startsWith('qwen') && name.length > 4) {
    const ch = name[4]
    return ch >= '0' && ch <= '9'
  }
  return false
}

function inferVendorFromPrefix(name: string): string {
  if (!name) return ''
  if (name.startsWith('deepseek-')) return 'deepseek'
  if (
    hasAnyPrefix(name, ['nemotron-', 'nvidia-nemotron-', 'magpie-tts-']) ||
    name.includes('-nemotron-')
  ) {
    return 'nvidia'
  }
  if (hasAnyPrefix(name, ['anthropic.claude-', 'claude-'])) return 'anthropic'
  if (name.startsWith('text-embedding-v')) return 'alibaba'
  if (
    hasAnyPrefix(name, [
      'gpt-',
      'chatgpt-',
      'codex-',
      'text-embedding-',
      'text-moderation-',
      'omni-moderation-',
      'dall-e-',
      'gpt-image-',
      'sora-',
      'tts-',
      'whisper-'
    ]) ||
    hasOpenAISeriesName(name)
  ) {
    return 'openai'
  }
  if (hasAnyPrefix(name, ['gemini-', 'gemma-', 'learnlm-', 'veo-', 'imagen-', 'deep-research-'])) {
    return 'google'
  }
  if (name === 'grok' || name.startsWith('grok-')) return 'xai'
  if (name === 'k3' || name === 'k3-256k' || hasAnyPrefix(name, ['k3.', 'kimi-', 'moonshot-'])) {
    return 'moonshot'
  }
  if (hasAnyPrefix(name, ['glm-', 'zai-glm-'])) return 'zhipu'
  if (hasQwenFamilyName(name)) return 'alibaba'
  if (name.startsWith('mimo-')) return 'xiaomi'
  if (hasAnyPrefix(name, ['step-', 'stepfun-', 'stepaudio-'])) return 'stepfun'
  if (hasAnyPrefix(name, ['llama-', 'llama3', 'llama4', 'muse-'])) return 'meta'
  if (hasAnyPrefix(name, ['ling-', 'ring-', 'bailing-', 'ming-'])) return 'ant'
  if (name.startsWith('longcat-')) return 'meituan'
  if (
    name === 'tc-code' ||
    hasAnyPrefix(name, ['hunyuan-', 'hy-', 'tc-code-']) ||
    (name.length > 2 && name.startsWith('hy') && name[2] >= '0' && name[2] <= '9')
  ) {
    return 'tencent'
  }
  if (hasAnyPrefix(name, ['ernie-', 'qianfan-'])) return 'baidu'
  if (hasAnyPrefix(name, ['doubao-', 'skylark-', 'seed-', 'dola-seed-', 'coze-', 'ui-tars-'])) {
    return 'bytedance'
  }
  if (
    hasAnyPrefix(name, [
      'mistral-',
      'mixtral-',
      'codestral-',
      'pixtral-',
      'ministral-',
      'voxtral-',
      'devstral-',
      'magistral-',
      'open-mistral-',
      'open-mixtral-'
    ])
  ) {
    return 'mistral'
  }
  if (hasAnyPrefix(name, ['minimax-', 'abab5', 'abab6', 'abab7'])) return 'minimax'
  if (hasAnyPrefix(name, ['nova-', 'titan-', 'ergo-', 'amazon.nova-', 'amazon.titan-'])) return 'amazon'
  if (hasAnyPrefix(name, ['command-', 'c4ai-aya-', 'tiny-aya-', 'aya-', 'north-'])) return 'cohere'
  if (name === 'sonar' || name === 'r1-1776' || hasAnyPrefix(name, ['sonar-', 'r1-1776-'])) {
    return 'perplexity'
  }
  if (name.startsWith('solar-')) return 'upstage'
  if (name === 'mercury' || name.startsWith('mercury-')) return 'inception'
  if (hasAnyPrefix(name, ['arcee-', 'trinity-', 'virtuoso-'])) return 'arcee'
  if (hasAnyPrefix(name, ['lfm-', 'lfm2', 'lfm3'])) return 'liquid'
  if (hasAnyPrefix(name, ['sakana-', 'fugu-'])) return 'sakana'
  if (name.startsWith('granite-')) return 'ibm'
  if (name.startsWith('hermes-')) return 'nous-research'
  if (name.startsWith('reka-')) return 'reka'
  if (name === 'inkling' || name.startsWith('inkling-')) return 'thinking-machines'
  if (name.startsWith('palmyra-')) return 'writer'
  return ''
}

function knownVendorFromPublisher(raw: string): string {
  const key = raw.trim().toLowerCase()
  if (!key || key === 'unknown') return ''
  if (Object.prototype.hasOwnProperty.call(VENDOR_SLUG_ALIASES, key)) {
    return VENDOR_SLUG_ALIASES[key]!
  }
  if (Object.prototype.hasOwnProperty.call(VENDOR_LABELS, key) && key !== 'omnihive') {
    return key
  }
  return ''
}

export function normalizeVendorSlug(raw?: string | null): string {
  const key = String(raw ?? '').trim().toLowerCase()
  if (!key || key === 'unknown') return ''
  if (Object.prototype.hasOwnProperty.call(VENDOR_SLUG_ALIASES, key)) {
    return VENDOR_SLUG_ALIASES[key]!
  }
  return key
}

export function inferVendorFromModelId(model?: string | null): string {
  let normalized = String(model ?? '').trim().toLowerCase()
  if (!normalized) return ''
  if (normalized.startsWith('models/')) {
    normalized = normalized.slice('models/'.length)
  }
  while (true) {
    const slash = normalized.indexOf('/')
    if (slash <= 0) break
    const head = normalized.slice(0, slash).trim()
    let rest = normalized.slice(slash + 1).trim()
    if (rest.startsWith('models/')) {
      rest = rest.slice('models/'.length)
    }
    const pubVendor = knownVendorFromPublisher(head)
    if (pubVendor) return pubVendor
    const prefixVendor = inferVendorFromPrefix(head)
    if (prefixVendor) return prefixVendor
    if (!rest || rest === normalized) break
    normalized = rest
  }
  return inferVendorFromPrefix(normalized)
}

export function resolveCatalogModelVendor(summary: {
  vendor?: string | null
  provider?: string | null
  model?: string | null
}): string {
  const explicit = normalizeVendorSlug(summary.vendor)
  if (explicit) return explicit

  const fromModel = inferVendorFromModelId(summary.model)
  if (fromModel) return fromModel

  const rawProvider = String(summary.provider ?? '').trim().toLowerCase()
  if (!rawProvider || rawProvider === 'unknown') return ''
  if (RELAY_PLATFORMS.has(rawProvider)) return 'omnihive'

  const fromProvider = knownVendorFromPublisher(rawProvider)
  if (fromProvider) return fromProvider

  return 'omnihive'
}

export function formatVendorLabel(
  vendor?: string | null,
  isZh = false,
  fallback?: string
): string {
  const slug = normalizeVendorSlug(vendor)
  if (!slug) {
    return fallback ?? (isZh ? '其他' : 'Other')
  }
  const entry = VENDOR_LABELS[slug]
  if (entry) {
    return isZh ? entry.zh : entry.en
  }
  return slug
}
