import { useEffect, useMemo, useState } from 'react'
import {
  AutoComboConfig,
  ComboTarget,
  HealthCheckConfig,
  ModelCombo,
  ModelProvider,
  OptimizerConfig,
  TierRoutingConfig,
  clearOptimizerCache,
  errorText,
  fmtNum,
  getModelsHealth,
  getOptimizer,
  getTelemetryFlow,
  listModelProviders,
  saveOptimizer,
  scanModelsHealth,
  syncAutoCombos,
} from '../api'
import { IconActivity, IconPlus, IconRefresh, IconSpark, IconTrash, IconZap } from '../icons'
import { isChatModel, providerLabel } from '../suggest'
import { Badge, Card, Code, CopyButton, Empty, Modal, PageHeader, SectionTitle, Spinner, useLoad, useToast } from '../ui'

const STRATEGIES: { id: ModelCombo['strategy']; label: string; desc: string }[] = [
  { id: 'round-robin', label: 'Xoay vòng đa Provider', desc: 'Chia tải xoay vòng qua các model/provider gọi được; tự failover ngay nếu gặp lỗi 429/5xx.' },
  { id: 'fallback', label: 'Fallback ưu tiên', desc: 'Ưu tiên model đầu (Subscription) → tự chuyển ngay sang Provider dự phòng khi gặp 429/lỗi.' },
  { id: 'complexity', label: 'Định tuyến độ phức tạp', desc: 'Prompt ngắn đi qua tầng Miễn phí/Giá rẻ; tác vụ code nặng/tools dùng tầng Subscription.' },
]

const TIER_LABELS: Record<ComboTarget['tier'], string> = {
  subscription: 'Subscription',
  cheap: 'Giá rẻ',
  free: 'Miễn phí',
}

const DEFAULT_HEALTH_CFG: HealthCheckConfig = {
  enabled: false,
  interval_minutes: 30,
  auto_remove_unhealthy: true,
  failure_threshold: 1,
  passive_circuit_breaker: true,
  passive_failure_threshold: 3,
  chat_only: true,
  concurrency: 3,
  auto_sync_combos: true,
}

const DEFAULT_AUTO_COMBO_CFG: AutoComboConfig = {
  enabled: false,
  verified_only: false,
  interleave_providers: true,
  create_tier_combos: true,
  bind_claude_tiers: false,
  prefix: 'auto',
}

export default function Optimizer() {
  const toast = useToast()
  const { data, loading, error, reload } = useLoad(async () => {
    const [opt, tel, providers, health] = await Promise.all([
      getOptimizer(),
      getTelemetryFlow(30).catch(() => null),
      listModelProviders().catch(() => [] as ModelProvider[]),
      getModelsHealth().catch(() => null),
    ])
    return { opt, tel, providers, health }
  })
  const [editingCombo, setEditingCombo] = useState<{ index: number; combo: ModelCombo } | null>(null)
  const [busy, setBusy] = useState(false)

  const modelChoices = useMemo(() => {
    const ids = new Set<string>()
    for (const cb of data?.opt.config?.combos ?? []) if (cb.name) ids.add(cb.name)
    for (const p of data?.providers ?? []) {
      for (const m of p.models ?? []) {
        if (m.id && !m.health?.blocked) ids.add(m.id)
      }
    }
    return [...ids].sort()
  }, [data])

  if (loading && !data) return <Spinner />
  if (error) return <div className="alert err">{error}</div>
  if (!data) return null

  const cfg = data.opt.config
  const combos = cfg.combos ?? []
  const healthCfg: HealthCheckConfig = { ...DEFAULT_HEALTH_CFG, ...(cfg.health_check ?? {}) }
  const autoComboCfg: AutoComboConfig = { ...DEFAULT_AUTO_COMBO_CFG, ...(cfg.auto_combo ?? {}) }
  const stats = data.opt.stats
  const cacheSum = data.tel?.cache_summary
  const healthSnap = data.health

  const updateConfig = async (next: OptimizerConfig, msg = 'Đã lưu cấu hình tối ưu') => {
    setBusy(true)
    try {
      await saveOptimizer(next)
      toast(msg)
      reload()
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const clearCache = async () => {
    setBusy(true)
    try {
      await clearOptimizerCache()
      toast('Đã xoá toàn bộ response cache trong SQLite')
      reload()
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const handleScanAndSync = async () => {
    setBusy(true)
    try {
      const snap = await scanModelsHealth({ sync_combos: true })
      if (snap.running) {
        toast(`Đang quét ${snap.scan_total} model trên nền và sẽ tự cập nhật Combo…`)
      } else {
        toast(`Quét hoàn tất: ${snap.scan_healthy} model sống, ${snap.scan_blocked} model lỗi đã loại & đồng bộ Combo!`)
      }
      reload()
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const handleGenerateAutoCombos = async (override?: Partial<AutoComboConfig>) => {
    setBusy(true)
    try {
      const merged = { ...autoComboCfg, ...(override ?? {}), enabled: true }
      const res = await syncAutoCombos(merged)
      if (res.summary.combos_generated.length === 0) {
        toast('Hiện chưa có model sống nào để tạo Combo (hãy bật tài khoản hoặc thêm API key trước).', 'err')
      } else {
        toast(
          `Đã tạo ${res.summary.combos_generated.length} Combo ghép ${res.summary.providers_merged} Provider (${res.summary.working_models} model chạy được)!`,
        )
      }
      reload()
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const removeCombo = (idx: number) => {
    updateConfig({ ...cfg, combos: combos.filter((_, i) => i !== idx) }, 'Đã xoá combo')
  }

  const toggleCombo = (idx: number) => {
    updateConfig(
      {
        ...cfg,
        combos: combos.map((c, i) => (i === idx ? { ...c, enabled: !c.enabled } : c)),
      },
      'Đã cập nhật trạng thái combo',
    )
  }

  const totalSaved = cacheSum?.total_saved_tokens ?? stats.rtk_saved_tokens + stats.cache_saved_tokens
  const hitRate = cacheSum ? Math.round(cacheSum.cache_hit_rate * 10) / 10 : 0

  return (
    <>
      <PageHeader
        title="Tối ưu, Tự lọc Model lỗi & Ghép đa Provider"
        desc="Tự động kiểm tra loại bỏ model chết, tự sinh Combo xoay vòng qua các model sống, ghép nhiều Provider khi gọi và tiết kiệm token bằng RTK + Cache."
        actions={
          <>
            <button type="button" className="btn" disabled={busy} onClick={handleScanAndSync}>
              <IconActivity size={14} />
              <span>Quét lỗi & Đồng bộ Combo</span>
            </button>
            <button type="button" className="btn" disabled={busy} onClick={() => handleGenerateAutoCombos()}>
              <IconZap size={14} />
              <span>Tự tạo Combo</span>
            </button>
            <button type="button" className="btn" onClick={reload}>
              <IconRefresh size={14} />
              <span>Làm mới</span>
            </button>
            <button
              type="button"
              className="btn primary"
              onClick={() =>
                setEditingCombo({
                  index: -1,
                  combo: {
                    name: 'multi-provider-pool',
                    strategy: 'round-robin',
                    complexity_threshold_chars: 2500,
                    enabled: true,
                    models: [],
                  },
                })
              }
            >
              <IconPlus size={14} />
              <span>Ghép Provider mới</span>
            </button>
          </>
        }
      />

      {/* Savings KPI Strip */}
      <div className="grid stats">
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Tổng token tiết kiệm</span>
            <span className="kpi-pill accent">{hitRate}%</span>
          </div>
          <div className="kpi-value">
            {fmtNum(totalSaved)}
            <span className="kpi-unit">tok</span>
          </div>
        </Card>
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Model Sống / Đã loại</span>
            {(healthSnap?.total_blocked ?? 0) > 0 && <span className="kpi-pill red">{healthSnap?.total_blocked} ẩn</span>}
          </div>
          <div className="kpi-value">
            {fmtNum(healthSnap?.total_healthy ?? 0)}
            <span className="kpi-unit">ok · {combos.filter((c) => c.enabled).length} combo</span>
          </div>
        </Card>
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">RTK nén Tool Output</span>
            <span className="kpi-pill">{fmtNum(stats.rtk_compressed_requests)} lượt</span>
          </div>
          <div className="kpi-value">
            {fmtNum(stats.rtk_saved_tokens)}
            <span className="kpi-unit">tok</span>
          </div>
        </Card>
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Failover & Response Cache</span>
            <span className="kpi-pill green">{fmtNum(stats.combo_fallbacks)} failover</span>
          </div>
          <div className="kpi-value">
            {fmtNum(stats.cache_hits)}
            <span className="kpi-unit">cache hit</span>
          </div>
        </Card>
      </div>

      {/* Section 1: Auto Model Health Guard & Multi-Provider Auto-Combo */}
      <SectionTitle
        title="Tự kiểm tra loại bỏ Model lỗi & Tự tạo Combo đa Provider"
        subtitle="Loại bỏ tự động model không gọi được khỏi /v1/models và ghép xen kẽ các model sống thành Combo xoay vòng"
      />

      <div className="grid two">
        <Card
          title="Health Guard — Tự kiểm tra & Loại bỏ Model chết"
          subtitle="Ẩn tức thì khỏi /v1/models, /v1beta/models và bộ định tuyến"
          actions={
            <button type="button" className="btn sm" disabled={busy} onClick={handleScanAndSync}>
              <IconActivity size={13} />
              <span>Quét ngay</span>
            </button>
          }
        >
          <div className="settings">
            <div className="setting">
              <div>
                <div className="strong">Tự loại bỏ model không gọi được</div>
                <div className="muted xs">
                  Khi model báo lỗi khi kiểm tra, tự ẩn ngay khỏi danh sách <code>/v1/models</code> để IDE/CLI không gọi nhầm.
                </div>
              </div>
              <label className="switch">
                <input
                  type="checkbox"
                  checked={healthCfg.auto_remove_unhealthy}
                  disabled={busy}
                  onChange={(e) =>
                    updateConfig({
                      ...cfg,
                      health_check: { ...healthCfg, auto_remove_unhealthy: e.target.checked },
                    })
                  }
                />
                <span />
              </label>
            </div>

            <div className="setting">
              <div>
                <div className="strong">Quét định kỳ tự động trên nền ( phút )</div>
                <div className="muted xs">Tự kiểm tra lại định kỳ và khôi phục nếu nhà cung cấp hoạt động trở lại.</div>
              </div>
              <div className="row gap-sm">
                <input
                  className="input num-input"
                  type="number"
                  min={5}
                  max={1440}
                  step={5}
                  value={healthCfg.interval_minutes}
                  disabled={busy}
                  onChange={(e) =>
                    updateConfig({
                      ...cfg,
                      health_check: { ...healthCfg, interval_minutes: Math.max(5, Number(e.target.value) || 30) },
                    })
                  }
                />
                <label className="switch">
                  <input
                    type="checkbox"
                    checked={healthCfg.enabled}
                    disabled={busy}
                    onChange={(e) =>
                      updateConfig({
                        ...cfg,
                        health_check: { ...healthCfg, enabled: e.target.checked },
                      })
                    }
                  />
                  <span />
                </label>
              </div>
            </div>

            <div className="setting">
              <div>
                <div className="strong">Tự cách ly khi lỗi liên tiếp lúc gọi thật (Circuit Breaker)</div>
                <div className="muted xs">
                  Tự loại bỏ model gặp ≥ {healthCfg.passive_failure_threshold} lỗi liên tiếp trên luồng request thực tế; tự mở lại khi có phản hồi thành công.
                </div>
              </div>
              <label className="switch">
                <input
                  type="checkbox"
                  checked={healthCfg.passive_circuit_breaker}
                  disabled={busy}
                  onChange={(e) =>
                    updateConfig({
                      ...cfg,
                      health_check: { ...healthCfg, passive_circuit_breaker: e.target.checked },
                    })
                  }
                />
                <span />
              </label>
            </div>
          </div>
        </Card>

        <Card
          title="Auto-Combo — Tự tạo Combo xoay vòng đa Provider"
          subtitle="Tự gom các model sống thành auto-roll, auto-smart, auto-strong/balanced/fast"
          actions={
            <button type="button" className="btn sm primary" disabled={busy} onClick={() => handleGenerateAutoCombos()}>
              <IconSpark size={13} />
              <span>Tạo / Làm mới ngay</span>
            </button>
          }
        >
          <div className="settings">
            <div className="setting">
              <div>
                <div className="strong">Tự đồng bộ Auto-Combo sau mỗi lần quét</div>
                <div className="muted xs">Luôn cập nhật danh sách Combo chỉ giữ các model đang hoạt động tốt.</div>
              </div>
              <label className="switch">
                <input
                  type="checkbox"
                  checked={autoComboCfg.enabled}
                  disabled={busy}
                  onChange={(e) => {
                    if (e.target.checked) handleGenerateAutoCombos({ enabled: true })
                    else updateConfig({ ...cfg, auto_combo: { ...autoComboCfg, enabled: false } })
                  }}
                />
                <span />
              </label>
            </div>

            <div className="setting">
              <div>
                <div className="strong">Ghép xen kẽ nhiều Provider (Interleave Providers)</div>
                <div className="muted xs">
                  Sắp xếp xen kẽ <code>Provider A → Provider B → Provider C</code> để chia tải hạn mức RPM/TPM đều qua mọi nguồn.
                </div>
              </div>
              <label className="switch">
                <input
                  type="checkbox"
                  checked={autoComboCfg.interleave_providers}
                  disabled={busy}
                  onChange={(e) => {
                    const next = { ...autoComboCfg, interleave_providers: e.target.checked }
                    if (autoComboCfg.enabled) handleGenerateAutoCombos(next)
                    else updateConfig({ ...cfg, auto_combo: next })
                  }}
                />
                <span />
              </label>
            </div>

            <div className="setting">
              <div>
                <div className="strong">Chỉ chọn model đã kiểm tra OK & Gắn vào Claude Tier</div>
                <div className="muted xs">Bật gắn tự động để menu Opus/Sonnet/Haiku trong Claude Code dùng ngay bộ Auto-Combo.</div>
              </div>
              <div className="row gap-sm">
                <label className="check xs" title="Chỉ lấy các model đã có kết quả kiểm tra OK">
                  <input
                    type="checkbox"
                    checked={autoComboCfg.verified_only}
                    disabled={busy}
                    onChange={(e) => {
                      const next = { ...autoComboCfg, verified_only: e.target.checked }
                      if (autoComboCfg.enabled) handleGenerateAutoCombos(next)
                      else updateConfig({ ...cfg, auto_combo: next })
                    }}
                  />
                  <span>Chỉ đã test OK</span>
                </label>
                <label className="check xs" title="Tự trỏ Opus -> auto-strong, Sonnet -> auto-balanced, Haiku -> auto-fast">
                  <input
                    type="checkbox"
                    checked={autoComboCfg.bind_claude_tiers}
                    disabled={busy}
                    onChange={(e) => {
                      const next = { ...autoComboCfg, bind_claude_tiers: e.target.checked }
                      if (autoComboCfg.enabled || e.target.checked) handleGenerateAutoCombos(next)
                      else updateConfig({ ...cfg, auto_combo: next })
                    }}
                  />
                  <span>Gắn Claude Tier</span>
                </label>
              </div>
            </div>
          </div>
        </Card>
      </div>

      {/* Section 2: Smart Multi-Provider Model Combos */}
      <SectionTitle
        title="Danh sách Model Combos & Ghép nhiều Provider"
        subtitle={`${combos.length} combo (tự xuất hiện trên /v1/models) · ${stats.combo_fallbacks} lần tự chuyển Provider khi lỗi · hỗ trợ gọi trực tiếp "modelA|modelB"`}
      />

      {combos.length === 0 ? (
        <Card>
          <Empty>
            <div className="stack" style={{ alignItems: 'center' }}>
              <span>
                Chưa có Combo nào. Bấm <b>Tự tạo Combo</b> để tự động gom các model gọi được, hoặc bấm <b>Ghép Provider mới</b> để tự chọn nhiều Provider vào chung một tên model ảo.
              </span>
              <div className="row gap-sm">
                <button type="button" className="btn sm primary" disabled={busy} onClick={() => handleGenerateAutoCombos()}>
                  <IconZap size={13} />
                  <span>Tự tạo Combo từ model sống</span>
                </button>
                <button
                  type="button"
                  className="btn sm"
                  onClick={() =>
                    setEditingCombo({
                      index: -1,
                      combo: { name: 'multi-provider-pool', strategy: 'round-robin', complexity_threshold_chars: 2500, enabled: true, models: [] },
                    })
                  }
                >
                  <IconPlus size={13} />
                  <span>Ghép Provider thủ công</span>
                </button>
              </div>
            </div>
          </Empty>
        </Card>
      ) : (
        <div className="grid two">
          {combos.map((cb, idx) => {
            const strat = STRATEGIES.find((s) => s.id === cb.strategy) ?? STRATEGIES[0]
            const cbModels = cb.models ?? []
            const distinctProviders = new Set(cbModels.map((m) => m.provider || 'auto')).size
            return (
              <Card
                key={cb.name}
                className={cb.enabled ? '' : 'dim'}
                title={
                  <>
                    <code className="strong">{cb.name}</code>
                    <CopyButton value={cb.name} iconOnly />
                    <Badge>{strat.label}</Badge>
                    {cb.auto_generated && <Badge tone="blue">Auto</Badge>}
                    {distinctProviders > 1 && <Badge tone="green">{distinctProviders} providers</Badge>}
                  </>
                }
                actions={
                  <>
                    <label className="switch" title={cb.enabled ? 'Tắt combo' : 'Bật combo'}>
                      <input type="checkbox" checked={cb.enabled} onChange={() => toggleCombo(idx)} />
                      <span />
                    </label>
                    <button type="button" className="btn sm ghost" onClick={() => setEditingCombo({ index: idx, combo: cb })}>
                      Sửa
                    </button>
                    <button
                      type="button"
                      className="btn sm ghost danger icon-only"
                      aria-label="Xoá combo"
                      onClick={() => removeCombo(idx)}
                    >
                      <IconTrash size={14} />
                    </button>
                  </>
                }
              >
                <p className="muted xs">{strat.desc}</p>
                <div className="combo-chain">
                  {cbModels.map((t, i) => (
                    <span key={`${t.provider ?? ''}-${t.model}-${i}`} className="row gap-sm">
                      {i > 0 && <span className="combo-arrow">→</span>}
                      <span className={`tier-pill ${t.tier}`}>
                        {t.provider && <b className="xs">{providerLabel(t.provider)}:</b>}
                        <span className="mono">{t.model}</span>
                        {t.weight && t.weight > 1 ? <span className="xs accent-text">×{t.weight}</span> : null}
                        <span className="xs muted">{TIER_LABELS[t.tier]}</span>
                      </span>
                    </span>
                  ))}
                </div>
              </Card>
            )
          })}
        </div>
      )}

      <Card className="tight">
        <div className="row between wrap gap">
          <div className="xs muted">
            <b>Mẹo ghép nhanh không cần tạo trước:</b> Khi gọi API từ bất kỳ công cụ nào, bạn có thể truyền thẳng nhiều model/provider cách nhau bởi dấu{' '}
            <code>|</code> hoặc <code>,</code> (kèm <code>@provider</code> nếu trùng tên model) để tự động failover qua nhiều nguồn:
          </div>
          <Code>{`model: "claude-sonnet-4|nim-deepseek-r1|groq-llama-70b"   # hoặc "deepseek-r1@nvidia-nim|deepseek-r1@openrouter-free"`}</Code>
        </div>
      </Card>

      {/* Section 3: Claude Code Tier Routing */}
      <TierRoutingCard
        initial={cfg.tier_routing ?? { enabled: false }}
        modelChoices={modelChoices}
        busy={busy}
        onSave={(nextTier) => updateConfig({ ...cfg, tier_routing: nextTier }, 'Đã lưu định tuyến phân tầng Claude Code')}
      />

      {/* Section 4: Cache & Compression */}
      <SectionTitle title="Bộ tối ưu token & Cache" subtitle="Áp dụng trực tiếp trên luồng proxy /v1 và lưu cấu hình vào SQLite" />

      <Card>
        <div className="settings">
          <div className="setting">
            <div>
              <div className="strong">RTK Token Saver (Nén Tool Output)</div>
              <div className="muted small">
                Tự động loại bỏ mã màu ANSI, gộp dòng lặp và rút gọn log quá dài trong <code>tool_result</code> (tiết kiệm 20–40% input token khi dùng Claude Code / Codex / Cursor).
              </div>
            </div>
            <div className="row gap">
              <input
                className="input num-input"
                type="number"
                min={1000}
                step={500}
                title="Giới hạn ký tự tối đa mỗi tool output"
                value={cfg.rtk.max_chars}
                onChange={(e) => updateConfig({ ...cfg, rtk: { ...cfg.rtk, max_chars: Number(e.target.value) || 12000 } })}
                disabled={busy}
              />
              <label className="switch">
                <input
                  type="checkbox"
                  checked={cfg.rtk.enabled}
                  disabled={busy}
                  onChange={(e) => updateConfig({ ...cfg, rtk: { ...cfg.rtk, enabled: e.target.checked } })}
                />
                <span />
              </label>
            </div>
          </div>

          <div className="setting">
            <div>
              <div className="strong">Prompt Cache tự động (Anthropic)</div>
              <div className="muted small">
                Tự động gắn <code>cache_control: ephemeral</code> cho system prompt dài (≥ {cfg.prompt_cache.min_system_chars} ký tự) trên <code>/v1/messages</code> để tối đa tỷ lệ cache read.
              </div>
            </div>
            <label className="switch">
              <input
                type="checkbox"
                checked={cfg.prompt_cache.auto_anthropic_cache_control}
                disabled={busy}
                onChange={(e) =>
                  updateConfig({
                    ...cfg,
                    prompt_cache: { ...cfg.prompt_cache, auto_anthropic_cache_control: e.target.checked },
                  })
                }
              />
              <span />
            </label>
          </div>

          <div className="setting">
            <div>
              <div className="strong">SQLite Response Cache (Exact Match)</div>
              <div className="muted small">
                Lưu phản hồi non-streaming có temperature ≤ {cfg.response_cache.max_temperature} vào SQLite trong {cfg.response_cache.ttl_seconds}s. Trả về ngay với chi phí 0đ khi lặp lại cùng prompt.
              </div>
            </div>
            <div className="row gap">
              <input
                className="input num-input"
                type="number"
                min={30}
                step={60}
                title="Thời gian sống (TTL giây)"
                value={cfg.response_cache.ttl_seconds}
                onChange={(e) =>
                  updateConfig({ ...cfg, response_cache: { ...cfg.response_cache, ttl_seconds: Number(e.target.value) || 600 } })
                }
                disabled={busy}
              />
              <button type="button" className="btn sm" disabled={busy} onClick={clearCache}>
                Xoá cache
              </button>
              <label className="switch">
                <input
                  type="checkbox"
                  checked={cfg.response_cache.enabled}
                  disabled={busy}
                  onChange={(e) =>
                    updateConfig({ ...cfg, response_cache: { ...cfg.response_cache, enabled: e.target.checked } })
                  }
                />
                <span />
              </label>
            </div>
          </div>
        </div>
      </Card>

      {editingCombo && (
        <ComboEditor
          initial={editingCombo.combo}
          isNew={editingCombo.index < 0}
          providers={data.providers ?? []}
          onClose={() => setEditingCombo(null)}
          onSave={(nextCombo) => {
            const nextList =
              editingCombo.index < 0
                ? [...combos, nextCombo]
                : combos.map((c, i) => (i === editingCombo.index ? nextCombo : c))
            setEditingCombo(null)
            updateConfig({ ...cfg, combos: nextList }, 'Đã lưu combo đa Provider')
          }}
        />
      )}
    </>
  )
}

const CLAUDE_TIERS: { key: keyof Omit<TierRoutingConfig, 'enabled'>; label: string; hint: string; placeholder: string }[] = [
  { key: 'opus', label: 'Tầng Opus (MODEL_OPUS)', hint: 'Khi Claude Code chọn Opus cho tác vụ suy luận sâu / kiến trúc', placeholder: 'vd: auto-strong, gpt-5(high), nim-deepseek-r1' },
  { key: 'sonnet', label: 'Tầng Sonnet (MODEL_SONNET)', hint: 'Model mặc định hằng ngày khi lập trình trong Claude Code', placeholder: 'vd: auto-balanced, codestral, nim-nemotron-49b' },
  { key: 'haiku', label: 'Tầng Haiku (MODEL_HAIKU)', hint: 'Tác vụ phụ trợ nhanh, tóm tắt, duyệt file tiết kiệm hạn mức', placeholder: 'vd: auto-fast, groq-llama-70b, gemini-2.5-flash' },
  { key: 'fable', label: 'Tầng Fable (MODEL_FABLE)', hint: 'Ánh xạ các lệnh gọi dòng model Claude Fable', placeholder: 'vd: auto-strong' },
  { key: 'default', label: 'Model dự phòng toàn cục (DEFAULT)', hint: 'Tự động tiếp nhận nếu ứng dụng gọi tên model chưa có nguồn phục vụ', placeholder: 'vd: auto-roll hoặc or-free' },
]

function TierRoutingCard({
  initial,
  modelChoices,
  busy,
  onSave,
}: {
  initial: TierRoutingConfig
  modelChoices: string[]
  busy: boolean
  onSave: (next: TierRoutingConfig) => void
}) {
  const [draft, setDraft] = useState<TierRoutingConfig>(initial)
  useEffect(() => {
    setDraft(initial)
  }, [initial])

  const dirty =
    (draft.fable ?? '') !== (initial.fable ?? '') ||
    (draft.opus ?? '') !== (initial.opus ?? '') ||
    (draft.sonnet ?? '') !== (initial.sonnet ?? '') ||
    (draft.haiku ?? '') !== (initial.haiku ?? '') ||
    (draft.default ?? '') !== (initial.default ?? '')

  return (
    <>
      <SectionTitle
        title="Ánh xạ phân tầng Claude Code (Tier Routing)"
        subtitle="Chuyển hướng liền mạch menu /model (Opus · Sonnet · Haiku · Fable) trong Claude Code sang bất kỳ model miễn phí, thuê bao hoặc Auto-Combo nào"
      />
      <Card
        actions={
          <div className="row gap">
            {dirty && (
              <button type="button" className="btn sm primary" disabled={busy} onClick={() => onSave(draft)}>
                Lưu ánh xạ Tier
              </button>
            )}
            <label className="row gap-sm small">
              <span>{draft.enabled ? 'Đang bật' : 'Đang tắt'}</span>
              <label className="switch">
                <input
                  type="checkbox"
                  checked={!!draft.enabled}
                  disabled={busy}
                  onChange={(e) => {
                    const next = { ...draft, enabled: e.target.checked }
                    setDraft(next)
                    onSave(next)
                  }}
                />
                <span />
              </label>
            </label>
          </div>
        }
        title="Bảng ánh xạ Tier → Model / Combo"
        subtitle="Để trống từng ô để giữ nguyên model gốc không chuyển hướng"
      >
        <datalist id="onehub-tier-models">
          {modelChoices.map((m) => (
            <option key={m} value={m} />
          ))}
        </datalist>
        <div className="settings">
          {CLAUDE_TIERS.map((t) => (
            <div key={t.key} className="setting">
              <div>
                <div className="strong">{t.label}</div>
                <div className="muted small">{t.hint}</div>
              </div>
              <div className="row gap" style={{ minWidth: 260 }}>
                <input
                  className="input mono grow"
                  list="onehub-tier-models"
                  value={draft[t.key] ?? ''}
                  placeholder={t.placeholder}
                  onChange={(e) => setDraft((d) => ({ ...d, [t.key]: e.target.value }))}
                />
              </div>
            </div>
          ))}
        </div>
      </Card>
    </>
  )
}

function ComboEditor({
  initial,
  isNew,
  providers,
  onClose,
  onSave,
}: {
  initial: ModelCombo
  isNew: boolean
  providers: ModelProvider[]
  onClose: () => void
  onSave: (c: ModelCombo) => void
}) {
  const [name, setName] = useState(initial.name)
  const [strategy, setStrategy] = useState<ModelCombo['strategy']>(initial.strategy)
  const [threshold, setThreshold] = useState(initial.complexity_threshold_chars ?? 2500)
  const [rows, setRows] = useState<ComboTarget[]>(
    (initial.models ?? []).length ? initial.models : [{ model: '', provider: '', tier: 'subscription', weight: 1 }],
  )
  const [err, setErr] = useState('')

  const availableByProvider = useMemo(
    () =>
      providers
        .map((p) => ({
          provider: p.provider,
          hasApiKey: (p.sources ?? []).some((s) => s.kind === 'api_key'),
          models: (p.models ?? []).filter((m) => !m.health?.blocked && isChatModel(m.id)),
        }))
        .filter((g) => g.models.length > 0),
    [providers],
  )

  const providerOptions = useMemo(() => providers.map((p) => p.provider), [providers])

  const isSelected = (prov: string, modelId: string) =>
    rows.some((r) => r.model.trim() === modelId && (r.provider ?? '') === prov)

  const toggleQuickPick = (prov: string, modelId: string, hasApiKey: boolean) => {
    setRows((cur) => {
      const cleaned = cur.filter((r) => r.model.trim() !== '')
      const exists = cleaned.some((r) => r.model.trim() === modelId && (r.provider ?? '') === prov)
      if (exists) {
        const next = cleaned.filter((r) => !(r.model.trim() === modelId && (r.provider ?? '') === prov))
        return next.length ? next : [{ model: '', provider: '', tier: 'subscription', weight: 1 }]
      }
      const tier: ComboTarget['tier'] = modelId.includes(':free')
        ? 'free'
        : hasApiKey
          ? 'cheap'
          : 'subscription'
      return [...cleaned, { model: modelId, provider: prov, tier, weight: 1 }]
    })
  }

  const interleaveRows = () => {
    const clean = rows.filter((r) => r.model.trim())
    if (clean.length < 2) return
    const buckets = new Map<string, ComboTarget[]>()
    for (const r of clean) {
      const k = r.provider || '_any'
      buckets.set(k, [...(buckets.get(k) ?? []), r])
    }
    const keys = [...buckets.keys()]
    const out: ComboTarget[] = []
    for (let round = 0; out.length < clean.length; round++) {
      for (const k of keys) {
        const item = buckets.get(k)?.[round]
        if (item) out.push(item)
      }
    }
    setRows(out)
  }

  const submit = () => {
    const cleanName = name.trim()
    const cleanRows = rows
      .map((r) => ({
        model: r.model.trim(),
        provider: (r.provider ?? '').trim() || undefined,
        tier: r.tier,
        weight: Math.max(1, Math.min(10, Number(r.weight) || 1)),
      }))
      .filter((r) => r.model)
    if (!cleanName) return setErr('Cần đặt tên model ảo cho combo.')
    if (!cleanRows.length) return setErr('Cần chọn hoặc nhập ít nhất một model đích.')
    onSave({
      name: cleanName,
      strategy,
      complexity_threshold_chars: threshold,
      models: cleanRows,
      auto_generated: false,
      enabled: initial.enabled,
    })
  }

  return (
    <Modal
      open
      title={isNew ? 'Ghép nhiều Provider thành Combo' : `Sửa Combo: ${initial.name}`}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            Huỷ
          </button>
          <button type="button" className="btn primary" onClick={submit}>
            Lưu Combo
          </button>
        </>
      }
    >
      <div className="stack">
        <div className="grid two" style={{ marginBottom: 0 }}>
          <label className="field">
            <span>
              Tên model ảo <em className="muted">(xuất hiện trên /v1/models)</em>
            </span>
            <input className="input mono" value={name} onChange={(e) => setName(e.target.value)} placeholder="multi-provider-pool" />
          </label>

          <label className="field">
            <span>Chế độ xoay vòng / định tuyến</span>
            <select className="input" value={strategy} onChange={(e) => setStrategy(e.target.value as ModelCombo['strategy'])}>
              {STRATEGIES.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.label}
                </option>
              ))}
            </select>
          </label>
        </div>

        <span className="muted xs">{STRATEGIES.find((s) => s.id === strategy)?.desc}</span>

        {strategy === 'complexity' && (
          <label className="field">
            <span>
              Ngưỡng prompt đơn giản (ký tự) <em className="muted">(nhỏ hơn ngưỡng này sẽ dùng tầng Miễn phí/Giá rẻ)</em>
            </span>
            <input className="input num-input" type="number" min={200} step={250} value={threshold} onChange={(e) => setThreshold(Number(e.target.value) || 2500)} />
          </label>
        )}

        {availableByProvider.length > 0 && (
          <div className="field">
            <div className="row between">
              <span>Chọn nhanh model sống từ nhiều Provider (1 chạm để thêm/bỏ)</span>
              <button type="button" className="btn sm ghost" onClick={interleaveRows}>
                Xếp xen kẽ Provider
              </button>
            </div>
            <div className="stack" style={{ maxHeight: 190, overflowY: 'auto', gap: 8, padding: 8, border: '1px solid var(--border)', borderRadius: 8 }}>
              {availableByProvider.map((g) => (
                <div key={g.provider}>
                  <div className="xs strong muted" style={{ marginBottom: 4 }}>
                    {providerLabel(g.provider)} ({g.models.length})
                  </div>
                  <div className="chips">
                    {g.models.slice(0, 18).map((m) => {
                      const active = isSelected(g.provider, m.id)
                      return (
                        <button
                          key={`${g.provider}|${m.id}`}
                          type="button"
                          className={`tag ${active ? 'on' : ''}`}
                          onClick={() => toggleQuickPick(g.provider, m.id, g.hasApiKey)}
                          title={m.health?.ok ? `Đã kiểm tra OK (${m.health.latency_ms}ms)` : 'Bấm để ghép vào Combo'}
                        >
                          {m.health?.ok ? '● ' : '+ '}
                          {m.id}
                        </button>
                      )
                    })}
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}

        <div className="field">
          <div className="row between">
            <span>Chuỗi model & Provider khi gọi (tự chuyển tiếp theo thứ tự khi lỗi)</span>
            <button
              type="button"
              className="btn sm ghost"
              onClick={() => setRows((r) => [...r, { model: '', provider: '', tier: 'cheap', weight: 1 }])}
            >
              + Thêm dòng
            </button>
          </div>
          <div className="stack" style={{ gap: 8 }}>
            {rows.map((r, i) => (
              <div key={i} className="row gap-sm wrap">
                <select
                  className="input sm"
                  style={{ width: 150 }}
                  value={r.provider ?? ''}
                  onChange={(e) => setRows((x) => x.map((it, j) => (j === i ? { ...it, provider: e.target.value } : it)))}
                  title="Chọn Provider cụ thể hoặc để Tự động"
                >
                  <option value="">Mọi Provider</option>
                  {providerOptions.map((p) => (
                    <option key={p} value={p}>
                      {providerLabel(p)}
                    </option>
                  ))}
                </select>
                <input
                  className="input sm mono grow"
                  placeholder="vd: claude-sonnet-4, nim-deepseek-r1, groq-llama-70b"
                  value={r.model}
                  onChange={(e) => setRows((x) => x.map((it, j) => (j === i ? { ...it, model: e.target.value } : it)))}
                />
                <select
                  className="input sm"
                  value={r.tier}
                  onChange={(e) => setRows((x) => x.map((it, j) => (j === i ? { ...it, tier: e.target.value as ComboTarget['tier'] } : it)))}
                >
                  <option value="subscription">Subscription</option>
                  <option value="cheap">Giá rẻ</option>
                  <option value="free">Miễn phí</option>
                </select>
                {strategy === 'round-robin' && (
                  <input
                    className="input sm num-input"
                    style={{ width: 64 }}
                    type="number"
                    min={1}
                    max={10}
                    title="Trọng số xoay vòng (1-10)"
                    value={r.weight ?? 1}
                    onChange={(e) => setRows((x) => x.map((it, j) => (j === i ? { ...it, weight: Number(e.target.value) || 1 } : it)))}
                  />
                )}
                {rows.length > 1 && (
                  <button
                    type="button"
                    className="btn sm ghost danger icon-only"
                    aria-label="Xoá dòng"
                    onClick={() => setRows((x) => x.filter((_, j) => j !== i))}
                  >
                    <IconTrash size={13} />
                  </button>
                )}
              </div>
            ))}
          </div>
        </div>

        {err && <div className="alert err">{err}</div>}
      </div>
    </Modal>
  )
}
