import { useEffect, useState } from 'react'
import { LocalRuntimeStatus, errorText, fetchUpstreamModels, getConfigPath, putConfigPath, scanLocalRuntimes } from '../api'
import { IconArrowUpRight, IconPlus, IconRefresh, IconSliders, IconSpark, IconTrash } from '../icons'
import { TIERS, rankIds, suggestIds } from '../suggest'
import { Badge, Card, Empty, Modal, PageHeader, SearchField, Segmented, Spinner, maskKey, useLoad, useToast } from '../ui'

type KeyEntry = { 'api-key'?: string; [k: string]: unknown }
type ModelEntry = { name: string; alias?: string; [k: string]: unknown }
type Group = {
  name?: string
  'base-url'?: string
  prefix?: string
  disabled?: boolean
  keys?: KeyEntry[]
  models?: ModelEntry[]
  [k: string]: unknown
}

const KINDS = [
  { id: 'openai-compatibility', name: 'OpenAI tương thích', url: 'https://openrouter.ai/api/v1', needModels: true, desc: 'OpenRouter, NVIDIA NIM, Groq, Cerebras, DeepSeek, Ollama, LM Studio… bất kỳ API nào theo chuẩn OpenAI.' },
  { id: 'gemini', name: 'Gemini API', url: 'https://generativelanguage.googleapis.com', needModels: false, desc: 'API key từ Google AI Studio (có gói Free-tier).' },
  { id: 'claude', name: 'Anthropic Claude', url: 'https://api.anthropic.com', needModels: false, desc: 'API key Anthropic hoặc gateway tương thích Messages API.' },
  { id: 'codex', name: 'OpenAI (Codex)', url: 'https://api.openai.com/v1', needModels: false, desc: 'API key OpenAI dùng cho các model Codex/GPT.' },
  { id: 'xai', name: 'xAI Grok', url: 'https://api.x.ai/v1', needModels: false, desc: 'API key từ console.x.ai.' },
  { id: 'meta', name: 'Meta Muse', url: 'https://api.meta.ai/v1', needModels: false, desc: 'API key Meta AI (Muse Code).' },
] as const

type Kind = (typeof KINDS)[number]['id']

type FreeTierPreset = {
  id: string
  title: string
  badge: string
  kind: Kind
  groupName: string
  baseUrl?: string
  prefix?: string
  keyUrl: string
  note: string
  starterModels: ModelEntry[]
}

const FREE_TIER_PRESETS: FreeTierPreset[] = [
  {
    id: 'nvidia-nim',
    title: 'NVIDIA NIM',
    badge: 'Free Credits hào phóng',
    kind: 'openai-compatibility',
    groupName: 'nvidia-nim',
    baseUrl: 'https://integrate.api.nvidia.com/v1',
    keyUrl: 'https://build.nvidia.com/settings/api-keys',
    note: 'Cung cấp Nemotron, DeepSeek R1/V3, Qwen Coder tốc độ cao miễn phí cho tài khoản nhà phát triển NVIDIA.',
    starterModels: [
      { name: 'nvidia/llama-3.3-nemotron-super-49b-v1', alias: 'nim-nemotron-49b' },
      { name: 'deepseek-ai/deepseek-r1', alias: 'nim-deepseek-r1' },
      { name: 'qwen/qwen2.5-coder-32b-instruct', alias: 'nim-qwen-coder' },
    ],
  },
  {
    id: 'openrouter-free',
    title: 'OpenRouter (Free Router)',
    badge: 'Nhiều model :free',
    kind: 'openai-compatibility',
    groupName: 'openrouter-free',
    baseUrl: 'https://openrouter.ai/api/v1',
    keyUrl: 'https://openrouter.ai/keys',
    note: 'Tự động chọn model miễn phí qua openrouter/free hoặc gọi trực tiếp các model hậu tố :free.',
    starterModels: [
      { name: 'openrouter/free', alias: 'or-free' },
      { name: 'deepseek/deepseek-chat-v3-0324:free', alias: 'or-deepseek-free' },
      { name: 'qwen/qwen3-coder:free', alias: 'or-qwen-coder' },
    ],
  },
  {
    id: 'groq',
    title: 'Groq Cloud (LPU)',
    badge: 'Free Tier siêu tốc',
    kind: 'openai-compatibility',
    groupName: 'groq',
    baseUrl: 'https://api.groq.com/openai/v1',
    keyUrl: 'https://console.groq.com/keys',
    note: 'Tốc độ sinh token cực nhanh cho Llama 3.3 70B và Qwen QwQ, rất hợp gán cho tầng Haiku / Nhanh.',
    starterModels: [
      { name: 'llama-3.3-70b-versatile', alias: 'groq-llama-70b' },
      { name: 'qwen-qwq-32b', alias: 'groq-qwq-32b' },
    ],
  },
  {
    id: 'cerebras',
    title: 'Cerebras Inference',
    badge: 'Free Tier ~2000 tok/s',
    kind: 'openai-compatibility',
    groupName: 'cerebras',
    baseUrl: 'https://api.cerebras.ai/v1',
    keyUrl: 'https://cloud.cerebras.ai',
    note: 'Hạn mức miễn phí theo ngày rất lớn, tốc độ phản hồi gần như tức thì.',
    starterModels: [
      { name: 'llama-3.3-70b', alias: 'cerebras-llama-70b' },
      { name: 'qwen-3-32b', alias: 'cerebras-qwen-32b' },
    ],
  },
  {
    id: 'codestral',
    title: 'Mistral Codestral',
    badge: 'Chuyên lập trình',
    kind: 'openai-compatibility',
    groupName: 'codestral',
    baseUrl: 'https://codestral.mistral.ai/v1',
    keyUrl: 'https://console.mistral.ai/codestral',
    note: 'Endpoint Codestral chuyên biệt cho tác vụ sinh code, sửa lỗi và hoàn thiện hàm.',
    starterModels: [{ name: 'codestral-latest', alias: 'codestral' }],
  },
  {
    id: 'github-models',
    title: 'GitHub Models',
    badge: 'Dùng GitHub PAT',
    kind: 'openai-compatibility',
    groupName: 'github-models',
    baseUrl: 'https://models.inference.ai.azure.com',
    keyUrl: 'https://github.com/settings/tokens',
    note: 'Dùng Personal Access Token của GitHub để trải nghiệm miễn phí GPT-4o, DeepSeek-R1.',
    starterModels: [
      { name: 'gpt-4o', alias: 'gh-gpt-4o' },
      { name: 'DeepSeek-R1', alias: 'gh-deepseek-r1' },
    ],
  },
  {
    id: 'google-aistudio',
    title: 'Google AI Studio (Gemini)',
    badge: 'Free Tier chính hãng',
    kind: 'gemini',
    groupName: 'aistudio-free',
    keyUrl: 'https://aistudio.google.com/apikey',
    note: 'Tạo API key miễn phí tại Google AI Studio để dùng Gemini 2.5 Flash / Pro ngữ cảnh 1M token.',
    starterModels: [],
  },
  {
    id: 'qwen-dashscope',
    title: 'Alibaba Qwen (Model Studio)',
    badge: 'Gói Free Quota',
    kind: 'openai-compatibility',
    groupName: 'alibaba-qwen',
    baseUrl: 'https://dashscope-intl.aliyuncs.com/compatible-mode/v1',
    keyUrl: 'https://bailian.console.aliyun.com',
    note: 'Endpoint quốc tế (Singapore) cho dòng Qwen Coder / Qwen Plus.',
    starterModels: [{ name: 'qwen-coder-plus', alias: 'qwen-coder' }],
  },
]

// Removes runtime-only fields that config reads add for display.
function clean<T>(value: T): T {
  if (Array.isArray(value)) return value.map(clean) as T
  if (value && typeof value === 'object') {
    const out: Record<string, unknown> = {}
    for (const [k, v] of Object.entries(value)) if (k !== 'auth_index') out[k] = clean(v)
    return out as T
  }
  return value
}

export default function Providers() {
  const toast = useToast()
  const [kind, setKind] = useState<Kind>('openai-compatibility')
  const [editing, setEditing] = useState<{ kindOverride?: Kind; index: number; group: Group; keyLink?: string } | null>(null)
  const [deleting, setDeleting] = useState<{ index: number; name: string } | null>(null)
  const [rawMode, setRawMode] = useState(false)
  const [catalogOpen, setCatalogOpen] = useState(false)
  const { data, loading, error, reload, setData } = useLoad(() => getConfigPath<Record<string, Group[]>>('api-keys', {}))
  const meta = KINDS.find((k) => k.id === kind)!
  const groups = Array.isArray(data?.[kind]) ? data[kind] : []

  const saveForKind = async (targetKind: Kind, next: Group[]) => {
    try {
      await putConfigPath(`api-keys/${targetKind}`, clean(next))
      setData({ ...(data ?? {}), [targetKind]: next })
      toast('Đã lưu')
      reload()
      return true
    } catch (e) {
      toast(errorText(e), 'err')
      return false
    }
  }

  const save = (next: Group[]) => saveForKind(kind, next)

  const toggleGroup = (i: number) => save(groups.map((g, j) => (j === i ? { ...g, disabled: !g.disabled } : g)))
  const confirmRemove = async () => {
    if (!deleting) return
    if (await save(groups.filter((_, j) => j !== deleting.index))) setDeleting(null)
  }

  const applyPreset = (p: FreeTierPreset) => {
    setCatalogOpen(false)
    setKind(p.kind)
    const existingGroups = data?.[p.kind] ?? []
    let candidateName = p.groupName
    let suffix = 2
    const taken = new Set(existingGroups.map((g) => (g.name ?? '').toLowerCase()))
    while (taken.has(candidateName.toLowerCase())) {
      candidateName = `${p.groupName}-${suffix++}`
    }
    setEditing({
      kindOverride: p.kind,
      index: -1,
      keyLink: p.keyUrl,
      group: {
        name: candidateName,
        'base-url': p.baseUrl,
        prefix: p.prefix,
        keys: [],
        models: p.starterModels,
      },
    })
  }

  const quickAddLocalRuntime = async (rt: LocalRuntimeStatus) => {
    const compatGroups = [...(data?.['openai-compatibility'] ?? [])]
    const existingIdx = compatGroups.findIndex(
      (g) => (g['base-url'] ?? '').replace(/\/+$/, '') === rt.base_url.replace(/\/+$/, '') || (g.name ?? '').toLowerCase() === rt.id,
    )
    const modelEntries: ModelEntry[] = (rt.models ?? []).map((m) => ({
      name: m,
      alias: `${rt.id}/${m}`,
    }))
    if (modelEntries.length === 0) {
      setCatalogOpen(false)
      setKind('openai-compatibility')
      setEditing({
        kindOverride: 'openai-compatibility',
        index: existingIdx,
        group:
          existingIdx >= 0
            ? compatGroups[existingIdx]
            : { name: rt.id, 'base-url': rt.base_url, keys: [{ 'api-key': 'local' }], models: [] },
      })
      return
    }
    const nextGroup: Group = {
      ...(existingIdx >= 0 ? compatGroups[existingIdx] : {}),
      name: existingIdx >= 0 ? compatGroups[existingIdx].name || rt.id : rt.id,
      'base-url': rt.base_url,
      keys: existingIdx >= 0 && (compatGroups[existingIdx].keys?.length ?? 0) > 0 ? compatGroups[existingIdx].keys : [{ 'api-key': 'local' }],
      models: modelEntries,
    }
    const nextList = existingIdx >= 0 ? compatGroups.map((g, i) => (i === existingIdx ? nextGroup : g)) : [...compatGroups, nextGroup]
    if (await saveForKind('openai-compatibility', nextList)) {
      setKind('openai-compatibility')
      setCatalogOpen(false)
      toast(`Đã kết nối ${rt.name} (${modelEntries.length} model)`)
    }
  }

  const editingKindMeta = editing ? KINDS.find((k) => k.id === (editing.kindOverride ?? kind))! : meta
  const editingKindGroups = editing ? (data?.[editingKindMeta.id] ?? []) : groups

  return (
    <>
      <PageHeader
        title="API key nguồn"
        desc={meta.desc}
        controls={
          <Segmented
            value={kind}
            onChange={setKind}
            options={KINDS.map((k) => ({
              value: k.id,
              label: k.name,
              count: data?.[k.id]?.length ?? 0,
            }))}
          />
        }
        actions={
          <>
            <button type="button" className="btn" onClick={() => setCatalogOpen(true)}>
              <IconSpark size={14} />
              <span>Kho Free-Tier & Local LLM</span>
            </button>
            <button type="button" className="btn" onClick={() => setRawMode(true)}>
              <IconSliders size={14} />
              <span>JSON</span>
            </button>
            <button
              type="button"
              className="btn primary"
              onClick={() =>
                setEditing({
                  index: -1,
                  group: { name: '', 'base-url': kind === 'openai-compatibility' ? '' : undefined, keys: [], models: [] },
                })
              }
            >
              <IconPlus size={14} />
              <span>Thêm nhóm</span>
            </button>
          </>
        }
      />

      {loading && !data ? (
        <Spinner />
      ) : error ? (
        <div className="alert err">{error}</div>
      ) : groups.length === 0 ? (
        <Card>
          <Empty>
            <div className="stack" style={{ alignItems: 'center' }}>
              <span>Chưa có nhóm {meta.name} nào. Bấm “Thêm nhóm” hoặc chọn nhanh từ kho mẫu miễn phí.</span>
              <button type="button" className="btn sm primary" onClick={() => setCatalogOpen(true)}>
                <IconSpark size={13} />
                <span>Mở Kho Free-Tier & Quét Local LLM</span>
              </button>
            </div>
          </Empty>
        </Card>
      ) : (
        <div className="grid two">
          {groups.map((g, i) => {
            const modelsList = g.models ?? []
            return (
              <Card
                key={i}
                className={g.disabled ? 'dim' : ''}
                title={
                  <>
                    <span>{g.name || `Nhóm ${i + 1}`}</span>
                    {g.disabled ? (
                      <Badge dot>Đã tắt</Badge>
                    ) : (
                      <Badge tone="green" dot>
                        Bật
                      </Badge>
                    )}
                  </>
                }
                actions={
                  <>
                    <label className="switch" title={g.disabled ? 'Bật nhóm' : 'Tắt nhóm'}>
                      <input type="checkbox" checked={!g.disabled} onChange={() => toggleGroup(i)} />
                      <span />
                    </label>
                    <button type="button" className="btn sm ghost" onClick={() => setEditing({ index: i, group: g })}>
                      Sửa
                    </button>
                    <button
                      type="button"
                      className="btn sm ghost danger icon-only"
                      title="Xoá nhóm"
                      aria-label="Xoá"
                      onClick={() => setDeleting({ index: i, name: g.name || `Nhóm ${i + 1}` })}
                    >
                      <IconTrash size={14} />
                    </button>
                  </>
                }
              >
                <dl className="kv">
                  <dt>Base URL</dt>
                  <dd className="mono small">{g['base-url'] || <span className="muted">mặc định ({meta.url})</span>}</dd>
                  {g.prefix && (
                    <>
                      <dt>Prefix</dt>
                      <dd className="mono">{g.prefix}/</dd>
                    </>
                  )}
                  <dt>Key</dt>
                  <dd>
                    {(g.keys ?? []).map((k) => (
                      <span key={String(k['api-key'])} className="chip mono">
                        {maskKey(String(k['api-key'] ?? ''))}
                      </span>
                    ))}
                  </dd>
                  <dt>Model</dt>
                  <dd>
                    {modelsList.length === 0 ? (
                      <span className="muted small">tất cả</span>
                    ) : (
                      <>
                        {modelsList.slice(0, 6).map((m) => (
                          <span key={`${m.name}-${m.alias ?? ''}`} className="chip mono">
                            {m.alias ? `${m.alias} → ${m.name}` : m.name}
                          </span>
                        ))}
                        {modelsList.length > 6 && <span className="chip muted">+{modelsList.length - 6} khác</span>}
                      </>
                    )}
                  </dd>
                </dl>
              </Card>
            )
          })}
        </div>
      )}

      {catalogOpen && (
        <FreeTierAndLocalModal
          onClose={() => setCatalogOpen(false)}
          onPickPreset={applyPreset}
          onQuickAddLocal={quickAddLocalRuntime}
        />
      )}

      {editing && (
        <GroupEditor
          kind={editingKindMeta}
          group={editing.group}
          keyLink={editing.keyLink}
          takenNames={editingKindGroups.filter((_, j) => j !== editing.index).map((g) => (g.name ?? '').toLowerCase())}
          onClose={() => setEditing(null)}
          onSave={async (g) => {
            const next = editing.index < 0 ? [...editingKindGroups, g] : editingKindGroups.map((x, j) => (j === editing.index ? g : x))
            if (await saveForKind(editingKindMeta.id, next)) setEditing(null)
          }}
        />
      )}
      {rawMode && (
        <RawEditor
          title={`api-keys.${kind}`}
          value={groups}
          onClose={() => setRawMode(false)}
          onSave={async (v) => (await save(v)) && setRawMode(false)}
        />
      )}
      <Modal
        open={!!deleting}
        title="Xoá nhóm nhà cung cấp?"
        onClose={() => setDeleting(null)}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setDeleting(null)}>
              Huỷ
            </button>
            <button type="button" className="btn danger-solid" onClick={confirmRemove}>
              Xoá
            </button>
          </>
        }
      >
        <p>
          Nhóm <b>{deleting?.name}</b> sẽ bị xoá khỏi <code>config.yaml</code>.
        </p>
      </Modal>
    </>
  )
}

function FreeTierAndLocalModal({
  onClose,
  onPickPreset,
  onQuickAddLocal,
}: {
  onClose: () => void
  onPickPreset: (p: FreeTierPreset) => void
  onQuickAddLocal: (rt: LocalRuntimeStatus) => void
}) {
  const [tab, setTab] = useState<'free' | 'local'>('free')
  const [runtimes, setRuntimes] = useState<LocalRuntimeStatus[] | null>(null)
  const [scanning, setScanning] = useState(false)
  const [scanErr, setScanErr] = useState('')

  const runScan = async () => {
    setScanning(true)
    setScanErr('')
    try {
      setRuntimes(await scanLocalRuntimes())
    } catch (e) {
      setScanErr(errorText(e))
    } finally {
      setScanning(false)
    }
  }

  useEffect(() => {
    if (tab === 'local' && runtimes === null && !scanning) {
      runScan()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab])

  return (
    <Modal
      open
      title="Kho Nguồn Miễn Phí (Free-Tier) & Quét Local LLM"
      onClose={onClose}
      footer={
        <button type="button" className="btn" onClick={onClose}>
          Đóng
        </button>
      }
    >
      <div className="stack">
        <div className="row between wrap gap">
          <Segmented
            size="sm"
            value={tab}
            onChange={setTab}
            options={[
              { value: 'free', label: 'API Miễn phí (Cloud Free-Tier)', count: FREE_TIER_PRESETS.length },
              { value: 'local', label: 'Quét máy chủ nội bộ (Local LLM)' },
            ]}
          />
          {tab === 'local' && (
            <button type="button" className="btn sm" disabled={scanning} onClick={runScan}>
              <IconRefresh size={13} />
              <span>{scanning ? 'Đang quét…' : 'Quét lại'}</span>
            </button>
          )}
        </div>

        {tab === 'free' ? (
          <div className="stack" style={{ maxHeight: '62vh', overflowY: 'auto', paddingRight: 4 }}>
            <p className="muted small" style={{ margin: 0 }}>
              Chọn một nhà cung cấp có hạn mức miễn phí bên dưới để điền sẵn Base URL và bộ model gợi ý — chỉ cần dán API key của bạn là dùng ngay cho Claude Code, Codex, Cursor…
            </p>
            {FREE_TIER_PRESETS.map((p) => (
              <div key={p.id} className="card tight" style={{ marginBottom: 0 }}>
                <div className="row between wrap gap">
                  <div style={{ flex: '1 1 260px' }}>
                    <div className="row gap-sm wrap">
                      <span className="strong">{p.title}</span>
                      <Badge tone="green">{p.badge}</Badge>
                    </div>
                    <p className="muted xs" style={{ margin: '4px 0 6px' }}>
                      {p.note}
                    </p>
                    <a className="xs" href={p.keyUrl} target="_blank" rel="noreferrer">
                      Lấy API key miễn phí ↗
                    </a>
                  </div>
                  <button type="button" className="btn sm primary" onClick={() => onPickPreset(p)}>
                    Chọn mẫu này
                  </button>
                </div>
              </div>
            ))}
          </div>
        ) : (
          <div className="stack">
            <p className="muted small" style={{ margin: 0 }}>
              Tự động kiểm tra các cổng Local LLM phổ biến trên máy này (<code>127.0.0.1</code>) và nhập toàn bộ model đang chạy chỉ với 1 cú nhấp.
            </p>
            {scanErr && <div className="alert err" style={{ marginBottom: 0 }}>{scanErr}</div>}
            {scanning && !runtimes ? (
              <p className="row gap">
                <Spinner /> Đang dò cổng Ollama (:11434), LM Studio (:1234), llama.cpp (:8080), vLLM (:8000)…
              </p>
            ) : (
              (runtimes ?? []).map((rt) => {
                const rtModels = rt.models ?? []
                return (
                  <div key={rt.id} className="card tight" style={{ marginBottom: 0 }}>
                    <div className="row between wrap gap">
                      <div>
                        <div className="row gap-sm wrap">
                          <span className="strong">{rt.name}</span>
                          {rt.online ? (
                            <Badge tone="green" dot>
                              Đang chạy · {rtModels.length} model{rt.latency_ms ? ` · ${rt.latency_ms}ms` : ''}
                            </Badge>
                          ) : (
                            <Badge dot>Chưa bật</Badge>
                          )}
                        </div>
                        <div className="xs mono muted" style={{ marginTop: 4 }}>
                          {rt.base_url} · {rt.hint}
                        </div>
                        {rtModels.length > 0 && (
                          <div className="chips" style={{ marginTop: 6 }}>
                            {rtModels.slice(0, 5).map((m) => (
                              <span key={m} className="chip mono">
                                {m}
                              </span>
                            ))}
                            {rtModels.length > 5 && <span className="chip muted">+{rtModels.length - 5}</span>}
                          </div>
                        )}
                      </div>
                      <button
                        type="button"
                        className={`btn sm ${rt.online ? 'primary' : ''}`}
                        onClick={() => onQuickAddLocal(rt)}
                      >
                        {rt.online && rtModels.length > 0 ? `Thêm 1 chạm (${rtModels.length})` : 'Điền sẵn cấu hình'}
                      </button>
                    </div>
                  </div>
                )
              })
            )}
          </div>
        )}
      </div>
    </Modal>
  )
}

function GroupEditor({
  kind,
  group,
  keyLink,
  takenNames,
  onClose,
  onSave,
}: {
  kind: (typeof KINDS)[number]
  group: Group
  keyLink?: string
  takenNames: string[]
  onClose: () => void
  onSave: (g: Group) => void
}) {
  const [name, setName] = useState(group.name ?? '')
  const [baseUrl, setBaseUrl] = useState(group['base-url'] ?? '')
  const [prefix, setPrefix] = useState(group.prefix ?? '')
  const [keys, setKeys] = useState((group.keys ?? []).map((k) => k['api-key']).filter(Boolean).join('\n'))
  const [models, setModels] = useState((group.models ?? []).map((m) => (m.alias && m.alias !== m.name ? `${m.name} = ${m.alias}` : m.name)).join('\n'))
  const [err, setErr] = useState('')
  const [upstream, setUpstream] = useState<string[] | null>(null)
  const [fetching, setFetching] = useState(false)

  const loadUpstream = async () => {
    const firstKey = keys
      .split('\n')
      .map((k) => k.trim())
      .find(Boolean)
    if (!firstKey) return setErr('Nhập ít nhất một API key trước khi lấy danh sách model (với Local LLM có thể nhập "local").')
    setErr('')
    setFetching(true)
    try {
      const ids = await fetchUpstreamModels(kind.id, baseUrl.trim(), firstKey)
      if (!ids.length) setErr('Nhà cung cấp không trả về model nào.')
      else setUpstream(ids)
    } catch (e) {
      setErr(`Không lấy được danh sách model: ${errorText(e)}`)
    } finally {
      setFetching(false)
    }
  }

  const submit = () => {
    const keyList = keys
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean)
    const modelList = models
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean)
      .map((line) => {
        const [upstreamId, alias] = line.split('=').map((s) => s.trim())
        return { upstream: upstreamId, alias }
      })
    if (!name.trim()) return setErr('Cần đặt tên nhóm.')
    if (takenNames.includes(name.trim().toLowerCase())) return setErr('Tên nhóm đã tồn tại.')
    if (kind.id === 'openai-compatibility' && !baseUrl.trim()) return setErr('Cần nhập Base URL.')
    if (kind.id === 'openai-compatibility' && modelList.length === 0) return setErr('Nhà cung cấp OpenAI tương thích cần ít nhất một model.')
    if (kind.id !== 'openai-compatibility' && keyList.length === 0) return setErr('Cần ít nhất một API key.')

    const oldKeys = new Map((group.keys ?? []).map((k) => [k['api-key'], k]))
    const oldModels = new Map((group.models ?? []).map((m) => [m.name, m]))
    const next: Group = { ...group, name: name.trim() }
    if (baseUrl.trim()) next['base-url'] = baseUrl.trim()
    else delete next['base-url']
    if (prefix.trim()) next.prefix = prefix.trim()
    else delete next.prefix
    next.keys = keyList.map((k) => ({ ...(oldKeys.get(k) ?? {}), 'api-key': k }))
    if (modelList.length) {
      next.models = modelList.map(({ upstream: u, alias }) => {
        const m: ModelEntry = { ...(oldModels.get(u) ?? {}), name: u }
        if (alias) m.alias = alias
        else delete m.alias
        return m
      })
    } else delete next.models
    if (!next.keys.length) delete next.keys
    onSave(next)
  }

  return (
    <Modal
      open
      title={group.name && takenNames.length >= 0 ? `Cấu hình nhóm: ${group.name}` : `Thêm nhóm ${kind.name}`}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            Huỷ
          </button>
          <button type="button" className="btn primary" onClick={submit}>
            Lưu
          </button>
        </>
      }
    >
      <div className="stack">
        {keyLink && (
          <div className="alert info" style={{ marginBottom: 0, justifyContent: 'space-between' }}>
            <span>Mẫu cấu hình đã điền sẵn Base URL và Model gợi ý.</span>
            <a className="btn sm" href={keyLink} target="_blank" rel="noreferrer">
              <span>Lấy API key</span>
              <IconArrowUpRight size={12} />
            </a>
          </div>
        )}
        <label className="field">
          <span>Tên nhóm</span>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} placeholder="vd: nvidia-nim" />
        </label>
        <label className="field">
          <span>Base URL {kind.id !== 'openai-compatibility' && <em className="muted">(để trống = mặc định)</em>}</span>
          <input className="input mono" value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} placeholder={kind.url} />
        </label>
        <label className="field">
          <span>
            API key <em className="muted">(mỗi dòng một key — xoay vòng tự động; Local LLM điền <code>local</code>)</em>
          </span>
          <textarea className="input mono" rows={3} value={keys} onChange={(e) => setKeys(e.target.value)} placeholder="nvapi-... hoặc sk-..." />
        </label>
        <div className="field">
          <div className="row between gap">
            <span>
              Model <em className="muted">(<code>model-gốc</code> hoặc <code>model-gốc = tên-tắt</code>{kind.needModels ? '' : '; trống = tất cả'})</em>
            </span>
            <button type="button" className="btn sm" disabled={fetching} onClick={loadUpstream}>
              {fetching ? 'Đang lấy…' : 'Lấy từ nhà cung cấp'}
            </button>
          </div>
          <textarea
            className="input mono"
            rows={4}
            value={models}
            onChange={(e) => setModels(e.target.value)}
            placeholder={'deepseek/deepseek-chat = deepseek\nmoonshotai/kimi-k2'}
          />
          {baseUrl.includes('openrouter.ai') &&
            name.toLowerCase().includes('free') &&
            models
              .split('\n')
              .map((l) => l.split('=')[0].trim())
              .some((id) => id && id !== 'openrouter/free' && !id.endsWith(':free')) && (
              <div className="alert warn small" style={{ justifyContent: 'space-between', marginBottom: 0, flexWrap: 'wrap' }}>
                <span>
                  Nhóm <b>{name}</b> đang chứa các model trả phí (không có hậu tố <code>:free</code>), dễ bị lỗi{' '}
                  <code>402 Insufficient Credits</code> khi gọi từ Claude Code.
                </span>
                <button
                  type="button"
                  className="btn sm"
                  onClick={() => {
                    const kept = models
                      .split('\n')
                      .map((l) => l.trim())
                      .filter((l) => {
                        const id = l.split('=')[0].trim()
                        return id === 'openrouter/free' || id.endsWith(':free')
                      })
                    setModels(
                      kept.length > 0
                        ? kept.join('\n')
                        : 'openrouter/free = or-free\ndeepseek/deepseek-chat-v3-0324:free = or-deepseek-free\nqwen/qwen3-coder:free = or-qwen-coder',
                    )
                  }}
                >
                  Chỉ giữ model :free
                </button>
              </div>
            )}
          {upstream && (
            <ModelPicker
              ids={upstream}
              groupName={name}
              baseUrl={baseUrl}
              existing={models
                .split('\n')
                .map((l) => l.split('=')[0].trim())
                .filter(Boolean)}
              onAdd={(ids) => {
                setModels((cur) => [cur.trim(), ...ids].filter(Boolean).join('\n'))
                setUpstream(null)
              }}
              onClose={() => setUpstream(null)}
            />
          )}
        </div>
        <label className="field">
          <span>
            Prefix <em className="muted">(tuỳ chọn — client gọi <code>prefix/model</code> để buộc dùng nhóm này)</em>
          </span>
          <input className="input mono" value={prefix} onChange={(e) => setPrefix(e.target.value)} />
        </label>
        {err && <div className="alert err">{err}</div>}
      </div>
    </Modal>
  )
}

export function RawEditor<T>({ title, value, onClose, onSave }: { title: string; value: T; onClose: () => void; onSave: (v: T) => void }) {
  const [text, setText] = useState(JSON.stringify(clean(value), null, 2))
  const [err, setErr] = useState('')
  const submit = () => {
    try {
      onSave(JSON.parse(text))
    } catch (e) {
      setErr(`JSON không hợp lệ: ${errorText(e)}`)
    }
  }
  return (
    <Modal
      open
      title={`Sửa JSON: ${title}`}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            Huỷ
          </button>
          <button type="button" className="btn primary" onClick={submit}>
            Lưu
          </button>
        </>
      }
    >
      <div className="stack">
        <p className="muted small">
          Chỉnh trực tiếp mảng cấu hình cho các tuỳ chọn nâng cao (headers, proxy-url từng key, priority, excluded-models…). Xem chú thích trong <code>config.example.yaml</code>.
        </p>
        <textarea className="input mono editor" rows={18} value={text} onChange={(e) => setText(e.target.value)} spellCheck={false} />
        {err && <div className="alert err">{err}</div>}
      </div>
    </Modal>
  )
}

function ModelPicker({
  ids,
  groupName,
  baseUrl,
  existing,
  onAdd,
  onClose,
}: {
  ids: string[]
  groupName?: string
  baseUrl?: string
  existing: string[]
  onAdd: (ids: string[]) => void
  onClose: () => void
}) {
  const isOpenRouter = Boolean(baseUrl?.includes('openrouter.ai'))
  const defaultFreeOnly = Boolean(isOpenRouter && groupName?.toLowerCase().includes('free'))
  const [freeOnly, setFreeOnly] = useState(defaultFreeOnly)
  const skip = new Set(existing)
  const poolIds = freeOnly ? ids.filter((id) => id === 'openrouter/free' || id.endsWith(':free')) : ids
  const ranked = rankIds(poolIds)
  const suggested = suggestIds(ranked, skip)
  const [q, setQ] = useState('')
  const [chatOnly, setChatOnly] = useState(true)
  const [picked, setPicked] = useState<Set<string>>(() => new Set(suggested.slice(0, 3)))

  const toggle = (id: string) =>
    setPicked((s) => {
      const n = new Set(s)
      if (n.has(id)) n.delete(id)
      else n.add(id)
      return n
    })

  const filtered = ranked.filter((m) => (!chatOnly || m.chat) && (!q || m.id.toLowerCase().includes(q.toLowerCase())))
  const tierBadge = (tier: string) => TIERS.find((t) => t.id === tier)?.label

  return (
    <div className="picker">
      <div className="row between wrap gap">
        <b className="small">{poolIds.length} model từ nhà cung cấp</b>
        <div className="row gap wrap">
          {isOpenRouter && (
            <label className="check">
              <input
                type="checkbox"
                checked={freeOnly}
                onChange={(e) => {
                  const next = e.target.checked
                  setFreeOnly(next)
                  const nextPool = next ? ids.filter((id) => id === 'openrouter/free' || id.endsWith(':free')) : ids
                  setPicked(new Set(suggestIds(rankIds(nextPool), skip).slice(0, 3)))
                }}
              />
              <span>Chỉ model miễn phí (:free)</span>
            </label>
          )}
          <label className="check">
            <input type="checkbox" checked={chatOnly} onChange={(e) => setChatOnly(e.target.checked)} />
            <span>Chỉ model chat</span>
          </label>
          <button type="button" className="btn sm ghost" onClick={onClose}>
            Đóng
          </button>
        </div>
      </div>
      {suggested.length > 0 && (
        <div className="picker-suggest">
          <div className="row between">
            <span className="xs muted">Gợi ý (mới nhất mỗi hãng):</span>
            <button type="button" className="btn sm ghost" onClick={() => setPicked(new Set(suggested))}>
              Chọn tất cả gợi ý
            </button>
          </div>
          <div className="chips">
            {suggested.map((id) => {
              const r = ranked.find((x) => x.id === id)!
              const on = picked.has(id)
              return (
                <button key={id} type="button" className={`tag ${on ? 'active' : ''}`} onClick={() => toggle(id)}>
                  <span className="mono">{id}</span> · {tierBadge(r.tier)}
                </button>
              )
            })}
          </div>
        </div>
      )}
      <SearchField value={q} onChange={setQ} placeholder="Tìm trong danh sách…" compact />
      <div className="picker-list">
        {filtered.slice(0, 200).map((m) => {
          const already = skip.has(m.id)
          return (
            <label key={m.id} className={`picker-item ${already ? 'dim' : ''}`}>
              <input type="checkbox" disabled={already} checked={already || picked.has(m.id)} onChange={() => toggle(m.id)} />
              <span className="mono">{m.id}</span>
              <span className="xs muted">{already ? 'đã có' : tierBadge(m.tier)}</span>
            </label>
          )
        })}
        {filtered.length > 200 && <div className="xs muted">Hiện 200/{filtered.length} — gõ thêm để lọc hẹp hơn.</div>}
      </div>
      <div className="row between">
        <span className="xs muted">Đã chọn {picked.size}</span>
        <button type="button" className="btn sm primary" disabled={!picked.size} onClick={() => onAdd([...picked])}>
          Thêm {picked.size} model
        </button>
      </div>
    </div>
  )
}
