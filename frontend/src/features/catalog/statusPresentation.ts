import type { UiTone } from '@/components/ui/types'
import {
  formatCatalogRateBand,
  formatTokenRatePerMillion
} from '@/features/shared/pricePresentation'
import type { CatalogMetrics, CatalogRate } from './contract'

export type CanonicalOriginKind =
  | 'reviewed_registry'
  | 'builtin_supplement'
  | 'platform_builtin'
  | 'pi_supplement'
  | 'account_discovery'
  | 'platform_preset'
  | 'channel_published'
  | 'heuristic'
  | 'unknown'

const ADMIN_ORIGIN_LABELS: Record<CanonicalOriginKind, { zh: string; en: string }> = {
  reviewed_registry: { zh: '内置审阅', en: 'Reviewed Registry' },
  builtin_supplement: { zh: '内置补充', en: 'Built-in Supplement' },
  platform_builtin: { zh: '平台内置目录', en: 'Platform Built-in' },
  pi_supplement: { zh: '社区目录（pi）', en: 'Community Catalog (pi)' },
  account_discovery: { zh: '上游实时发现', en: 'Account Discovery' },
  platform_preset: { zh: '平台候选', en: 'Platform Preset' },
  channel_published: { zh: '渠道已发布', en: 'Channel Published' },
  heuristic: { zh: '启发式补充', en: 'Heuristic' },
  unknown: { zh: '来源未知', en: 'Unknown Source' }
}

export function normalizeCatalogOriginKind(raw?: string | null): CanonicalOriginKind {
  const key = String(raw ?? '').trim().toLowerCase()
  switch (key) {
    case 'builtin_reviewed':
    case 'approved_registry':
    case 'reviewed_registry':
      return 'reviewed_registry'
    case 'builtin_supplement':
      return 'builtin_supplement'
    case 'platform_builtin':
      return 'platform_builtin'
    case 'pi_ai_reference':
    case 'pi_supplement':
    case 'pi-ai':
    case 'pi':
    case 'external_reference':
    case 'public_plaza_reference':
    case 'scoped_plaza_reference':
    case 'reference':
      return 'pi_supplement'
    case 'account_discovery':
    case 'account_declaration':
    case 'upstream_discovered':
      return 'account_discovery'
    case 'platform_preset':
      return 'platform_preset'
    case 'channel_published':
    case 'operator_config':
    case 'published':
      return 'channel_published'
    case 'heuristic':
      return 'heuristic'
    default:
      return 'unknown'
  }
}

/**
 * Admin-only origin label formatter. Never use in customer-facing views.
 */
export function formatAdminOriginLabel(raw?: string | null, isZh = false): string {
  const kind = normalizeCatalogOriginKind(raw)
  if (kind !== 'unknown') {
    const entry = ADMIN_ORIGIN_LABELS[kind]
    return isZh ? entry.zh : entry.en
  }
  const trimmed = String(raw ?? '').trim()
  if (!trimmed || trimmed.toLowerCase() === 'unknown') {
    return isZh ? ADMIN_ORIGIN_LABELS.unknown.zh : ADMIN_ORIGIN_LABELS.unknown.en
  }
  if (trimmed.toLowerCase().includes('pi-ai')) {
    return isZh ? ADMIN_ORIGIN_LABELS.pi_supplement.zh : ADMIN_ORIGIN_LABELS.pi_supplement.en
  }
  return trimmed
}

export function originTone(kind: CanonicalOriginKind): UiTone {
  switch (kind) {
    case 'channel_published':
      return 'accent'
    case 'account_discovery':
      return 'info'
    case 'reviewed_registry':
      return 'success'
    case 'builtin_supplement':
    case 'platform_builtin':
    case 'pi_supplement':
    case 'platform_preset':
    case 'heuristic':
      return 'neutral'
    default:
      return 'unknown'
  }
}

/** @deprecated Internal provenance must not be displayed on customer pages. */
export function formatCatalogOriginLabel(_raw?: string | null, _isZh = false): string {
  return ''
}

/** @deprecated Internal price sources must not be displayed on customer pages. */
export function formatPriceSourceLabel(_source?: string | null, _isZh = false): string {
  return ''
}

/** @deprecated Internal version hashes must not be displayed on customer pages. */
export function formatShortVersion(_version?: string | null): string {
  return ''
}

export function formatRateBandKind(kind?: string | null, isZh = false): string {
  if (!kind) return '—'
  const normalized = kind.trim().toLowerCase()
  const map: Record<string, { zh: string; en: string }> = {
    cache_read: { zh: '缓存读取', en: 'Cache read' },
    cached_input: { zh: '缓存输入', en: 'Cached input' },
    cache_write: { zh: '缓存写入', en: 'Cache write' },
    cache_write_1h: { zh: '1 小时缓存写入', en: '1h cache write' },
    reasoning: { zh: '推理输出', en: 'Reasoning tokens' },
    input: { zh: '阶梯输入', en: 'Tiered input' },
    output: { zh: '阶梯输出', en: 'Tiered output' }
  }
  const entry = map[normalized]
  if (entry) {
    return isZh ? entry.zh : entry.en
  }
  return isZh ? '其他计费项' : 'Other'
}

export function formatProtocolLabel(protocol?: string | null): string {
  const normalized = String(protocol ?? '').trim().toLowerCase()
  switch (normalized) {
    case 'openai_chat':
      return 'OpenAI Chat'
    case 'openai_responses':
      return 'OpenAI Responses'
    case 'anthropic_messages':
      return 'Anthropic'
    case 'gemini_generate':
      return 'Gemini'
    case 'openai_images':
      return 'Images API'
    case 'openai_embeddings':
      return 'Embeddings API'
    default:
      return ''
  }
}

export function publicValue(value?: string | null, fallback = '—'): string {
  return value && value !== 'unknown' ? value : fallback
}

export function publicTokenPrice(
  rate?: CatalogRate | null,
  _digits: 2 | 4 | 'adaptive' = 'adaptive',
  isZh = false
): string {
  return formatTokenRatePerMillion(rate, {
    minDecimals: 2,
    maxDecimals: 4,
    locale: isZh ? 'zh' : 'en',
    zeroAsFree: true
  })
}

export function formatRateBandPrice(rate?: CatalogRate | null, isZh = false): string {
  return formatCatalogRateBand(rate, {
    minDecimals: 2,
    maxDecimals: 4,
    locale: isZh ? 'zh' : 'en',
    zeroAsFree: true
  })
}

export function formatContextTokens(value?: string | number | null): string {
  if (value === null || value === undefined || value === '') return '—'
  const tokens = Number(value)
  if (!Number.isFinite(tokens) || tokens <= 0) return '—'
  if (tokens >= 1_000_000) {
    const millions = tokens / 1_000_000
    return Number.isInteger(millions) ? `${millions}M` : `${millions.toFixed(1)}M`
  }
  if (tokens >= 1_000) return `${Math.round(tokens / 1_000)}K`
  return String(tokens)
}

export function formatPublicTimestamp(iso?: string | null): string {
  if (!iso || iso.startsWith('0001-')) return '—'
  const parsed = new Date(iso)
  if (Number.isNaN(parsed.getTime())) return iso
  const pad = (num: number) => String(num).padStart(2, '0')
  return `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())} ${pad(parsed.getHours())}:${pad(parsed.getMinutes())}`
}

export function formatMetricsWindow(
  metrics?: (Partial<CatalogMetrics> & { window?: string | null }) | null,
  isZh = false
): string {
  if (!metrics) return ''
  const explicit = metrics.window?.trim().toLowerCase()
  if (explicit && explicit !== 'unknown' && explicit !== 'unavailable') {
    switch (explicit) {
      case '1h':
        return isZh ? '近 1 小时' : 'Last 1h'
      case '24h':
        return isZh ? '近 24 小时' : 'Last 24h'
      case '7d':
        return isZh ? '近 7 天' : 'Last 7d'
      case '30d':
        return isZh ? '近 30 天' : 'Last 30d'
      default: {
        const hourMatch = /^(\d+)h$/.exec(explicit)
        if (hourMatch) {
          return isZh ? `近 ${hourMatch[1]} 小时` : `Last ${hourMatch[1]}h`
        }
        const dayMatch = /^(\d+)d$/.exec(explicit)
        if (dayMatch) {
          return isZh ? `近 ${dayMatch[1]} 天` : `Last ${dayMatch[1]}d`
        }
        break
      }
    }
  }
  const startValid = Boolean(metrics.window_start && !metrics.window_start.startsWith('0001-'))
  const endValid = Boolean(metrics.window_end && !metrics.window_end.startsWith('0001-'))
  if (startValid && endValid) {
    const startMs = Date.parse(metrics.window_start!)
    const endMs = Date.parse(metrics.window_end!)
    if (Number.isFinite(startMs) && Number.isFinite(endMs) && endMs > startMs) {
      const hours = (endMs - startMs) / 3_600_000
      if (Math.abs(hours - 1) < 0.25) {
        return isZh ? '近 1 小时' : 'Last 1h'
      }
      if (Math.abs(hours - 24) < 0.25) {
        return isZh ? '近 24 小时' : 'Last 24h'
      }
      if (Math.abs(hours - 24 * 7) < 1) {
        return isZh ? '近 7 天' : 'Last 7d'
      }
      if (Math.abs(hours - 24 * 30) < 24) {
        return isZh ? '近 30 天' : 'Last 30d'
      }
      if (hours < 48) {
        const roundedHours = Math.max(1, Math.round(hours))
        return isZh ? `近 ${roundedHours} 小时` : `Last ${roundedHours}h`
      }
      const roundedDays = Math.max(1, Math.round(hours / 24))
      return isZh ? `近 ${roundedDays} 天` : `Last ${roundedDays}d`
    }
  }
  return ''
}

/** @deprecated Internal telemetry sources must not be displayed on customer pages. */
export function formatMetricsSource(_source?: string | null, _isZh = false): string {
  return ''
}

export function routeStateLabel(state?: string | null, isZh = false): string {
  switch (state) {
    case 'eligible':
      return isZh ? '可用' : 'Available'
    case 'ineligible':
      return isZh ? '暂不可用' : 'Unavailable'
    case 'requires_scope':
      return isZh ? '需开通权限' : 'Access required'
    default:
      return '—'
  }
}

export function routeStateTone(state?: string | null): UiTone {
  if (state === 'eligible') return 'success'
  if (state === 'ineligible') return 'warning'
  if (state === 'requires_scope') return 'info'
  return 'unknown'
}

export function maturityLabel(maturity?: string | null, isZh = false): string {
  switch (maturity) {
    case 'stable':
      return isZh ? '稳定版' : 'Stable'
    case 'experimental':
    case 'candidate':
      return isZh ? '预览版' : 'Preview'
    case 'deprecated':
    case 'closed':
      return isZh ? '已弃用' : 'Deprecated'
    default:
      return ''
  }
}

export function maturityTone(maturity?: string | null): UiTone {
  if (maturity === 'stable') return 'success'
  if (maturity === 'experimental' || maturity === 'candidate') return 'warning'
  if (maturity === 'deprecated' || maturity === 'closed') return 'danger'
  return 'unknown'
}

/** @deprecated Internal evidence states must not be displayed on customer pages. */
export function evidenceStateLabel(_state?: string | null, _isZh = false): string {
  return ''
}

/** @deprecated Internal metrics reasons must not be displayed on customer pages. */
export function metricsStateReason(_state?: string | null, _isZh = false): string {
  return ''
}

export function statusStateLabel(state?: string | null, isZh = false): string {
  switch (state) {
    case 'operational':
      return isZh ? '运行正常' : 'Operational'
    case 'degraded':
      return isZh ? '性能降级' : 'Degraded'
    case 'outage':
      return isZh ? '服务中断' : 'Outage'
    case 'maintenance':
      return isZh ? '维护中' : 'Maintenance'
    default:
      return isZh ? '暂无数据' : 'No recent data'
  }
}

export function statusStateTone(state?: string | null): UiTone {
  if (state === 'operational') return 'success'
  if (state === 'maintenance' || state === 'degraded') return 'warning'
  if (state === 'outage') return 'danger'
  return 'unknown'
}

/** @deprecated Internal telemetry status reasons must not be displayed on customer pages. */
export function statusReasonLabel(_reason?: string | null, _isZh = false): string {
  return ''
}

export function incidentStateLabel(state?: string | null, isZh = false): string {
  switch (state) {
    case 'investigating':
      return isZh ? '排查中' : 'Investigating'
    case 'identified':
      return isZh ? '已定位' : 'Identified'
    case 'monitoring':
      return isZh ? '观察恢复中' : 'Monitoring'
    case 'resolved':
      return isZh ? '已恢复' : 'Resolved'
    default:
      return isZh ? '处理中' : 'Update'
  }
}

export function incidentSeverityLabel(severity?: string | null, isZh = false): string {
  switch (severity) {
    case 'outage':
      return isZh ? '严重中断' : 'Outage'
    case 'degraded':
      return isZh ? '性能降级' : 'Degraded'
    case 'maintenance':
      return isZh ? '计划维护' : 'Maintenance'
    default:
      return isZh ? '通知' : 'Notice'
  }
}

export function componentDisplayName(id: string, fallbackName: string | undefined, isZh: boolean): string {
  const zhMap: Record<string, string> = {
    inference: 'API 核心服务',
    openai_compatible: 'OpenAI 兼容接口',
    anthropic_compatible: 'Anthropic 兼容接口',
    gemini_compatible: 'Google Gemini 接口',
    console_auth: '账号与登录认证',
    async_workers: '媒体与异步任务服务'
  }
  const enMap: Record<string, string> = {
    inference: 'Core API',
    openai_compatible: 'OpenAI-Compatible API',
    anthropic_compatible: 'Anthropic Messages API',
    gemini_compatible: 'Google Gemini API',
    console_auth: 'Account & Authentication',
    async_workers: 'Media & Batch API'
  }
  if (isZh && zhMap[id]) return zhMap[id]
  if (!isZh && enMap[id]) return enMap[id]
  return fallbackName || id
}

export type ModalityFilterKey =
  | 'all'
  | 'text'
  | 'image'
  | 'video'
  | 'audio'
  | 'embedding'
  | 'realtime'
  | 'pdf'
  | 'audio_input'
  | 'audio_generation'
  | 'rerank'
  | 'image_input'
  | 'image_generation'
  | 'video_input'
  | 'video_generation'
  | 'speech_synthesis'
  | 'speech_recognition'

export interface ModalityFilterPill {
  key: ModalityFilterKey
  labelZh: string
  labelEn: string
}

export const MODALITY_FILTER_PILLS: readonly ModalityFilterPill[] = [
  { key: 'all', labelZh: '全部', labelEn: 'All' },
  { key: 'text', labelZh: '文本', labelEn: 'Text' },
  { key: 'image_input', labelZh: '图像理解', labelEn: 'Image understanding' },
  { key: 'image_generation', labelZh: '图像生成', labelEn: 'Image generation' },
  { key: 'video_input', labelZh: '视频理解', labelEn: 'Video understanding' },
  { key: 'video_generation', labelZh: '视频生成', labelEn: 'Video generation' },
  { key: 'audio_input', labelZh: '音频理解', labelEn: 'Audio understanding' },
  { key: 'audio_generation', labelZh: '音频生成', labelEn: 'Audio generation' },
  { key: 'rerank', labelZh: '重排', labelEn: 'Reranking' },
  { key: 'speech_synthesis', labelZh: '语音合成', labelEn: 'Text to speech' },
  { key: 'speech_recognition', labelZh: '语音识别', labelEn: 'Speech to text' },
  { key: 'embedding', labelZh: '向量', labelEn: 'Embeddings' },
  { key: 'realtime', labelZh: '实时', labelEn: 'Realtime' },
  { key: 'pdf', labelZh: 'PDF', labelEn: 'PDF' }
] as const

function normalizedTokens(values?: string[] | null): string[] {
  if (!Array.isArray(values)) return []
  return values.map((v) => String(v ?? '').trim().toLowerCase()).filter(Boolean)
}

export function matchesModalityFilter(
  model: { modalities?: string[] | null; actions?: string[] | null; capability_tags?: string[] | null },
  key: ModalityFilterKey
): boolean {
  if (key === 'all') return true
  const mods = normalizedTokens(model.modalities)
  const acts = normalizedTokens(model.actions)

  switch (key) {
    case 'image_generation':
      return normalizedTokens(model.capability_tags).includes(key) || acts.includes('image.generate')
    case 'video_generation':
      return normalizedTokens(model.capability_tags).includes(key) || acts.includes('video.generate')
    case 'audio_input':
    case 'audio_generation':
    case 'rerank':
    case 'image_input':
    case 'video_input':
    case 'speech_synthesis':
    case 'speech_recognition':
      return normalizedTokens(model.capability_tags).includes(key)
    case 'text':
      return (
        mods.includes('text') ||
        acts.some((a) => a === 'text.chat' || a === 'text.completion' || a === 'chat')
      )
    case 'image':
      return (
        mods.includes('image') ||
        acts.some((a) => a.startsWith('image') || a.includes('image_generation'))
      )
    case 'video':
      return (
        mods.includes('video') ||
        acts.some((a) => a.startsWith('video') || a.includes('video_generation'))
      )
    case 'audio':
      return (
        mods.includes('audio') ||
        mods.includes('speech') ||
        acts.some(
          (a) =>
            a.startsWith('audio') ||
            a.includes('speech') ||
            a.includes('tts') ||
            a.includes('stt')
        )
      )
    case 'embedding':
      return (
        mods.some((m) => m === 'embedding' || m === 'embeddings') ||
        acts.some((a) => a.includes('embedding'))
      )
    case 'realtime':
      return (
        mods.includes('realtime') ||
        acts.some((a) => a.includes('realtime'))
      )
    case 'pdf':
      return (
        mods.includes('pdf') ||
        acts.some((a) => a.includes('pdf'))
      )
  }
}

export function extractDisplayModalities(
  model?: { modalities?: string[] | null; actions?: string[] | null; capability_tags?: string[] | null } | null
): string[] {
  if (!model) return []
  const seen = new Set<string>()
  for (const mod of normalizedTokens(model.modalities)) {
    if (mod === 'embeddings') seen.add('embedding')
    else seen.add(mod)
  }
  for (const act of normalizedTokens(model.actions)) {
    if (act.startsWith('image') || act.includes('image_generation')) seen.add('image')
    else if (act.startsWith('video') || act.includes('video_generation')) seen.add('video')
    else if (
      act.startsWith('audio') ||
      act.includes('speech') ||
      act.includes('tts') ||
      act.includes('stt')
    ) {
      seen.add('audio')
    } else if (act.includes('embedding')) seen.add('embedding')
    else if (act.includes('realtime')) seen.add('realtime')
    else if (act.includes('pdf')) seen.add('pdf')
    else if (act.startsWith('text.chat') || act === 'chat') seen.add('text')
  }
  const tags = normalizedTokens(model.capability_tags).filter((tag) =>
    MODALITY_FILTER_PILLS.some((pill) => pill.key === tag)
  )
  if (tags.some((tag) => tag.startsWith('image_'))) seen.delete('image')
  if (tags.some((tag) => tag.startsWith('video_'))) seen.delete('video')
  if (tags.some((tag) => tag.startsWith('speech_') || tag.startsWith('audio_'))) {
    seen.delete('audio')
    seen.delete('speech')
  }
  return [...new Set([...tags, ...seen])]
}

export function modalityLabel(modality: string, isZh = false): string {
  const key = modality.trim().toLowerCase()
  const pill = MODALITY_FILTER_PILLS.find((item) => item.key === key)
  if (pill && (key.includes('_') || key === 'rerank')) return isZh ? pill.labelZh : pill.labelEn
  switch (key) {
    case 'text':
      return isZh ? '文本' : 'Text'
    case 'image':
      return isZh ? '图像' : 'Image'
    case 'video':
      return isZh ? '视频' : 'Video'
    case 'audio':
    case 'speech':
      return isZh ? '音频' : 'Audio'
    case 'embedding':
    case 'embeddings':
      return isZh ? '向量' : 'Embeddings'
    case 'realtime':
      return isZh ? '实时' : 'Realtime'
    case 'vision':
      return isZh ? '视觉' : 'Vision'
    case 'reasoning':
      return isZh ? '推理' : 'Reasoning'
    case 'tools':
      return isZh ? '工具调用' : 'Tool calling'
    case '3d':
      return '3D'
    case 'pdf':
      return 'PDF'
    default: {
      if (!key || /[_:./\-\s]/.test(key)) return ''
      return `${key[0]!.toUpperCase()}${key.slice(1)}`
    }
  }
}

export function modalityTone(modality: string): UiTone {
  switch (modality.trim().toLowerCase()) {
    case 'image':
      return 'accent'
    case 'video':
      return 'info'
    case 'audio':
    case 'speech':
      return 'success'
    case 'embedding':
    case 'embeddings':
      return 'warning'
    case 'realtime':
      return 'accent'
    default:
      return 'neutral'
  }
}
