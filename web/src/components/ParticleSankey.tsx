import { useEffect, useMemo, useRef, useState } from 'react'
import { FlowEdge, fmtNum } from '../api'
import { providerLabel } from '../suggest'

export type SankeyMode = 'all' | 'models' | 'providers'

type NodeItem = {
  id: string
  label: string
  col: number
  x: number
  y: number
  w: number
  h: number
  value: number
  requests: number
  tokens: number
  active: number
  color: string
}

type LinkItem = {
  id: string
  source: NodeItem
  target: NodeItem
  sy: number
  ty: number
  thickness: number
  value: number
  requests: number
  tokens: number
  cached: number
  latencyMs: number
  active: number
}

type Particle = {
  linkIdx: number
  t: number
  speed: number
  offset: number
  radius: number
  active: boolean
}

const MAX_NODES_PER_COL = 7
const NODE_W = 10

function cubicBezier(p0: number, p1: number, p2: number, p3: number, t: number): number {
  const u = 1 - t
  return u * u * u * p0 + 3 * u * u * t * p1 + 3 * u * t * t * p2 + t * t * t * p3
}

function buildGraph(edges: FlowEdge[], mode: SankeyMode, width: number, height: number) {
  const padX = 128
  const padY = 26
  const usableH = Math.max(120, height - padY * 2)

  // Aggregate pairwise links according to selected mode.
  type RawLink = {
    srcId: string
    srcLabel: string
    srcCol: number
    dstId: string
    dstLabel: string
    dstCol: number
    requests: number
    tokens: number
    cached: number
    latencyWeighted: number
    active: number
  }
  const linkMap = new Map<string, RawLink>()
  const pushLink = (
    srcCol: number,
    srcKey: string,
    srcLabel: string,
    dstCol: number,
    dstKey: string,
    dstLabel: string,
    e: FlowEdge,
  ) => {
    const srcId = `${srcCol}:${srcKey}`
    const dstId = `${dstCol}:${dstKey}`
    const id = `${srcId}->${dstId}`
    const cur = linkMap.get(id) ?? {
      srcId,
      srcLabel,
      srcCol,
      dstId,
      dstLabel,
      dstCol,
      requests: 0,
      tokens: 0,
      cached: 0,
      latencyWeighted: 0,
      active: 0,
    }
    cur.requests += e.requests
    cur.tokens += e.total_tokens
    cur.cached += e.cached_tokens
    cur.latencyWeighted += e.avg_latency_ms * Math.max(1, e.requests)
    cur.active += e.active_count
    linkMap.set(id, cur)
  }

  for (const e of edges) {
    const cKey = e.client_id || '_direct'
    const cLabel = e.client_name || 'Trực tiếp'
    const mKey = e.model || 'unknown'
    const pKey = e.provider || 'unknown'
    const pLabel = providerLabel(pKey)
    if (mode === 'all') {
      pushLink(0, cKey, cLabel, 1, mKey, mKey, e)
      pushLink(1, mKey, mKey, 2, pKey, pLabel, e)
    } else if (mode === 'models') {
      pushLink(0, cKey, cLabel, 1, mKey, mKey, e)
    } else {
      pushLink(0, mKey, mKey, 1, pKey, pLabel, e)
    }
  }

  const rawLinks = [...linkMap.values()]
  if (rawLinks.length === 0) return { nodes: [] as NodeItem[], links: [] as LinkItem[] }

  const colCount = mode === 'all' ? 3 : 2
  const weightOf = (l: RawLink) => Math.max(1, l.requests + l.active * 6)

  // Build nodes per column and cap to top N to preserve clean minimalist readability.
  const nodeTotals = new Map<string, { id: string; label: string; col: number; weight: number; requests: number; tokens: number; active: number }>()
  for (const l of rawLinks) {
    const w = weightOf(l)
    const add = (id: string, label: string, col: number) => {
      const cur = nodeTotals.get(id) ?? { id, label, col, weight: 0, requests: 0, tokens: 0, active: 0 }
      cur.weight += w
      cur.requests += l.requests
      cur.tokens += l.tokens
      cur.active += l.active
      nodeTotals.set(id, cur)
    }
    add(l.srcId, l.srcLabel, l.srcCol)
    add(l.dstId, l.dstLabel, l.dstCol)
  }

  const keptIds = new Set<string>()
  const cols: (typeof nodeTotals extends Map<string, infer V> ? V[] : never)[] = Array.from({ length: colCount }, () => [])
  for (const n of nodeTotals.values()) cols[n.col].push(n)
  for (let c = 0; c < colCount; c++) {
    cols[c].sort((a, b) => b.active - a.active || b.weight - a.weight)
    cols[c] = cols[c].slice(0, MAX_NODES_PER_COL)
    for (const n of cols[c]) keptIds.add(n.id)
  }

  const filteredLinks = rawLinks.filter((l) => keptIds.has(l.srcId) && keptIds.has(l.dstId))
  if (filteredLinks.length === 0) return { nodes: [] as NodeItem[], links: [] as LinkItem[] }

  const colColors =
    colCount === 3
      ? ['#171717', '#F0521F', '#525252']
      : mode === 'models'
        ? ['#171717', '#F0521F']
        : ['#F0521F', '#171717']

  // Position nodes vertically in each column.
  const nodeMap = new Map<string, NodeItem>()
  const nodes: NodeItem[] = []
  const nodeGap = 14
  for (let c = 0; c < colCount; c++) {
    const list = cols[c]
    const totalW = list.reduce((s, n) => s + n.weight, 0) || 1
    const availH = Math.max(40, usableH - nodeGap * Math.max(0, list.length - 1))
    const x = colCount === 2 ? (c === 0 ? padX : width - padX - NODE_W) : padX + (c / (colCount - 1)) * (width - padX * 2 - NODE_W)
    let y = padY
    // Center vertically if total height is smaller than canvas.
    const heights = list.map((n) => Math.max(14, (n.weight / totalW) * availH))
    const usedH = heights.reduce((a, b) => a + b, 0) + nodeGap * Math.max(0, list.length - 1)
    if (usedH < usableH) y = padY + (usableH - usedH) / 2

    list.forEach((n, idx) => {
      const h = heights[idx]
      const item: NodeItem = {
        id: n.id,
        label: n.label,
        col: c,
        x,
        y,
        w: NODE_W,
        h,
        value: n.weight,
        requests: n.requests,
        tokens: n.tokens,
        active: n.active,
        color: n.active > 0 ? '#F0521F' : colColors[c],
      }
      nodeMap.set(item.id, item)
      nodes.push(item)
      y += h + nodeGap
    })
  }

  // Compute stacked ribbon offsets at source and target nodes.
  const srcOffsets = new Map<string, number>()
  const dstOffsets = new Map<string, number>()
  const srcTotals = new Map<string, number>()
  const dstTotals = new Map<string, number>()
  for (const l of filteredLinks) {
    const w = weightOf(l)
    srcTotals.set(l.srcId, (srcTotals.get(l.srcId) ?? 0) + w)
    dstTotals.set(l.dstId, (dstTotals.get(l.dstId) ?? 0) + w)
  }

  filteredLinks.sort((a, b) => {
    const sa = nodeMap.get(a.srcId)!.y
    const sb = nodeMap.get(b.srcId)!.y
    if (sa !== sb) return sa - sb
    return nodeMap.get(a.dstId)!.y - nodeMap.get(b.dstId)!.y
  })

  const links: LinkItem[] = filteredLinks.map((l) => {
    const src = nodeMap.get(l.srcId)!
    const dst = nodeMap.get(l.dstId)!
    const w = weightOf(l)
    const sh = Math.max(3, (w / (srcTotals.get(l.srcId) || 1)) * src.h)
    const th = Math.max(3, (w / (dstTotals.get(l.dstId) || 1)) * dst.h)
    const sOff = srcOffsets.get(l.srcId) ?? 0
    const tOff = dstOffsets.get(l.dstId) ?? 0
    srcOffsets.set(l.srcId, sOff + sh)
    dstOffsets.set(l.dstId, tOff + th)
    return {
      id: `${l.srcId}->${l.dstId}`,
      source: src,
      target: dst,
      sy: src.y + Math.min(src.h - sh / 2, sOff + sh / 2),
      ty: dst.y + Math.min(dst.h - th / 2, tOff + th / 2),
      thickness: Math.max(3, Math.min(sh, th)),
      value: w,
      requests: l.requests,
      tokens: l.tokens,
      cached: l.cached,
      latencyMs: l.requests > 0 ? Math.round(l.latencyWeighted / l.requests) : 0,
      active: l.active,
    }
  })

  return { nodes, links }
}

export default function ParticleSankey({
  edges,
  mode,
  inFlightTotal,
}: {
  edges: FlowEdge[]
  mode: SankeyMode
  inFlightTotal: number
}) {
  const wrapRef = useRef<HTMLDivElement>(null)
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const [size, setSize] = useState({ width: 760, height: 290 })
  const [hoverLinkId, setHoverLinkId] = useState<string | null>(null)
  const [hoverNodeId, setHoverNodeId] = useState<string | null>(null)
  const [mousePos, setMousePos] = useState<{ x: number; y: number } | null>(null)

  useEffect(() => {
    const el = wrapRef.current
    if (!el) return
    const update = () => {
      const rect = el.getBoundingClientRect()
      if (rect.width > 100) {
        setSize({ width: Math.round(rect.width), height: Math.max(260, Math.min(340, Math.round(rect.width * 0.36))) })
      }
    }
    update()
    const obs = new ResizeObserver(update)
    obs.observe(el)
    return () => obs.disconnect()
  }, [])

  const graph = useMemo(() => buildGraph(edges, mode, size.width, size.height), [edges, mode, size.width, size.height])

  // Animate glowing particles smoothly along each cubic Bézier Sankey ribbon.
  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas || graph.links.length === 0) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return

    const dpr = Math.min(2, window.devicePixelRatio || 1)
    canvas.width = Math.round(size.width * dpr)
    canvas.height = Math.round(size.height * dpr)

    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches

    // Seed particles proportional to link activity (active realtime links emit denser, faster streams).
    const particles: Particle[] = []
    graph.links.forEach((link, idx) => {
      const count = link.active > 0 ? Math.min(18, 6 + link.active * 3) : Math.min(7, Math.max(2, Math.round(Math.log2(link.requests + 2))))
      for (let i = 0; i < count; i++) {
        particles.push({
          linkIdx: idx,
          t: Math.random(),
          speed: link.active > 0 ? 0.0055 + Math.random() * 0.0038 : 0.0018 + Math.random() * 0.0015,
          offset: (Math.random() - 0.5) * Math.max(2, link.thickness * 0.62),
          radius: link.active > 0 ? 2.1 + Math.random() * 1.1 : 1.4 + Math.random() * 0.6,
          active: link.active > 0,
        })
      }
    })

    let rafId = 0
    const render = () => {
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
      ctx.clearRect(0, 0, size.width, size.height)

      const isDark = document.documentElement.getAttribute('data-theme') === 'dark'
      const accent = isDark ? '#ff6433' : '#f0521f'
      const neutral = isDark ? 'rgba(220,220,220,0.55)' : 'rgba(90,90,90,0.45)'

      for (const p of particles) {
        const l = graph.links[p.linkIdx]
        if (!l) continue
        if (!reducedMotion) {
          p.t += p.speed
          if (p.t > 1) p.t -= 1
        }
        const dimmed =
          (hoverLinkId && hoverLinkId !== l.id) || (hoverNodeId && l.source.id !== hoverNodeId && l.target.id !== hoverNodeId)

        const x0 = l.source.x + l.source.w
        const x3 = l.target.x
        const cx = (x0 + x3) / 2
        const px = cubicBezier(x0, cx, cx, x3, p.t)
        const py = cubicBezier(l.sy, l.sy, l.ty, l.ty, p.t) + p.offset
        const edgeFade = Math.sin(p.t * Math.PI)
        const alpha = (dimmed ? 0.14 : p.active ? 0.95 : 0.62) * Math.max(0.15, edgeFade)

        ctx.save()
        ctx.globalAlpha = alpha
        if (p.active) {
          ctx.shadowColor = accent
          ctx.shadowBlur = 7
          ctx.fillStyle = accent
        } else {
          ctx.fillStyle = hoverLinkId === l.id || hoverNodeId === l.source.id || hoverNodeId === l.target.id ? accent : neutral
        }
        ctx.beginPath()
        ctx.arc(px, py, p.radius, 0, Math.PI * 2)
        ctx.fill()
        ctx.restore()
      }

      if (!reducedMotion) {
        rafId = window.requestAnimationFrame(render)
      }
    }

    rafId = window.requestAnimationFrame(render)
    return () => window.cancelAnimationFrame(rafId)
  }, [graph, size.width, size.height, hoverLinkId, hoverNodeId])

  const hoveredLink = hoverLinkId ? graph.links.find((l) => l.id === hoverLinkId) : null
  const hoveredNode = !hoveredLink && hoverNodeId ? graph.nodes.find((n) => n.id === hoverNodeId) : null

  const colHeaders =
    mode === 'all' ? ['Client / Khoá', 'Model', 'Nhà cung cấp'] : mode === 'models' ? ['Client / Khoá', 'Model'] : ['Model', 'Nhà cung cấp']

  if (graph.links.length === 0) {
    return (
      <div className="sankey-empty" ref={wrapRef}>
        <div className="sankey-empty-ring">
          <span className="sankey-pulse" />
        </div>
        <div className="strong small">Chưa có luồng kết nối trong khoảng thời gian này</div>
        <div className="muted xs">
          Khi ứng dụng gọi API qua proxy, sơ đồ Particle Flow sẽ hiển thị luồng Client → Model → Provider trực tiếp tại đây.
        </div>
      </div>
    )
  }

  return (
    <div
      className="sankey-wrap"
      ref={wrapRef}
      onMouseMove={(e) => {
        const rect = e.currentTarget.getBoundingClientRect()
        setMousePos({ x: e.clientX - rect.left, y: e.clientY - rect.top })
      }}
      onMouseLeave={() => {
        setHoverLinkId(null)
        setHoverNodeId(null)
        setMousePos(null)
      }}
    >
      <div className="sankey-cols-head">
        {colHeaders.map((h) => (
          <span key={h}>{h}</span>
        ))}
      </div>

      <div className="sankey-stage" style={{ height: size.height }}>
        <svg className="sankey-svg" width={size.width} height={size.height} viewBox={`0 0 ${size.width} ${size.height}`}>
          <defs>
            {graph.links.map((l) => (
              <linearGradient key={`g-${l.id}`} id={`sk-${l.id.replace(/[^a-zA-Z0-9_-]/g, '_')}`} x1="0%" y1="0%" x2="100%" y2="0%">
                <stop offset="0%" stopColor={l.active > 0 ? 'var(--accent)' : 'var(--text-2)'} stopOpacity={l.active > 0 ? 0.34 : 0.14} />
                <stop offset="100%" stopColor={l.active > 0 ? 'var(--accent)' : 'var(--accent)'} stopOpacity={l.active > 0 ? 0.22 : 0.08} />
              </linearGradient>
            ))}
          </defs>

          {/* Sankey ribbons */}
          {graph.links.map((l) => {
            const x0 = l.source.x + l.source.w
            const x3 = l.target.x
            const cx = (x0 + x3) / 2
            const d = `M ${x0} ${l.sy} C ${cx} ${l.sy}, ${cx} ${l.ty}, ${x3} ${l.ty}`
            const highlighted = hoverLinkId === l.id || hoverNodeId === l.source.id || hoverNodeId === l.target.id
            const dimmed = (hoverLinkId && hoverLinkId !== l.id) || (hoverNodeId && !highlighted)
            const gradId = `sk-${l.id.replace(/[^a-zA-Z0-9_-]/g, '_')}`
            return (
              <path
                key={l.id}
                d={d}
                fill="none"
                stroke={highlighted ? 'var(--accent)' : `url(#${gradId})`}
                strokeOpacity={dimmed ? 0.15 : highlighted ? 0.42 : 1}
                strokeWidth={Math.max(2.5, l.thickness)}
                className="sankey-link"
                onMouseEnter={() => {
                  setHoverLinkId(l.id)
                  setHoverNodeId(null)
                }}
              />
            )
          })}

          {/* Nodes & crisp labels */}
          {graph.nodes.map((n) => {
            const isLeft = n.col === 0
            const isRight = n.col === (mode === 'all' ? 2 : 1)
            const highlighted = hoverNodeId === n.id
            const labelX = isLeft ? n.x - 10 : isRight ? n.x + n.w + 10 : n.x + n.w / 2
            const anchor = isLeft ? 'end' : isRight ? 'start' : 'middle'
            const labelY = isLeft || isRight ? n.y + n.h / 2 : n.y - 7
            const shortLabel = n.label.length > 20 ? `${n.label.slice(0, 19)}…` : n.label

            return (
              <g
                key={n.id}
                className="sankey-node"
                onMouseEnter={() => {
                  setHoverNodeId(n.id)
                  setHoverLinkId(null)
                }}
              >
                <rect
                  x={n.x}
                  y={n.y}
                  width={n.w}
                  height={n.h}
                  rx={5}
                  fill={n.active > 0 || highlighted ? 'var(--accent)' : n.col === 1 && mode === 'all' ? 'var(--accent)' : 'var(--primary)'}
                  opacity={hoverNodeId && !highlighted ? 0.45 : 0.92}
                />
                {n.active > 0 && <circle cx={n.x + n.w / 2} cy={n.y + 5} r={2.5} fill="#ffffff" />}
                <text
                  x={labelX}
                  y={labelY}
                  textAnchor={anchor}
                  dominantBaseline={isLeft || isRight ? 'central' : 'auto'}
                  className="sankey-label"
                >
                  {shortLabel}
                </text>
                {(isLeft || isRight) && (
                  <text
                    x={labelX}
                    y={labelY + 13}
                    textAnchor={anchor}
                    dominantBaseline="central"
                    className="sankey-sublabel"
                  >
                    {n.active > 0 ? `${n.active} live · ` : ''}
                    {fmtNum(n.requests)} lượt
                  </text>
                )}
              </g>
            )
          })}
        </svg>

        <canvas ref={canvasRef} className="sankey-canvas" />

        {mousePos && (hoveredLink || hoveredNode) && (
          <div
            className="chart-tooltip sankey-tip"
            style={{
              left: Math.min(size.width - 110, Math.max(110, mousePos.x)),
              top: Math.max(8, mousePos.y - 78),
            }}
          >
            {hoveredLink ? (
              <>
                <div className="chart-tooltip-date">
                  {hoveredLink.source.label} → {hoveredLink.target.label}
                </div>
                {hoveredLink.active > 0 && (
                  <div className="chart-tooltip-row">
                    <span className="chart-tooltip-key">
                      <i className="chart-tooltip-dot" /> Đang chạy
                    </span>
                    <b className="accent-text">{hoveredLink.active} kết nối</b>
                  </div>
                )}
                <div className="chart-tooltip-row">
                  <span className="chart-tooltip-key">Lượt gọi</span>
                  <b>{fmtNum(hoveredLink.requests)}</b>
                </div>
                <div className="chart-tooltip-row">
                  <span className="chart-tooltip-key">Token</span>
                  <b>{fmtNum(hoveredLink.tokens)}</b>
                </div>
                {hoveredLink.cached > 0 && (
                  <div className="chart-tooltip-row">
                    <span className="chart-tooltip-key">Cache read</span>
                    <b style={{ color: 'var(--green)' }}>{fmtNum(hoveredLink.cached)}</b>
                  </div>
                )}
                {hoveredLink.latencyMs > 0 && (
                  <div className="chart-tooltip-row">
                    <span className="chart-tooltip-key">Độ trễ TB</span>
                    <b>{fmtNum(hoveredLink.latencyMs)} ms</b>
                  </div>
                )}
              </>
            ) : hoveredNode ? (
              <>
                <div className="chart-tooltip-date">{hoveredNode.label}</div>
                {hoveredNode.active > 0 && (
                  <div className="chart-tooltip-row">
                    <span className="chart-tooltip-key">
                      <i className="chart-tooltip-dot" /> Đang chạy
                    </span>
                    <b className="accent-text">{hoveredNode.active} kết nối</b>
                  </div>
                )}
                <div className="chart-tooltip-row">
                  <span className="chart-tooltip-key">Lượt gọi</span>
                  <b>{fmtNum(hoveredNode.requests)}</b>
                </div>
                <div className="chart-tooltip-row">
                  <span className="chart-tooltip-key">Tổng token</span>
                  <b>{fmtNum(hoveredNode.tokens)}</b>
                </div>
              </>
            ) : null}
          </div>
        )}
      </div>

      <div className="sankey-foot">
        <span className="row gap-sm xs muted">
          <span className={`live-dot ${inFlightTotal > 0 ? 'on' : ''}`} />
          {inFlightTotal > 0 ? `${inFlightTotal} kết nối đang truyền trực tiếp` : 'Đang lắng nghe kết nối mới realtime'}
        </span>
        <span className="xs muted">{graph.links.length} tuyến luồng · lưu trong SQLite</span>
      </div>
    </div>
  )
}
