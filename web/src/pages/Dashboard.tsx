import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  ClientKey,
  Credential,
  TelemetrySnapshot,
  fmtBytes,
  fmtNum,
  getTelemetryFlow,
  health,
  listAccountAlerts,
  listClientKeys,
  listCredentials,
  listModels,
  serverId,
} from '../api'
import { AlertList } from '../AccountAlerts'
import ParticleSankey, { SankeyMode } from '../components/ParticleSankey'
import { IconArrowUpRight, IconDatabase, IconDownload, IconRefresh, IconTerminal } from '../icons'
import { providerLabel } from '../suggest'
import { Badge, Card, Code, CopyButton, Empty, Modal, PageHeader, SectionTitle, Segmented, Spinner, useLoad } from '../ui'

type RangeDays = '7' | '14' | '30'
type MetricKind = 'tokens' | 'requests'

type DayPoint = {
  day: string
  shortLabel: string
  weekday: string
  requests: number
  failed: number
  tokens: number
  saved: number
}

const WEEKDAYS = ['CN', 'T2', 'T3', 'T4', 'T5', 'T6', 'T7']

function formatSeries(snap: TelemetrySnapshot | null): DayPoint[] {
  if (!snap?.daily?.length) return []
  return snap.daily.map((d) => {
    const parts = d.day.split('-').map(Number)
    const dt = new Date(parts[0], (parts[1] || 1) - 1, parts[2] || 1)
    return {
      day: d.day,
      shortLabel: `${dt.getDate()}/${dt.getMonth() + 1}`,
      weekday: WEEKDAYS[dt.getDay()],
      requests: d.requests,
      failed: d.failed,
      tokens: d.total_tokens,
      saved: d.saved_tokens,
    }
  })
}

// Builds a smooth SVG path through data points using quadratic midpoints.
function smoothPath(pts: { x: number; y: number }[]): string {
  if (!pts.length) return ''
  if (pts.length === 1) return `M ${pts[0].x} ${pts[0].y}`
  let d = `M ${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`
  for (let i = 1; i < pts.length; i++) {
    const prev = pts[i - 1]
    const cur = pts[i]
    const midX = ((prev.x + cur.x) / 2).toFixed(1)
    const midY = ((prev.y + cur.y) / 2).toFixed(1)
    d += ` Q ${prev.x.toFixed(1)} ${prev.y.toFixed(1)}, ${midX} ${midY}`
  }
  const last = pts[pts.length - 1]
  d += ` L ${last.x.toFixed(1)} ${last.y.toFixed(1)}`
  return d
}

export default function Dashboard() {
  const base = window.location.origin
  const [range, setRange] = useState<RangeDays>('14')
  const [metric, setMetric] = useState<MetricKind>('tokens')
  const [sankeyMode, setSankeyMode] = useState<SankeyMode>('all')
  const [live, setLive] = useState(true)
  const [showCurl, setShowCurl] = useState(false)

  const { data, loading, error, reload: reloadBase } = useLoad(async () => {
    const [ok, id, creds, ck, alerts] = await Promise.all([
      health(),
      serverId().catch(() => ''),
      listCredentials().catch(() => [] as Credential[]),
      listClientKeys().catch(() => ({ keys: [] as ClientKey[], groups: [], tags: [] })),
      listAccountAlerts().catch(() => []),
    ])
    return { ok, id, creds, keys: ck.keys ?? [], alerts }
  })

  const [telemetry, setTelemetry] = useState<TelemetrySnapshot | null>(null)
  const [telemetry30, setTelemetry30] = useState<TelemetrySnapshot | null>(null)
  const [models, setModels] = useState<{ id: string; owned_by?: string }[] | null>(null)

  const fetchTelemetry = useCallback(async () => {
    try {
      const [cur, month] = await Promise.all([
        getTelemetryFlow(Number(range)),
        Number(range) === 30 ? Promise.resolve(null) : getTelemetryFlow(30),
      ])
      setTelemetry(cur)
      setTelemetry30(month ?? cur)
    } catch {
      /* ignore transient polling failures */
    }
  }, [range])

  useEffect(() => {
    fetchTelemetry()
  }, [fetchTelemetry])

  useEffect(() => {
    if (!live) return
    const timer = window.setInterval(() => {
      getTelemetryFlow(Number(range))
        .then((snap) => {
          setTelemetry(snap)
          if (Number(range) === 30) setTelemetry30(snap)
        })
        .catch(() => undefined)
    }, 2500)
    return () => window.clearInterval(timer)
  }, [live, range])

  const reload = () => {
    reloadBase()
    fetchTelemetry()
  }

  const firstActiveKey = (data?.keys ?? []).find((k) => !k.meta.disabled)?.key ?? data?.keys?.[0]?.key ?? ''

  useEffect(() => {
    if (!firstActiveKey) {
      setModels(null)
      return
    }
    listModels(firstActiveKey)
      .then(setModels)
      .catch(() => setModels([]))
  }, [firstActiveKey])

  const series = useMemo(() => formatSeries(telemetry), [telemetry])
  const series30 = useMemo(() => formatSeries(telemetry30), [telemetry30])
  const series7 = useMemo(() => series30.slice(-7), [series30])

  if (loading && !data) return <Spinner />
  if (error) return <div className="alert err">{error}</div>
  if (!data) return null

  const activeCreds = data.creds.filter((c) => !c.disabled && !c.unavailable).length
  const activeKeys = data.keys.filter((k) => !k.meta.disabled).length
  const totalReq = series.reduce((s, p) => s + p.requests, 0)
  const totalFailed = series.reduce((s, p) => s + p.failed, 0)
  const totalTok = series.reduce((s, p) => s + p.tokens, 0)
  const successRate = totalReq > 0 ? Math.round(((totalReq - totalFailed) / totalReq) * 1000) / 10 : 100
  const cacheSum = telemetry?.cache_summary
  const savedTotal = cacheSum?.total_saved_tokens ?? 0
  const hitRate = cacheSum ? Math.round(cacheSum.cache_hit_rate * 10) / 10 : 0
  const inFlight = telemetry?.in_flight_total ?? 0
  const dbInfo = telemetry?.db_info

  const byProvider = data.creds.reduce<Record<string, { active: number; total: number }>>((acc, c) => {
    const p = c.provider || c.type || 'khác'
    const slot = acc[p] ?? { active: 0, total: 0 }
    slot.total++
    if (!c.disabled && !c.unavailable) slot.active++
    acc[p] = slot
    return acc
  }, {})
  const providerRows = Object.entries(byProvider).sort((a, b) => b[1].total - a[1].total)

  const exampleKey = firstActiveKey || '<khoá-truy-cập>'
  const firstModel = models?.[0]?.id ?? 'gpt-5'
  const curlSnippet = `curl ${base}/v1/chat/completions \\
  -H "Authorization: Bearer ${exampleKey}" \\
  -H "Content-Type: application/json" \\
  -d '{"model":"${firstModel}","messages":[{"role":"user","content":"Xin chào"}]}'`

  return (
    <>
      <PageHeader
        title="Tổng quan"
        desc={`Dữ liệu lưu SQLite · ${dbInfo?.size_bytes ? `onehub-data.db (${fmtBytes(dbInfo.size_bytes)})` : 'onehub-data.db'}${data.id ? ` · ${data.id.slice(0, 12)}` : ''}`}
        controls={
          <>
            <Segmented
              value={range}
              onChange={setRange}
              options={[
                { value: '7', label: '7 ngày' },
                { value: '14', label: '14 ngày' },
                { value: '30', label: '30 ngày' },
              ]}
            />
            <button type="button" className="btn sm" onClick={() => setLive((v) => !v)}>
              <span className={`live-dot ${live ? 'on' : ''}`} />
              <span>{live ? (inFlight > 0 ? `Trực tiếp · ${inFlight}` : 'Trực tiếp') : 'Tạm dừng'}</span>
            </button>
          </>
        }
        actions={
          <>
            <a href="#/settings?tab=backup" className="btn">
              <IconDownload size={14} />
              <span>Xuất / Nhập</span>
            </a>
            <button type="button" className="btn" onClick={reload}>
              <IconRefresh size={14} />
              <span>Làm mới</span>
            </button>
            <button type="button" className="btn primary" onClick={() => setShowCurl(true)}>
              <IconTerminal size={14} />
              <span>Thử gọi API</span>
            </button>
          </>
        }
      />

      <AlertList alerts={data.alerts} onChanged={reload} />

      {data.keys.length === 0 && (
        <div className="alert warn">
          Chưa có khoá truy cập nào — client sẽ không gọi được API. Vào <a href="#/keys">Khoá truy cập</a> để tạo khoá đầu tiên.
        </div>
      )}
      {data.creds.length === 0 && (
        <div className="alert info">
          Chưa có nguồn tài khoản nào. Đăng nhập ở <a href="#/accounts">Tài khoản OAuth</a> hoặc thêm ở <a href="#/providers">API key nguồn</a>.
        </div>
      )}

      {/* Top KPI Row */}
      <div className="grid stats">
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Lượt gọi ({range} ngày)</span>
            <span className={`kpi-pill ${totalFailed > 0 ? 'accent' : ''}`}>{successRate}% đạt</span>
          </div>
          <div className="kpi-bottom">
            <div className="kpi-value">
              {fmtNum(totalReq)}
              <span className="kpi-unit">lượt</span>
            </div>
            <MiniSpark values={series.map((p) => p.requests)} />
          </div>
        </Card>

        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Lưu lượng token</span>
            <span className="kpi-pill">{range} ngày</span>
          </div>
          <div className="kpi-bottom">
            <div className="kpi-value">
              {fmtNum(totalTok)}
              <span className="kpi-unit">tok</span>
            </div>
            <MiniSpark values={series.map((p) => p.tokens)} />
          </div>
        </Card>

        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Tiết kiệm (Cache + RTK)</span>
            <span className="kpi-pill accent">{hitRate}%</span>
          </div>
          <div className="kpi-bottom">
            <div className="kpi-value">
              {fmtNum(savedTotal)}
              <span className="kpi-unit">tok</span>
            </div>
            <a href="#/optimizer" className="btn sm ghost" aria-label="Mở tối ưu chi phí">
              <IconArrowUpRight size={14} />
            </a>
          </div>
        </Card>

        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Tài khoản & Model</span>
            <span className={`kpi-pill ${data.ok ? 'green' : 'red'}`}>{data.ok ? 'Đang chạy' : 'Tắt'}</span>
          </div>
          <div className="kpi-bottom">
            <div className="kpi-value">
              {activeCreds}
              <span className="kpi-unit">/ {data.creds.length} · {models ? models.length : '—'} model</span>
            </div>
            <a href="#/models" className="btn sm ghost" aria-label="Xem model">
              <IconArrowUpRight size={14} />
            </a>
          </div>
        </Card>
      </div>

      {/* Real-time Particle Flow Sankey */}
      <SectionTitle
        title="Luồng kết nối realtime (Particle Flow)"
        subtitle="Theo dõi luồng từ Client → Model → Provider trực tiếp và lịch sử SQLite"
        action={
          <Badge tone={inFlight > 0 ? 'accent' : 'gray'} dot>
            {inFlight > 0 ? `${inFlight} kết nối đang chạy` : 'Sẵn sàng'}
          </Badge>
        }
      />

      <Card
        title={
          sankeyMode === 'all'
            ? 'Toàn bộ tuyến kết nối'
            : sankeyMode === 'models'
              ? 'Kết nối tới các Model'
              : 'Kết nối tới các Provider'
        }
        subtitle={`${telemetry?.edges?.length ?? 0} tuyến luồng (${range} ngày)`}
        actions={
          <Segmented
            size="sm"
            value={sankeyMode}
            onChange={setSankeyMode}
            options={[
              { value: 'all', label: 'Toàn luồng' },
              { value: 'models', label: 'Kết nối Model' },
              { value: 'providers', label: 'Kết nối Provider' },
            ]}
          />
        }
      >
        <ParticleSankey edges={telemetry?.edges ?? []} mode={sankeyMode} inFlightTotal={inFlight} />
      </Card>

      {/* Main Analytics Section */}
      <SectionTitle
        title="Lưu lượng"
        subtitle={`${range} ngày gần nhất · lưu trữ tập trung trong SQLite`}
        action={
          <a href="#/keys" className="small muted">
            Chi tiết khoá
          </a>
        }
      />

      <div className="grid hero-split">
        <TrafficAreaCard series={series} metric={metric} onMetricChange={setMetric} />

        <Card
          title="Phân bổ nguồn"
          subtitle={`${data.creds.length} tài khoản`}
          actions={
            <a href="#/accounts" className="btn sm ghost">
              Quản lý
            </a>
          }
        >
          {providerRows.length === 0 ? (
            <Empty>Chưa có tài khoản.</Empty>
          ) : (
            <ul className="bars">
              {providerRows.map(([p, info], idx) => (
                <li key={p}>
                  <div className="bar-head">
                    <span className="bar-label">{providerLabel(p)}</span>
                    <span className="bar-num">
                      {info.active}/{info.total}
                    </span>
                  </div>
                  <div className={`bar ${idx === 0 ? '' : 'mono-bar'}`}>
                    <span style={{ width: `${(info.total / Math.max(1, data.creds.length)) * 100}%` }} />
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>

      {/* Operations & Quick Connect */}
      <SectionTitle
        title="Vận hành & Kết nối"
        subtitle={`${activeCreds} tài khoản sẵn sàng · ${activeKeys} khoá hoạt động`}
        action={
          <a href="#/settings?tab=backup" className="row gap-sm small muted">
            <IconDatabase size={13} />
            <span>Quản lý SQLite</span>
          </a>
        }
      />

      <div className="grid three">
        <WeekBarCard points={series7} />
        <HeatmapCard points={series30} />
        <Card
          title="Kết nối nhanh"
          actions={
            <button type="button" className="btn sm ghost" onClick={() => setShowCurl(true)}>
              cURL
            </button>
          }
        >
          <div className="endpoint-list">
            <div className="endpoint-row">
              <div className="endpoint-meta">
                <span className="small strong">OpenAI / Cursor / Codex</span>
                <code>{base}/v1</code>
              </div>
              <CopyButton value={`${base}/v1`} iconOnly />
            </div>
            <div className="endpoint-row">
              <div className="endpoint-meta">
                <span className="small strong">Anthropic / Claude Code</span>
                <code>{base}</code>
              </div>
              <CopyButton value={base} iconOnly />
            </div>
            <div className="endpoint-row">
              <div className="endpoint-meta">
                <span className="small strong">Gemini API</span>
                <code>{base}/v1beta</code>
              </div>
              <CopyButton value={`${base}/v1beta`} iconOnly />
            </div>
          </div>
        </Card>
      </div>

      <Modal
        open={showCurl}
        title="Thử gọi API nhanh"
        onClose={() => setShowCurl(false)}
        footer={
          <button type="button" className="btn primary" onClick={() => setShowCurl(false)}>
            Đóng
          </button>
        }
      >
        <div className="stack">
          <p className="muted small">
            Sao chép lệnh bên dưới để kiểm tra kết nối tới ONEhub Proxy bằng model <code>{firstModel}</code>.
          </p>
          <Code>{curlSnippet}</Code>
          {models && models.length > 0 && (
            <div>
              <div className="small strong" style={{ marginBottom: 8 }}>
                Một số model đang bật ({models.length})
              </div>
              <div className="chips">
                {models.slice(0, 18).map((m) => (
                  <span key={m.id} className="chip mono">
                    {m.id}
                  </span>
                ))}
                {models.length > 18 && (
                  <a href="#/models" className="chip">
                    +{models.length - 18} model khác
                  </a>
                )}
              </div>
            </div>
          )}
        </div>
      </Modal>
    </>
  )
}

function MiniSpark({ values }: { values: number[] }) {
  const w = 78
  const h = 28
  const max = Math.max(1, ...values)
  const pts = values.map((v, i) => ({
    x: values.length <= 1 ? w / 2 : (i / (values.length - 1)) * (w - 4) + 2,
    y: h - 3 - (v / max) * (h - 7),
  }))
  const line = smoothPath(pts)
  const area = pts.length ? `${line} L ${pts[pts.length - 1].x.toFixed(1)} ${h} L ${pts[0].x.toFixed(1)} ${h} Z` : ''
  return (
    <svg className="kpi-spark" width={w} height={h} viewBox={`0 0 ${w} ${h}`} aria-hidden="true">
      <path d={area} fill="var(--panel-2)" opacity={0.75} />
      <path d={line} fill="none" stroke="var(--text-2)" strokeWidth={1.5} strokeLinecap="round" />
    </svg>
  )
}

function TrafficAreaCard({
  series,
  metric,
  onMetricChange,
}: {
  series: DayPoint[]
  metric: MetricKind
  onMetricChange: (m: MetricKind) => void
}) {
  const [hoverIdx, setHoverIdx] = useState<number | null>(null)
  const values = series.map((p) => (metric === 'tokens' ? p.tokens : p.requests))
  const total = values.reduce((a, b) => a + b, 0)
  const max = Math.max(1, ...values)

  const W = 620
  const H = 200
  const padL = 42
  const padR = 14
  const padT = 16
  const padB = 26
  const plotW = W - padL - padR
  const plotH = H - padT - padB

  const pts = series.map((p, i) => ({
    x: series.length <= 1 ? padL + plotW / 2 : padL + (i / (series.length - 1)) * plotW,
    y: padT + plotH - ((metric === 'tokens' ? p.tokens : p.requests) / max) * plotH,
    p,
  }))

  const line = smoothPath(pts)
  const area = pts.length
    ? `${line} L ${pts[pts.length - 1].x.toFixed(1)} ${(padT + plotH).toFixed(1)} L ${pts[0].x.toFixed(1)} ${(padT + plotH).toFixed(1)} Z`
    : ''

  const ticks = [0, 0.5, 1]
  const labelStep = Math.max(1, Math.ceil(series.length / 6))
  const activePt = hoverIdx !== null ? pts[hoverIdx] : null

  return (
    <Card>
      <div className="chart-header">
        <div>
          <h2>{metric === 'tokens' ? 'Lưu lượng token' : 'Lượt gọi API'}</h2>
          <div className="chart-big-val">
            <span>{fmtNum(total)}</span>
            <span className="kpi-pill accent">{metric === 'tokens' ? 'tổng token' : 'tổng lượt gọi'}</span>
          </div>
        </div>
        <Segmented
          size="sm"
          value={metric}
          onChange={onMetricChange}
          options={[
            { value: 'tokens', label: 'Token' },
            { value: 'requests', label: 'Lượt gọi' },
          ]}
        />
      </div>

      <div className="chart-wrap" onMouseLeave={() => setHoverIdx(null)}>
        <svg className="area-svg" viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Biểu đồ lưu lượng theo ngày">
          <defs>
            <linearGradient id="onehubAreaGrad" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--accent)" stopOpacity="0.22" />
              <stop offset="100%" stopColor="var(--accent)" stopOpacity="0.01" />
            </linearGradient>
          </defs>

          {ticks.map((t) => {
            const y = padT + plotH - t * plotH
            return (
              <g key={t}>
                <line x1={padL} y1={y} x2={W - padR} y2={y} stroke="var(--border)" strokeWidth={1} />
                <text x={padL - 8} y={y + 3.5} textAnchor="end" fill="var(--subtle)" fontSize="10.5">
                  {t === 0 ? '0' : fmtNum(Math.round(max * t))}
                </text>
              </g>
            )
          })}

          {area && <path d={area} fill="url(#onehubAreaGrad)" />}
          {line && <path d={line} fill="none" stroke="var(--accent)" strokeWidth={2.2} strokeLinecap="round" />}

          {activePt && (
            <>
              <line
                x1={activePt.x}
                y1={padT}
                x2={activePt.x}
                y2={padT + plotH}
                stroke="var(--border-strong)"
                strokeDasharray="3 3"
              />
              <circle cx={activePt.x} cy={activePt.y} r={4.5} fill="var(--panel)" stroke="var(--accent)" strokeWidth={2.2} />
            </>
          )}

          {pts.map((pt, i) => {
            const bandW = plotW / Math.max(1, pts.length - 1)
            const showLabel = i === 0 || i === pts.length - 1 || i % labelStep === 0
            return (
              <g key={pt.p.day}>
                {showLabel && (
                  <text x={pt.x} y={H - 6} textAnchor="middle" fill="var(--subtle)" fontSize="10.5">
                    {pt.p.shortLabel}
                  </text>
                )}
                <rect
                  x={pt.x - bandW / 2}
                  y={padT}
                  width={bandW}
                  height={plotH}
                  fill="transparent"
                  onMouseEnter={() => setHoverIdx(i)}
                />
              </g>
            )
          })}
        </svg>

        {activePt && (
          <div className="chart-tooltip" style={{ left: `${Math.min(82, Math.max(18, (activePt.x / W) * 100))}%` }}>
            <div className="chart-tooltip-date">
              {activePt.p.weekday} · {activePt.p.shortLabel}
            </div>
            <div className="chart-tooltip-row">
              <span className="chart-tooltip-key">
                <i className="chart-tooltip-dot" /> Token
              </span>
              <b>{fmtNum(activePt.p.tokens)}</b>
            </div>
            <div className="chart-tooltip-row">
              <span className="chart-tooltip-key">
                <i className="chart-tooltip-dot neutral" /> Lượt gọi
              </span>
              <b>{fmtNum(activePt.p.requests)}</b>
            </div>
            {activePt.p.saved > 0 && (
              <div className="chart-tooltip-row">
                <span className="chart-tooltip-key">Cache tiết kiệm</span>
                <b style={{ color: 'var(--green)' }}>{fmtNum(activePt.p.saved)}</b>
              </div>
            )}
            {activePt.p.failed > 0 && (
              <div className="chart-tooltip-row">
                <span className="chart-tooltip-key">Lỗi</span>
                <b style={{ color: 'var(--red)' }}>{fmtNum(activePt.p.failed)}</b>
              </div>
            )}
          </div>
        )}
      </div>
    </Card>
  )
}

function WeekBarCard({ points }: { points: DayPoint[] }) {
  const totalReq = points.reduce((s, p) => s + p.requests, 0)
  const avg = totalReq / Math.max(1, points.length)
  const max = Math.max(1, ...points.map((p) => p.requests))
  const peakIdx = points.reduce((best, p, i) => (p.requests > points[best].requests ? i : best), 0)
  const avgPct = Math.min(92, Math.max(12, (avg / max) * 100))

  return (
    <Card title="7 ngày gần nhất" subtitle="lượt gọi">
      <div className="kpi-value" style={{ fontSize: 24 }}>
        {fmtNum(totalReq)}
        <span className="kpi-unit">lượt</span>
      </div>
      <div className="week-bars-wrap">
        {totalReq > 0 && (
          <div className="week-target-line" style={{ bottom: `${22 + (avgPct / 100) * 92}px` }}>
            <span className="week-target-pill">TB · {fmtNum(Math.round(avg))}</span>
          </div>
        )}
        <div className="week-bars">
          {points.map((p, i) => {
            const h = p.requests > 0 ? Math.max(10, (p.requests / max) * 100) : 6
            const isPeak = p.requests > 0 && i === peakIdx
            return (
              <div key={p.day} className="week-bar-col" title={`${p.shortLabel}: ${fmtNum(p.requests)} lượt`}>
                <div className="week-bar-track">
                  <div className={`week-bar-fill ${isPeak ? 'peak' : p.requests > 0 ? 'has-data' : ''}`} style={{ height: `${h}%` }} />
                </div>
                <span className={`week-bar-label ${isPeak ? 'peak' : ''}`}>{p.weekday}</span>
              </div>
            )
          })}
        </div>
      </div>
    </Card>
  )
}

function HeatmapCard({ points }: { points: DayPoint[] }) {
  const activeDays = points.filter((p) => p.requests > 0).length
  const max = Math.max(1, ...points.map((p) => p.requests))
  const levelClass = (v: number) => {
    if (v <= 0) return ''
    const r = v / max
    if (r < 0.25) return 'l1'
    if (r < 0.55) return 'l2'
    if (r < 0.85) return 'l3'
    return 'l4'
  }

  return (
    <Card title="Mật độ hoạt động" subtitle="30 ngày">
      <div className="row between">
        <div className="kpi-value" style={{ fontSize: 24 }}>
          {activeDays}
          <span className="kpi-unit">/ 30 ngày</span>
        </div>
        <span className="xs muted">{fmtNum(points.reduce((s, p) => s + p.tokens, 0))} tok</span>
      </div>
      <div className="heatmap-wrap">
        <div className="heatmap-grid">
          {points.map((p) => (
            <span
              key={p.day}
              className={`heatmap-dot ${levelClass(p.requests)}`}
              title={`${p.shortLabel}: ${fmtNum(p.requests)} lượt · ${fmtNum(p.tokens)} token`}
            />
          ))}
        </div>
        <div className="heatmap-legend">
          <span>{points[0]?.shortLabel}</span>
          <span className="heatmap-scale">
            <span>Ít</span>
            <i style={{ background: 'var(--panel-2)' }} />
            <i className="heatmap-dot l1" />
            <i className="heatmap-dot l2" />
            <i className="heatmap-dot l3" />
            <i className="heatmap-dot l4" />
            <span>Nhiều</span>
          </span>
        </div>
      </div>
    </Card>
  )
}
