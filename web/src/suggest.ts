// Heuristic model suggestions. Names are matched against well-known naming
// conventions (opus/pro/max = strongest, haiku/flash/mini = fast), newer models
// win ties. Test results override the heuristic: failed models are never suggested.

import type { ModelInfo, ModelTestResult } from './api'

export type Tier = 'strong' | 'balanced' | 'fast'

export const TIERS: { id: Tier; label: string; hint: string }[] = [
  { id: 'strong', label: 'Mạnh nhất', hint: 'Việc khó, code lớn, suy luận sâu' },
  { id: 'balanced', label: 'Cân bằng', hint: 'Dùng hằng ngày, code thường' },
  { id: 'fast', label: 'Nhanh & tiết kiệm', hint: 'Việc nhỏ, phản hồi nhanh, tốn ít hạn mức' },
]

// Matching works on name tokens ("gemini-4-pro" -> gemini, 4, pro) so that
// substrings such as "mini" inside "gemini" do not count.
const tokens = (id: string) => id.toLowerCase().split(/[^a-z0-9]+/).filter(Boolean)

const NON_CHAT = new Set([
  'embed', 'embedding', 'embeddings',
  'image', 'images', 'imagen', 'dall',
  'tts', 'whisper', 'audio', 'transcribe', 'voxtral',
  'moderation', 'veo', 'sora', 'rerank', 'reranker', 'realtime',
  'guard', 'safeguard', 'nemoguard', 'promptguard', 'shield',
  'pii', 'gliner', 'ocr', 'canary', 'bge', 'classifier', 'allam',
])
const FAST = new Set(['haiku', 'flash', 'mini', 'nano', 'lite', 'luna', 'small', 'fast', 'spark', 'instant', 'turbo', 'tiny', 'air'])
// Effort suffixes such as -high / -xhigh describe a thinking level, not a model tier, so they are not listed.
const STRONG = new Set(['opus', 'fable', 'astra', 'ultra', 'pro', 'max', 'large', 'wonder', 'reasoner', 'k3', 'o1', 'o3', 'o4'])

// Parameter-count tokens such as "8b" or "70b".
const paramsB = (t: string) => (/^\d+b$/.test(t) ? Number(t.slice(0, -1)) : NaN)

export function tierOf(id: string): Tier {
  const ts = tokens(id)
  if (ts.some((t) => FAST.has(t) || paramsB(t) <= 13)) return 'fast'
  if (ts.some((t) => STRONG.has(t) || paramsB(t) >= 200)) return 'strong'
  return 'balanced'
}

export const isChatModel = (id: string) => !tokens(id).some((t) => NON_CHAT.has(t) || t.startsWith('embed'))

// Larger means newer: release timestamp first, then version numbers in the id.
function recency(m: ModelInfo): number[] {
  // Version numbers only: skip dates (20250929) and parameter counts (120b).
  const parts = tokens(m.id)
    .filter((t) => /^\d+$/.test(t) && t.length < 4)
    .map(Number)
  const dated = /\d{8}/.test(m.id) ? 0 : 1 // undated aliases usually point at the latest
  return [m.created ?? 0, ...parts.slice(0, 4), dated]
}

function compareDesc(a: number[], b: number[]) {
  for (let i = 0; i < Math.max(a.length, b.length); i++) {
    const d = (b[i] ?? 0) - (a[i] ?? 0)
    if (d) return d
  }
  return 0
}

export function suggest(models: ModelInfo[], results: Record<string, ModelTestResult | undefined>): Partial<Record<Tier, ModelInfo>> {
  const usable = models.filter((m) => isChatModel(m.id) && results[m.id]?.ok !== false)
  const out: Partial<Record<Tier, ModelInfo>> = {}
  for (const t of TIERS) {
    const pool = usable.filter((m) => tierOf(m.id) === t.id)
    pool.sort((a, b) => {
      const okA = results[a.id]?.ok ? 1 : 0
      const okB = results[b.id]?.ok ? 1 : 0
      return okB - okA || compareDesc(recency(a), recency(b)) || a.id.localeCompare(b.id)
    })
    if (pool[0]) out[t.id] = pool[0]
  }
  return out
}

export type RankedId = { id: string; tier: Tier; chat: boolean; vendor: string }

// Vendor prefix such as "anthropic" in "anthropic/claude-x", or the family word ("deepseek-chat" -> "deepseek").
export const vendorOf = (id: string) => (id.includes('/') ? id.split('/')[0] : id.split(/[-_.:]/)[0]).toLowerCase()

// Ranks upstream model ids for the "add models" picker: chat models first, newest first.
export function rankIds(ids: string[]): RankedId[] {
  return ids
    .map((id) => ({ id, tier: tierOf(id), chat: isChatModel(id), vendor: vendorOf(id) }))
    .sort((a, b) => Number(b.chat) - Number(a.chat) || compareDesc(recency({ id: a.id, sources: [] }), recency({ id: b.id, sources: [] })) || a.id.localeCompare(b.id))
}

// Picks the newest chat model of each tier for every vendor, so routers that serve
// many vendors (OpenRouter, etc.) get suggestions from each family.
export function suggestIds(ranked: RankedId[], skip: Set<string>, limit = 12): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  for (const m of ranked) {
    if (!m.chat || skip.has(m.id)) continue
    const slot = `${m.vendor}|${m.tier}`
    if (seen.has(slot)) continue
    seen.add(slot)
    out.push(m.id)
    if (out.length >= limit) break
  }
  return out
}

export const PROVIDER_LABELS: Record<string, string> = {
  claude: 'Claude',
  anthropic: 'Claude',
  codex: 'OpenAI Codex',
  openai: 'OpenAI',
  antigravity: 'Gemini / Antigravity',
  gemini: 'Gemini API',
  'gemini-cli': 'Gemini CLI',
  vertex: 'Vertex AI',
  aistudio: 'AI Studio',
  xai: 'Grok (xAI)',
  kimi: 'Kimi',
  'kimi-ai': 'Kimi Global',
  meta: 'Meta Muse',
  devin: 'Devin',
  copilot: 'GitHub Copilot',
  kiro: 'Kiro (AWS)',
  kiro4cpa: 'Kiro (AWS)',
  'kiro-ha': 'Kiro (AWS)',
}

export const providerLabel = (p: string) => PROVIDER_LABELS[p] ?? p
