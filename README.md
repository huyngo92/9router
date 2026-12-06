<div align="center">

<img src="./assets/readme/hero-banner.jpg" alt="ONEhub Proxy — Universal Local AI Gateway, Multi-Provider Router & Token Optimizer" width="100%" />

<br />

<h1>ONEhub Proxy</h1>

<p>
  <strong>Universal Local AI Gateway, Multi-Provider Failover Router &amp; RTK Token Optimizer</strong><br />
  Connect <strong>Claude Code</strong>, <strong>OpenAI Codex</strong>, <strong>Cursor</strong>, <strong>Cline</strong>, <strong>Aider</strong>, and <strong>Gemini CLI</strong> to all your OAuth subscriptions, Free-Tier Cloud APIs, and Local LLMs through a single self-hosted Go binary.
</p>

<p>
  <a href="https://github.com/huyngo92/9router/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/huyngo92/9router/ci.yml?branch=master&style=flat-square&logo=githubactions&logoColor=white&label=CI%20Build" alt="CI Build" /></a>
  <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26+" />
  <img src="https://img.shields.io/badge/Footprint-~18%20MB%20RAM-10B981?style=flat-square&logo=speedtest&logoColor=white" alt="Single Binary ~18MB RAM" />
  <img src="https://img.shields.io/badge/Protocols-OpenAI%20%7C%20Anthropic%20%7C%20Responses%20%7C%20Gemini-6366F1?style=flat-square" alt="4 Native Protocols" />
  <img src="https://img.shields.io/badge/Token%20Saver-RTK%20--20~60%25-F97316?style=flat-square" alt="RTK Token Compression" />
  <a href="https://render.com/deploy?repo=https://github.com/huyngo92/9router"><img src="https://img.shields.io/badge/Deploy%20to-Render-46E3B7?style=flat-square&logo=render&logoColor=black" alt="Deploy to Render" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-F59E0B?style=flat-square" alt="MIT License" /></a>
</p>

<p>
  <strong>🇺🇸 English</strong> ·
  <a href="./README.vi.md">🇻🇳 Tiếng Việt</a> ·
  <a href="./HUONG_DAN.md">📖 Full Admin Guide (VI)</a> ·
  <a href="#-60-second-quick-start">⚡ Quick Start</a> ·
  <a href="#-system-architecture">🧠 Architecture</a> ·
  <a href="#-multi-provider-aggregation--auto-combo">🔀 Auto-Combo</a> ·
  <a href="#-connect-any-ai-coding-tool">🔌 Connect IDEs &amp; CLIs</a>
</p>

</div>

---

## 💡 Why ONEhub Proxy?

Modern AI coding agents (**Claude Code**, **Codex CLI**, **Cursor**, **Cline**, **OpenCode**) burn through quotas and context windows fast. When a single provider hits `429 Too Many Requests`, deprecates a model ID, or receives a 40,000-token `git diff` / test log, your coding session stalls.

**ONEhub Proxy** sits locally at `http://127.0.0.1:8317` as an ultra-fast, single-binary AI control plane:

- **Zero-Downtime Multi-Provider Rollover**: Combine **OAuth subscriptions** (Claude Pro/Max, ChatGPT Plus/Pro Codex, Gemini/Antigravity, Kiro AWS, Qwen, Grok) + **8 Cloud Free-Tier APIs** (NVIDIA NIM, Groq, Cerebras, OpenRouter `:free`, Mistral Codestral, Google AI Studio, GitHub Models, SambaNova) + **Local LLMs** (Ollama, LM Studio, llama.cpp, vLLM) into unified virtual models.
- **Auto Model Health Guard**: Actively probes configured models, trips a circuit breaker on consecutive upstream errors, and **automatically hides dead models** from `/v1/models` and `/v1beta/models` before your IDE ever calls them.
- **Auto-Combo & Provider Interleaving**: One click generates smart multi-provider pools (`auto-roll`, `auto-smart`, `auto-strong`, `auto-balanced`, `auto-fast`) interleaved as `Provider A → Provider B → Provider C` to multiply effective RPM/TPM limits.
- **RTK + Headroom Token Compression (`-20%` to `-60%`)**: Strips ANSI codes, progress bars, duplicate log lines, and verbose `git status` / `git diff` / test noise from tool outputs—plus injects Anthropic `cache_control` breakpoints and serves deterministic hits from an embedded **SQLite WAL Exact Cache**.
- **Free Claude Code Tier Routing**: Map Claude Code's internal tiers (`Opus`, `Sonnet`, `Haiku`, `Subagent`) independently—e.g. route `Opus` to DeepSeek R1 / Claude Max, and `Haiku` background tasks to ultra-fast free Groq / Cerebras / Local Ollama.

### How ONEhub Proxy Compares

| Capability | **ONEhub Proxy** | Typical Node.js / Python Routers | Single-Vendor CLI Proxies |
| :--- | :---: | :---: | :---: |
| **Runtime & Memory** | **1 Go Binary (~18 MB RAM)** | Node/Python + Redis/Postgres (250–800 MB) | Go/Node (~30–120 MB) |
| **Embedded Storage** | **Pure-Go SQLite WAL (`onehub-data.db`)** | External Postgres / JSON files | Stateless or flat files |
| **Native API Protocols** | **OpenAI Chat · Responses · Anthropic · Gemini** | Usually OpenAI Chat only | Single vendor protocol |
| **Auto Dead-Model Pruning** | **Active Probe + Passive Quarantine + `/v1/models` Filter** | Manual config edits | None |
| **Multi-Provider Aggregation** | **`auto-roll` Combos + Inline `modelA\|modelB@provider`** | Manual fallback chains | Single upstream |
| **Pre-Commit Stream Failover** | **Seamless cross-provider hop before first SSE byte** | Often drops SSE stream on 429 | Retries same vendor only |
| **Tool-Output Token Saver** | **Built-in RTK + Headroom (`-20~60%` tokens)** | Requires external proxy | None |
| **Claude Code Tier Router** | **Native `Opus` / `Sonnet` / `Haiku` / `Subagent` mapping** | Partial or manual | None |
| **OAuth + Dynamic Plugins** | **Claude, Codex, Gemini, Grok + 1-Click Kiro AWS Plugin** | API keys or OAuth only | 1–2 OAuth providers |

---

## 🧠 System Architecture

<div align="center">
  <img src="./assets/readme/architecture.svg" alt="ONEhub Proxy System Architecture" width="100%" />
</div>

### Real-Time Multi-Provider Rollover & Health Guard

When an upstream provider hits a `429 Rate Limit`, `503 Overloaded`, or auth expiration **before the first streaming token is committed**, ONEhub Proxy transparently hops to the next healthy provider in your combo—translating wire protocols on the fly without crashing your coding agent:

<div align="center">
  <img src="./assets/readme/failover-flow.svg" alt="Zero-Downtime Pre-Commit Failover Flow" width="100%" />
</div>

---

## 🖥️ Embedded Web Console (`/ui/`)

ONEhub Proxy ships with a zero-dependency React console compiled directly into the Go binary at `http://127.0.0.1:8317/ui/` (supports both **Light** and **Dark** themes):

<div align="center">
  <img src="./assets/readme/ui-dashboard.png" alt="ONEhub Proxy Dashboard & Realtime Particle Flow" width="100%" />
  <p><em>Realtime Particle Flow Dashboard — Live request routing from Client Key → Virtual Model → Upstream Provider backed by SQLite WAL telemetry.</em></p>
</div>

<table>
  <tr>
    <td width="50%" valign="top">
      <img src="./assets/readme/ui-optimizer.png" alt="Health Guard, Auto-Combo & RTK Token Optimizer" width="100%" />
      <p align="center"><strong>Health Guard, Auto-Combo &amp; RTK Optimizer</strong><br/><sub>Auto-probe models, hide dead endpoints from <code>/v1/models</code>, interleave providers, and track RTK + Cache token savings.</sub></p>
    </td>
    <td width="50%" valign="top">
      <img src="./assets/readme/ui-providers.png" alt="Free-Tier Cloud Presets & Local LLM Scanner" width="100%" />
      <p align="center"><strong>Free-Tier Cloud &amp; Local LLM Hub</strong><br/><sub>1-click templates for NVIDIA NIM, OpenRouter <code>:free</code>, Groq, Cerebras, Codestral + automatic local port scanner for Ollama / LM Studio / vLLM.</sub></p>
    </td>
  </tr>
</table>

---

## ⚡ 60-Second Quick Start

### Option 1: Build Single Binary from Source (macOS / Linux / Windows)

> **Prerequisites:** Go `1.26+` (the pre-built Web Console in `internal/onehubui/dist` is already included—Node.js is only needed if you edit `web/`).

```bash
# 1. Clone the repository
git clone https://github.com/huyngo92/9router.git onehub-proxy
cd onehub-proxy

# 2. Build the single self-contained binary
go build -o onehub-proxy ./cmd/server

# 3. Create your local config from the starter template
cp config.simple.yaml config.yaml

# 4. Launch ONEhub Proxy
./onehub-proxy --config config.yaml
```

Open **`http://127.0.0.1:8317/ui/`** in your browser and sign in with the `management.secret-key` from `config.yaml` (default in `config.simple.yaml`: `thay-bang-mat-khau-quan-tri-cua-ban`).

### Option 2: Docker Compose

```bash
docker compose up -d --build
```

### Option 3: Automated CI/CD Deployment to Render

This repository ships with a complete **[`render.yaml`](./render.yaml) Blueprint**, a multi-stage **[`Dockerfile`](./Dockerfile)**, and a 3-stage **[GitHub Actions CI/CD pipeline](./.github/workflows/ci.yml)** (`Test & Smoke Check` → `Publish GHCR Image` → `Deploy to Render`):

1. **Create the Render Service**:
   - **Via Blueprint**: Click **[Deploy to Render](https://render.com/deploy?repo=https://github.com/huyngo92/9router)** (or *Render Dashboard → New → Blueprint*) — `PORT`, `MANAGEMENT_PASSWORD`, `ONEHUB_API_KEY`, and `/healthz` are configured automatically.
   - **Ultra-Fast Pre-Built Image Mode (Recommended for Free Tier)**: Create a Render Web Service from **Existing Image** → `ghcr.io/huyngo92/9router:latest` (skips compiling Go + React on Render's CPU so deploys finish in ~12 seconds!).
2. **Connect GitHub Actions CD** *(Repository → Settings → Secrets and variables → Actions)*:
   - Add **`RENDER_DEPLOY_HOOK_URL`** *(copied from Render → Service → Settings → Deploy Hook)* — **or** add **`RENDER_API_KEY`** + **`RENDER_SERVICE_ID`** for live deployment status polling in GitHub Actions.
   - *(Optional)* Add **`RENDER_SERVICE_URL`** (e.g. `https://onehub-proxy.onrender.com`) so GitHub Actions automatically verifies `/healthz` after every release.

---

## 🔥 Core Capabilities Deep-Dive

### 1. Multi-Provider Aggregation & Auto-Combo (`auto-*`)

Instead of hardcoding a single vendor model in Cursor or Claude Code, ONEhub Proxy lets you aggregate models across **OAuth + Cloud APIs + Local LLMs** in three ways:

1. **One-Click Auto-Combos** (auto-synced whenever Health Guard finishes probing):
   - `auto-roll` — Round-robins across every verified healthy model, interleaved across distinct providers (`Provider A → Provider B → Provider C`).
   - `auto-smart` — Capability-ranked failover chain from flagship reasoning models down to fast fallbacks.
   - `auto-strong` / `auto-balanced` / `auto-fast` — Tier-specialized multi-provider pools.
2. **Custom Named Combos** (configured visually in **`#/optimizer`** or **`#/models`** with `first-available` or `round-robin` strategy).
3. **Inline Ad-Hoc Pipe & `@provider` Pinning** directly in any API call—zero pre-configuration required:

```bash
curl http://127.0.0.1:8317/v1/chat/completions \
  -H "Authorization: Bearer sk-onehub-your-client-key" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "claude-sonnet-4-5|deepseek-r1@nvidia-nim|llama-3.3-70b-versatile@groq|qwen2.5-coder:14b@ollama",
    "stream": true,
    "messages": [
      {"role": "user", "content": "Refactor this HTTP handler for graceful shutdown."}
    ]
  }'
```

### 2. Automatic Model Health Guard & Dead-Model Pruning

Upstream free tiers and OAuth catalogs change frequently. ONEhub Proxy keeps your model list clean automatically:

- **Active Background Probe**: Periodically sends ultra-light `max_tokens: 1` probes to verify every registered model (`ok`, `unhealthy`, `quarantined`).
- **Passive Runtime Circuit Breaker**: Consecutive `404 Model Not Found`, `401/403`, or `5xx` failures during real traffic automatically quarantine broken models for a configurable cooldown window.
- **Clean `/v1/models` & `/v1beta/models` Discovery**: Quarantined and unhealthy models are hidden automatically so Cursor, Continue, and CLI autocompletes never pick dead endpoints.
- **1-Click `config.yaml` Pruner**: Permanently strip dead model aliases from `openai-compatibility` / API key entries directly from the UI (`#/models` or `#/optimizer`).

### 3. RTK + Headroom Token Optimizer (`-20%` to `-60%` Context Savings)

Inspired by [rtk-ai/rtk](https://github.com/rtk-ai/rtk) and Headroom context optimization, ONEhub Proxy compresses noisy tool outputs **before** forwarding requests upstream:

- **ANSI & Spinner Stripping**: Removes terminal color escape sequences, progress bars, and carriage-return noise.
- **Smart Git & Test Compaction**: Condenses verbose `git status`, `git diff`, `go test`, `pytest`, `npm test`, and build logs while preserving every failing assertion, file path, and stack trace.
- **JSON Log Deduplication**: Collapses repetitive structured log lines without altering JSON schemas.
- **Auto Prompt Cache Injection**: Injects `cache_control: {"type": "ephemeral"}` breakpoints on Anthropic system prompts & large tool definitions for up to **90% input token discounts**.
- **SQLite Exact Response Cache**: Deterministic (`temperature = 0`, non-streaming) requests are served in `<1 ms` at **zero token cost**.

### 4. Free Claude Code Mode — Tier Routing + Free-Tier Cloud + Local LLMs

Run **Claude Code** at `$0` marginal API cost—or stretch your Claude Pro / ChatGPT Plus subscriptions 5× further—by routing each internal Claude tier to the ideal backend in **`#/optimizer`**:

| Claude Code Tier | Recommended Multi-Provider Target | Purpose |
| :--- | :--- | :--- |
| **`MODEL_OPUS`** (Architecture / Deep Plan) | `auto-strong` or `claude-opus-4-6\|nim-deepseek-r1` | Complex reasoning, multi-file debugging |
| **`MODEL_SONNET`** (Primary Coding) | `auto-smart` or `claude-sonnet-4-5\|codestral-latest` | Daily code generation & edits |
| **`MODEL_HAIKU`** (Search / Indexing / Subtasks) | `auto-fast` (`groq-llama-3.3-70b\|cerebras-qwen-32b`) | Instant ~2,000 tok/s background operations |
| **`MODEL_SUBAGENT`** (Parallel Workers) | `openrouter/free\|ollama-qwen2.5-coder` | High-concurrency zero-cost exploration |

Built-in 1-click presets in **`#/providers` → Free-Tier & Local LLM**:
- **Cloud Free-Tier**: NVIDIA NIM, OpenRouter (`:free`), Groq Cloud (LPU), Cerebras Inference, Mistral Codestral, Google AI Studio, GitHub Models, SambaNova Cloud.
- **Local LLM Port Scanner**: Automatically detects running **Ollama** (`:11434`), **LM Studio** (`:1234`), **llama.cpp** (`:8080`), and **vLLM** (`:8000`) servers on `127.0.0.1` and imports every local model in one click.

### 5. Native OAuth Subscriptions & 1-Click Kiro (AWS) C-ABI Plugin

Authenticate directly via browser OAuth PKCE or Device Flow in **`#/accounts`**—no manual cookie scraping:

- **Anthropic Claude** (Pro / Max)
- **OpenAI ChatGPT Codex** (Plus / Pro / Team)
- **Google Gemini CLI & Antigravity**
- **Kiro (AWS Builder ID / IAM Identity Center / CodeWhisperer)** — includes a 1-click dynamic C-ABI plugin installer (`.dylib` / `.so` / `.dll`) right inside **`#/accounts`**!
- **Qwen Code**, **iFlow**, and **xAI Grok**

---

## 🔌 Connect Any AI Coding Tool

ONEhub Proxy exposes all 4 industry-standard AI endpoints simultaneously on `:8317`:

| Protocol | Endpoint | Compatible Clients |
| :--- | :--- | :--- |
| **OpenAI Chat Completions** | `POST /v1/chat/completions` | Cursor, Cline, Roo Code, Continue, Aider, OpenCode, LangChain |
| **OpenAI Responses API** | `POST /v1/responses` (HTTP + WS) | OpenAI Codex CLI, OpenAI Agents SDK |
| **Anthropic Messages API** | `POST /v1/messages` | Claude Code CLI, Anthropic SDKs |
| **Google Gemini API** | `POST /v1beta/models/*` | Gemini CLI, Google GenAI SDKs |

### Instant Shell Shortcuts (`scripts/onehub-env.sh`)

Load pre-wired wrapper commands into `zsh` / `bash` without overwriting your global tool configs:

```bash
export ONEHUB_API_KEY="sk-onehub-your-client-key"
export ONEHUB_URL="http://127.0.0.1:8317"
source ./scripts/onehub-env.sh

# Launch any coding agent directly through ONEhub Proxy:
oh-claude                  # Claude Code CLI (auto-routed via Tier Map or custom model)
oh-claude auto-smart       # Claude Code pinned to your multi-provider Auto-Combo
oh-codex auto-strong       # OpenAI Codex CLI via /v1/responses
oh-gemini                  # Google Gemini CLI via /v1beta
oh-aider auto-roll         # Aider pair programmer with multi-provider rollover
oh-opencode                # OpenCode CLI
```

<details>
<summary><strong>⚙️ Manual Configuration Snippets (Claude Code, Codex, Cursor, Cline, Python/TS SDKs)</strong></summary>

#### Claude Code (`~/.claude/settings.json` or env vars)
```bash
export ANTHROPIC_BASE_URL="http://127.0.0.1:8317"
export ANTHROPIC_AUTH_TOKEN="sk-onehub-your-client-key"
claude
```

#### OpenAI Codex CLI (`~/.codex/config.toml`)
```toml
model = "auto-smart"
model_provider = "onehub"

[model_providers.onehub]
name = "ONEhub Proxy"
base_url = "http://127.0.0.1:8317/v1"
env_key = "ONEHUB_API_KEY"
wire_api = "responses"
```

#### Cursor / Cline / Roo Code / Continue
- **Base URL**: `http://127.0.0.1:8317/v1`
- **API Key**: `sk-onehub-your-client-key`
- **Model**: `auto-smart`, `auto-roll`, or any model listed at `GET http://127.0.0.1:8317/v1/models`

#### Python (OpenAI SDK)
```python
from openai import OpenAI

client = OpenAI(
    base_url="http://127.0.0.1:8317/v1",
    api_key="sk-onehub-your-client-key",
)

resp = client.chat.completions.create(
    model="auto-smart",
    messages=[{"role": "user", "content": "Write a lock-free ring buffer in Go."}],
)
print(resp.choices[0].message.content)
```

</details>

---

## 📂 Project Architecture & Layout

```text
├── cmd/server/              # Main Go entrypoint (single-binary server)
├── internal/
│   ├── api/                 # Gin HTTP/SSE server, Multi-Provider Failover & Management v0 API
│   ├── onehubkeys/          # Client API keys (sk-onehub-*), SQLite WAL engine, Health Guard & Combos
│   ├── onehubopt/           # RTK + Headroom compressor, Auto-Combo generator, Free-Tier catalog
│   ├── onehubui/            # go:embed static server for the compiled React Web Console
│   ├── pluginhost/          # C-ABI dynamic shared-library host (Kiro AWS, Gemini CLI plugins)
│   ├── registry/            # Unified multi-provider model registry & quota cooldown state
│   └── runtime/executor/    # Upstream protocol translators, SSE streaming & OAuth refreshers
├── sdk/cliproxy/            # Embeddable Go SDK & routing core
├── web/                     # React 19 + TypeScript + Vite Web Console source
├── scripts/onehub-env.sh    # Zero-pollution CLI launcher aliases (oh-claude, oh-codex, ...)
└── config.simple.yaml       # Clean starter configuration template
```

### Modifying the Embedded Web Console

If you customize the frontend under `web/`, rebuild the static bundle before compiling the Go binary:

```bash
cd web && npm install && npm run build && cd ..
go build -o onehub-proxy ./cmd/server
```

---

## 🔒 Security & Self-Hosted Privacy

- **100% Local Loopback by Default**: Binds to `127.0.0.1:8317` so your management console and local proxy are never exposed to LAN/WAN unless explicitly configured.
- **Scoped Client Keys (`sk-onehub-*`)**: Issue separate keys per IDE/agent with expiration dates, daily request caps, token budgets, and model allowlists—never paste raw upstream credentials into third-party plugins.
- **Zero External Telemetry**: All logs, token counters, health states, and cached responses stay strictly inside your local `onehub-data.db` SQLite file.

---

## 📈 Star History

<div align="center">
  <a href="https://star-history.com/#huyngo92/9router&Date">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=huyngo92/9router&type=Date&theme=dark" />
      <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=huyngo92/9router&type=Date" />
      <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=huyngo92/9router&type=Date" width="100%" />
    </picture>
  </a>
</div>

---

## 🤝 Contributing & Acknowledgements

Contributions, issues, and feature requests are welcome! Feel free to open an issue or submit a pull request.

ONEhub Proxy builds upon ideas from the open-source AI tooling ecosystem, including `CLIProxyAPI`, [rtk-ai/rtk](https://github.com/rtk-ai/rtk) (Rust Token Killer), and [free-claude-code](https://github.com/alishahryar1/free-claude-code).

## 📄 License

Released under the [MIT License](./LICENSE).
