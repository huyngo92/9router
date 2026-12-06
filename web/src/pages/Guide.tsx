import { useMemo, useState } from 'react'
import { listClientKeys, listModelProviders } from '../api'
import { Card, Code, CopyButton, PageHeader, SectionTitle, Segmented, useLoad } from '../ui'

type Category = 'all' | 'cli' | 'app' | 'aliases' | 'sdk'

export default function Guide() {
  const base = window.location.origin
  const [cat, setCat] = useState<Category>('all')
  const keysLoad = useLoad(() => listClientKeys().catch(() => ({ keys: [], groups: [], tags: [] })))
  const modelsLoad = useLoad(() => listModelProviders().catch(() => []))

  const activeKeys = useMemo(() => (keysLoad.data?.keys ?? []).filter((k) => !k.meta.disabled), [keysLoad.data])
  const allModels = useMemo(() => {
    const s = new Set<string>()
    for (const p of modelsLoad.data ?? []) for (const m of p.models ?? []) if (m.id) s.add(m.id)
    return [...s].sort()
  }, [modelsLoad.data])

  const [selectedKey, setSelectedKey] = useState('')
  const [selectedModel, setSelectedModel] = useState('')

  const effectiveKey = selectedKey || activeKeys[0]?.key || '<khoá-truy-cập>'
  const effectiveModel = selectedModel || allModels[0] || 'gpt-5'
  const show = (c: Exclude<Category, 'all'>) => cat === 'all' || cat === c

  return (
    <>
      <PageHeader
        title="Hướng dẫn & Kết nối đa công cụ"
        desc="Chọn khoá truy cập và model để tạo sẵn lệnh kết nối cho 10+ công cụ lập trình AI (Claude Code, Codex, Gemini, Aider, OpenCode, Pi, Cursor…)."
        controls={
          <Segmented
            value={cat}
            onChange={setCat}
            options={[
              { value: 'all', label: 'Tất cả' },
              { value: 'cli', label: 'Coding CLI' },
              { value: 'aliases', label: 'Bộ lệnh tắt (oh-*)' },
              { value: 'app', label: 'IDE & Desktop' },
              { value: 'sdk', label: 'SDK' },
            ]}
          />
        }
      />

      <Card title="Điền tự động vào đoạn mã mẫu" subtitle="Chọn khoá và model đang có trên máy chủ">
        <div className="grid two" style={{ marginBottom: 0 }}>
          <label className="field">
            <span>Khoá truy cập (Client API Key)</span>
            <select className="input mono" value={selectedKey} onChange={(e) => setSelectedKey(e.target.value)}>
              <option value="">{activeKeys[0] ? `Mặc định (${activeKeys[0].meta.name || activeKeys[0].id})` : 'Chưa có khoá (<khoá-truy-cập>)'}</option>
              {activeKeys.map((k) => (
                <option key={k.id} value={k.key}>
                  {k.meta.name ? `${k.meta.name} (${k.key.slice(0, 12)}…)` : k.key}
                </option>
              ))}
            </select>
          </label>
          <label className="field">
            <span>Model mặc định (hoặc tên Combo)</span>
            <input
              className="input mono"
              list="guide-model-list"
              value={selectedModel}
              onChange={(e) => setSelectedModel(e.target.value)}
              placeholder={effectiveModel}
            />
            <datalist id="guide-model-list">
              {allModels.map((m) => (
                <option key={m} value={m} />
              ))}
            </datalist>
          </label>
        </div>
      </Card>

      {show('aliases') && (
        <>
          <SectionTitle
            title="Bộ lệnh khởi chạy nhanh oh-* (Tương tự fcc-claude / fcc-codex)"
            subtitle="Dán vào ~/.zshrc hoặc ~/.bashrc (hoặc dùng file scripts/onehub-env.sh) để gọi nhanh mọi công cụ qua ONEhub Proxy"
          />
          <Card title="Shell Aliases cho macOS / Linux (zsh & bash)">
            <Code>{`# ONEhub Proxy multi-harness launchers
export ONEHUB_URL="${base}"
export ONEHUB_API_KEY="${effectiveKey}"
export ONEHUB_MODEL="${effectiveModel}"

oh-claude()   { ANTHROPIC_BASE_URL="$ONEHUB_URL" ANTHROPIC_AUTH_TOKEN="$ONEHUB_API_KEY" ANTHROPIC_MODEL="\${1:-$ONEHUB_MODEL}" claude "\${@:2}"; }
oh-codex()    { OPENAI_BASE_URL="$ONEHUB_URL/v1" OPENAI_API_KEY="$ONEHUB_API_KEY" codex -m "\${1:-$ONEHUB_MODEL}" "\${@:2}"; }
oh-gemini()   { GOOGLE_GEMINI_BASE_URL="$ONEHUB_URL" GEMINI_API_KEY="$ONEHUB_API_KEY" gemini "$@"; }
oh-aider()    { OPENAI_API_BASE="$ONEHUB_URL/v1" OPENAI_API_KEY="$ONEHUB_API_KEY" aider --model "openai/\${1:-$ONEHUB_MODEL}" "\${@:2}"; }
oh-opencode() { OPENAI_BASE_URL="$ONEHUB_URL/v1" OPENAI_API_KEY="$ONEHUB_API_KEY" opencode "$@"; }
oh-pi()       { OPENAI_BASE_URL="$ONEHUB_URL/v1" OPENAI_API_KEY="$ONEHUB_API_KEY" pi "$@"; }`}</Code>
            <p className="muted xs" style={{ margin: 0 }}>
              Sau khi nạp (<code>source ~/.zshrc</code>), chỉ cần gõ <code>oh-claude</code>, <code>oh-codex</code>, <code>oh-aider</code>… để chạy ngay với nguồn miễn phí hoặc thuê bao trên ONEhub.
            </p>
          </Card>
        </>
      )}

      <SectionTitle title="Kết nối từng công cụ" subtitle="Sao chép nhanh đoạn cấu hình tương ứng" />

      <div className="grid two">
        {show('cli') && (
          <Card title="Claude Code">
            <Code>{`export ANTHROPIC_BASE_URL="${base}"
export ANTHROPIC_AUTH_TOKEN="${effectiveKey}"
export ANTHROPIC_MODEL="${effectiveModel}"
claude`}</Code>
            <p className="muted xs">
              Mẹo: Bật <b>Ánh xạ phân tầng Claude Code</b> tại trang <a href="#/optimizer">Tối ưu & Cache</a> để menu <code>/model</code> (Opus / Sonnet / Haiku) tự trỏ tới các model Free-Tier hoặc Combo của bạn.
            </p>
          </Card>
        )}

        {show('cli') && (
          <Card title="OpenAI Codex CLI">
            <p className="xs muted">
              Thêm vào <code>~/.codex/config.toml</code>:
            </p>
            <Code>{`model_provider = "onehub"
model = "${effectiveModel}"

[model_providers.onehub]
name = "ONEhub Proxy"
base_url = "${base}/v1"
env_key = "ONEHUB_API_KEY"
wire_api = "responses"`}</Code>
            <Code>{`export ONEHUB_API_KEY="${effectiveKey}"
codex`}</Code>
          </Card>
        )}

        {show('cli') && (
          <Card title="Gemini CLI">
            <Code>{`export GOOGLE_GEMINI_BASE_URL="${base}"
export GEMINI_API_KEY="${effectiveKey}"
gemini`}</Code>
          </Card>
        )}

        {show('cli') && (
          <Card title="Aider / OpenCode / Pi Coding Agent">
            <Code>{`# Aider
OPENAI_API_BASE="${base}/v1" OPENAI_API_KEY="${effectiveKey}" aider --model "openai/${effectiveModel}"

# OpenCode / Pi
OPENAI_BASE_URL="${base}/v1" OPENAI_API_KEY="${effectiveKey}" opencode`}</Code>
          </Card>
        )}

        {show('app') && (
          <Card title="Cursor, Cline, Continue, VS Code, JetBrains, Open WebUI…">
            <p className="xs muted" style={{ marginBottom: 12 }}>
              Chọn nhà cung cấp dạng <b>OpenAI Compatible</b> rồi điền:
            </p>
            <div className="endpoint-list">
              <div className="endpoint-row">
                <div className="endpoint-meta">
                  <span className="xs muted">Base URL</span>
                  <code className="mono">{base}/v1</code>
                </div>
                <CopyButton value={`${base}/v1`} iconOnly />
              </div>
              <div className="endpoint-row">
                <div className="endpoint-meta">
                  <span className="xs muted">API key</span>
                  <code className="mono">{effectiveKey}</code>
                </div>
                <CopyButton value={effectiveKey} iconOnly />
              </div>
              <div className="endpoint-row">
                <div className="endpoint-meta">
                  <span className="xs muted">Model</span>
                  <code className="mono">{effectiveModel}</code>
                </div>
                <CopyButton value={effectiveModel} iconOnly />
              </div>
            </div>
          </Card>
        )}

        {show('sdk') && (
          <Card title="Python (OpenAI SDK)">
            <Code>{`from openai import OpenAI

client = OpenAI(base_url="${base}/v1", api_key="${effectiveKey}")
r = client.chat.completions.create(
    model="${effectiveModel}",
    messages=[{"role": "user", "content": "Xin chào"}],
)
print(r.choices[0].message.content)`}</Code>
          </Card>
        )}

        {show('sdk') && (
          <Card title="Node.js (Anthropic SDK)">
            <Code>{`import Anthropic from "@anthropic-ai/sdk";

const client = new Anthropic({ baseURL: "${base}", apiKey: "${effectiveKey}" });
const msg = await client.messages.create({
  model: "${effectiveModel}",
  max_tokens: 512,
  messages: [{ role: "user", "content": "Xin chào" }],
});
console.log(msg.content);`}</Code>
          </Card>
        )}
      </div>
    </>
  )
}
