import { Component, ComponentType, ErrorInfo, FormEvent, ReactNode, useCallback, useEffect, useState } from 'react'
import { ApiError, getKey, health, listAccountAlerts, listClientKeys, listCredentials, serverId, setKey } from './api'
import { ToastProvider } from './ui'
import {
  IconBell,
  IconBook,
  IconGrid,
  IconKey,
  IconLogOut,
  IconMenu,
  IconMoon,
  IconPie,
  IconServer,
  IconSettings,
  IconSidebar,
  IconSpark,
  IconSun,
  IconTerminal,
  IconUsers,
  IconZap,
} from './icons'
import Dashboard from './pages/Dashboard'
import Accounts from './pages/Accounts'
import ClientKeys from './pages/ClientKeys'
import Providers from './pages/Providers'
import Models from './pages/Models'
import Quota from './pages/Quota'
import Optimizer from './pages/Optimizer'
import Settings from './pages/Settings'
import Logs from './pages/Logs'
import Guide from './pages/Guide'

type Route = 'dashboard' | 'accounts' | 'providers' | 'models' | 'quota' | 'optimizer' | 'keys' | 'settings' | 'logs' | 'guide'

type NavItem = {
  id: Route
  label: string
  group: string
  Icon: ComponentType<{ size?: number }>
}

const NAV_GROUPS: { title: string; items: NavItem[] }[] = [
  {
    title: 'Không gian',
    items: [
      { id: 'dashboard', label: 'Tổng quan', group: 'Không gian', Icon: IconGrid },
      { id: 'models', label: 'Model', group: 'Không gian', Icon: IconSpark },
      { id: 'quota', label: 'Hạn mức', group: 'Không gian', Icon: IconPie },
      { id: 'optimizer', label: 'Tối ưu & Cache', group: 'Không gian', Icon: IconZap },
    ],
  },
  {
    title: 'Nguồn & Truy cập',
    items: [
      { id: 'accounts', label: 'Tài khoản OAuth', group: 'Nguồn & Truy cập', Icon: IconUsers },
      { id: 'providers', label: 'API key nguồn', group: 'Nguồn & Truy cập', Icon: IconServer },
      { id: 'keys', label: 'Khoá truy cập', group: 'Nguồn & Truy cập', Icon: IconKey },
    ],
  },
  {
    title: 'Hệ thống',
    items: [
      { id: 'logs', label: 'Nhật ký', group: 'Hệ thống', Icon: IconTerminal },
      { id: 'guide', label: 'Hướng dẫn', group: 'Hệ thống', Icon: IconBook },
    ],
  },
]

const ALL_NAV: NavItem[] = [
  ...NAV_GROUPS.flatMap((g) => g.items),
  { id: 'settings', label: 'Cấu hình', group: 'Hệ thống', Icon: IconSettings },
]

const readRoute = (): Route => {
  const id = window.location.hash.replace(/^#\/?/, '').split('?')[0]
  return (ALL_NAV.find((n) => n.id === id)?.id ?? 'dashboard') as Route
}

const THEME_KEY = 'onehub.theme'

function readInitialTheme(): 'light' | 'dark' {
  try {
    const saved = localStorage.getItem(THEME_KEY)
    if (saved === 'dark' || saved === 'light') return saved
  } catch {
    /* ignore storage errors */
  }
  return 'light'
}

type ShellMeta = {
  ok: boolean
  activeCreds: number
  totalCreds: number
  totalKeys: number
  alerts: number
}

export default function App() {
  const [authed, setAuthed] = useState<boolean | null>(null)
  const [route, setRoute] = useState<Route>(readRoute)
  const [menuOpen, setMenuOpen] = useState(false)
  const [collapsed, setCollapsed] = useState(false)
  const [theme, setTheme] = useState<'light' | 'dark'>(readInitialTheme)
  const [meta, setMeta] = useState<ShellMeta | null>(null)

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme)
    try {
      localStorage.setItem(THEME_KEY, theme)
    } catch {
      /* ignore storage errors */
    }
  }, [theme])

  useEffect(() => {
    const onHash = () => {
      setRoute(readRoute())
      setMenuOpen(false)
    }
    const onUnauthorized = () => setAuthed(false)
    window.addEventListener('hashchange', onHash)
    window.addEventListener('onehub:unauthorized', onUnauthorized)
    return () => {
      window.removeEventListener('hashchange', onHash)
      window.removeEventListener('onehub:unauthorized', onUnauthorized)
    }
  }, [])

  useEffect(() => {
    if (!getKey()) return setAuthed(false)
    serverId()
      .then(() => setAuthed(true))
      .catch(() => setAuthed(false))
  }, [])

  const loadMeta = useCallback(async () => {
    const [ok, creds, ck, alerts] = await Promise.all([
      health(),
      listCredentials().catch(() => []),
      listClientKeys().catch(() => ({ keys: [], groups: [], tags: [] })),
      listAccountAlerts().catch(() => []),
    ])
    const activeCreds = creds.filter((c) => !c.disabled && !c.unavailable).length
    setMeta({
      ok,
      activeCreds,
      totalCreds: creds.length,
      totalKeys: ck.keys?.length ?? 0,
      alerts: alerts.length,
    })
  }, [])

  useEffect(() => {
    if (!authed) return
    loadMeta()
  }, [authed, route, loadMeta])

  const logout = () => {
    setKey('', false)
    setAuthed(false)
  }

  if (authed === null) return <div className="center-screen muted small">Đang kết nối…</div>

  const currentNav = ALL_NAV.find((n) => n.id === route) ?? ALL_NAV[0]
  const activeRatio = meta && meta.totalCreds > 0 ? Math.round((meta.activeCreds / meta.totalCreds) * 100) : meta?.ok ? 100 : 0

  const badgeFor = (id: Route) => {
    if (!meta) return undefined
    if (id === 'accounts' && meta.totalCreds > 0) return meta.totalCreds
    if (id === 'keys' && meta.totalKeys > 0) return meta.totalKeys
    return undefined
  }

  return (
    <ToastProvider>
      {!authed ? (
        <Login onDone={() => setAuthed(true)} />
      ) : (
        <div className={`shell ${menuOpen ? 'menu-open' : ''} ${collapsed ? 'sidebar-collapsed' : ''}`}>
          <aside className="sidebar">
            <div className="sidebar-head">
              <a className="brand" href="#/dashboard">
                <span className="brand-mark" aria-hidden>
                  <svg width="15" height="15" viewBox="0 0 24 24" fill="currentColor">
                    <circle cx="6.5" cy="12" r="2.2" />
                    <circle cx="12" cy="12" r="2.2" />
                    <circle cx="17.5" cy="12" r="2.2" />
                  </svg>
                </span>
                <span className="brand-text">
                  <span className="brand-name">ONEhub</span>
                  <span className="brand-sub">Proxy console</span>
                </span>
              </a>
              <button
                type="button"
                className="icon-btn ghost sm collapse-toggle"
                onClick={() => setCollapsed((v) => !v)}
                title={collapsed ? 'Mở rộng thanh bên' : 'Thu gọn thanh bên'}
                aria-label={collapsed ? 'Mở rộng thanh bên' : 'Thu gọn thanh bên'}
              >
                <IconSidebar size={15} />
              </button>
            </div>

            <nav className="nav-scroll" aria-label="Điều hướng chính">
              {NAV_GROUPS.map((g) => (
                <div key={g.title} className="nav-group">
                  <div className="nav-label">{g.title}</div>
                  {g.items.map(({ id, label, Icon }) => {
                    const count = badgeFor(id)
                    return (
                      <a
                        key={id}
                        href={`#/${id}`}
                        className={`nav-item ${route === id ? 'active' : ''}`}
                        title={collapsed ? label : undefined}
                      >
                        <Icon size={16} />
                        <span className="nav-text">{label}</span>
                        {count !== undefined && <span className="nav-badge">{count}</span>}
                      </a>
                    )
                  })}
                </div>
              ))}
            </nav>

            <div className="sidebar-foot">
              <a
                href="#/settings"
                className={`nav-item ${route === 'settings' ? 'active' : ''}`}
                title={collapsed ? 'Cấu hình' : undefined}
              >
                <IconSettings size={16} />
                <span className="nav-text">Cấu hình</span>
              </a>

              <div className="sidebar-status">
                <div className="sidebar-status-head">
                  <span className="strong">Máy chủ</span>
                  <span className="muted">{meta ? (meta.ok ? `${activeRatio}%` : 'Tắt') : '…'}</span>
                </div>
                <div className={`sidebar-status-bar ${meta && !meta.ok ? 'off' : meta && meta.alerts > 0 ? 'warn' : ''}`}>
                  <span style={{ width: `${meta ? (meta.ok ? Math.max(8, activeRatio) : 100) : 0}%` }} />
                </div>
                <div className="xs muted">
                  {meta
                    ? meta.ok
                      ? `${meta.activeCreds}/${meta.totalCreds} tài khoản sẵn sàng`
                      : 'Không phản hồi /healthz'
                    : 'Đang kiểm tra…'}
                </div>
              </div>
            </div>
          </aside>

          <div className="backdrop" onClick={() => setMenuOpen(false)} />

          <div className="workspace">
            <div className="topbar">
              <div className="row gap">
                <button type="button" className="icon-btn ghost" onClick={() => setMenuOpen((v) => !v)} aria-label="Mở menu">
                  <IconMenu size={18} />
                </button>
                <span className="brand-name">ONEhub Proxy</span>
              </div>
              <div className="row gap-sm">
                <button
                  type="button"
                  className="icon-btn sm"
                  onClick={() => setTheme((t) => (t === 'light' ? 'dark' : 'light'))}
                  aria-label="Đổi giao diện sáng/tối"
                >
                  {theme === 'light' ? <IconMoon size={14} /> : <IconSun size={14} />}
                </button>
                <button type="button" className="icon-btn sm" onClick={logout} aria-label="Đăng xuất">
                  <IconLogOut size={14} />
                </button>
              </div>
            </div>

            <header className="top-utility">
              <div className="crumb-pill" aria-label="Vị trí hiện tại">
                <span>{currentNav.group}</span>
                <span className="crumb-sep">/</span>
                <b>{currentNav.label}</b>
              </div>
              <div className="utility-actions">
                <a
                  href="#/accounts"
                  className="icon-btn"
                  title={meta?.alerts ? `${meta.alerts} cảnh báo tài khoản` : 'Không có cảnh báo'}
                  aria-label="Cảnh báo tài khoản"
                >
                  <IconBell size={15} />
                  {meta && meta.alerts > 0 && <span className="alert-dot" />}
                </a>
                <button
                  type="button"
                  className="icon-btn"
                  onClick={() => setTheme((t) => (t === 'light' ? 'dark' : 'light'))}
                  title={theme === 'light' ? 'Chuyển sang giao diện tối' : 'Chuyển sang giao diện sáng'}
                  aria-label="Đổi giao diện sáng/tối"
                >
                  {theme === 'light' ? <IconMoon size={15} /> : <IconSun size={15} />}
                </button>
                <button type="button" className="icon-btn" onClick={logout} title="Đăng xuất" aria-label="Đăng xuất">
                  <IconLogOut size={15} />
                </button>
              </div>
            </header>

            <main className="content">
              <PageErrorBoundary resetKey={route}>
                {route === 'dashboard' && <Dashboard />}
                {route === 'accounts' && <Accounts />}
                {route === 'providers' && <Providers />}
                {route === 'models' && <Models />}
                {route === 'quota' && <Quota />}
                {route === 'optimizer' && <Optimizer />}
                {route === 'keys' && <ClientKeys />}
                {route === 'settings' && <Settings />}
                {route === 'logs' && <Logs />}
                {route === 'guide' && <Guide />}
              </PageErrorBoundary>
            </main>
          </div>
        </div>
      )}
    </ToastProvider>
  )
}

class PageErrorBoundary extends Component<{ resetKey: string; children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null }

  static getDerivedStateFromError(error: Error) {
    return { error }
  }

  componentDidUpdate(prevProps: { resetKey: string }) {
    if (prevProps.resetKey !== this.props.resetKey && this.state.error) {
      this.setState({ error: null })
    }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error('ONEhub page render error:', error, info)
  }

  render() {
    if (!this.state.error) return this.props.children
    return (
      <div className="card stack">
        <div className="strong">Không thể hiển thị trang này</div>
        <div className="alert err" style={{ marginBottom: 0 }}>
          {this.state.error.message || String(this.state.error)}
        </div>
        <div className="row gap">
          <button type="button" className="btn primary" onClick={() => this.setState({ error: null })}>
            Thử tải lại trang
          </button>
          <a href="#/dashboard" className="btn">
            Về Tổng quan
          </a>
        </div>
      </div>
    )
  }
}

function Login({ onDone }: { onDone: () => void }) {
  const [key, setValue] = useState('')
  const [remember, setRemember] = useState(true)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    setKey(key.trim(), remember)
    try {
      await serverId()
      onDone()
    } catch (err) {
      setKey('', false)
      if (err instanceof ApiError && err.status === 404) {
        setError('Management API đang tắt. Hãy đặt management.secret-key trong config.yaml rồi khởi động lại server.')
      } else if (err instanceof ApiError && err.status === 403) {
        setError(`Bị từ chối: ${err.message}. Nếu truy cập từ máy khác, bật management.allow-remote: true.`)
      } else if (err instanceof ApiError && err.status === 401) {
        setError('Management key không đúng.')
      } else {
        setError(err instanceof Error ? err.message : String(err))
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="center-screen">
      <form className="card login" onSubmit={submit}>
        <div className="brand big">
          <span className="brand-mark" aria-hidden>
            <svg width="18" height="18" viewBox="0 0 24 24" fill="currentColor">
              <circle cx="6.5" cy="12" r="2.2" />
              <circle cx="12" cy="12" r="2.2" />
              <circle cx="17.5" cy="12" r="2.2" />
            </svg>
          </span>
          <span className="brand-text">
            <span className="brand-name">ONEhub Proxy</span>
            <span className="brand-sub">Management console</span>
          </span>
        </div>
        <p className="muted small">
          Nhập <code>management.secret-key</code> trong <code>config.yaml</code> để truy cập bảng điều khiển.
        </p>
        <label className="field">
          <span>Management key</span>
          <input
            type="password"
            autoFocus
            value={key}
            onChange={(e) => setValue(e.target.value)}
            placeholder="••••••••"
            required
          />
        </label>
        <label className="check">
          <input type="checkbox" checked={remember} onChange={(e) => setRemember(e.target.checked)} />
          <span>Ghi nhớ trên trình duyệt này</span>
        </label>
        {error && <div className="alert err">{error}</div>}
        <button className="btn primary block" disabled={busy || !key.trim()}>
          {busy ? 'Đang kiểm tra…' : 'Đăng nhập'}
        </button>
        <p className="xs muted">Chưa có key? Xem mục “Cài đặt lần đầu” trong HUONG_DAN.md.</p>
      </form>
    </div>
  )
}
