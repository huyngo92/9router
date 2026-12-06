import { ChangeEvent, useEffect, useMemo, useRef, useState } from 'react'
import {
  Credential,
  InstalledPlugin,
  KiroDeviceStart,
  OAuthStart,
  cancelOAuth,
  deleteCredential,
  downloadCredential,
  errorText,
  fmtNum,
  installStorePlugin,
  kiroCompleteSocial,
  kiroImportCredential,
  kiroStartDevice,
  kiroStartSocial,
  listAccountAlerts,
  listCredentials,
  listPlugins,
  mgmt,
  oauthStatus,
  setCredentialDisabled,
  setPluginItemEnabled,
  setPluginsGlobalEnabled,
  startOAuth,
  submitOAuthCallback,
  uploadCredentials,
} from '../api'
import { AlertList } from '../AccountAlerts'
import { IconArrowUpRight, IconDownload, IconPlus, IconRefresh, IconTrash, IconUpload } from '../icons'
import { providerLabel } from '../suggest'
import { Badge, Card, CopyButton, Empty, Modal, PageHeader, SearchField, Segmented, Spinner, useLoad, useToast } from '../ui'

type ProviderOption = { id: string; name: string; hint: string; isKiro?: boolean }

const BUILTIN_PROVIDERS: ProviderOption[] = [
  { id: 'claude', name: 'Claude', hint: 'Claude Pro / Max' },
  { id: 'codex', name: 'OpenAI Codex', hint: 'ChatGPT Plus / Pro' },
  { id: 'antigravity', name: 'Gemini / Antigravity', hint: 'Tài khoản Google' },
  { id: 'kiro', name: 'Kiro (AWS)', hint: 'Builder ID · Google/GitHub · IdC · Token', isKiro: true },
  { id: 'xai', name: 'Grok (xAI)', hint: 'Grok Build' },
  { id: 'kimi', name: 'Kimi', hint: 'Kimi Code (CN)' },
  { id: 'kimi-ai', name: 'Kimi Global', hint: 'Kimi Code (Quốc tế)' },
  { id: 'meta', name: 'Meta Muse', hint: 'Muse Code' },
  { id: 'devin', name: 'Devin', hint: 'Tài khoản Devin' },
]

const KIRO_PLUGIN_IDS = ['kiro4cpa', 'kiro-ha', 'kiro'] as const
const isKiroProvider = (p?: string) => !!p && (p === 'kiro' || p === 'kiro4cpa' || p === 'kiro-ha')

// Upstream errors are often raw (and possibly truncated) JSON; show just the message.
function readableStatus(msg: string): string {
  const m = msg.match(/"message"\s*:\s*"([^"]+)"/)
  const text = (m ? m[1] : msg).trim()
  return text.length > 160 ? `${text.slice(0, 160)}…` : text
}

function statusOf(c: Credential): { tone: 'green' | 'red' | 'amber' | 'gray'; text: string } {
  if (c.disabled) return { tone: 'gray', text: 'Đã tắt' }
  if (c.requires_sign_in) return { tone: 'red', text: 'Cần đăng nhập lại' }
  if (c.unavailable) return { tone: 'amber', text: 'Tạm nghỉ' }
  if (c.status && c.status !== 'active' && c.status !== 'ok') return { tone: 'amber', text: c.status }
  return { tone: 'green', text: 'Hoạt động' }
}

export default function Accounts() {
  const toast = useToast()
  const { data, loading, error, reload: reloadCreds } = useLoad(listCredentials)
  const alertsLoad = useLoad(() => listAccountAlerts().catch(() => []))
  const pluginsLoad = useLoad(() => listPlugins().catch(() => ({ plugins_enabled: false, plugins_dir: 'plugins', plugins: [] })))
  const alerts = alertsLoad.data ?? []
  const reload = () => {
    reloadCreds()
    alertsLoad.reload()
    pluginsLoad.reload()
  }

  const [filter, setFilter] = useState('')
  const [providerFilter, setProviderFilter] = useState('')
  const [pickerOpen, setPickerOpen] = useState(false)
  const [login, setLogin] = useState<string | null>(null)
  const [kiroOpen, setKiroOpen] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState<Credential | null>(null)
  const fileRef = useRef<HTMLInputElement>(null)

  const providers = useMemo<ProviderOption[]>(() => {
    const out = [...BUILTIN_PROVIDERS]
    const seen = new Set(out.map((p) => p.id))
    for (const p of pluginsLoad.data?.plugins ?? []) {
      if (!p.effective_enabled || !p.supports_oauth || KIRO_PLUGIN_IDS.includes(p.id as any)) continue
      const entries = p.oauth_provider_entries?.length
        ? p.oauth_provider_entries
        : p.oauth_provider
          ? [{ identifier: p.oauth_provider, name: p.metadata?.name || p.oauth_provider }]
          : []
      for (const e of entries) {
        if (!e.identifier || isKiroProvider(e.identifier) || seen.has(e.identifier)) continue
        seen.add(e.identifier)
        out.push({ id: e.identifier, name: e.name || providerLabel(e.identifier), hint: `Plugin · ${p.id}` })
      }
    }
    return out
  }, [pluginsLoad.data])

  const openProviderLogin = (providerId: string) => {
    setPickerOpen(false)
    if (isKiroProvider(providerId)) setKiroOpen(true)
    else setLogin(providerId)
  }

  const creds = data ?? []
  const providersInUse = useMemo(() => [...new Set(creds.map((c) => c.provider || c.type || 'khác'))], [creds])

  const list = useMemo(() => {
    const q = filter.trim().toLowerCase()
    return creds.filter((c) => {
      const p = c.provider || c.type || 'khác'
      if (providerFilter && p !== providerFilter) return false
      if (!q) return true
      return JSON.stringify([c.name, c.provider, c.email, c.label, c.account]).toLowerCase().includes(q)
    })
  }, [creds, filter, providerFilter])

  const stats = useMemo(() => {
    let active = 0
    let attention = 0
    let ok = 0
    let fail = 0
    for (const c of creds) {
      if (!c.disabled && !c.unavailable && !c.requires_sign_in) active++
      if (!c.disabled && (c.unavailable || c.requires_sign_in)) attention++
      ok += c.success ?? 0
      fail += c.failed ?? 0
    }
    return { active, attention: attention + alerts.length, ok, fail }
  }, [creds, alerts.length])

  const toggle = async (c: Credential) => {
    try {
      await setCredentialDisabled(c.name, !c.disabled)
      toast(c.disabled ? `Đã bật ${c.name}` : `Đã tắt ${c.name}`)
      reload()
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const remove = async () => {
    if (!confirmDelete) return
    try {
      await deleteCredential(confirmDelete.name)
      toast(`Đã xoá ${confirmDelete.name}`)
      setConfirmDelete(null)
      reload()
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const resetCooldown = async (c: Credential) => {
    try {
      await mgmt('/routing/cooldown/reset', { method: 'POST', body: { auth_index: c.auth_index } })
      toast(`${c.email || c.name} sẽ được dùng lại ngay`)
      reload()
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const onUpload = async (e: ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files ?? [])
    e.target.value = ''
    if (!files.length) return
    try {
      await uploadCredentials(files)
      toast(`Đã tải lên ${files.length} file`)
      reload()
    } catch (err) {
      toast(errorText(err), 'err')
    }
  }

  return (
    <>
      <PageHeader
        title="Tài khoản OAuth"
        desc="Đăng nhập các tài khoản thuê bao (Claude, Codex, Gemini, Kiro AWS…). Nhiều tài khoản cùng loại sẽ được xoay vòng tự động."
        controls={
          <>
            {providersInUse.length > 1 && (
              <Segmented
                value={providerFilter}
                onChange={setProviderFilter}
                options={[
                  { value: '', label: 'Tất cả', count: creds.length },
                  ...providersInUse.map((p) => ({
                    value: p,
                    label: providerLabel(p),
                    count: creds.filter((c) => (c.provider || c.type || 'khác') === p).length,
                  })),
                ]}
              />
            )}
            <SearchField value={filter} onChange={setFilter} placeholder="Tìm tên, email…" />
          </>
        }
        actions={
          <>
            <a href="#/settings?tab=backup" className="btn" title="Sao lưu hoặc khôi phục toàn bộ OAuth + config.yaml + SQLite">
              <IconDownload size={14} />
              <span>Sao lưu hệ thống</span>
            </a>
            <button type="button" className="btn" onClick={() => setKiroOpen(true)}>
              <IconPlus size={14} />
              <span>Thêm Kiro</span>
            </button>
            <button type="button" className="btn" onClick={() => fileRef.current?.click()}>
              <IconUpload size={14} />
              <span>Tải .json</span>
            </button>
            <input ref={fileRef} type="file" accept=".json,application/json" multiple hidden onChange={onUpload} />
            <button type="button" className="btn" onClick={reload}>
              <IconRefresh size={14} />
              <span>Làm mới</span>
            </button>
            <button type="button" className="btn primary" onClick={() => setPickerOpen(true)}>
              <IconPlus size={14} />
              <span>Thêm tài khoản</span>
            </button>
          </>
        }
      />

      <AlertList alerts={alerts} onChanged={reload} />

      <div className="grid stats">
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Đang hoạt động</span>
            <span className="kpi-pill green">{creds.length ? `${Math.round((stats.active / creds.length) * 100)}%` : '0%'}</span>
          </div>
          <div className="kpi-value">
            {stats.active}
            <span className="kpi-unit">/ {creds.length}</span>
          </div>
        </Card>
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Cần chú ý</span>
            {stats.attention > 0 && <span className="kpi-pill accent">Kiểm tra</span>}
          </div>
          <div className="kpi-value">
            {stats.attention}
            <span className="kpi-unit">mục</span>
          </div>
        </Card>
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Request thành công</span>
          </div>
          <div className="kpi-value">{fmtNum(stats.ok)}</div>
        </Card>
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Request lỗi</span>
          </div>
          <div className="kpi-value">{fmtNum(stats.fail)}</div>
        </Card>
      </div>

      <Card title="Danh sách tài khoản" subtitle={`${list.length} tài khoản`}>
        {loading && !data ? (
          <Spinner />
        ) : error ? (
          <div className="alert err">{error}</div>
        ) : list.length === 0 ? (
          creds.length > 0 ? (
            <Empty>Không có kết quả phù hợp.</Empty>
          ) : (
            <div className="stack">
              <p className="muted small">Chưa có tài khoản nào. Chọn một nhà cung cấp bên dưới để đăng nhập:</p>
              <div className="provider-grid">
                {providers.map((p) => (
                  <button key={p.id} type="button" className="provider" onClick={() => openProviderLogin(p.id)}>
                    <b>{p.name}</b>
                    <span className="muted xs">{p.hint}</span>
                  </button>
                ))}
              </div>
            </div>
          )
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Tài khoản</th>
                  <th>Loại</th>
                  <th>Trạng thái</th>
                  <th className="num">Thành công / Lỗi</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {list.map((c) => {
                  const st = statusOf(c)
                  const alert = alerts.find((a) => a.auth_index === c.auth_index)
                  return (
                    <tr key={c.id ?? c.name} className={c.disabled ? 'dim' : ''}>
                      <td>
                        <div className="strong">{c.email || c.label || c.account || c.name}</div>
                        <div className="muted xs mono">{c.name}</div>
                        {c.status_message && (
                          <div className="xs warn-text" title={c.status_message}>
                            {readableStatus(c.status_message)}
                          </div>
                        )}
                      </td>
                      <td>
                        <Badge>{providerLabel(c.provider || c.type || '—')}</Badge>
                      </td>
                      <td>
                        {alert ? (
                          <Badge tone={alert.reason === 'PROMPT_REJECTED' ? 'amber' : 'red'} dot>
                            {alert.reason === 'VALIDATION_REQUIRED'
                              ? 'Cần xác minh'
                              : alert.reason === 'PROMPT_REJECTED'
                                ? 'Nguy cơ khoá'
                                : 'Bị khoá'}
                          </Badge>
                        ) : (
                          <Badge tone={st.tone} dot>
                            {st.text}
                          </Badge>
                        )}
                      </td>
                      <td className="num mono">
                        {fmtNum(c.success ?? 0)} <span className="subtle">/</span> {fmtNum(c.failed ?? 0)}
                      </td>
                      <td className="actions">
                        {c.unavailable && !c.disabled && c.auth_index && (
                          <button
                            type="button"
                            className="btn sm"
                            title="Bỏ thời gian tạm nghỉ và dùng lại tài khoản ngay"
                            onClick={() => resetCooldown(c)}
                          >
                            Thử lại ngay
                          </button>
                        )}
                        {c.requires_sign_in && c.provider && (
                          <button type="button" className="btn sm" onClick={() => openProviderLogin(c.provider!)}>
                            Đăng nhập lại
                          </button>
                        )}
                        <label className="switch" title={c.disabled ? 'Bật' : 'Tắt'}>
                          <input type="checkbox" checked={!c.disabled} onChange={() => toggle(c)} disabled={c.runtime_only} />
                          <span />
                        </label>
                        {!c.runtime_only && (
                          <>
                            <button
                              type="button"
                              className="btn sm ghost icon-only"
                              title="Tải file JSON"
                              aria-label="Tải về"
                              onClick={() => downloadCredential(c.name).catch((e) => toast(errorText(e), 'err'))}
                            >
                              <IconDownload size={14} />
                            </button>
                            <button
                              type="button"
                              className="btn sm ghost danger icon-only"
                              title="Xoá tài khoản"
                              aria-label="Xoá"
                              onClick={() => setConfirmDelete(c)}
                            >
                              <IconTrash size={14} />
                            </button>
                          </>
                        )}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Modal open={pickerOpen} title="Thêm tài khoản OAuth" onClose={() => setPickerOpen(false)}>
        <div className="stack">
          <p className="muted small">Chọn nhà cung cấp để kết nối tài khoản thuê bao.</p>
          <div className="provider-grid">
            {providers.map((p) => (
              <button key={p.id} type="button" className="provider" onClick={() => openProviderLogin(p.id)}>
                <b>{p.name}</b>
                <span className="muted xs">{p.hint}</span>
              </button>
            ))}
          </div>
        </div>
      </Modal>

      {login && (
        <LoginFlow
          provider={login}
          providers={providers}
          onClose={(changed) => {
            setLogin(null)
            if (changed) reload()
          }}
        />
      )}

      {kiroOpen && (
        <KiroModal
          onClose={(changed) => {
            setKiroOpen(false)
            if (changed) reload()
          }}
        />
      )}

      <Modal
        open={!!confirmDelete}
        title="Xoá tài khoản?"
        onClose={() => setConfirmDelete(null)}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setConfirmDelete(null)}>
              Huỷ
            </button>
            <button type="button" className="btn danger-solid" onClick={remove}>
              Xoá
            </button>
          </>
        }
      >
        <p>
          File <code>{confirmDelete?.name}</code> sẽ bị xoá khỏi thư mục auths. Thao tác này không hoàn tác được.
        </p>
      </Modal>
    </>
  )
}

type KiroPluginChoice = 'kiro4cpa' | 'kiro-ha' | 'kiro'
type KiroAuthTab = 'builder' | 'social' | 'import' | 'idc'

const KIRO_PLUGIN_CHOICES: { id: KiroPluginChoice; label: string; desc: string }[] = [
  {
    id: 'kiro4cpa',
    label: 'Kiro OAuth (kiro4cpa — Khuyên dùng)',
    desc: 'Hỗ trợ đầy đủ AWS Builder ID, Google/GitHub, IAM Identity Center, nhập Refresh Token / file JSON và xem hạn mức trực tiếp ngay trong ONEhub.',
  },
  {
    id: 'kiro-ha',
    label: 'Kiro Multi-Method (kiro-ha)',
    desc: 'Hỗ trợ Builder ID, IAM Identity Center, External IdP, API Key và trang theo dõi hạn mức riêng.',
  },
  {
    id: 'kiro',
    label: 'Kiro Basic (kiro)',
    desc: 'Bản cầu nối gọn nhẹ Kiro OAuth sang giao diện Claude Messages.',
  },
]

function findActiveKiroPlugin(plugins: InstalledPlugin[]): InstalledPlugin | undefined {
  for (const id of KIRO_PLUGIN_IDS) {
    const found = plugins.find((p) => p.id === id && p.effective_enabled && p.supports_oauth)
    if (found) return found
  }
  return plugins.find(
    (p) =>
      p.effective_enabled &&
      p.supports_oauth &&
      (isKiroProvider(p.oauth_provider) || (p.oauth_providers ?? []).some((op) => isKiroProvider(op))),
  )
}

function KiroModal({ onClose }: { onClose: (changed: boolean) => void }) {
  const toast = useToast()
  const [checking, setChecking] = useState(true)
  const [installing, setInstalling] = useState(false)
  const [choice, setChoice] = useState<KiroPluginChoice>('kiro4cpa')
  const [activePlugin, setActivePlugin] = useState<InstalledPlugin | null>(null)
  const [installedList, setInstalledList] = useState<InstalledPlugin[]>([])
  const [setupError, setSetupError] = useState('')
  const [changed, setChanged] = useState(false)

  const refreshPluginState = async () => {
    setChecking(true)
    setSetupError('')
    try {
      const res = await listPlugins()
      setInstalledList(res.plugins ?? [])
      const active = findActiveKiroPlugin(res.plugins ?? [])
      setActivePlugin(active ?? null)
    } catch (e) {
      setSetupError(errorText(e))
    } finally {
      setChecking(false)
    }
  }

  useEffect(() => {
    refreshPluginState()
  }, [])

  const setupAndActivate = async () => {
    setInstalling(true)
    setSetupError('')
    try {
      const cur = await listPlugins()
      if (!cur.plugins_enabled) {
        await setPluginsGlobalEnabled(true)
      }
      const existing = (cur.plugins ?? []).find((p) => p.id === choice && p.path)
      if (existing) {
        await setPluginItemEnabled(choice, true)
      } else {
        await installStorePlugin(choice)
      }

      let ready: InstalledPlugin | undefined
      for (let i = 0; i < 12; i++) {
        await new Promise((r) => setTimeout(r, 800))
        const next = await listPlugins()
        setInstalledList(next.plugins ?? [])
        ready = findActiveKiroPlugin(next.plugins ?? [])
        if (ready) break
      }

      if (!ready) {
        setSetupError(
          'Đã tải và bật plugin Kiro trong config.yaml, nhưng tiến trình hiện tại chưa nạp được thư viện động. Hãy khởi động lại ./onehub-proxy (bản build có CGO) rồi thử lại.',
        )
        return
      }
      setActivePlugin(ready)
      setChanged(true)
      toast(`Đã kích hoạt ${ready.metadata?.name || ready.id}`)
    } catch (e) {
      setSetupError(`Không thể cài đặt Kiro: ${errorText(e)}`)
    } finally {
      setInstalling(false)
    }
  }

  return (
    <Modal
      open
      title="Thêm tài khoản Kiro (AWS CodeWhisperer)"
      onClose={() => onClose(changed)}
      footer={
        <button type="button" className="btn" onClick={() => onClose(changed)}>
          Đóng
        </button>
      }
    >
      {checking ? (
        <p className="row gap">
          <Spinner /> Đang kiểm tra trạng thái tích hợp Kiro…
        </p>
      ) : !activePlugin ? (
        <div className="stack">
          <div className="alert info" style={{ marginBottom: 0 }}>
            <span>
              Kiro sử dụng plugin chính thức từ kho <b>CLIProxyAPI Plugin Store</b> để kết nối tới AWS CodeWhisperer (hỗ trợ các model Claude Sonnet/Opus, tự làm mới token và kiểm tra hạn mức).
            </span>
          </div>

          <div className="stack">
            {KIRO_PLUGIN_CHOICES.map((c) => {
              const local = installedList.find((p) => p.id === c.id && p.path)
              return (
                <label
                  key={c.id}
                  className="card tight"
                  style={{
                    marginBottom: 0,
                    cursor: 'pointer',
                    borderColor: choice === c.id ? 'var(--text)' : 'var(--border)',
                  }}
                >
                  <div className="row gap" style={{ alignItems: 'flex-start' }}>
                    <input
                      type="radio"
                      name="kiro-plugin"
                      checked={choice === c.id}
                      onChange={() => setChoice(c.id)}
                      style={{ marginTop: 3 }}
                    />
                    <div style={{ flex: 1 }}>
                      <div className="row gap-sm wrap">
                        <span className="strong">{c.label}</span>
                        {local && <Badge tone="blue">Đã tải sẵn</Badge>}
                      </div>
                      <div className="muted small" style={{ marginTop: 4 }}>
                        {c.desc}
                      </div>
                    </div>
                  </div>
                </label>
              )
            })}
          </div>

          {setupError && (
            <div className="alert err" style={{ marginBottom: 0 }}>
              {setupError}
            </div>
          )}

          <button type="button" className="btn primary block" disabled={installing} onClick={setupAndActivate}>
            {installing ? 'Đang tải và kích hoạt plugin Kiro…' : 'Cài đặt & Kích hoạt Kiro tự động'}
          </button>
        </div>
      ) : activePlugin.id === 'kiro4cpa' ? (
        <Kiro4CpaConnectPanel
          plugin={activePlugin}
          onSuccess={() => {
            setChanged(true)
          }}
        />
      ) : (
        <GenericKiroPluginPanel
          plugin={activePlugin}
          onSuccess={() => {
            setChanged(true)
          }}
        />
      )}
    </Modal>
  )
}

function Kiro4CpaConnectPanel({ plugin, onSuccess }: { plugin: InstalledPlugin; onSuccess: () => void }) {
  const toast = useToast()
  const oauthProvider = plugin.oauth_provider || 'kiro4cpa'
  const [method, setMethod] = useState<KiroAuthTab>('builder')
  const [session, setSession] = useState<OAuthStart | null>(null)
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState(false)
  const [err, setErr] = useState('')
  const [warn, setWarn] = useState('')

  // Builder ID / IdC device flow state
  const [device, setDevice] = useState<KiroDeviceStart | null>(null)
  const [idcStartUrl, setIdcStartUrl] = useState('')
  const [idcRegion, setIdcRegion] = useState('us-east-1')

  // Social PKCE state
  const [socialUrl, setSocialUrl] = useState('')
  const [socialCallback, setSocialCallback] = useState('')

  // Import credential state
  const [importKind, setImportKind] = useState<'social' | 'idc' | 'api_key'>('social')
  const [refreshToken, setRefreshToken] = useState('')
  const [clientId, setClientId] = useState('')
  const [clientSecret, setClientSecret] = useState('')
  const [region, setRegion] = useState('us-east-1')
  const [kiroApiKey, setKiroApiKey] = useState('')
  const tokenFileRef = useRef<HTMLInputElement>(null)

  const stateRef = useRef('')
  const doneRef = useRef(false)
  const pollTimerRef = useRef<number | undefined>(undefined)

  const createFreshSession = async (): Promise<OAuthStart> => {
    if (stateRef.current && !doneRef.current) {
      cancelOAuth(stateRef.current)
    }
    window.clearTimeout(pollTimerRef.current)
    const s = await startOAuth(oauthProvider)
    stateRef.current = s.state
    setSession(s)
    return s
  }

  const startPollingStatus = (state: string) => {
    window.clearTimeout(pollTimerRef.current)
    const poll = async () => {
      try {
        const res = await oauthStatus(state)
        if (stateRef.current !== state) return
        if (res.status === 'ok') {
          doneRef.current = true
          setDone(true)
          setBusy(false)
          toast('Đã thêm tài khoản Kiro thành công!')
          onSuccess()
          return
        }
        if (res.status === 'error') {
          doneRef.current = true
          setBusy(false)
          setErr(res.error ?? 'Xác thực Kiro thất bại')
          return
        }
      } catch {
        /* transient error: continue polling */
      }
      pollTimerRef.current = window.setTimeout(poll, 2000)
    }
    pollTimerRef.current = window.setTimeout(poll, 2000)
  }

  useEffect(() => {
    return () => {
      window.clearTimeout(pollTimerRef.current)
      if (stateRef.current && !doneRef.current) cancelOAuth(stateRef.current)
    }
  }, [])

  const switchMethod = (next: KiroAuthTab) => {
    setMethod(next)
    setErr('')
    setWarn('')
    setDevice(null)
    setSocialUrl('')
    setBusy(false)
  }

  const handleStartBuilderOrIdc = async (kind: 'builder' | 'idc') => {
    setErr('')
    setWarn('')
    setBusy(true)
    try {
      const s = await createFreshSession()
      const d = await kiroStartDevice(s.state, kind, kind === 'idc' ? idcStartUrl.trim() : '', kind === 'idc' ? idcRegion.trim() || 'us-east-1' : 'us-east-1')
      setDevice(d)
      window.open(d.verificationUri, '_blank', 'noopener')
      startPollingStatus(s.state)
    } catch (e) {
      setBusy(false)
      setErr(errorText(e))
    }
  }

  const handleStartSocial = async () => {
    setErr('')
    setWarn('')
    setBusy(true)
    try {
      const s = await createFreshSession()
      const soc = await kiroStartSocial(s.state)
      setSocialUrl(soc.url)
      window.open(soc.url, '_blank', 'noopener')
      startPollingStatus(s.state)
    } catch (e) {
      setBusy(false)
      setErr(errorText(e))
    }
  }

  const handleCompleteSocial = async () => {
    if (!session?.state || !socialCallback.trim()) return
    setErr('')
    setBusy(true)
    try {
      await kiroCompleteSocial(session.state, socialCallback.trim())
      setSocialCallback('')
      toast('Đã gửi callback Kiro, đang lưu tài khoản…')
    } catch (e) {
      setBusy(false)
      setErr(errorText(e))
    }
  }

  const onPickKiroJsonFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    setErr('')
    try {
      const raw = JSON.parse(await file.text())
      const rt = raw.refreshToken ?? raw.refresh_token ?? ''
      const cid = raw.clientId ?? raw.client_id ?? ''
      const csec = raw.clientSecret ?? raw.client_secret ?? ''
      const reg = raw.region ?? raw.authRegion ?? 'us-east-1'
      const apiKey = raw.kiroApiKey ?? raw.apiKey ?? raw.api_key ?? ''
      if (apiKey) {
        setImportKind('api_key')
        setKiroApiKey(String(apiKey))
      } else if (cid && csec) {
        setImportKind('idc')
        setRefreshToken(String(rt))
        setClientId(String(cid))
        setClientSecret(String(csec))
        setRegion(String(reg))
      } else if (rt) {
        setImportKind('social')
        setRefreshToken(String(rt))
        setRegion(String(reg))
      } else {
        setErr('Không tìm thấy refreshToken hoặc clientId/clientSecret hợp lệ trong file JSON.')
        return
      }
      toast(`Đã đọc thông tin từ ${file.name}`)
    } catch (errParse) {
      setErr(`File JSON không hợp lệ: ${errorText(errParse)}`)
    }
  }

  const handleImport = async () => {
    setErr('')
    setWarn('')
    setBusy(true)
    try {
      const s = await createFreshSession()
      const res = await kiroImportCredential({
        state: s.state,
        method: importKind,
        refreshToken: refreshToken.trim(),
        clientId: clientId.trim(),
        clientSecret: clientSecret.trim(),
        region: region.trim() || 'us-east-1',
        kiroApiKey: kiroApiKey.trim(),
      })
      if (res.warning) setWarn(res.warning)
      startPollingStatus(s.state)
    } catch (e) {
      setBusy(false)
      setErr(errorText(e))
    }
  }

  const openStandaloneConnectPage = async () => {
    setErr('')
    try {
      const s = session ?? (await createFreshSession())
      window.open(s.url, '_blank', 'noopener')
      startPollingStatus(s.state)
    } catch (e) {
      setErr(errorText(e))
    }
  }

  if (done) {
    return (
      <div className="stack">
        <div className="alert ok" style={{ marginBottom: 0 }}>
          Đăng nhập Kiro thành công! Tài khoản đã được lưu vào thư mục OAuth và sẵn sàng phục vụ model.
        </div>
        {warn && (
          <div className="alert warn" style={{ marginBottom: 0 }}>
            {warn}
          </div>
        )}
        <button
          type="button"
          className="btn"
          onClick={() => {
            doneRef.current = false
            stateRef.current = ''
            setDone(false)
            setDevice(null)
            setSocialUrl('')
          }}
        >
          + Thêm một tài khoản Kiro khác
        </button>
      </div>
    )
  }

  return (
    <div className="stack">
      <Segmented
        size="sm"
        value={method}
        onChange={switchMethod}
        options={[
          { value: 'builder', label: 'AWS Builder ID' },
          { value: 'social', label: 'Google / GitHub' },
          { value: 'import', label: 'Nhập Token / .json' },
          { value: 'idc', label: 'AWS IdC (SSO)' },
        ]}
      />

      {method === 'builder' && (
        <div className="stack">
          <p className="muted small" style={{ margin: 0 }}>
            Đăng nhập bằng tài khoản <b>AWS Builder ID</b> miễn phí hoặc trả phí qua mã xác nhận thiết bị (không cần cấu hình callback).
          </p>
          {!device ? (
            <button type="button" className="btn primary" disabled={busy} onClick={() => handleStartBuilderOrIdc('builder')}>
              {busy ? 'Đang khởi tạo mã thiết bị AWS…' : 'Bắt đầu đăng nhập AWS Builder ID'}
            </button>
          ) : (
            <div className="stack">
              <div className="device-code">
                <span>
                  Mã xác nhận AWS: <b className="mono">{device.userCode}</b>
                </span>
                <CopyButton value={device.userCode} />
              </div>
              <div className="row gap wrap">
                <a className="btn primary" href={device.verificationUri} target="_blank" rel="noreferrer">
                  <span>Mở trang xác nhận AWS</span>
                  <IconArrowUpRight size={13} />
                </a>
                <span className="muted small row gap">
                  <Spinner /> Đang chờ bạn bấm Allow trên trang AWS…
                </span>
              </div>
            </div>
          )}
        </div>
      )}

      {method === 'social' && (
        <div className="stack">
          <p className="muted small" style={{ margin: 0 }}>
            Đăng nhập Kiro bằng tài khoản <b>Google</b> hoặc <b>GitHub</b>. Sau khi xác thực trên trình duyệt, chép đường dẫn chuyển hướng (dạng <code>kiro://…</code> hoặc <code>http://127.0.0.1…</code>) dán vào ô bên dưới.
          </p>
          <div className="row gap wrap">
            <button type="button" className="btn primary" onClick={handleStartSocial}>
              <span>{socialUrl ? 'Mở lại trang Google / GitHub' : '1. Mở trang đăng nhập Kiro'}</span>
              <IconArrowUpRight size={13} />
            </button>
          </div>
          {socialUrl && (
            <div className="stack">
              <label className="field">
                <span>2. Dán URL callback nhận được sau khi đăng nhập</span>
                <input
                  className="input mono"
                  placeholder="kiro://kiro.kiroAgent/authenticate-success?code=...&state=..."
                  value={socialCallback}
                  onChange={(e) => setSocialCallback(e.target.value)}
                />
              </label>
              <button type="button" className="btn primary" disabled={!socialCallback.trim() || busy} onClick={handleCompleteSocial}>
                {busy ? 'Đang đổi token…' : 'Hoàn tất kết nối'}
              </button>
            </div>
          )}
        </div>
      )}

      {method === 'import' && (
        <div className="stack">
          <div className="row between wrap gap">
            <span className="muted small">
              Nhập nhanh từ Kiro IDE (<code>~/.kiro/kiro-auth-token.json</code>) hoặc dán trực tiếp Refresh Token.
            </span>
            <button type="button" className="btn sm" onClick={() => tokenFileRef.current?.click()}>
              <IconUpload size={13} />
              <span>Đọc file .json từ Kiro IDE</span>
            </button>
            <input ref={tokenFileRef} type="file" accept=".json,application/json" hidden onChange={onPickKiroJsonFile} />
          </div>

          <Segmented
            size="sm"
            value={importKind}
            onChange={setImportKind}
            options={[
              { value: 'social', label: 'Social Refresh Token' },
              { value: 'idc', label: 'Builder ID / IdC Token' },
              { value: 'api_key', label: 'Kiro API Key' },
            ]}
          />

          {importKind === 'api_key' ? (
            <label className="field">
              <span>Kiro API Key</span>
              <input
                className="input mono"
                type="password"
                placeholder="Nhập Kiro API Key…"
                value={kiroApiKey}
                onChange={(e) => setKiroApiKey(e.target.value)}
              />
            </label>
          ) : (
            <>
              <label className="field">
                <span>Refresh Token</span>
                <textarea
                  className="input mono"
                  rows={3}
                  placeholder="aorAAAAAG..."
                  value={refreshToken}
                  onChange={(e) => setRefreshToken(e.target.value)}
                />
              </label>
              {importKind === 'idc' && (
                <div className="grid two" style={{ marginBottom: 0 }}>
                  <label className="field">
                    <span>OIDC Client ID</span>
                    <input className="input mono" value={clientId} onChange={(e) => setClientId(e.target.value)} />
                  </label>
                  <label className="field">
                    <span>OIDC Client Secret</span>
                    <input
                      className="input mono"
                      type="password"
                      value={clientSecret}
                      onChange={(e) => setClientSecret(e.target.value)}
                    />
                  </label>
                </div>
              )}
              <label className="field">
                <span>AWS Region</span>
                <input className="input mono" value={region} onChange={(e) => setRegion(e.target.value)} placeholder="us-east-1" />
              </label>
            </>
          )}

          <button
            type="button"
            className="btn primary"
            disabled={
              busy ||
              (importKind === 'api_key'
                ? !kiroApiKey.trim()
                : importKind === 'idc'
                  ? !refreshToken.trim() || !clientId.trim() || !clientSecret.trim()
                  : !refreshToken.trim())
            }
            onClick={handleImport}
          >
            {busy ? 'Đang xác thực & nhập tài khoản…' : 'Nhập tài khoản Kiro'}
          </button>
        </div>
      )}

      {method === 'idc' && (
        <div className="stack">
          <p className="muted small" style={{ margin: 0 }}>
            Dành cho tài khoản doanh nghiệp <b>AWS IAM Identity Center (SSO)</b>.
          </p>
          <label className="field">
            <span>AWS Start URL</span>
            <input
              className="input mono"
              placeholder="https://d-xxxxxxxxxx.awsapps.com/start"
              value={idcStartUrl}
              onChange={(e) => setIdcStartUrl(e.target.value)}
            />
          </label>
          <label className="field">
            <span>AWS SSO Region</span>
            <input
              className="input mono"
              placeholder="us-east-1"
              value={idcRegion}
              onChange={(e) => setIdcRegion(e.target.value)}
            />
          </label>
          {!device ? (
            <button
              type="button"
              className="btn primary"
              disabled={busy || !idcStartUrl.trim()}
              onClick={() => handleStartBuilderOrIdc('idc')}
            >
              {busy ? 'Đang khởi tạo…' : 'Lấy mã xác nhận IAM Identity Center'}
            </button>
          ) : (
            <div className="stack">
              <div className="device-code">
                <span>
                  Mã xác nhận: <b className="mono">{device.userCode}</b>
                </span>
                <CopyButton value={device.userCode} />
              </div>
              <a className="btn primary" href={device.verificationUri} target="_blank" rel="noreferrer">
                <span>Mở cổng AWS SSO</span>
                <IconArrowUpRight size={13} />
              </a>
            </div>
          )}
        </div>
      )}

      {err && (
        <div className="alert err" style={{ marginBottom: 0 }}>
          {err}
        </div>
      )}

      <div className="row between wrap gap" style={{ borderTop: '1px solid var(--border)', paddingTop: 10 }}>
        <span className="xs muted">Plugin đang dùng: {plugin.id}</span>
        <button type="button" className="btn sm ghost" onClick={openStandaloneConnectPage}>
          <span>Mở trang Kiro độc lập</span>
          <IconArrowUpRight size={12} />
        </button>
      </div>
    </div>
  )
}

function GenericKiroPluginPanel({ plugin, onSuccess }: { plugin: InstalledPlugin; onSuccess: () => void }) {
  const toast = useToast()
  const provider = plugin.oauth_provider || 'kiro'
  const [start, setStart] = useState<OAuthStart | null>(null)
  const [phase, setPhase] = useState<'starting' | 'waiting' | 'ok' | 'error'>('starting')
  const [message, setMessage] = useState('')
  const stateRef = useRef('')
  const doneRef = useRef(false)

  useEffect(() => {
    let timer: number | undefined
    let alive = true
    startOAuth(provider)
      .then((r) => {
        if (!alive) return
        setStart(r)
        stateRef.current = r.state
        setPhase('waiting')
        window.open(r.url, '_blank', 'noopener')
        const poll = async () => {
          try {
            const s = await oauthStatus(r.state)
            if (!alive) return
            if (s.status === 'ok') {
              doneRef.current = true
              setPhase('ok')
              toast('Đã thêm tài khoản Kiro!')
              onSuccess()
              return
            }
            if (s.status === 'error') {
              doneRef.current = true
              setPhase('error')
              setMessage(s.error ?? 'Đăng nhập Kiro thất bại')
              return
            }
          } catch {
            /* keep polling */
          }
          timer = window.setTimeout(poll, 2000)
        }
        timer = window.setTimeout(poll, 2000)
      })
      .catch((e) => {
        if (!alive) return
        setPhase('error')
        setMessage(errorText(e))
      })
    return () => {
      alive = false
      window.clearTimeout(timer)
      if (stateRef.current && !doneRef.current) cancelOAuth(stateRef.current)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [provider])

  return (
    <div className="stack">
      {phase === 'starting' && (
        <p className="row gap">
          <Spinner /> Đang khởi tạo trang đăng nhập Kiro ({plugin.id})…
        </p>
      )}
      {phase === 'waiting' && start && (
        <div className="stack">
          <p style={{ margin: 0 }}>
            Trang đăng nhập Kiro đã được mở trong tab mới (đã tự động đồng bộ Management Key). Nếu trình duyệt chặn popup, bấm vào nút bên dưới:
          </p>
          <a className="btn primary" href={start.url} target="_blank" rel="noreferrer">
            <span>Mở trang đăng nhập Kiro</span>
            <IconArrowUpRight size={13} />
          </a>
          <p className="muted small row gap" style={{ margin: 0 }}>
            <Spinner /> Đang chờ hoàn tất đăng nhập trên trang Kiro…
          </p>
        </div>
      )}
      {phase === 'ok' && <div className="alert ok">Đã thêm tài khoản Kiro thành công!</div>}
      {phase === 'error' && <div className="alert err">{message}</div>}
    </div>
  )
}

function LoginFlow({
  provider,
  providers,
  onClose,
}: {
  provider: string
  providers: ProviderOption[]
  onClose: (changed: boolean) => void
}) {
  const toast = useToast()
  const meta = providers.find((p) => p.id === provider)
  const [start, setStart] = useState<OAuthStart | null>(null)
  const [phase, setPhase] = useState<'starting' | 'waiting' | 'ok' | 'error'>('starting')
  const [message, setMessage] = useState('')
  const [callback, setCallback] = useState('')
  const stateRef = useRef('')
  const doneRef = useRef(false)

  useEffect(() => {
    let timer: number | undefined
    let alive = true
    startOAuth(provider)
      .then((r) => {
        if (!alive) return
        setStart(r)
        stateRef.current = r.state
        setPhase('waiting')
        window.open(r.url, '_blank', 'noopener')
        const poll = async () => {
          try {
            const s = await oauthStatus(r.state)
            if (!alive) return
            if (s.status === 'ok') {
              doneRef.current = true
              setPhase('ok')
              toast(`Đã thêm tài khoản ${meta?.name ?? provider}`)
              return
            }
            if (s.status === 'error') {
              doneRef.current = true
              setPhase('error')
              setMessage(s.error ?? 'Đăng nhập thất bại')
              return
            }
          } catch {
            /* transient error: keep polling */
          }
          timer = window.setTimeout(poll, 2000)
        }
        timer = window.setTimeout(poll, 2000)
      })
      .catch((e) => {
        if (!alive) return
        setPhase('error')
        setMessage(errorText(e))
      })
    return () => {
      alive = false
      window.clearTimeout(timer)
      if (stateRef.current && !doneRef.current) cancelOAuth(stateRef.current)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [provider])

  const sendCallback = async () => {
    try {
      await submitOAuthCallback(provider, callback.trim())
      toast('Đã gửi callback, đang chờ xác nhận…')
      setCallback('')
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  return (
    <Modal
      open
      title={`Đăng nhập ${meta?.name ?? provider}`}
      onClose={() => onClose(phase === 'ok')}
      footer={
        <button type="button" className={`btn ${phase === 'ok' ? 'primary' : ''}`} onClick={() => onClose(phase === 'ok')}>
          {phase === 'ok' ? 'Xong' : 'Đóng'}
        </button>
      }
    >
      {phase === 'starting' && (
        <p className="row gap">
          <Spinner /> Đang tạo phiên đăng nhập…
        </p>
      )}
      {phase === 'waiting' && start && (
        <div className="stack">
          <p>
            Một tab mới đã mở để bạn đăng nhập. Nếu tab không mở, bấm{' '}
            <a href={start.url} target="_blank" rel="noreferrer">
              vào đây
            </a>
            .
          </p>
          {start.user_code && (
            <div className="device-code">
              <span>
                Mã xác nhận: <b className="mono">{start.user_code}</b>
              </span>
              <CopyButton value={start.user_code} />
            </div>
          )}
          <p className="muted small row gap">
            <Spinner /> Đang chờ bạn hoàn tất đăng nhập…
          </p>
          {start.flow !== 'device' && (
            <details>
              <summary>Server chạy trên máy khác (VPS)?</summary>
              <p className="small muted">
                Sau khi đăng nhập, trình duyệt sẽ chuyển tới địa chỉ <code>http://localhost:…/callback?code=…</code>. Hãy chép toàn bộ URL trên thanh địa chỉ và dán vào đây.
              </p>
              <div className="row gap">
                <input
                  className="input grow"
                  placeholder="http://localhost:54545/callback?code=...&state=..."
                  value={callback}
                  onChange={(e) => setCallback(e.target.value)}
                />
                <button type="button" className="btn primary" disabled={!callback.trim()} onClick={sendCallback}>
                  Gửi
                </button>
              </div>
            </details>
          )}
        </div>
      )}
      {phase === 'ok' && <div className="alert ok">Đăng nhập thành công! Tài khoản đã được thêm vào danh sách.</div>}
      {phase === 'error' && <div className="alert err">{message}</div>}
    </Modal>
  )
}
