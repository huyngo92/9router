// Thin client for the ONEhub / CLIProxyAPI v8 management API.

const MGMT = '/v8/management'
const KEY_STORAGE = 'onehub.managementKey'
const CPA_AUTH_STORAGE = 'cli-proxy-auth'

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

function syncPluginAuthStorage(key: string, remember: boolean) {
  try {
    if (!key) {
      localStorage.removeItem(CPA_AUTH_STORAGE)
      return
    }
    if (remember) {
      localStorage.setItem(
        CPA_AUTH_STORAGE,
        JSON.stringify({
          apiBase: window.location.origin,
          managementKey: key,
          rememberPassword: true,
        }),
      )
    }
  } catch {
    /* ignore storage errors */
  }
}

export function getKey(): string {
  try {
    const saved = localStorage.getItem(KEY_STORAGE)
    if (saved) {
      syncPluginAuthStorage(saved, true)
      return saved
    }
    return sessionStorage.getItem(KEY_STORAGE) ?? ''
  } catch {
    return ''
  }
}

export function setKey(key: string, remember: boolean) {
  try {
    localStorage.removeItem(KEY_STORAGE)
    sessionStorage.removeItem(KEY_STORAGE)
    if (key) (remember ? localStorage : sessionStorage).setItem(KEY_STORAGE, key)
    syncPluginAuthStorage(key, remember)
  } catch {
    /* storage unavailable: key only lives for this page load */
  }
  memoryKey = key
}

let memoryKey = ''
const currentKey = () => getKey() || memoryKey

type Options = {
  method?: string
  body?: unknown
  rawBody?: BodyInit
  contentType?: string
  text?: boolean
  headers?: Record<string, string>
}

export async function mgmt<T = unknown>(path: string, opts: Options = {}): Promise<T> {
  const headers: Record<string, string> = { Authorization: `Bearer ${currentKey()}`, ...opts.headers }
  let body: BodyInit | undefined
  if (opts.rawBody !== undefined) {
    body = opts.rawBody
    if (opts.contentType) headers['Content-Type'] = opts.contentType
  } else if (opts.body !== undefined) {
    body = JSON.stringify(opts.body)
    headers['Content-Type'] = 'application/json'
  }
  const res = await fetch(MGMT + path, { method: opts.method ?? 'GET', headers, body })
  if (res.status === 401) window.dispatchEvent(new Event('onehub:unauthorized'))
  if (!res.ok) {
    let message = `${res.status} ${res.statusText}`
    try {
      const data = await res.json()
      message = data.message || data.error || message
    } catch {
      /* non-JSON error body */
    }
    throw new ApiError(res.status, message)
  }
  if (opts.text) return (await res.text()) as T
  const ct = res.headers.get('content-type') ?? ''
  return (ct.includes('json') ? await res.json() : await res.text()) as T
}

// ---- Typed helpers -------------------------------------------------------

export type Credential = {
  id?: string
  name: string
  provider?: string
  type?: string
  label?: string
  email?: string
  account?: string
  status?: string
  status_message?: string
  disabled?: boolean
  unavailable?: boolean
  runtime_only?: boolean
  source?: string
  auth_index?: string
  success?: number
  failed?: number
  modtime?: string
  updated_at?: string
  requires_sign_in?: boolean
  [k: string]: unknown
}

export const listCredentials = () => mgmt<{ files: Credential[] }>('/credentials').then((r) => r.files ?? [])

export const setCredentialDisabled = (name: string, disabled: boolean) =>
  mgmt('/credentials/status', { method: 'PATCH', body: { name, disabled } })

export const deleteCredential = (name: string) =>
  mgmt(`/credentials?name=${encodeURIComponent(name)}`, { method: 'DELETE' })

export const uploadCredentials = (files: File[]) => {
  const form = new FormData()
  files.forEach((f) => form.append('file', f, f.name))
  return mgmt('/credentials', { method: 'POST', rawBody: form })
}

export async function downloadCredential(name: string) {
  const res = await fetch(`${MGMT}/credentials/download?name=${encodeURIComponent(name)}`, {
    headers: { Authorization: `Bearer ${currentKey()}` },
  })
  if (!res.ok) throw new ApiError(res.status, `${res.status} ${res.statusText}`)
  const url = URL.createObjectURL(await res.blob())
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export type OAuthStart = { status: string; url: string; state: string; flow?: string; user_code?: string }

export const resolveOAuthUrl = (url: string) => (url.startsWith('/') ? `${window.location.origin}${url}` : url)

export const startOAuth = (provider: string) =>
  mgmt<OAuthStart>(`/oauth/auth-url?provider=${encodeURIComponent(provider)}&is_webui=true`).then((r) => ({
    ...r,
    url: resolveOAuthUrl(r.url ?? ''),
  }))

export const oauthStatus = (state: string) =>
  mgmt<{ status: 'ok' | 'wait' | 'error'; error?: string }>(`/oauth/status?state=${encodeURIComponent(state)}`)

export const cancelOAuth = (state: string) =>
  mgmt(`/oauth/session?state=${encodeURIComponent(state)}`, { method: 'DELETE' }).catch(() => undefined)

export const submitOAuthCallback = (provider: string, redirectUrl: string) =>
  mgmt('/oauth/callback', { method: 'POST', body: { provider, redirect_url: redirectUrl } })

// Reads a v8 config path, returning `fallback` when it does not exist yet.
export async function getConfigPath<T>(path: string, fallback: T): Promise<T> {
  try {
    const v = await mgmt<T>(`/config/${path}`)
    return (v ?? fallback) as T
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) return fallback
    throw e
  }
}

export const putConfigPath = (path: string, value: unknown) => mgmt(`/config/${path}`, { method: 'PUT', body: value })

export const serverId = () => mgmt<{ 'server-id': string }>('/server/server-id').then((r) => r['server-id'])

export async function health(): Promise<boolean> {
  try {
    const res = await fetch('/healthz')
    return res.ok
  } catch {
    return false
  }
}

// Lists models through the public proxy API using a client key.
export async function listModels(clientKey: string): Promise<{ id: string; owned_by?: string }[]> {
  const res = await fetch('/v1/models', { headers: { Authorization: `Bearer ${clientKey}` } })
  if (!res.ok) throw new ApiError(res.status, `${res.status} ${res.statusText}`)
  const data = await res.json()
  return data.data ?? []
}

export function randomKey(prefix = 'sk-onehub-'): string {
  const bytes = new Uint8Array(24)
  crypto.getRandomValues(bytes)
  return prefix + Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

export const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e))

// ---- Client access keys with metadata and traffic --------------------------

export type Counter = { requests: number; failed: number; input_tokens: number; output_tokens: number; total_tokens: number }
export type KeyUsage = Counter & { last_used_at?: string; last_model?: string; daily?: Record<string, Counter>; models?: Record<string, Counter> }
export type KeyMeta = { name?: string; group?: string; tags?: string[]; note?: string; disabled?: boolean; created_at?: string }
export type ClientKey = { id: string; key: string; meta: KeyMeta; usage: KeyUsage }
export type KeyInput = { key?: string; name: string; group: string; tags: string[]; note: string }

const CK = '/onehub/client-keys'
export const listClientKeys = () =>
  mgmt<{ keys?: ClientKey[] | null; groups?: string[] | null; tags?: string[] | null }>(CK).then((r) => ({
    keys: r?.keys ?? [],
    groups: r?.groups ?? [],
    tags: r?.tags ?? [],
  }))
export const createClientKey = (input: KeyInput) => mgmt<{ key: ClientKey }>(CK, { method: 'POST', body: input }).then((r) => r.key)
export const patchClientKey = (id: string, patch: Partial<KeyMeta>) => mgmt(`${CK}/${id}`, { method: 'PATCH', body: patch })
export const deleteClientKey = (id: string) => mgmt(`${CK}/${id}`, { method: 'DELETE' })
export const resetClientKeyUsage = (id: string) => mgmt(`${CK}/${id}/reset-usage`, { method: 'POST' })

// Local calendar day, matching how the server buckets daily usage.
export const dayKey = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

export const fmtNum = (n: number | undefined) => new Intl.NumberFormat('vi-VN', { notation: (n ?? 0) >= 10000 ? 'compact' : 'standard', maximumFractionDigits: 1 }).format(n ?? 0)

export function fmtAgo(iso?: string): string {
  if (!iso) return 'chưa dùng'
  const t = new Date(iso).getTime()
  if (!t || t < 0) return 'chưa dùng'
  const s = Math.max(0, (Date.now() - t) / 1000)
  if (s < 60) return 'vừa xong'
  if (s < 3600) return `${Math.floor(s / 60)} phút trước`
  if (s < 86400) return `${Math.floor(s / 3600)} giờ trước`
  if (s < 86400 * 30) return `${Math.floor(s / 86400)} ngày trước`
  return new Date(iso).toLocaleDateString('vi-VN')
}

// ---- Models per provider ---------------------------------------------------

export type ModelSource = {
  auth_index: string
  name: string
  kind: string
  account?: string
  disabled?: boolean
  status?: string
  base_url?: string
  next_retry_after?: string
  alert?: AccountAlert
}
export type ModelHealth = {
  provider: string
  model: string
  auth_index?: string
  ok: boolean
  blocked: boolean
  manual_override?: boolean
  status?: number
  latency_ms?: number
  error?: string
  reply?: string
  consecutive_fails: number
  checked_at: string
}

export type ModelInfo = {
  id: string
  display_name?: string
  owned_by?: string
  description?: string
  context_length?: number
  max_completion_tokens?: number
  thinking?: boolean
  thinking_levels?: string[]
  input_modalities?: string[]
  created?: number
  sources: string[]
  health?: ModelHealth
}
export type ModelProvider = { provider: string; sources: ModelSource[]; models: ModelInfo[] }
export type ModelTestResult = {
  ok: boolean
  model: string
  provider?: string
  latency_ms: number
  status?: number
  error?: string
  reply?: string
  response_model?: string
  input_tokens?: number
  output_tokens?: number
  blocked?: boolean
  at?: number
  source?: string
  alert?: AccountAlert
}

export type ModelsHealthSnapshot = {
  running: boolean
  scan_total: number
  scan_completed: number
  scan_healthy: number
  scan_unhealthy: number
  scan_blocked: number
  started_at?: string
  finished_at?: string
  total_healthy: number
  total_unhealthy: number
  total_blocked: number
  entries: ModelHealth[]
}

export const listModelProviders = () =>
  mgmt<{ providers?: ModelProvider[] | null }>('/onehub/models').then((r) =>
    (r?.providers ?? []).map((p) => ({
      ...p,
      sources: p.sources ?? [],
      models: (p.models ?? []).map((m) => ({
        ...m,
        sources: m.sources ?? [],
      })),
    })),
  )

export const getModelsHealth = () =>
  mgmt<ModelsHealthSnapshot>('/onehub/models/health').then((r) => ({
    ...r,
    entries: r?.entries ?? [],
  }))

export const scanModelsHealth = (opts: { provider?: string; chat_only?: boolean; async?: boolean; sync_combos?: boolean } = {}) =>
  mgmt<ModelsHealthSnapshot>('/onehub/models/health/scan', { method: 'POST', body: opts }).then((r) => ({
    ...r,
    entries: r?.entries ?? [],
  }))

export const stopModelsHealthScan = () =>
  mgmt<ModelsHealthSnapshot>('/onehub/models/health/stop', { method: 'POST' }).then((r) => ({
    ...r,
    entries: r?.entries ?? [],
  }))

export const setModelBlocked = (body: {
  provider?: string
  model?: string
  blocked?: boolean
  unblock_all?: boolean
  clear_all?: boolean
}) =>
  mgmt<ModelsHealthSnapshot>('/onehub/models/health/block', { method: 'POST', body }).then((r) => ({
    ...r,
    entries: r?.entries ?? [],
  }))

export const pruneUnhealthyModels = () =>
  mgmt<{ status: string; removed_api_models: number; disabled_groups: number; added_exclusions: number }>(
    '/onehub/models/health/prune',
    { method: 'POST', body: {} },
  )

export async function testModel(model: string, authIndex?: string, provider?: string): Promise<ModelTestResult> {
  const ctrl = new AbortController()
  const timer = window.setTimeout(() => ctrl.abort(), 90_000)
  try {
    const res = await fetch('/v8/management/onehub/models/test', {
      method: 'POST',
      headers: { Authorization: `Bearer ${currentKey()}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({
        model,
        auth_index: authIndex || undefined,
        provider: provider || undefined,
      }),
      signal: ctrl.signal,
    })
    const data = await res.json().catch(() => ({}))
    if (!res.ok) return { ok: false, model, latency_ms: 0, status: res.status, error: data.error || `${res.status}` }
    return data as ModelTestResult
  } catch (e) {
    return { ok: false, model, latency_ms: 0, error: ctrl.signal.aborted ? 'Quá 90 giây không phản hồi' : errorText(e) }
  } finally {
    window.clearTimeout(timer)
  }
}

// Fetches the model list straight from an upstream API through the management
// api-call relay (avoids CORS and keeps keys off third-party pages).
export async function fetchUpstreamModels(kind: string, baseUrl: string, apiKey: string): Promise<string[]> {
  const trim = (u: string) => u.replace(/\/+$/, '')
  let url: string
  const header: Record<string, string> = {}
  if (kind === 'gemini') {
    url = `${trim(baseUrl || 'https://generativelanguage.googleapis.com')}/v1beta/models?pageSize=1000`
    header['x-goog-api-key'] = apiKey
  } else if (kind === 'claude') {
    url = `${trim(baseUrl || 'https://api.anthropic.com')}/v1/models?limit=1000`
    header['x-api-key'] = apiKey
    header['anthropic-version'] = '2023-06-01'
  } else {
    const fallback =
      kind === 'xai'
        ? 'https://api.x.ai/v1'
        : kind === 'codex'
          ? 'https://api.openai.com/v1'
          : kind === 'meta'
            ? 'https://api.meta.ai/v1'
            : ''
    if (!baseUrl && !fallback) throw new Error('Cần nhập Base URL trước')
    url = `${trim(baseUrl || fallback)}/models`
    header.Authorization = `Bearer ${apiKey}`
  }
  const r = await mgmt<{ status_code: number; body: string }>('/requests/api-call', { method: 'POST', body: { method: 'GET', url, header } })
  let data: any
  try {
    data = JSON.parse(r.body)
  } catch {
    throw new Error(`Nhà cung cấp trả về dữ liệu không đọc được (HTTP ${r.status_code})`)
  }
  if (r.status_code >= 400) throw new Error(data?.error?.message || data?.message || `HTTP ${r.status_code}`)
  const list: any[] = data?.data ?? data?.models ?? (Array.isArray(data) ? data : [])
  const ids = list.map((m) => String(m?.id ?? m?.name ?? '').replace(/^models\//, '')).filter(Boolean)
  return [...new Set(ids)].sort()
}

// ---- Account alerts (provider asks the owner to act) -----------------------

export type AccountAlert = {
  auth_index: string
  auth_id?: string
  provider?: string
  reason: 'VALIDATION_REQUIRED' | 'TOS_VIOLATION' | 'PROMPT_REJECTED' | string
  message?: string
  action_url?: string
  action_text?: string
  learn_more_url?: string
  at: string
  name?: string
  account?: string
  next_retry_after?: string
}

export const listAccountAlerts = () => mgmt<{ alerts: AccountAlert[] }>('/onehub/account-alerts').then((r) => r.alerts ?? [])
export const retryAccountAlert = (authIndex: string) => mgmt(`/onehub/account-alerts/${encodeURIComponent(authIndex)}/retry`, { method: 'POST' })
export const dismissAccountAlert = (authIndex: string) => mgmt(`/onehub/account-alerts/${encodeURIComponent(authIndex)}`, { method: 'DELETE' })

// ---- Quota (subscription limits) -------------------------------------------

export type QuotaWindow = { id: string; label: string; used_percent: number; resets_at?: string; window_seconds?: number }
export type QuotaModel = { model: string; label?: string; remaining_percent: number; resets_at?: string }
export type QuotaResult = {
  auth_index: string
  provider: string
  name: string
  account?: string
  disabled?: boolean
  supported: boolean
  source?: 'live' | 'observed'
  plan?: string
  limit_reached?: boolean
  windows?: QuotaWindow[]
  models?: QuotaModel[]
  credits?: { amount: number; available: boolean; unlimited?: boolean; label?: string }
  observed_at?: string
  checked_at?: string
  error?: string
  status?: number
  alert?: AccountAlert
}

export const listQuota = () =>
  mgmt<{ accounts?: QuotaResult[] | null }>('/onehub/quota').then((r) =>
    (r?.accounts ?? []).map((a) => ({
      ...a,
      windows: a.windows ?? [],
      models: a.models ?? [],
    })),
  )
export const checkQuota = (authIndex: string) => mgmt<QuotaResult>('/onehub/quota/check', { method: 'POST', body: { auth_index: authIndex } })

// "còn 2 giờ 10 phút" style countdown to an ISO timestamp.
export function fmtUntil(iso?: string): string {
  if (!iso) return ''
  const ms = new Date(iso).getTime() - Date.now()
  if (!Number.isFinite(ms)) return ''
  if (ms <= 0) return 'đã reset'
  const m = Math.round(ms / 60000)
  if (m < 60) return `còn ${m} phút`
  const h = Math.floor(m / 60)
  if (h < 48) return `còn ${h} giờ${m % 60 ? ` ${m % 60} phút` : ''}`
  return `còn ${Math.floor(h / 24)} ngày ${h % 24} giờ`
}

// ---- SQLite Telemetry, Real-Time Particle Flow, Optimizer & Backup ---------

export type FlowEdge = {
  client_id: string
  client_name: string
  model: string
  provider: string
  requests: number
  failed: number
  input_tokens: number
  output_tokens: number
  cached_tokens: number
  saved_tokens: number
  total_tokens: number
  avg_latency_ms: number
  active_count: number
}

export type DailyTelemetry = {
  day: string
  requests: number
  failed: number
  input_tokens: number
  output_tokens: number
  cached_tokens: number
  cache_read_tokens: number
  cache_creation_tokens: number
  saved_tokens: number
  total_tokens: number
}

export type CacheSummary = {
  requests: number
  input_tokens: number
  output_tokens: number
  cached_tokens: number
  cache_read_tokens: number
  cache_creation_tokens: number
  rtk_compressed_requests: number
  rtk_saved_tokens: number
  response_cache_hits: number
  response_cache_saved_tokens: number
  response_cache_entries: number
  combo_fallbacks: number
  combo_smart_routes: number
  total_saved_tokens: number
  cache_hit_rate: number
}

export type DBInfo = {
  path: string
  size_bytes: number
  total_flows: number
  total_keys: number
  total_alerts: number
}

export type TelemetrySnapshot = {
  days: number
  in_flight_total: number
  active_edges: FlowEdge[]
  edges: FlowEdge[]
  daily: DailyTelemetry[]
  cache_summary: CacheSummary
  db_info: DBInfo
  updated_at: string
}

export const getTelemetryFlow = (days = 14) =>
  mgmt<TelemetrySnapshot>(`/onehub/telemetry/flow?days=${days}`).then((r) => ({
    ...r,
    active_edges: r?.active_edges ?? [],
    edges: r?.edges ?? [],
    daily: r?.daily ?? [],
  }))

export type ComboTarget = {
  model: string
  provider?: string
  auth_index?: string
  tier: 'subscription' | 'cheap' | 'free'
  weight?: number
}
export type ModelCombo = {
  name: string
  strategy: 'fallback' | 'round-robin' | 'complexity'
  models: ComboTarget[]
  complexity_threshold_chars?: number
  auto_generated?: boolean
  enabled: boolean
}

export type HealthCheckConfig = {
  enabled: boolean
  interval_minutes: number
  auto_remove_unhealthy: boolean
  failure_threshold: number
  passive_circuit_breaker: boolean
  passive_failure_threshold: number
  chat_only: boolean
  concurrency: number
  auto_sync_combos: boolean
}

export type AutoComboConfig = {
  enabled: boolean
  verified_only: boolean
  interleave_providers: boolean
  create_tier_combos: boolean
  bind_claude_tiers: boolean
  prefix?: string
}

export type TierRoutingConfig = {
  enabled: boolean
  fable?: string
  opus?: string
  sonnet?: string
  haiku?: string
  default?: string
}

export type OptimizerConfig = {
  rtk: {
    enabled: boolean
    min_chars: number
    max_chars: number
    strip_ansi: boolean
    dedupe_lines: boolean
  }
  response_cache: {
    enabled: boolean
    ttl_seconds: number
    max_temperature: number
    max_entries: number
  }
  prompt_cache: {
    auto_anthropic_cache_control: boolean
    min_system_chars: number
  }
  health_check?: HealthCheckConfig
  auto_combo?: AutoComboConfig
  tier_routing?: TierRoutingConfig
  combos: ModelCombo[]
}

export type OptimizerStats = {
  rtk_compressed_requests: number
  rtk_saved_tokens: number
  cache_hits: number
  cache_saved_tokens: number
  combo_fallbacks: number
  combo_smart_routes: number
}

export type AutoComboSummary = {
  working_models: number
  providers_merged: number
  combos_generated: string[]
  combos: ModelCombo[]
}

export const getOptimizer = () =>
  mgmt<{ config: OptimizerConfig; stats: OptimizerStats }>('/onehub/optimizer').then((r) => ({
    ...r,
    config: {
      ...r.config,
      combos: (r.config?.combos ?? []).map((c) => ({ ...c, models: c.models ?? [] })),
    },
  }))
export const saveOptimizer = (config: OptimizerConfig) =>
  mgmt<{ status: string; config: OptimizerConfig }>('/onehub/optimizer', { method: 'PUT', body: config })
export const syncAutoCombos = (opts?: Partial<AutoComboConfig>) =>
  mgmt<{ status: string; config: OptimizerConfig; summary: AutoComboSummary }>('/onehub/optimizer/auto-combos', {
    method: 'POST',
    body: opts ?? {},
  })
export const clearOptimizerCache = () => mgmt('/onehub/optimizer/cache/clear', { method: 'POST' })

export type LocalRuntimeStatus = {
  id: string
  name: string
  base_url: string
  hint: string
  online: boolean
  latency_ms?: number
  models: string[]
}

export const scanLocalRuntimes = () =>
  mgmt<{ runtimes?: LocalRuntimeStatus[] | null }>('/onehub/local-runtimes').then((r) =>
    (r?.runtimes ?? []).map((rt) => ({ ...rt, models: rt.models ?? [] })),
  )

async function triggerMgmtDownload(path: string, fallbackName: string) {
  const res = await fetch(MGMT + path, { headers: { Authorization: `Bearer ${currentKey()}` } })
  if (!res.ok) throw new ApiError(res.status, `${res.status} ${res.statusText}`)
  const disp = res.headers.get('content-disposition') ?? ''
  const match = disp.match(/filename="([^"]+)"/)
  const filename = match ? match[1] : fallbackName
  const url = URL.createObjectURL(await res.blob())
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1500)
}

export type OAuthBackupFileInfo = {
  name: string
  provider: string
  label: string
  disabled: boolean
  size_bytes: number
  updated_at?: string
}

export type BackupStatus = {
  oauth_count: number
  oauth_providers: Record<string, number>
  oauth_files: OAuthBackupFileInfo[]
  config_exists: boolean
  config_path?: string
  config_size_bytes: number
  upstream_providers_count: number
  upstream_provider_names: string[]
  client_keys_count: number
  plugins_enabled: boolean
  combos_count: number
  rtk_enabled: boolean
  tier_routing_enabled: boolean
  health_records_count: number
  healthy_models_count: number
  db_size_bytes: number
  total_flows: number
  total_keys_meta: number
  cache_entries: number
  server_id?: string
}

export type BackupExportOptions = {
  include_oauth?: boolean
  include_config?: boolean
  include_keys?: boolean
  include_optimizer?: boolean
  include_telemetry?: boolean
}

function buildExportQuery(opts: BackupExportOptions = {}): string {
  const p = new URLSearchParams()
  p.set('include_oauth', opts.include_oauth !== false ? 'true' : 'false')
  p.set('include_config', opts.include_config !== false ? 'true' : 'false')
  p.set('include_keys', opts.include_keys !== false ? 'true' : 'false')
  p.set('include_optimizer', opts.include_optimizer !== false ? 'true' : 'false')
  p.set('include_telemetry', opts.include_telemetry !== false ? 'true' : 'false')
  return p.toString()
}

export const getBackupStatus = () =>
  mgmt<BackupStatus>('/onehub/data/status').then((r) => ({
    ...r,
    oauth_providers: r?.oauth_providers ?? {},
    oauth_files: r?.oauth_files ?? [],
    upstream_provider_names: r?.upstream_provider_names ?? [],
  }))

export type CloudSeedResponse = {
  status: string
  seed: string
  size_bytes: number
  oauth_count: number
  providers_count: number
  combos_count: number
  keys_count: number
}

export const getCloudSeed = () => mgmt<CloudSeedResponse>('/onehub/data/cloud-seed')

export const exportBackupZip = (opts: BackupExportOptions = {}) =>
  triggerMgmtDownload(`/onehub/data/export.zip?${buildExportQuery(opts)}`, 'onehub-system-backup.zip')

export const exportBackupJSON = (opts: BackupExportOptions | boolean = {}) => {
  const normalized: BackupExportOptions = typeof opts === 'boolean' ? { include_config: opts } : opts
  return triggerMgmtDownload(`/onehub/data/export?${buildExportQuery(normalized)}`, 'onehub-system-backup.json')
}

export const exportBackupYAML = () => triggerMgmtDownload('/onehub/data/export.yaml', 'config.yaml')

export const exportBackupSQLite = () => triggerMgmtDownload('/onehub/data/export.db', 'onehub-data.db')

export type ImportPreview = {
  format: string
  version: number
  exported_at?: string
  oauth_count: number
  oauth_accounts: OAuthBackupFileInfo[]
  has_config_yaml: boolean
  config_valid: boolean
  config_error?: string
  upstream_providers_count: number
  upstream_provider_names: string[]
  client_keys_count: number
  meta_count: number
  combos_count: number
  health_records_count: number
  flows_count: number
  usage_count: number
  alerts_count: number
  has_optimizer: boolean
}

export type BackupImportOptions = {
  mode: 'merge' | 'replace'
  import_oauth: boolean
  replace_oauth: boolean
  import_config: boolean
  preserve_server_network: boolean
  import_keys: boolean
  import_optimizer: boolean
  import_telemetry: boolean
}

export type ImportSummary = {
  mode: string
  oauth_imported: number
  oauth_failed?: string[]
  config_restored: boolean
  providers_imported: number
  meta_imported: number
  usage_imported: number
  flows_imported: number
  alerts_imported: number
  health_imported: number
  api_keys_added: number
  optimizer_restored: boolean
}

export async function previewBackupFiles(files: File[]): Promise<ImportPreview> {
  const fd = new FormData()
  for (const f of files) fd.append('files', f, f.name)
  const res = await fetch(`${MGMT}/onehub/data/preview`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${currentKey()}` },
    body: fd,
  })
  const payload = await res.json().catch(() => ({}))
  if (!res.ok) throw new ApiError(res.status, payload?.error ?? `${res.status} ${res.statusText}`)
  const p = payload.preview as ImportPreview
  return {
    ...p,
    oauth_accounts: p?.oauth_accounts ?? [],
    upstream_provider_names: p?.upstream_provider_names ?? [],
  }
}

export async function importBackupFiles(
  files: File[],
  opts: BackupImportOptions,
): Promise<{ status: string; summary: ImportSummary }> {
  const fd = new FormData()
  fd.append('mode', opts.mode)
  fd.append('import_oauth', opts.import_oauth ? 'true' : 'false')
  fd.append('replace_oauth', opts.replace_oauth ? 'true' : 'false')
  fd.append('import_config', opts.import_config ? 'true' : 'false')
  fd.append('preserve_server_network', opts.preserve_server_network ? 'true' : 'false')
  fd.append('import_keys', opts.import_keys ? 'true' : 'false')
  fd.append('import_optimizer', opts.import_optimizer ? 'true' : 'false')
  fd.append('import_telemetry', opts.import_telemetry ? 'true' : 'false')
  for (const f of files) fd.append('files', f, f.name)

  const res = await fetch(`${MGMT}/onehub/data/import`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${currentKey()}` },
    body: fd,
  })
  const payload = await res.json().catch(() => ({}))
  if (!res.ok) throw new ApiError(res.status, payload?.error ?? `${res.status} ${res.statusText}`)
  return payload
}

export const importBackupJSON = (bundle: unknown, mode: 'merge' | 'replace', importKeys: boolean) =>
  mgmt<{ status: string; summary: ImportSummary }>('/onehub/data/import', {
    method: 'POST',
    body: { mode, import_keys: importKeys, bundle },
  })

export function fmtBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

// ---- Plugins, Store & Kiro OAuth / Credential Import ------------------------

export type PluginOAuthEntry = { identifier: string; name: string; logo?: string }
export type PluginMenu = { path: string; menu: string; description?: string }
export type InstalledPlugin = {
  id: string
  path: string
  configured: boolean
  registered: boolean
  priority?: number
  enabled: boolean
  effective_enabled: boolean
  supports_oauth: boolean
  oauth_provider: string
  oauth_providers?: string[]
  oauth_provider_entries?: PluginOAuthEntry[]
  supports_quota: boolean
  quota_provider?: string
  logo?: string
  menus?: PluginMenu[]
  metadata?: {
    name?: string
    version?: string
    author?: string
    github_repository?: string
    logo?: string
  }
}

export type PluginListResponse = {
  plugins_enabled: boolean
  plugins_dir: string
  plugins: InstalledPlugin[]
}

export type StorePluginEntry = {
  store_id: string
  source_id: string
  source_name: string
  id: string
  name: string
  description: string
  author: string
  version: string
  repository: string
  logo?: string
  homepage?: string
  license?: string
  tags?: string[]
  installed: boolean
  installed_version: string
  registered: boolean
  enabled: boolean
  effective_enabled: boolean
  update_available: boolean
}

export type PluginStoreResponse = {
  plugins_enabled: boolean
  plugins_dir: string
  plugins: StorePluginEntry[]
}

export const listPlugins = () =>
  mgmt<PluginListResponse>('/plugins').then((r) => ({
    ...r,
    plugins_enabled: !!r?.plugins_enabled,
    plugins_dir: r?.plugins_dir ?? 'plugins',
    plugins: r?.plugins ?? [],
  }))
export const deletePlugin = (id: string) => mgmt(`/plugins/${encodeURIComponent(id)}`, { method: 'DELETE' })
export const listPluginStore = (refresh = false) =>
  mgmt<PluginStoreResponse>(`/plugins/store${refresh ? '?refresh=true' : ''}`).then((r) => ({
    ...r,
    plugins_enabled: !!r?.plugins_enabled,
    plugins_dir: r?.plugins_dir ?? 'plugins',
    plugins: r?.plugins ?? [],
  }))
export const installStorePlugin = (id: string, source?: string) =>
  mgmt<{ status: string; id: string; version: string; plugins_enabled: boolean; restart_required: boolean }>(
    `/plugins/store/${encodeURIComponent(id)}/install${source ? `?source=${encodeURIComponent(source)}` : ''}`,
    { method: 'POST', body: {} },
  )
export const setPluginsGlobalEnabled = (enabled: boolean) =>
  mgmt('/config', { method: 'PATCH', body: { plugins: { enabled } } })
export const setPluginItemEnabled = (id: string, enabled: boolean) =>
  mgmt(`/config/plugins/configs/${encodeURIComponent(id)}`, { method: 'PATCH', body: { enabled } })

// Calls a dynamic plugin-registered management endpoint (/v0/management/plugins/...).
export async function pluginMgmt<T = unknown>(pluginPath: string, opts: Options = {}): Promise<T> {
  const headers: Record<string, string> = { Authorization: `Bearer ${currentKey()}`, ...opts.headers }
  let body: BodyInit | undefined
  if (opts.rawBody !== undefined) {
    body = opts.rawBody
    if (opts.contentType) headers['Content-Type'] = opts.contentType
  } else if (opts.body !== undefined) {
    body = JSON.stringify(opts.body)
    headers['Content-Type'] = 'application/json'
  }
  const res = await fetch(`/v0/management/plugins/${pluginPath.replace(/^\/+/, '')}`, {
    method: opts.method ?? 'GET',
    headers,
    body,
  })
  if (res.status === 401) window.dispatchEvent(new Event('onehub:unauthorized'))
  if (!res.ok) {
    let message = `${res.status} ${res.statusText}`
    try {
      const data = await res.json()
      message = data.message || data.error || message
    } catch {
      /* non-JSON error body */
    }
    throw new ApiError(res.status, message)
  }
  const ct = res.headers.get('content-type') ?? ''
  return (ct.includes('json') ? await res.json() : await res.text()) as T
}

export type KiroDeviceStart = { userCode: string; verificationUri: string; expiresIn: number }
export type KiroSocialStart = { url: string; redirectUri: string }
export type KiroImportInput = {
  state: string
  method: 'social' | 'idc' | 'api_key'
  refreshToken?: string
  clientId?: string
  clientSecret?: string
  region?: string
  kiroApiKey?: string
}
export type KiroLoginStatus = {
  status: 'pending' | 'success' | 'error'
  method?: string
  message?: string
  error?: string
  warning?: string
  validation?: string
  userCode?: string
  verificationUri?: string
}

export const kiroStartDevice = (state: string, kind: 'builder' | 'idc', startUrl = '', region = 'us-east-1') =>
  pluginMgmt<KiroDeviceStart>('kiro4cpa/login/device', {
    method: 'POST',
    body: { state, kind, startUrl, region },
  })

export const kiroStartSocial = (state: string) =>
  pluginMgmt<KiroSocialStart>('kiro4cpa/login/social/start', { method: 'POST', body: { state } })

export const kiroCompleteSocial = (state: string, callbackUrl: string) =>
  pluginMgmt<{ ok: boolean }>('kiro4cpa/login/social/complete', {
    method: 'POST',
    body: { state, callbackUrl },
  })

export const kiroImportCredential = (input: KiroImportInput) =>
  pluginMgmt<KiroLoginStatus>('kiro4cpa/login/import', { method: 'POST', body: input })

