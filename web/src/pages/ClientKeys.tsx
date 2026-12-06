import { useMemo, useState } from 'react'
import {
  ClientKey,
  Counter,
  KeyInput,
  createClientKey,
  dayKey,
  deleteClientKey,
  errorText,
  fmtAgo,
  fmtNum,
  listClientKeys,
  patchClientKey,
  resetClientKeyUsage,
} from '../api'
import { IconEye, IconEyeOff, IconPlus, IconRefresh, IconTrash } from '../icons'
import { Badge, Card, Code, CopyButton, Empty, Modal, PageHeader, SearchField, Spinner, maskKey, useLoad, useToast } from '../ui'

const EXAMPLE = /^your-api-key-\d+$/
const NO_GROUP = '__none__'

type SortBy = 'name' | 'recent' | 'tokens'

const lastDays = (n: number) => {
  const out: string[] = []
  const d = new Date()
  for (let i = n - 1; i >= 0; i--) {
    const x = new Date(d)
    x.setDate(d.getDate() - i)
    out.push(dayKey(x))
  }
  return out
}

const sumDays = (k: ClientKey, days: string[]): Counter => {
  const acc: Counter = { requests: 0, failed: 0, input_tokens: 0, output_tokens: 0, total_tokens: 0 }
  for (const d of days) {
    const c = k.usage?.daily?.[d]
    if (!c) continue
    acc.requests += c.requests
    acc.failed += c.failed
    acc.input_tokens += c.input_tokens
    acc.output_tokens += c.output_tokens
    acc.total_tokens += c.total_tokens
  }
  return acc
}

const displayName = (k: ClientKey) => k.meta.name || 'Chưa đặt tên'

export function shareText(k: ClientKey) {
  const base = window.location.origin
  return `ONEhub Proxy${k.meta.name ? ` — ${k.meta.name}` : ''}
API key: ${k.key}
Base URL (OpenAI / Cursor / Codex): ${base}/v1
Base URL (Claude Code / Anthropic): ${base}

Claude Code:
  export ANTHROPIC_BASE_URL=${base}
  export ANTHROPIC_AUTH_TOKEN=${k.key}`
}

export default function ClientKeys() {
  const toast = useToast()
  const { data, loading, error, reload } = useLoad(listClientKeys)
  const [q, setQ] = useState('')
  const [group, setGroup] = useState('')
  const [tagFilter, setTagFilter] = useState<string[]>([])
  const [sortBy, setSortBy] = useState<SortBy>('name')
  const [editing, setEditing] = useState<ClientKey | 'new' | null>(null)
  const [detail, setDetail] = useState<ClientKey | null>(null)
  const [created, setCreated] = useState<ClientKey | null>(null)
  const [deleting, setDeleting] = useState<ClientKey | null>(null)

  const keys = data?.keys ?? []
  const today = dayKey(new Date())
  const days30 = useMemo(() => lastDays(30), [])

  const filtered = useMemo(() => {
    const needle = q.trim().toLowerCase()
    const list = keys.filter((k) => {
      if (group === NO_GROUP && k.meta.group) return false
      if (group && group !== NO_GROUP && k.meta.group !== group) return false
      if (tagFilter.length && !tagFilter.every((t) => k.meta.tags?.includes(t))) return false
      if (!needle) return true
      return [k.meta.name, k.meta.group, k.meta.note, ...(k.meta.tags ?? []), k.key].some((v) => v?.toLowerCase().includes(needle))
    })
    const byName = (a: ClientKey, b: ClientKey) => displayName(a).localeCompare(displayName(b), 'vi')
    list.sort((a, b) => {
      if (sortBy === 'recent') return (b.usage?.last_used_at ?? '').localeCompare(a.usage?.last_used_at ?? '') || byName(a, b)
      if (sortBy === 'tokens') return (b.usage?.total_tokens ?? 0) - (a.usage?.total_tokens ?? 0) || byName(a, b)
      return byName(a, b)
    })
    return list
  }, [keys, q, group, tagFilter, sortBy])

  const sections = useMemo(() => {
    const map = new Map<string, ClientKey[]>()
    for (const k of filtered) {
      const g = k.meta.group || ''
      map.set(g, [...(map.get(g) ?? []), k])
    }
    return [...map.entries()].sort(([a], [b]) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b, 'vi')))
  }, [filtered])

  const totals = useMemo(() => {
    const t = { active: 0, todayReq: 0, todayTok: 0, monthTok: 0 }
    for (const k of keys) {
      if (!k.meta.disabled) t.active++
      t.todayReq += k.usage?.daily?.[today]?.requests ?? 0
      t.todayTok += k.usage?.daily?.[today]?.total_tokens ?? 0
      t.monthTok += sumDays(k, days30).total_tokens
    }
    return t
  }, [keys, today, days30])

  const setDisabled = async (list: ClientKey[], disabled: boolean) => {
    try {
      await Promise.all(list.map((k) => patchClientKey(k.id, { disabled })))
      toast(disabled ? `Đã tắt ${list.length} khoá` : `Đã bật ${list.length} khoá`)
      reload()
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const remove = async () => {
    if (!deleting) return
    try {
      await deleteClientKey(deleting.id)
      toast('Đã xoá khoá')
      setDeleting(null)
      reload()
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const toggleTag = (t: string) => setTagFilter((x) => (x.includes(t) ? x.filter((y) => y !== t) : [...x, t]))

  return (
    <>
      <PageHeader
        title="Khoá truy cập"
        desc="Quản lý khoá cho từng người dùng hoặc ứng dụng, phân nhóm và theo dõi lưu lượng."
        controls={
          <>
            <SearchField value={q} onChange={setQ} placeholder="Tìm tên, nhóm, tag…" />
            <select className="input sm" value={group} onChange={(e) => setGroup(e.target.value)} aria-label="Lọc theo nhóm">
              <option value="">Tất cả nhóm</option>
              {(data?.groups ?? []).map((g) => (
                <option key={g} value={g}>
                  {g}
                </option>
              ))}
              <option value={NO_GROUP}>Chưa phân nhóm</option>
            </select>
            <select className="input sm" value={sortBy} onChange={(e) => setSortBy(e.target.value as SortBy)} aria-label="Sắp xếp">
              <option value="name">Sắp xếp: Tên</option>
              <option value="recent">Sắp xếp: Dùng gần nhất</option>
              <option value="tokens">Sắp xếp: Nhiều token</option>
            </select>
          </>
        }
        actions={
          <>
            <button type="button" className="btn" onClick={reload}>
              <IconRefresh size={14} />
              <span>Làm mới</span>
            </button>
            <button type="button" className="btn primary" onClick={() => setEditing('new')}>
              <IconPlus size={14} />
              <span>Tạo khoá</span>
            </button>
          </>
        }
      />

      {!!(data?.tags ?? []).length && (
        <div className="filter-tags">
          <span className="muted xs">Tag:</span>
          {(data?.tags ?? []).map((t) => (
            <button key={t} type="button" className={`tag ${tagFilter.includes(t) ? 'on' : ''}`} onClick={() => toggleTag(t)}>
              #{t}
            </button>
          ))}
          {tagFilter.length > 0 && (
            <button type="button" className="btn sm ghost" onClick={() => setTagFilter([])}>
              Bỏ lọc
            </button>
          )}
        </div>
      )}

      {keys.some((k) => EXAMPLE.test(k.key)) && (
        <div className="alert warn">
          Đang có khoá mẫu (<code>your-api-key-…</code>). Server khoá toàn bộ API cho tới khi bạn xoá các khoá mẫu.
        </div>
      )}

      <div className="grid stats">
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Khoá đang bật</span>
          </div>
          <div className="kpi-value">
            {totals.active}
            <span className="kpi-unit">/ {keys.length}</span>
          </div>
        </Card>
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Lượt gọi hôm nay</span>
          </div>
          <div className="kpi-value">
            {fmtNum(totals.todayReq)}
            <span className="kpi-unit">lượt</span>
          </div>
        </Card>
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Token hôm nay</span>
          </div>
          <div className="kpi-value">
            {fmtNum(totals.todayTok)}
            <span className="kpi-unit">tok</span>
          </div>
        </Card>
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Token 30 ngày</span>
          </div>
          <div className="kpi-value">
            {fmtNum(totals.monthTok)}
            <span className="kpi-unit">tok</span>
          </div>
        </Card>
      </div>

      {loading && !data ? (
        <Spinner />
      ) : error ? (
        <div className="alert err">{error}</div>
      ) : keys.length === 0 ? (
        <Card>
          <Empty>Chưa có khoá nào. Bấm “Tạo khoá” để bắt đầu.</Empty>
        </Card>
      ) : filtered.length === 0 ? (
        <Card>
          <Empty>Không có khoá nào khớp bộ lọc.</Empty>
        </Card>
      ) : (
        sections.map(([g, list]) => {
          const groupTokens = list.reduce((s, k) => s + sumDays(k, days30).total_tokens, 0)
          const allOff = list.every((k) => k.meta.disabled)
          return (
            <Card
              key={g || NO_GROUP}
              title={g ? g : 'Chưa phân nhóm'}
              subtitle={`${list.length} khoá · ${fmtNum(groupTokens)} token / 30 ngày`}
              actions={
                list.length > 1 && (
                  <button type="button" className="btn sm ghost" onClick={() => setDisabled(list, !allOff)}>
                    {allOff ? (g ? 'Bật cả nhóm' : 'Bật tất cả') : g ? 'Tắt cả nhóm' : 'Tắt tất cả'}
                  </button>
                )
              }
            >
              <ul className="ck-list">
                {list.map((k) => (
                  <KeyRow
                    key={k.id}
                    k={k}
                    today={today}
                    onToggle={() => setDisabled([k], !k.meta.disabled)}
                    onEdit={() => setEditing(k)}
                    onDetail={() => setDetail(k)}
                    onDelete={() => setDeleting(k)}
                    onTag={(t) => setTagFilter([t])}
                  />
                ))}
              </ul>
            </Card>
          )
        })
      )}

      {editing && (
        <KeyEditor
          initial={editing === 'new' ? null : editing}
          groups={data?.groups ?? []}
          tags={data?.tags ?? []}
          onClose={() => setEditing(null)}
          onSaved={(k) => {
            setEditing(null)
            if (k) setCreated(k)
            reload()
          }}
        />
      )}
      {detail && (
        <KeyDetail
          k={keys.find((x) => x.id === detail.id) ?? detail}
          onClose={() => setDetail(null)}
          onReset={async () => {
            try {
              await resetClientKeyUsage(detail.id)
              toast('Đã đặt lại thống kê')
              reload()
            } catch (e) {
              toast(errorText(e), 'err')
            }
          }}
        />
      )}
      {created && (
        <Modal
          open
          title="Đã tạo khoá"
          onClose={() => setCreated(null)}
          footer={
            <button type="button" className="btn primary" onClick={() => setCreated(null)}>
              Xong
            </button>
          }
        >
          <div className="stack">
            <p className="small muted">Gửi thông tin dưới đây cho người dùng khoá này:</p>
            <Code>{shareText(created)}</Code>
            <p className="muted xs">
              Nếu người nhận ở máy khác, thay <code>{window.location.host}</code> bằng địa chỉ LAN hoặc tên miền của server.
            </p>
          </div>
        </Modal>
      )}
      <Modal
        open={!!deleting}
        title="Xoá khoá?"
        onClose={() => setDeleting(null)}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setDeleting(null)}>
              Huỷ
            </button>
            <button type="button" className="btn danger-solid" onClick={remove}>
              Xoá
            </button>
          </>
        }
      >
        <p>
          Khoá <b>{deleting && displayName(deleting)}</b> sẽ bị xoá cùng thống kê. Ai đang dùng khoá này sẽ mất kết nối ngay. Muốn tạm ngưng thì nên <b>tắt</b> thay vì xoá.
        </p>
      </Modal>
    </>
  )
}

function KeyRow({
  k,
  today,
  onToggle,
  onEdit,
  onDetail,
  onDelete,
  onTag,
}: {
  k: ClientKey
  today: string
  onToggle: () => void
  onEdit: () => void
  onDetail: () => void
  onDelete: () => void
  onTag: (t: string) => void
}) {
  const [show, setShow] = useState(false)
  const t = k.usage?.daily?.[today]
  return (
    <li className={`ck-row ${k.meta.disabled ? 'dim' : ''}`}>
      <div className="ck-main">
        <div className="row gap-sm wrap">
          <button type="button" className="link strong" onClick={onDetail}>
            {displayName(k)}
          </button>
          {k.meta.disabled && <Badge dot>Đã tắt</Badge>}
          {EXAMPLE.test(k.key) && <Badge tone="amber">khoá mẫu</Badge>}
          {k.meta.tags?.map((tag) => (
            <button key={tag} type="button" className="tag" onClick={() => onTag(tag)}>
              #{tag}
            </button>
          ))}
        </div>
        {k.meta.note && <div className="muted xs">{k.meta.note}</div>}
        <div className="row gap-sm ck-key">
          <code>{show ? k.key : maskKey(k.key)}</code>
          <button
            type="button"
            className="btn sm ghost icon-only"
            title={show ? 'Ẩn khoá' : 'Hiện khoá'}
            aria-label={show ? 'Ẩn khoá' : 'Hiện khoá'}
            onClick={() => setShow((v) => !v)}
          >
            {show ? <IconEyeOff size={13} /> : <IconEye size={13} />}
          </button>
          <CopyButton value={k.key} iconOnly />
          <CopyButton value={shareText(k)} label="Chia sẻ" />
        </div>
      </div>
      <div className="ck-usage">
        <Sparkline k={k} />
        <div className="ck-nums">
          <span title="Lượt gọi hôm nay">
            <b>{fmtNum(t?.requests)}</b> lượt
          </span>
          <span title="Token hôm nay">
            <b>{fmtNum(t?.total_tokens)}</b> tok
          </span>
          <span className="muted xs" title={k.usage?.last_used_at ? new Date(k.usage.last_used_at).toLocaleString('vi-VN') : ''}>
            {fmtAgo(k.usage?.last_used_at)}
          </span>
        </div>
      </div>
      <div className="ck-actions">
        <label className="switch" title={k.meta.disabled ? 'Bật khoá' : 'Tắt khoá'}>
          <input type="checkbox" checked={!k.meta.disabled} onChange={onToggle} />
          <span />
        </label>
        <button type="button" className="btn sm ghost" onClick={onEdit}>
          Sửa
        </button>
        <button type="button" className="btn sm ghost danger icon-only" title="Xoá khoá" aria-label="Xoá" onClick={onDelete}>
          <IconTrash size={14} />
        </button>
      </div>
    </li>
  )
}

function Sparkline({ k, days = 14 }: { k: ClientKey; days?: number }) {
  const ds = lastDays(days)
  const vals = ds.map((d) => k.usage?.daily?.[d]?.total_tokens ?? 0)
  const max = Math.max(1, ...vals)
  const w = 4
  const gap = 2
  return (
    <svg className="spark" width={days * (w + gap)} height={24} role="img" aria-label={`Token ${days} ngày gần nhất`}>
      {vals.map((v, i) => {
        const h = v ? Math.max(3, (v / max) * 24) : 2
        return (
          <rect key={i} x={i * (w + gap)} y={24 - h} width={w} height={h} rx={1.5} className={v ? '' : 'zero'}>
            <title>{`${ds[i]}: ${fmtNum(v)} token`}</title>
          </rect>
        )
      })}
    </svg>
  )
}

function KeyEditor({
  initial,
  groups,
  tags,
  onClose,
  onSaved,
}: {
  initial: ClientKey | null
  groups: string[]
  tags: string[]
  onClose: () => void
  onSaved: (created: ClientKey | null) => void
}) {
  const toast = useToast()
  const [name, setName] = useState(initial?.meta.name ?? '')
  const [group, setGroup] = useState(initial?.meta.group ?? '')
  const [tagList, setTagList] = useState<string[]>(initial?.meta.tags ?? [])
  const [tagDraft, setTagDraft] = useState('')
  const [note, setNote] = useState(initial?.meta.note ?? '')
  const [customKey, setCustomKey] = useState('')
  const [busy, setBusy] = useState(false)

  const addTags = (raw: string) => {
    const parts = raw
      .split(/[,\s]+/)
      .map((t) => t.trim().toLowerCase().replace(/^#/, ''))
      .filter(Boolean)
    if (parts.length) setTagList((x) => [...new Set([...x, ...parts])])
    setTagDraft('')
  }

  const submit = async () => {
    const allTags = [
      ...new Set([
        ...tagList,
        ...tagDraft
          .split(/[,\s]+/)
          .map((t) => t.trim().toLowerCase().replace(/^#/, ''))
          .filter(Boolean),
      ]),
    ]
    if (!name.trim()) return toast('Hãy đặt tên cho khoá (ví dụ tên người dùng)', 'err')
    setBusy(true)
    try {
      if (initial) {
        await patchClientKey(initial.id, { name, group, tags: allTags, note })
        toast('Đã lưu')
        onSaved(null)
      } else {
        const input: KeyInput = { name, group, tags: allTags, note }
        if (customKey.trim()) input.key = customKey.trim()
        onSaved(await createClientKey(input))
      }
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const suggestions = tags.filter((t) => !tagList.includes(t))

  return (
    <Modal
      open
      title={initial ? `Sửa khoá: ${displayName(initial)}` : 'Tạo khoá mới'}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            Huỷ
          </button>
          <button type="button" className="btn primary" disabled={busy} onClick={submit}>
            {initial ? 'Lưu' : 'Tạo khoá'}
          </button>
        </>
      }
    >
      <div className="stack">
        <label className="field">
          <span>Tên khoá</span>
          <input className="input" autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="vd: Minh – laptop, Bot Telegram…" />
        </label>
        <label className="field">
          <span>
            Nhóm <em className="muted">(chọn có sẵn hoặc gõ tên mới)</em>
          </span>
          <input className="input" list="ck-groups" value={group} onChange={(e) => setGroup(e.target.value)} placeholder="vd: Team Dev, Gia đình, Khách hàng A" />
          <datalist id="ck-groups">
            {groups.map((g) => (
              <option key={g} value={g} />
            ))}
          </datalist>
        </label>
        <div className="field">
          <span>Tag</span>
          <div className="tag-input">
            {tagList.map((t) => (
              <span key={t} className="tag on">
                #{t}
                <button type="button" aria-label={`Bỏ tag ${t}`} onClick={() => setTagList((x) => x.filter((y) => y !== t))}>
                  ×
                </button>
              </span>
            ))}
            <input
              value={tagDraft}
              onChange={(e) => (/[,\s]$/.test(e.target.value) ? addTags(e.target.value) : setTagDraft(e.target.value))}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault()
                  addTags(tagDraft)
                } else if (e.key === 'Backspace' && !tagDraft && tagList.length) setTagList((x) => x.slice(0, -1))
              }}
              onBlur={() => tagDraft && addTags(tagDraft)}
              placeholder={tagList.length ? '' : 'gõ tag rồi Enter, vd: dev, trial'}
            />
          </div>
          {suggestions.length > 0 && (
            <div className="chips">
              {suggestions.map((t) => (
                <button key={t} type="button" className="tag" onClick={() => setTagList((x) => [...x, t])}>
                  + {t}
                </button>
              ))}
            </div>
          )}
        </div>
        <label className="field">
          <span>Ghi chú</span>
          <textarea className="input" rows={2} value={note} onChange={(e) => setNote(e.target.value)} placeholder="vd: dùng thử tới hết tháng 12" />
        </label>
        {!initial && (
          <label className="field">
            <span>
              Khoá tuỳ chỉnh <em className="muted">(để trống để tạo khoá ngẫu nhiên an toàn)</em>
            </span>
            <input className="input mono" value={customKey} onChange={(e) => setCustomKey(e.target.value)} placeholder="sk-onehub-…" />
          </label>
        )}
      </div>
    </Modal>
  )
}

function KeyDetail({ k, onClose, onReset }: { k: ClientKey; onClose: () => void; onReset: () => Promise<void> }) {
  const [confirmReset, setConfirmReset] = useState(false)
  const days = lastDays(30)
  const vals = days.map((d) => k.usage?.daily?.[d] ?? null)
  const max = Math.max(1, ...vals.map((v) => v?.total_tokens ?? 0))
  const month = sumDays(k, days)
  const models = Object.entries(k.usage?.models ?? {}).sort((a, b) => b[1].total_tokens - a[1].total_tokens)
  const u = k.usage

  return (
    <Modal
      open
      title={displayName(k)}
      onClose={onClose}
      footer={
        <>
          {confirmReset ? (
            <>
              <button type="button" className="btn sm ghost" onClick={() => setConfirmReset(false)}>
                Huỷ đặt lại
              </button>
              <button
                type="button"
                className="btn sm danger-solid"
                onClick={async () => {
                  await onReset()
                  setConfirmReset(false)
                }}
              >
                Xác nhận đặt lại
              </button>
            </>
          ) : (
            <button type="button" className="btn ghost danger" onClick={() => setConfirmReset(true)}>
              Đặt lại thống kê
            </button>
          )}
          <button type="button" className="btn primary" onClick={onClose}>
            Đóng
          </button>
        </>
      }
    >
      <div className="stack">
        <div className="row gap-sm wrap">
          {k.meta.group && <Badge>{k.meta.group}</Badge>}
          {k.meta.tags?.map((t) => (
            <span key={t} className="tag">
              #{t}
            </span>
          ))}
          {k.meta.disabled && <Badge dot>Đã tắt</Badge>}
        </div>
        {k.meta.note && <p className="muted small">{k.meta.note}</p>}

        <div className="mini-stats">
          <div>
            <span className="muted xs">30 ngày</span>
            <b>{fmtNum(month.requests)} lượt</b>
            <span className="xs muted">{fmtNum(month.total_tokens)} tok</span>
          </div>
          <div>
            <span className="muted xs">Tổng cộng</span>
            <b>{fmtNum(u?.requests)} lượt</b>
            <span className="xs muted">{fmtNum(u?.total_tokens)} tok</span>
          </div>
          <div>
            <span className="muted xs">Vào / Ra</span>
            <b>{fmtNum(u?.input_tokens)}</b>
            <span className="xs muted">{fmtNum(u?.output_tokens)} ra</span>
          </div>
          <div>
            <span className="muted xs">Lỗi</span>
            <b>{fmtNum(u?.failed)}</b>
            <span className="xs muted">{u?.requests ? `${((100 * (u.failed ?? 0)) / u.requests).toFixed(1)}%` : '—'}</span>
          </div>
        </div>

        <div>
          <div className="row between gap">
            <b className="small">Token theo ngày (30 ngày)</b>
            <span className="muted xs">
              Dùng gần nhất: {fmtAgo(u?.last_used_at)}
              {u?.last_model ? ` · ${u.last_model}` : ''}
            </span>
          </div>
          <div className="day-chart">
            {vals.map((v, i) => (
              <div key={days[i]} className="day-col" title={`${days[i]}: ${fmtNum(v?.requests)} lượt, ${fmtNum(v?.total_tokens)} token`}>
                <span style={{ height: `${v?.total_tokens ? Math.max(4, (v.total_tokens / max) * 100) : 0}%` }} />
              </div>
            ))}
          </div>
          <div className="row between xs muted">
            <span>{days[0].slice(5)}</span>
            <span>hôm nay</span>
          </div>
        </div>

        <div>
          <b className="small">Theo model</b>
          {models.length === 0 ? (
            <Empty>Chưa có lưu lượng.</Empty>
          ) : (
            <table className="table compact">
              <thead>
                <tr>
                  <th>Model</th>
                  <th className="num">Lượt</th>
                  <th className="num">Token</th>
                  <th className="num">Lỗi</th>
                </tr>
              </thead>
              <tbody>
                {models.map(([m, c]) => (
                  <tr key={m}>
                    <td className="mono xs">{m}</td>
                    <td className="num">{fmtNum(c.requests)}</td>
                    <td className="num">{fmtNum(c.total_tokens)}</td>
                    <td className="num">{fmtNum(c.failed)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>

        <div>
          <b className="small">Thông tin chia sẻ</b>
          <Code>{shareText(k)}</Code>
        </div>
      </div>
    </Modal>
  )
}
