#!/usr/bin/env sh
# ONEhub Proxy — Multi-Harness Shell Launchers (macOS / Linux, bash & zsh)
#
# Usage in ~/.zshrc or ~/.bashrc:
#   export ONEHUB_URL="http://127.0.0.1:8317"
#   export ONEHUB_API_KEY="sk-onehub-..."
#   export ONEHUB_MODEL="smart-coding"   # optional default model or combo
#   source /path/to/ONEhubProxy/scripts/onehub-env.sh

: "${ONEHUB_URL:=http://127.0.0.1:8317}"

_onehub_require_key() {
  if [ -z "${ONEHUB_API_KEY:-}" ]; then
    echo "[ONEhub] Chưa đặt ONEHUB_API_KEY. Hãy chạy: export ONEHUB_API_KEY=\"sk-onehub-...\"" >&2
    return 1
  fi
  return 0
}

# Launch Claude Code routed through ONEhub Proxy
oh-claude() {
  _onehub_require_key || return 1
  if [ -n "${ONEHUB_MODEL:-}" ]; then
    ANTHROPIC_BASE_URL="$ONEHUB_URL" ANTHROPIC_AUTH_TOKEN="$ONEHUB_API_KEY" ANTHROPIC_MODEL="$ONEHUB_MODEL" command claude "$@"
  else
    ANTHROPIC_BASE_URL="$ONEHUB_URL" ANTHROPIC_AUTH_TOKEN="$ONEHUB_API_KEY" command claude "$@"
  fi
}

# Launch OpenAI Codex CLI routed through ONEhub Proxy
oh-codex() {
  _onehub_require_key || return 1
  if [ -n "${ONEHUB_MODEL:-}" ]; then
    OPENAI_BASE_URL="$ONEHUB_URL/v1" OPENAI_API_KEY="$ONEHUB_API_KEY" command codex -m "$ONEHUB_MODEL" "$@"
  else
    OPENAI_BASE_URL="$ONEHUB_URL/v1" OPENAI_API_KEY="$ONEHUB_API_KEY" command codex "$@"
  fi
}

# Launch Google Gemini CLI routed through ONEhub Proxy
oh-gemini() {
  _onehub_require_key || return 1
  GOOGLE_GEMINI_BASE_URL="$ONEHUB_URL" GEMINI_API_KEY="$ONEHUB_API_KEY" command gemini "$@"
}

# Launch Aider routed through ONEhub Proxy
oh-aider() {
  _onehub_require_key || return 1
  _m="${ONEHUB_MODEL:-gpt-5}"
  OPENAI_API_BASE="$ONEHUB_URL/v1" OPENAI_API_KEY="$ONEHUB_API_KEY" command aider --model "openai/$_m" "$@"
}

# Launch OpenCode routed through ONEhub Proxy
oh-opencode() {
  _onehub_require_key || return 1
  OPENAI_BASE_URL="$ONEHUB_URL/v1" OPENAI_API_KEY="$ONEHUB_API_KEY" command opencode "$@"
}

# Launch Pi Coding Agent routed through ONEhub Proxy
oh-pi() {
  _onehub_require_key || return 1
  OPENAI_BASE_URL="$ONEHUB_URL/v1" OPENAI_API_KEY="$ONEHUB_API_KEY" command pi "$@"
}

# Quick health & available models check
oh-status() {
  printf "ONEhub URL: %s -> " "$ONEHUB_URL"
  curl -fsS "$ONEHUB_URL/healthz" || { echo "OFFLINE"; return 1; }
  echo ""
  if [ -n "${ONEHUB_API_KEY:-}" ]; then
    curl -fsS "$ONEHUB_URL/v1/models" -H "Authorization: Bearer $ONEHUB_API_KEY" | tr ',' '\n' | grep '"id"' | head -n 20
  fi
}
