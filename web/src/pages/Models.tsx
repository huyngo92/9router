import { useEffect, useMemo, useRef, useState } from 'react'
import {
  ModelHealth,
  ModelInfo,
  ModelProvider,
  ModelTestResult,
  ModelsHealthSnapshot,
  errorText,
  fmtAgo,
  fmtNum,
  getModelsHealth,
  listModelProviders,
  pruneUnhealthyModels,
  scanModelsHealth,
  setModelBlocked,
  stopModelsHealthScan,
  syncAutoCombos,
  testModel,
} from '../api'
import { AlertCard } from '../AccountAlerts'
import { IconActivity, IconEye, IconEyeOff, IconPlay, IconRefresh, IconSpark, IconTrash, IconZap } from '../icons'
import { TIERS, isChatModel, providerLabel, suggest, tierOf } from '../suggest'
import { Badge, Card, CopyButton, Empty, Modal, PageHeader, SearchField, Segmented, Spinner, useLoad, useToast } from '../ui'

const RESULTS_KEY = 'onehub.modelTests'
const PREVIEW = 8
const CONCURRENCY = 2

type ScopeMode = 'chat' | 'all' | 'blocked'
type Results = Record<string, ModelTestResult> // key: provider|model

const resultKey = (provider: string, model: string) => `${provider}|${model}`

function loadResults(): Results {
  try {
    return JSON.parse(localStorage.getItem(RESULTS_KEY) ?? '{}')
  } catch {
    return {}
  }
}

function saveResults(r: Results) {
  try {
    localStorage.setItem(RESULTS_KEY, JSON.stringify(r))
  } catch {
    /* storage unavailable */
  }
}

const fmtCtx = (n?: number) => (n ? (n >= 1_000_000 ? `${+(n / 1_000_000).toFixed(1)}M` : `${Math.round(n / 1000)}K`) : '—')

// Merge server-persisted SQLite health with local browser test cache (newest wins).
function effectiveTestResult(m: ModelInfo, local?: ModelTestResult): ModelTestResult | undefined {
  const h = m.health
  if (!h && !local) return undefined
  const hTime = h?.checked_at ? new Date(h.checked_at).getTime() : 0
  const lTime = local?.at ?? 0
  if (h && hTime >= lTime) {
    return {
      ok: h.ok && !h.blocked,
      model: m.id,
      provider: h.provider,
      latency_ms: h.latency_ms ?? 0,
      status: h.status,
      error: h.blocked && !h.error ? 'Đã loại khỏi danh sách gọi' : h.error,
      reply: h.reply,
      blocked: h.blocked,
      at: hTime || undefined,
      source: h.auth_index,
    }
  }
  return local ? { ...local, blocked: h?.blocked ?? local.blocked } : undefined
}

export default function Models() {
  const toast = useToast()
  const { data, loading, error, reload } = useLoad(listModelProviders)
  const [healthSnap, setHealthSnap] = useState<ModelsHealthSnapshot | null>(null)
  const [results, setResults] = useState<Results>(loadResults)
  const [running, setRunning] = useState<Record<string, boolean>>({})
  const [q, setQ] = useState('')
  const [scope, setScope] = useState<ScopeMode>('chat')
  const [hideBlocked, setHideBlocked] = useState(true)
  const [providerFilter, setProviderFilter] = useState('')
  const [confirmBatch, setConfirmBatch] = useState<{ provider: string; models: string[]; authIndex: string } | null>(null)
  const [confirmPrune, setConfirmPrune] = useState(false)
  const [actionBusy, setActionBusy] = useState(false)
  const cancelRef = useRef<Record<string, boolean>>({})

  useEffect(() => saveResults(results), [results])

  const refreshHealth = async () => {
    try {
      const snap = await getModelsHealth()
      setHealthSnap(snap)
      return snap
    } catch {
      return null
    }
  }

  useEffect(() => {
    refreshHealth()
  }, [])

  // Poll live progress while a server-side background health scan is running.
  useEffect(() => {
    if (!healthSnap?.running) return
    const timer = window.setInterval(async () => {
      const snap = await refreshHealth()
      if (snap && !snap.running) {
        reload()
        toast(`Quét xong: ${snap.scan_healthy} model chạy tốt, ${snap.scan_blocked} model lỗi đã loại bỏ`, snap.scan_unhealthy > 0 && snap.scan_healthy === 0 ? 'err' : 'ok')
      }
    }, 1500)
    return () => window.clearInterval(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [healthSnap?.running])

  const reloadAll = () => {
    reload()
    refreshHealth()
  }

  const runServerScan = async (syncCombos: boolean) => {
    setActionBusy(true)
    try {
      const snap = await scanModelsHealth({
        provider: providerFilter || undefined,
        chat_only: scope !== 'all',
        sync_combos: syncCombos,
      })
      setHealthSnap(snap)
      if (!snap.running) {
        reload()
        toast(
          syncCombos
            ? `Đã quét (${snap.scan_healthy} chạy tốt, ${snap.scan_blocked} đã loại) & cập nhật Auto-Combo`
            : `Đã quét (${snap.scan_healthy} chạy tốt, ${snap.scan_blocked} đã loại khỏi /v1/models)`,
        )
      } else {
        toast(`Đang quét ${snap.scan_total} model trên nền máy chủ…`)
      }
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setActionBusy(false)
    }
  }

  const handleStopScan = async () => {
    try {
      setHealthSnap(await stopModelsHealthScan())
      reload()
      toast('Đã dừng quét')
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const handleAutoCombo = async () => {
    setActionBusy(true)
    try {
      const res = await syncAutoCombos({ interleave_providers: true, create_tier_combos: true })
      const names = res.summary.combos_generated
      if (names.length === 0) {
        toast('Chưa có model chạy được để tạo Combo. Hãy bật tài khoản hoặc thêm API key trước.', 'err')
      } else {
        toast(`Đã tạo ${names.length} Combo đa Provider (${names.join(', ')}) từ ${res.summary.working_models} model sống!`)
      }
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setActionBusy(false)
    }
  }

  const handleToggleBlock = async (provider: string, model: string, blocked: boolean) => {
    try {
      setHealthSnap(await setModelBlocked({ provider, model, blocked }))
      reload()
      toast(blocked ? `Đã loại ${model} khỏi danh sách gọi` : `Đã khôi phục ${model}`)
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const handleUnblockAll = async () => {
    setActionBusy(true)
    try {
      setHealthSnap(await setModelBlocked({ unblock_all: true }))
      reload()
      toast('Đã khôi phục toàn bộ model bị loại')
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setActionBusy(false)
    }
  }

  const handlePruneConfig = async () => {
    setActionBusy(true)
    try {
      const res = await pruneUnhealthyModels()
      setConfirmPrune(false)
      reloadAll()
      toast(
        `Đã dọn cấu hình: xoá ${res.removed_api_models} model API lỗi, tắt ${res.disabled_groups} nhóm chết, thêm ${res.added_exclusions} mục loại trừ OAuth`,
      )
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setActionBusy(false)
    }
  }

  const runTests = async (provider: string, models: string[], authIndex: string) => {
    const keyOf = (m: string) => resultKey(provider, m)
    setRunning((r) => ({ ...r, ...Object.fromEntries(models.map((m) => [keyOf(m), true])) }))
    cancelRef.current[provider] = false
    const queue = [...models]
    let ok = 0
    let fail = 0
    const worker = async () => {
      while (queue.length && !cancelRef.current[provider]) {
        const m = queue.shift()!
        const res = { ...(await testModel(m, authIndex, provider)), at: Date.now(), source: authIndex }
        if (res.ok) ok++
        else fail++
        setResults((r) => ({ ...r, [keyOf(m)]: res }))
        setRunning((r) => {
          const next = { ...r }
          delete next[keyOf(m)]
          return next
        })
      }
    }
    await Promise.all(Array.from({ length: Math.min(CONCURRENCY, models.length) }, worker))
    setRunning((r) => Object.fromEntries(Object.entries(r).filter(([k]) => !k.startsWith(`${provider}|`))))
    reloadAll()
    if (models.length > 1) toast(`${providerLabel(provider)}: ${ok} chạy được, ${fail} lỗi (đã tự ẩn khỏi /v1/models)`, fail && !ok ? 'err' : 'ok')
  }

  const providers = data ?? []
  const shownProviders = providers.filter((p) => !providerFilter || p.provider === providerFilter)
  const totalModels = providers.reduce((s, p) => s + (p.models?.length ?? 0), 0)
  const blockedCount = useMemo(() => {
    let n = 0
    for (const p of providers) {
      for (const m of p.models ?? []) {
        if (m.health?.blocked) n++
      }
    }
    return Math.max(n, healthSnap?.total_blocked ?? 0)
  }, [providers, healthSnap])

  const healthyCount = healthSnap?.total_healthy ?? 0

  return (
    <>
      <PageHeader
        title="Model"
        desc="Tự động kiểm tra model sống/chết, loại bỏ model không gọi được khỏi /v1/models và tạo Combo xoay vòng đa Provider."
        controls={
          <>
            <Segmented
              value={scope}
              onChange={setScope}
              options={[
                { value: 'chat', label: 'Chỉ chat' },
                { value: 'all', label: 'Tất cả', count: totalModels },
                ...(blockedCount > 0 ? [{ value: 'blocked' as ScopeMode, label: 'Đã loại (lỗi)', count: blockedCount }] : []),
              ]}
            />
            {providers.length > 1 && (
              <Segmented
                value={providerFilter}
                onChange={setProviderFilter}
                options={[
                  { value: '', label: 'Mọi nguồn' },
                  ...providers.map((p) => ({ value: p.provider, label: providerLabel(p.provider), count: p.models?.length ?? 0 })),
                ]}
              />
            )}
            <SearchField value={q} onChange={setQ} placeholder={`Tìm trong ${totalModels} model…`} />
          </>
        }
        actions={
          <>
            {healthSnap?.running ? (
              <button type="button" className="btn" onClick={handleStopScan}>
                <Spinner />
                <span>
                  Đang quét {healthSnap.scan_completed}/{healthSnap.scan_total} · Dừng
                </span>
              </button>
            ) : (
              <button
                type="button"
                className="btn primary"
                disabled={actionBusy || totalModels === 0}
                onClick={() => runServerScan(true)}
                title="Kiểm tra toàn bộ model, tự ẩn model chết khỏi /v1/models và cập nhật Combo xoay vòng"
              >
                <IconActivity size={14} />
                <span>Quét lỗi & Tự tạo Combo</span>
              </button>
            )}
            <button
              type="button"
              className="btn"
              disabled={actionBusy || totalModels === 0}
              onClick={handleAutoCombo}
              title="Tạo ngay các Combo auto-roll, auto-smart, auto-strong/balanced/fast ghép nhiều provider"
            >
              <IconZap size={14} />
              <span>Tự tạo Combo</span>
            </button>
            <button type="button" className="btn" onClick={reloadAll}>
              <IconRefresh size={14} />
              <span>Làm mới</span>
            </button>
          </>
        }
      />

      {/* Health Guard Status Bar */}
      {(totalModels > 0 || blockedCount > 0 || healthSnap?.running) && (
        <Card className="tight">
          <div className="row between wrap gap">
            <div className="row gap-sm wrap">
              <Badge tone="green" dot>
                {healthyCount} model đã xác thực chạy tốt
              </Badge>
              {blockedCount > 0 && (
                <Badge tone="red" dot>
                  {blockedCount} model lỗi đã loại khỏi /v1/models
                </Badge>
              )}
              {healthSnap?.finished_at && !healthSnap.running && (
                <span className="xs muted">Quét gần nhất: {fmtAgo(healthSnap.finished_at)}</span>
              )}
            </div>
            <div className="row gap-sm wrap">
              {blockedCount > 0 && scope !== 'blocked' && (
                <label className="check xs">
                  <input type="checkbox" checked={hideBlocked} onChange={(e) => setHideBlocked(e.target.checked)} />
                  <span>Ẩn model lỗi trên bảng</span>
                </label>
              )}
              {blockedCount > 0 && (
                <>
                  <button type="button" className="btn sm ghost" disabled={actionBusy} onClick={handleUnblockAll}>
                    Khôi phục tất cả
                  </button>
                  <button type="button" className="btn sm ghost danger" disabled={actionBusy} onClick={() => setConfirmPrune(true)}>
                    <IconTrash size={13} />
                    <span>Dọn khỏi config.yaml</span>
                  </button>
                </>
              )}
              <a href="#/optimizer" className="btn sm ghost">
                <IconSpark size={13} />
                <span>Cấu hình Quét định kỳ & Ghép Provider</span>
              </a>
            </div>
          </div>
        </Card>
      )}

      {loading && !data ? (
        <Spinner />
      ) : error ? (
        <div className="alert err">{error}</div>
      ) : providers.length === 0 ? (
        <Card>
          <Empty>
            Chưa có nhà cung cấp nào. Thêm tài khoản ở <a href="#/accounts">Tài khoản OAuth</a> hoặc khoá ở <a href="#/providers">API key nguồn</a>.
          </Empty>
        </Card>
      ) : (
        shownProviders.map((p) => (
          <ProviderCard
            key={p.provider}
            p={p}
            q={q}
            scope={scope}
            hideBlocked={hideBlocked}
            results={results}
            running={running}
            onTest={(models, authIndex) => {
              if (models.length > 3) setConfirmBatch({ provider: p.provider, models, authIndex })
              else runTests(p.provider, models, authIndex)
            }}
            onToggleBlock={(model, blocked) => handleToggleBlock(p.provider, model, blocked)}
            onCancel={() => {
              cancelRef.current[p.provider] = true
            }}
            onClear={() => setResults((r) => Object.fromEntries(Object.entries(r).filter(([k]) => !k.startsWith(`${p.provider}|`))))}
            onAlertChanged={reloadAll}
          />
        ))
      )}

      <Modal
        open={!!confirmBatch}
        title="Kiểm tra hàng loạt?"
        onClose={() => setConfirmBatch(null)}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setConfirmBatch(null)}>
              Huỷ
            </button>
            <button
              type="button"
              className="btn primary"
              onClick={() => {
                if (!confirmBatch) return
                const b = confirmBatch
                setConfirmBatch(null)
                runTests(b.provider, b.models, b.authIndex)
              }}
            >
              Chạy kiểm tra
            </button>
          </>
        }
      >
        <p className="small muted">
          Sẽ gửi một request ngắn (tối đa 16 token) tới <b>{confirmBatch?.models.length}</b> model của{' '}
          <b>{confirmBatch ? providerLabel(confirmBatch.provider) : ''}</b>. Các model báo lỗi sẽ tự động được ẩn khỏi <code>/v1/models</code> và bộ định tuyến Combo.
        </p>
      </Modal>

      <Modal
        open={confirmPrune}
        title="Dọn hẳn các model lỗi khỏi config.yaml?"
        onClose={() => setConfirmPrune(false)}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setConfirmPrune(false)}>
              Huỷ
            </button>
            <button type="button" className="btn danger-solid" disabled={actionBusy} onClick={handlePruneConfig}>
              {actionBusy ? 'Đang dọn…' : 'Xoá khỏi config.yaml'}
            </button>
          </>
        }
      >
        <p className="small muted">
          Hiện tại các model lỗi đã được ONEhub tự động ẩn khỏi <code>/v1/models</code> và Combo. Nếu chọn dọn hẳn, ONEhub sẽ xoá luôn các model lỗi khỏi danh sách{' '}
          <code>api-keys</code> và thêm vào <code>oauth.excluded-models</code> trong <code>config.yaml</code>.
        </p>
      </Modal>
    </>
  )
}

function ProviderCard({
  p,
  q,
  scope,
  hideBlocked,
  results,
  running,
  onTest,
  onToggleBlock,
  onCancel,
  onClear,
  onAlertChanged,
}: {
  p: ModelProvider
  q: string
  scope: ScopeMode
  hideBlocked: boolean
  results: Results
  running: Record<string, boolean>
  onTest: (models: string[], authIndex: string) => void
  onToggleBlock: (model: string, blocked: boolean) => void
  onCancel: () => void
  onClear: () => void
  onAlertChanged: () => void
}) {
  const models = p.models ?? []
  const sources = p.sources ?? []
  const activeSources = sources.filter((s) => !s.disabled)
  const [source, setSource] = useState('')
  const [expanded, setExpanded] = useState(false)
  const busy = Object.keys(running).some((k) => k.startsWith(`${p.provider}|`))

  const res = (m: ModelInfo) => effectiveTestResult(m, results[resultKey(p.provider, m.id)])
  const byModel = useMemo(
    () => Object.fromEntries(models.map((m) => [m.id, effectiveTestResult(m, results[resultKey(p.provider, m.id)])])),
    [models, results, p.provider],
  )
  const picks = useMemo(() => suggest(models.filter((m) => !m.health?.blocked), byModel), [models, byModel])

  const needle = q.trim().toLowerCase()
  const onlyChat = scope === 'chat'
  const onlyBlocked = scope === 'blocked'
  const blockedHere = models.filter((m) => m.health?.blocked).length

  const list = models.filter((m) => {
    const isBlocked = !!m.health?.blocked
    if (onlyBlocked && !isBlocked) return false
    if (!onlyBlocked && hideBlocked && isBlocked && !needle) return false
    if (onlyChat && !isChatModel(m.id)) return false
    if (needle && !`${m.id} ${m.display_name ?? ''}`.toLowerCase().includes(needle)) return false
    return true
  })

  const shown = expanded || needle || onlyBlocked ? list : list.slice(0, PREVIEW)
  const tested = models.filter((m) => res(m))
  const passed = tested.filter((m) => res(m)?.ok).length

  if ((needle || onlyBlocked) && list.length === 0) return null

  return (
    <Card
      title={providerLabel(p.provider)}
      subtitle={`${models.length - blockedHere}/${models.length} model sẵn sàng · ${activeSources.length} nguồn bật${
        tested.length ? ` · ${passed}/${tested.length} đạt` : ''
      }${blockedHere > 0 ? ` · ${blockedHere} đã loại` : ''}`}
      actions={
        <>
          <select className="input sm" value={source} onChange={(e) => setSource(e.target.value)} aria-label="Kiểm tra bằng nguồn">
            <option value="">Nguồn: tự động</option>
            {sources.map((s) => (
              <option key={s.auth_index} value={s.auth_index} disabled={s.disabled}>
                {s.kind === 'api_key' ? 'API key: ' : 'OAuth: '}
                {s.account || s.name}
                {s.disabled ? ' (đã tắt)' : ''}
              </option>
            ))}
          </select>
          {busy ? (
            <button type="button" className="btn sm" onClick={onCancel}>
              Dừng
            </button>
          ) : (
            <button type="button" className="btn sm primary" onClick={() => onTest(list.map((m) => m.id), source)} disabled={!list.length}>
              <IconPlay size={11} />
              <span>Kiểm tra {needle || onlyChat || onlyBlocked ? 'danh sách' : 'tất cả'}</span>
            </button>
          )}
          {tested.length > 0 && !busy && (
            <button type="button" className="btn sm ghost" onClick={onClear}>
              Xoá bộ nhớ tạm
            </button>
          )}
        </>
      }
    >
      {activeSources.length === 0 && <div className="alert warn">Mọi nguồn của nhà cung cấp này đang tắt — model sẽ không chạy được.</div>}
      {sources
        .filter((s) => s.alert)
        .map((s) => (
          <AlertCard
            key={s.auth_index}
            a={{ ...s.alert!, account: s.account, name: s.name, next_retry_after: s.next_retry_after }}
            onChanged={onAlertChanged}
          />
        ))}

      {!needle && !onlyBlocked && models.length > 0 && (
        <div className="suggest-grid">
          {TIERS.map((t) => {
            const m = picks[t.id]
            const r = m && res(m)
            return (
              <div key={t.id} className={`suggest ${m ? '' : 'empty'}`}>
                <div className="suggest-head">
                  <b>
                    <span className={`tier-dot ${t.id}`} />
                    {t.label}
                  </b>
                  <span className="muted xs">{t.hint}</span>
                </div>
                {m ? (
                  <>
                    <div className="row gap-sm wrap">
                      <code className="strong">{m.id}</code>
                      <CopyButton value={m.id} iconOnly />
                    </div>
                    <div className="muted xs">
                      {[m.context_length ? `${fmtCtx(m.context_length)} context` : '', m.thinking ? 'suy luận' : ''].filter(Boolean).join(' · ') || '—'}
                    </div>
                    <div className="row between gap-sm">
                      <TestStatus r={r} health={m.health} running={running[resultKey(p.provider, m.id)]} />
                      {!r?.ok && !running[resultKey(p.provider, m.id)] && (
                        <button type="button" className="btn sm ghost" onClick={() => onTest([m.id], source)}>
                          Kiểm tra
                        </button>
                      )}
                    </div>
                  </>
                ) : (
                  <span className="muted xs">Không có model phù hợp</span>
                )}
              </div>
            )
          })}
        </div>
      )}

      {list.length === 0 ? (
        <Empty>
          {models.length === 0 ? (
            <>
              Nguồn này hiện chưa công bố model nào. Hãy kiểm tra trạng thái đăng nhập tại <a href="#/accounts">Tài khoản OAuth</a> hoặc khai báo model tại{' '}
              <a href="#/providers">API key nguồn</a>.
            </>
          ) : blockedHere > 0 && hideBlocked ? (
            <>
              Tất cả {blockedHere} model của nguồn này đang bị loại do lỗi. Bỏ chọn <b>Ẩn model lỗi trên bảng</b> hoặc chuyển sang tab <b>Đã loại (lỗi)</b> để xem chi tiết.
            </>
          ) : (
            'Không có model chat nào khớp bộ lọc hiện tại (chuyển sang "Tất cả" để xem các model khác).'
          )}
        </Empty>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>Model</th>
                <th>Phân loại</th>
                <th className="num">Context</th>
                <th className="num">Nguồn</th>
                <th>Trạng thái</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {shown.map((m) => (
                <ModelRow
                  key={m.id}
                  m={m}
                  r={res(m)}
                  running={!!running[resultKey(p.provider, m.id)]}
                  total={sources.length}
                  onTest={() => onTest([m.id], source)}
                  onToggleBlock={(blocked) => onToggleBlock(m.id, blocked)}
                />
              ))}
            </tbody>
          </table>
          {list.length > shown.length && (
            <div className="more">
              <button type="button" className="btn sm ghost" onClick={() => setExpanded(true)}>
                Xem thêm {list.length - shown.length} model
              </button>
            </div>
          )}
        </div>
      )}
    </Card>
  )
}

function ModelRow({
  m,
  r,
  running,
  total,
  onTest,
  onToggleBlock,
}: {
  m: ModelInfo
  r?: ModelTestResult
  running: boolean
  total: number
  onTest: () => void
  onToggleBlock: (blocked: boolean) => void
}) {
  const tier = TIERS.find((t) => t.id === tierOf(m.id)) ?? TIERS[1]
  const isBlocked = !!m.health?.blocked
  return (
    <tr className={isBlocked ? 'dim' : ''}>
      <td>
        <div className="row gap-sm wrap">
          <code>{m.id}</code>
          <CopyButton value={m.id} iconOnly />
          {isBlocked && <Badge tone="red">Đã loại</Badge>}
        </div>
        {m.display_name && m.display_name !== m.id && <div className="muted xs">{m.display_name}</div>}
      </td>
      <td>
        <div className="row gap-sm wrap">
          {isChatModel(m.id) ? <span className={`tier ${tier.id}`}>{tier.label}</span> : <Badge>khác</Badge>}
          {m.thinking && <Badge>suy luận</Badge>}
        </div>
      </td>
      <td className="num mono xs muted">{fmtCtx(m.context_length)}</td>
      <td className="num xs muted">
        {(m.sources ?? []).length}/{total}
      </td>
      <td>
        <TestStatus r={r} health={m.health} running={running} />
      </td>
      <td className="actions">
        <button type="button" className="btn sm ghost" onClick={onTest} disabled={running}>
          {r ? 'Thử lại' : 'Kiểm tra'}
        </button>
        <button
          type="button"
          className="btn sm ghost icon-only"
          title={isBlocked ? 'Khôi phục model vào /v1/models' : 'Loại bỏ / ẩn model này khỏi /v1/models'}
          aria-label={isBlocked ? 'Khôi phục' : 'Loại bỏ'}
          onClick={() => onToggleBlock(!isBlocked)}
        >
          {isBlocked ? <IconEye size={13} /> : <IconEyeOff size={13} />}
        </button>
      </td>
    </tr>
  )
}

function TestStatus({ r, health, running }: { r?: ModelTestResult; health?: ModelHealth; running?: boolean }) {
  if (running)
    return (
      <span className="muted xs row gap-sm">
        <Spinner /> đang thử…
      </span>
    )
  if (!r && !health) return <span className="subtle xs">Chưa kiểm tra</span>
  const when = r?.at ? fmtAgo(new Date(r.at).toISOString()) : health?.checked_at ? fmtAgo(health.checked_at) : ''
  if (r?.ok && !health?.blocked)
    return (
      <span className="test ok" title={`${r.reply ? `Trả lời: "${r.reply}"` : ''}${r.response_model ? ` · model thực: ${r.response_model}` : ''} · ${when}`}>
        {fmtNum(r.latency_ms)} ms
      </span>
    )
  const errMsg = r?.error || health?.error || (health?.blocked ? 'Đã ẩn thủ công' : 'Lỗi')
  const status = r?.status || health?.status
  return (
    <span className="test err" title={`${errMsg} · ${when}`}>
      {status ? `${status} · ` : ''}
      {errMsg.slice(0, 52)}
      {r?.alert?.action_url && (
        <>
          {' '}
          <a href={r.alert.action_url} target="_blank" rel="noreferrer noopener">
            {r.alert.reason === 'VALIDATION_REQUIRED' ? 'Xác minh' : 'Xử lý'}
          </a>
        </>
      )}
    </span>
  )
}
