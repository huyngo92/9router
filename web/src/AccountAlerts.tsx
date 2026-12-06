import { useState } from 'react'
import { AccountAlert, dismissAccountAlert, errorText, retryAccountAlert } from './api'
import { IconAlert, IconArrowUpRight } from './icons'
import { useToast } from './ui'

const TITLES: Record<string, string> = {
  VALIDATION_REQUIRED: 'Google yêu cầu xác minh tài khoản',
  TOS_VIOLATION: 'Tài khoản bị khoá do vi phạm điều khoản',
  PROMPT_REJECTED: 'Google từ chối prompt — nguy cơ bị khoá tài khoản',
}

const fmtTime = (iso?: string) => (iso ? new Date(iso).toLocaleTimeString('vi-VN', { hour: '2-digit', minute: '2-digit' }) : '')

// Guidance shown when the provider did not return a direct link.
function fallbackSteps(a: AccountAlert) {
  if (a.reason === 'VALIDATION_REQUIRED')
    return (
      <>
        Mở ứng dụng <b>Antigravity</b> (hoặc{' '}
        <a href="https://accounts.google.com/" target="_blank" rel="noreferrer">
          accounts.google.com
        </a>
        ), đăng nhập bằng tài khoản này và làm theo yêu cầu xác minh.
      </>
    )
  if (a.reason === 'PROMPT_REJECTED')
    return (
      <>
        Request đã được dừng, tài khoản <b>chưa</b> bị khoá. Nên ngừng gửi prompt của client này (ví dụ Claude Code) qua tài khoản
        Antigravity, hoặc chuyển model sang nguồn khác.
      </>
    )
  return <>Liên hệ nhà cung cấp để khiếu nại, hoặc tắt tài khoản này trong danh sách.</>
}

export function AlertCard({ a, onChanged, compact = false }: { a: AccountAlert; onChanged: () => void; compact?: boolean }) {
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const cooling = a.next_retry_after && new Date(a.next_retry_after).getTime() > Date.now()
  // A refused prompt is only a warning: nothing to fix on the account, so no retry.
  const warningOnly = a.reason === 'PROMPT_REJECTED'

  const retry = async () => {
    setBusy(true)
    try {
      await retryAccountAlert(a.auth_index)
      toast('Đã cho tài khoản hoạt động lại. Hãy bấm Kiểm tra để xác nhận.')
      onChanged()
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const dismiss = async () => {
    try {
      await dismissAccountAlert(a.auth_index)
      onChanged()
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  return (
    <div className={`alert-card ${a.reason === 'TOS_VIOLATION' ? 'danger' : ''}`}>
      <span className="alert-card-icon">
        <IconAlert size={18} />
      </span>
      <div className="alert-card-body">
        <b>{TITLES[a.reason] ?? a.reason}</b>
        {!compact && (a.account || a.name) && <span className="mono xs muted">{a.account || a.name}</span>}
        {a.message && <span className="small">“{a.message}”</span>}
        <span className="small muted">
          {a.action_url ? 'Bấm nút bên cạnh, đăng nhập đúng tài khoản trên và làm theo hướng dẫn.' : fallbackSteps(a)}
          {!warningOnly && (
            <>
              {' '}
              Xong thì bấm <b>Đã xử lý, thử lại</b>.
            </>
          )}
        </span>
        {warningOnly && a.at && <span className="muted xs">Lần gần nhất lúc {fmtTime(a.at)}.</span>}
        {cooling && <span className="muted xs">Đang tạm ngưng tài khoản tới {fmtTime(a.next_retry_after)}.</span>}
      </div>
      <div className="alert-card-actions">
        {a.action_url && (
          <a className="btn sm primary" href={a.action_url} target="_blank" rel="noreferrer noopener">
            <span>{a.reason === 'VALIDATION_REQUIRED' ? 'Xác minh' : a.action_text || 'Khiếu nại'}</span>
            <IconArrowUpRight size={13} />
          </a>
        )}
        {!warningOnly && (
          <button type="button" className="btn sm" disabled={busy} onClick={retry}>
            Đã xử lý, thử lại
          </button>
        )}
        {a.learn_more_url && (
          <a className="btn sm ghost" href={a.learn_more_url} target="_blank" rel="noreferrer noopener">
            Tìm hiểu
          </a>
        )}
        <button type="button" className="btn sm ghost" onClick={dismiss}>
          {warningOnly ? 'Đã hiểu' : 'Bỏ qua'}
        </button>
      </div>
    </div>
  )
}

export function AlertList({ alerts, onChanged }: { alerts: AccountAlert[]; onChanged: () => void }) {
  if (!alerts.length) return null
  return (
    <div className="alert-list">
      {alerts.map((a) => (
        <AlertCard key={a.auth_index} a={a} onChanged={onChanged} />
      ))}
    </div>
  )
}
