import { ReactNode, createContext, useCallback, useContext, useEffect, useState } from 'react'
import { IconCheck, IconCopy, IconSearch, IconX } from './icons'

// ---- Toasts --------------------------------------------------------------

type Toast = { id: number; text: string; kind: 'ok' | 'err' }
const ToastCtx = createContext<(text: string, kind?: 'ok' | 'err') => void>(() => {})
export const useToast = () => useContext(ToastCtx)

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<Toast[]>([])
  const push = useCallback((text: string, kind: 'ok' | 'err' = 'ok') => {
    const id = Date.now() + Math.random()
    setItems((x) => [...x, { id, text, kind }])
    setTimeout(() => setItems((x) => x.filter((t) => t.id !== id)), 3800)
  }, [])
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div className="toasts" role="status" aria-live="polite">
        {items.map((t) => (
          <div key={t.id} className={`toast ${t.kind}`}>
            <span className="toast-dot" aria-hidden />
            <span>{t.text}</span>
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  )
}

// ---- Building blocks -----------------------------------------------------

export function Card({
  title,
  subtitle,
  actions,
  children,
  className = '',
}: {
  title?: ReactNode
  subtitle?: ReactNode
  actions?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section className={`card ${className}`}>
      {(title || actions) && (
        <header className="card-head">
          <div className="card-title-wrap">
            {title && <h2>{title}</h2>}
            {subtitle && <span className="card-sub">{subtitle}</span>}
          </div>
          {actions && <div className="row gap wrap">{actions}</div>}
        </header>
      )}
      {children}
    </section>
  )
}

export function SectionTitle({ title, subtitle, action }: { title: ReactNode; subtitle?: ReactNode; action?: ReactNode }) {
  return (
    <div className="section-head">
      <div className="section-head-left">
        <h3>{title}</h3>
        {subtitle && <span className="muted small">{subtitle}</span>}
      </div>
      {action && <div>{action}</div>}
    </div>
  )
}

export function PageHeader({
  title,
  desc,
  controls,
  actions,
}: {
  title: string
  desc?: ReactNode
  controls?: ReactNode
  actions?: ReactNode
}) {
  return (
    <div className="page-head">
      <div className="page-head-top">
        <div className="page-head-copy">
          <h1>{title}</h1>
          {desc && <p className="page-desc">{desc}</p>}
        </div>
        {!controls && actions && <div className="row gap wrap">{actions}</div>}
      </div>
      {controls && (
        <div className="page-controls">
          <div className="row gap wrap">{controls}</div>
          {actions && <div className="row gap wrap">{actions}</div>}
        </div>
      )}
    </div>
  )
}

export function Segmented<T extends string>({
  value,
  onChange,
  options,
  size = 'md',
}: {
  value: T
  onChange: (v: T) => void
  options: { value: T; label: ReactNode; count?: number }[]
  size?: 'sm' | 'md'
}) {
  return (
    <div className={`segmented ${size}`} role="tablist">
      {options.map((o) => {
        const active = o.value === value
        return (
          <button
            key={o.value}
            type="button"
            role="tab"
            aria-selected={active}
            className={active ? 'active' : ''}
            onClick={() => onChange(o.value)}
          >
            <span>{o.label}</span>
            {o.count !== undefined && o.count > 0 && <span className="seg-count">{o.count}</span>}
          </button>
        )
      })}
    </div>
  )
}

export function SearchField({
  value,
  onChange,
  placeholder = 'Tìm kiếm…',
  className = '',
  compact = false,
}: {
  value: string
  onChange: (v: string) => void
  placeholder?: string
  className?: string
  compact?: boolean
}) {
  return (
    <div className={`search-field ${compact ? 'sm' : ''} ${className}`}>
      <IconSearch size={14} className="search-icon" />
      <input value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} />
      {value && (
        <button type="button" className="search-clear" onClick={() => onChange('')} aria-label="Xoá tìm kiếm">
          <IconX size={13} />
        </button>
      )}
    </div>
  )
}

export function Badge({
  tone = 'gray',
  dot = false,
  children,
}: {
  tone?: 'green' | 'red' | 'amber' | 'gray' | 'blue' | 'accent'
  dot?: boolean
  children: ReactNode
}) {
  return (
    <span className={`badge ${tone}`}>
      {dot && <span className="badge-dot" aria-hidden />}
      {children}
    </span>
  )
}

export function CopyButton({ value, label = 'Chép', iconOnly = false }: { value: string; label?: string; iconOnly?: boolean }) {
  const [done, setDone] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value)
    } catch {
      const ta = document.createElement('textarea')
      ta.value = value
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      ta.remove()
    }
    setDone(true)
    setTimeout(() => setDone(false), 1500)
  }
  return (
    <button
      type="button"
      className={`btn sm ghost copy-btn ${done ? 'copied' : ''} ${iconOnly ? 'icon-only' : ''}`}
      onClick={copy}
      title={done ? 'Đã sao chép' : label}
      aria-label={done ? 'Đã sao chép' : label}
    >
      {done ? <IconCheck size={13} /> : <IconCopy size={13} />}
      {!iconOnly && <span>{done ? 'Đã chép' : label}</span>}
    </button>
  )
}

export function Code({ children, copy = true }: { children: string; copy?: boolean }) {
  return (
    <div className="code">
      <pre>{children}</pre>
      {copy && (
        <div className="code-copy">
          <CopyButton value={children} />
        </div>
      )}
    </div>
  )
}

export function Modal({
  open,
  title,
  onClose,
  children,
  footer,
}: {
  open: boolean
  title: string
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
}) {
  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])
  if (!open) return null
  return (
    <div className="modal-backdrop" onMouseDown={onClose}>
      <div className="modal" role="dialog" aria-modal="true" aria-label={title} onMouseDown={(e) => e.stopPropagation()}>
        <header className="modal-head">
          <h2>{title}</h2>
          <button type="button" className="icon-btn sm" onClick={onClose} aria-label="Đóng">
            <IconX size={15} />
          </button>
        </header>
        <div className="modal-body">{children}</div>
        {footer && <footer className="modal-foot">{footer}</footer>}
      </div>
    </div>
  )
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="empty">{children}</div>
}

export function Spinner() {
  return <span className="spinner" aria-label="Đang tải" />
}

// Runs an async loader and exposes loading/error/reload state.
export function useLoad<T>(loader: () => Promise<T>, deps: unknown[] = []) {
  const [data, setData] = useState<T | undefined>()
  const [error, setError] = useState<string>('')
  const [loading, setLoading] = useState(true)
  const reload = useCallback(async () => {
    setLoading(true)
    try {
      setData(await loader())
      setError('')
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setLoading(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps)
  useEffect(() => {
    reload()
  }, [reload])
  return { data, error, loading, reload, setData }
}

export const maskKey = (k: string) => (k.length <= 12 ? k : `${k.slice(0, 8)}…${k.slice(-4)}`)
