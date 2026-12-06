import { useEffect, useRef, useState } from 'react'
import { ApiError, errorText, mgmt } from '../api'
import { IconRefresh, IconTrash } from '../icons'
import { Badge, Card, Modal, PageHeader, SearchField, Segmented, Spinner, useToast } from '../ui'

type LogResp = { lines: string[]; 'line-count': number; 'latest-timestamp': number }
type LogScope = 'all' | 'warn' | 'err'

const level = (line: string) => (/\berror\b|\[error\]|level=error/i.test(line) ? 'err' : /\bwarn(ing)?\b|level=warn/i.test(line) ? 'warn' : '')

export default function Logs() {
  const toast = useToast()
  const [lines, setLines] = useState<string[] | null>(null)
  const [error, setError] = useState('')
  const [disabled, setDisabled] = useState(false)
  const [auto, setAuto] = useState(true)
  const [filter, setFilter] = useState('')
  const [scope, setScope] = useState<LogScope>('all')
  const [confirmClear, setConfirmClear] = useState(false)
  const boxRef = useRef<HTMLDivElement>(null)

  const load = async () => {
    try {
      const r = await mgmt<LogResp>('/observability/logs?limit=500')
      setLines(r.lines ?? [])
      setError('')
      setDisabled(false)
    } catch (e) {
      if (e instanceof ApiError && e.status === 400 && /disabled/.test(e.message)) setDisabled(true)
      else setError(errorText(e))
    }
  }

  useEffect(() => {
    load()
    if (!auto) return
    const t = window.setInterval(load, 4000)
    return () => window.clearInterval(t)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [auto])

  useEffect(() => {
    const el = boxRef.current
    if (el && auto) el.scrollTop = el.scrollHeight
  }, [lines, auto])

  const enableFileLogging = async () => {
    try {
      await mgmt('/config', { method: 'PATCH', body: { observability: { logs: { 'logging-to-file': true } } } })
      toast('Đã bật ghi log ra file')
      setTimeout(load, 1500)
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const clear = async () => {
    try {
      await mgmt('/observability/logs', { method: 'DELETE' })
      toast('Đã xoá log')
      setConfirmClear(false)
      load()
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const allLines = lines ?? []
  const warnCount = allLines.filter((l) => level(l) === 'warn').length
  const errCount = allLines.filter((l) => level(l) === 'err').length
  const shown = allLines.filter((l) => {
    if (scope !== 'all' && level(l) !== scope) return false
    return !filter || l.toLowerCase().includes(filter.toLowerCase())
  })

  return (
    <>
      <PageHeader
        title="Nhật ký"
        desc="500 dòng log gần nhất của server theo thời gian thực."
        controls={
          !disabled && (
            <>
              <Segmented
                value={scope}
                onChange={setScope}
                options={[
                  { value: 'all', label: 'Tất cả', count: allLines.length },
                  { value: 'warn', label: 'Cảnh báo', count: warnCount },
                  { value: 'err', label: 'Lỗi', count: errCount },
                ]}
              />
              <SearchField value={filter} onChange={setFilter} placeholder="Lọc dòng log…" />
              <label className="check">
                <input type="checkbox" checked={auto} onChange={(e) => setAuto(e.target.checked)} />
                <span>Tự cập nhật</span>
              </label>
              {auto && (
                <Badge tone="green" dot>
                  Trực tiếp
                </Badge>
              )}
            </>
          )
        }
        actions={
          !disabled && (
            <>
              <button type="button" className="btn" onClick={load}>
                <IconRefresh size={14} />
                <span>Làm mới</span>
              </button>
              <button type="button" className="btn ghost danger" onClick={() => setConfirmClear(true)}>
                <IconTrash size={14} />
                <span>Xoá log</span>
              </button>
            </>
          )
        }
      />

      {disabled ? (
        <Card>
          <div className="row between wrap gap">
            <div>
              <div className="strong">Server đang tắt ghi log ra file</div>
              <div className="muted small">Bật tuỳ chọn logging-to-file để theo dõi nhật ký trực tiếp tại đây.</div>
            </div>
            <button type="button" className="btn primary" onClick={enableFileLogging}>
              Bật ghi log
            </button>
          </div>
        </Card>
      ) : (
        <Card className="tight">
          {error && <div className="alert err">{error}</div>}
          {lines === null ? (
            <Spinner />
          ) : (
            <div className="logbox" ref={boxRef}>
              {shown.length === 0 ? (
                <div className="muted">Chưa có dòng log phù hợp.</div>
              ) : (
                shown.map((l, i) => (
                  <div key={i} className={`logline ${level(l)}`}>
                    {l}
                  </div>
                ))
              )}
            </div>
          )}
        </Card>
      )}

      <Modal
        open={confirmClear}
        title="Xoá toàn bộ file log?"
        onClose={() => setConfirmClear(false)}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setConfirmClear(false)}>
              Huỷ
            </button>
            <button type="button" className="btn danger-solid" onClick={clear}>
              Xoá log
            </button>
          </>
        }
      >
        <p className="small muted">Thao tác này sẽ xoá toàn bộ nội dung file log hiện tại trên máy chủ.</p>
      </Modal>
    </>
  )
}
