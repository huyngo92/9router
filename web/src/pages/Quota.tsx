import { useEffect, useMemo, useState } from 'react'
import { QuotaResult, checkQuota, errorText, fmtAgo, fmtUntil, listQuota } from '../api'
import { AlertCard } from '../AccountAlerts'
import { IconPlay, IconRefresh } from '../icons'
import { providerLabel } from '../suggest'
import { Badge, Card, Empty, PageHeader, Segmented, Spinner, useLoad, useToast } from '../ui'

const LIVE_KEY = 'onehub.quotaLive'
const MODEL_PREVIEW = 6

function loadLive(): Record<string, QuotaResult> {
  try {
    return JSON.parse(localStorage.getItem(LIVE_KEY) ?? '{}')
  } catch {
    return {}
  }
}

function saveLive(v: Record<string, QuotaResult>) {
  try {
    localStorage.setItem(LIVE_KEY, JSON.stringify(v))
  } catch {
    /* storage unavailable */
  }
}

const level = (usedPercent: number) => (usedPercent >= 90 ? 'red' : usedPercent >= 70 ? 'amber' : 'green')
const fmtClock = (iso?: string) => (iso ? new Date(iso).toLocaleString('vi-VN', { hour: '2-digit', minute: '2-digit', day: '2-digit', month: '2-digit' }) : '')

// Prefer a live check result unless the cached observation is newer.
function merge(observed: QuotaResult, live?: QuotaResult): QuotaResult {
  if (!live) return observed
  const liveAt = new Date(live.checked_at ?? 0).getTime()
  const obsAt = new Date(observed.observed_at ?? 0).getTime()
  if (live.source === 'live' && liveAt >= obsAt) return { ...live, alert: observed.alert ?? live.alert, disabled: observed.disabled }
  return { ...observed, error: live.error && liveAt > obsAt ? live.error : undefined, checked_at: live.checked_at }
}

export default function Quota() {
  const toast = useToast()
  const { data, loading, error, reload } = useLoad(listQuota)
  const [live, setLive] = useState<Record<string, QuotaResult>>(loadLive)
  const [busy, setBusy] = useState<Record<string, boolean>>({})
  const [filter, setFilter] = useState('')

  useEffect(() => saveLive(live), [live])

  const accounts = useMemo(() => (data ?? []).map((a) => merge(a, live[a.auth_index])), [data, live])
  const providers = useMemo(() => [...new Set(accounts.map((a) => a.provider))], [accounts])
  const shown = accounts.filter((a) => !filter || a.provider === filter)

  const check = async (ids: string[]) => {
    setBusy((b) => ({ ...b, ...Object.fromEntries(ids.map((i) => [i, true])) }))
    const queue = [...ids]
    let failed = 0
    const worker = async () => {
      while (queue.length) {
        const id = queue.shift()!
        try {
          const r = await checkQuota(id)
          if (r.error) failed++
          setLive((l) => ({ ...l, [id]: r }))
        } catch (e) {
          failed++
          setLive((l) => ({
            ...l,
            [id]: { ...(l[id] ?? ({} as QuotaResult)), auth_index: id, error: errorText(e), checked_at: new Date().toISOString() },
          }))
        } finally {
          setBusy((b) => {
            const n = { ...b }
            delete n[id]
            return n
          })
        }
      }
    }
    await Promise.all(Array.from({ length: Math.min(2, ids.length) }, worker))
    if (ids.length > 1)
      toast(failed ? `Đã kiểm tra ${ids.length} tài khoản, ${failed} lỗi` : `Đã kiểm tra ${ids.length} tài khoản`, failed === ids.length ? 'err' : 'ok')
    reload()
  }

  const checkable = shown.filter((a) => a.supported && !a.disabled).map((a) => a.auth_index)
  const supportedCount = accounts.filter((a) => a.supported).length
  const nearLimit = accounts.filter((a) => a.limit_reached || (a.windows ?? []).some((w) => w.used_percent >= 90)).length

  return (
    <>
      <PageHeader
        title="Hạn mức"
        desc="Theo dõi tỷ lệ sử dụng và thời gian reset của từng tài khoản thuê bao (không tốn hạn mức khi kiểm tra)."
        controls={
          <Segmented
            value={filter}
            onChange={setFilter}
            options={[
              { value: '', label: 'Tất cả', count: accounts.length },
              ...providers.map((p) => ({
                value: p,
                label: providerLabel(p),
                count: accounts.filter((a) => a.provider === p).length,
              })),
            ]}
          />
        }
        actions={
          <>
            <button type="button" className="btn" onClick={reload}>
              <IconRefresh size={14} />
              <span>Làm mới</span>
            </button>
            <button
              type="button"
              className="btn primary"
              disabled={!checkable.length || Object.keys(busy).length > 0}
              onClick={() => check(checkable)}
            >
              <IconPlay size={11} />
              <span>Kiểm tra {filter ? providerLabel(filter) : 'tất cả'}</span>
            </button>
          </>
        }
      />

      {accounts.length > 0 && (
        <div className="grid stats">
          <Card className="kpi-card">
            <div className="kpi-top">
              <span className="kpi-label">Tài khoản hỗ trợ</span>
            </div>
            <div className="kpi-value">
              {supportedCount}
              <span className="kpi-unit">/ {accounts.length}</span>
            </div>
          </Card>
          <Card className="kpi-card">
            <div className="kpi-top">
              <span className="kpi-label">Sắp / Đã chạm giới hạn</span>
              {nearLimit > 0 && <span className="kpi-pill red">Cảnh báo</span>}
            </div>
            <div className="kpi-value">
              {nearLimit}
              <span className="kpi-unit">tài khoản</span>
            </div>
          </Card>
          <Card className="kpi-card">
            <div className="kpi-top">
              <span className="kpi-label">Nhà cung cấp</span>
            </div>
            <div className="kpi-value">{providers.length}</div>
          </Card>
        </div>
      )}

      {loading && !data ? (
        <Spinner />
      ) : error ? (
        <div className="alert err">{error}</div>
      ) : accounts.length === 0 ? (
        <Card>
          <Empty>
            Chưa có tài khoản thuê bao nào. Thêm ở <a href="#/accounts">Tài khoản OAuth</a>.
          </Empty>
        </Card>
      ) : (
        <div className="quota-grid">
          {shown.map((a) => (
            <QuotaCard key={a.auth_index} a={a} busy={!!busy[a.auth_index]} onCheck={() => check([a.auth_index])} onAlertChanged={reload} />
          ))}
        </div>
      )}
    </>
  )
}

function QuotaCard({ a, busy, onCheck, onAlertChanged }: { a: QuotaResult; busy: boolean; onCheck: () => void; onAlertChanged: () => void }) {
  const [allModels, setAllModels] = useState(false)
  const models = [...(a.models ?? [])].sort((x, y) => x.remaining_percent - y.remaining_percent)
  const shownModels = allModels ? models : models.slice(0, MODEL_PREVIEW)
  const hasData = !!(a.windows?.length || a.models?.length || a.credits)
  const when = a.source === 'live' ? a.checked_at : a.observed_at

  return (
    <Card
      className={`quota-card ${a.disabled ? 'dim' : ''}`}
      title={<span className="quota-title">{a.account || a.name}</span>}
      actions={
        a.supported && (
          <button type="button" className="btn sm" disabled={busy || a.disabled} onClick={onCheck}>
            {busy ? (
              <>
                <Spinner /> Đang kiểm tra
              </>
            ) : (
              'Kiểm tra'
            )}
          </button>
        )
      }
    >
      <div className="row gap-sm wrap quota-meta">
        <Badge>{providerLabel(a.provider)}</Badge>
        {a.plan && <Badge>{a.plan}</Badge>}
        {a.disabled && <Badge dot>Đã tắt</Badge>}
        {a.limit_reached && (
          <Badge tone="red" dot>
            {a.models?.length && !a.windows?.length ? 'Có model hết hạn mức' : 'Chạm giới hạn'}
          </Badge>
        )}
        {when && (
          <span className="muted xs">
            {a.source === 'live' ? 'Kiểm tra' : 'Ghi nhận'} {fmtAgo(when)}
          </span>
        )}
      </div>

      {a.alert && <AlertCard a={a.alert} onChanged={onAlertChanged} compact />}
      {a.error && !a.alert && <div className="alert err small">{a.error}</div>}

      {!a.supported ? (
        <p className="muted small">Nhà cung cấp này chưa hỗ trợ xem hạn mức.</p>
      ) : !hasData && !a.error ? (
        <p className="muted small">Chưa có dữ liệu. Bấm “Kiểm tra” để lấy từ nhà cung cấp.</p>
      ) : null}

      {!!a.windows?.length && (
        <div className="quota-bars">
          {a.windows.map((w) => (
            <div key={w.id} className="quota-bar">
              <div className="row gap quota-bar-head">
                <span className="muted">{w.label}</span>
                <b className={`q-${level(w.used_percent)}`}>{w.used_percent}% đã dùng</b>
              </div>
              <div className="meter">
                <span className={`q-bg-${level(w.used_percent)}`} style={{ width: `${Math.max(1, w.used_percent)}%` }} />
              </div>
              {w.resets_at && (
                <div className="muted xs" style={{ marginTop: 4 }} title={fmtClock(w.resets_at)}>
                  Reset {fmtUntil(w.resets_at)} · {fmtClock(w.resets_at)}
                </div>
              )}
            </div>
          ))}
        </div>
      )}

      {!!models.length && (
        <div className="quota-bars">
          <div className="xs strong muted">Hạn mức còn lại theo model</div>
          {shownModels.map((m) => {
            const used = 100 - m.remaining_percent
            return (
              <div key={m.model} className="quota-bar">
                <div className="row gap quota-bar-head">
                  <span className="mono xs" title={m.label}>
                    {m.model}
                  </span>
                  <b className={`q-${level(used)}`}>còn {m.remaining_percent}%</b>
                </div>
                <div className="meter">
                  <span className={`q-bg-${level(used)}`} style={{ width: `${Math.max(1, m.remaining_percent)}%` }} />
                </div>
                {m.resets_at && (
                  <div className="muted xs" style={{ marginTop: 3 }}>
                    Reset {fmtUntil(m.resets_at)} · {fmtClock(m.resets_at)}
                  </div>
                )}
              </div>
            )
          })}
          {models.length > MODEL_PREVIEW && (
            <button type="button" className="btn sm ghost" onClick={() => setAllModels((v) => !v)}>
              {allModels ? 'Thu gọn' : `Xem thêm ${models.length - MODEL_PREVIEW} model`}
            </button>
          )}
        </div>
      )}

      {a.credits && (
        <div className="row gap-sm small quota-credits">
          <span className="muted">{a.credits.label ?? 'Credit'}:</span>
          <b>{a.credits.unlimited ? 'Không giới hạn' : a.credits.amount.toLocaleString('vi-VN')}</b>
          {!a.credits.available && !a.credits.unlimited && <Badge tone="amber">không đủ</Badge>}
        </div>
      )}
    </Card>
  )
}
