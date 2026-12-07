package executor

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

func TestOpenAICompatExecutor_AutoCompactsClaudeCodePayloadOnGroq413(t *testing.T) {
	var calls atomic.Int32
	var secondBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		attempt := calls.Add(1)
		if attempt == 1 {
			if len(raw) < 50000 {
				t.Errorf("expected initial bloated payload >50KB, got %d bytes", len(raw))
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"tokens","message":"Request too large for model qwen/qwen3.8-27b on input tokens per minute (ITPM): Limit 7000, Requested 30018, please reduce your message size and try again."}}`))
			return
		}
		secondBody = raw
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"chatcmpl-test","object":"chat.completion","created":1735689600,"model":"qwen/qwen3.8-27b","choices":[{"index":0,"message":{"role":"assistant","content":"Hi there! How can I help with your code today?"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1850,"completion_tokens":12,"total_tokens":1862}}`))
	}))
	defer srv.Close()

	// Build a realistic 120KB Claude Code payload (18 verbose tools incl. a "description" parameter + 40KB system prompt).
	tools := make([]any, 0, 18)
	verboseDesc := strings.Repeat("Executes commands in a persistent shell session with detailed git commit & PR rules. ", 80)
	for i, name := range []string{"Bash", "Read", "Edit", "MultiEdit", "Write", "Glob", "Grep", "LS", "Task", "TodoWrite", "NotebookEdit", "WebFetch", "WebSearch", "Skill", "SlashCommand", "MCP1", "MCP2", "MCP3"} {
		_ = i
		tools = append(tools, map[string]any{
			"name":        name,
			"description": verboseDesc,
			"input_schema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"command":     map[string]any{"type": "string", "description": verboseDesc},
					"description": map[string]any{"type": "string", "description": verboseDesc},
				},
				"required": []any{"command", "description"},
			},
		})
	}
	claudePayloadMap := map[string]any{
		"model":      "qwen/qwen3.8-27b",
		"max_tokens": 32000,
		"system":     strings.Repeat("You are Claude Code, Anthropic's official CLI for Claude. ", 800) + "\nWorking directory: /Users/dev/project",
		"tools":      tools,
		"messages": []any{
			map[string]any{"role": "user", "content": "hi"},
		},
	}
	rawClaude, err := json.Marshal(claudePayloadMap)
	if err != nil {
		t.Fatalf("marshal claude payload: %v", err)
	}

	cfg := &config.Config{
		OpenAICompatibility: []config.OpenAICompatibility{
			{
				Name:    "groq",
				BaseURL: srv.URL,
				Models: []config.OpenAICompatibilityModel{
					{Name: "qwen/qwen3.8-27b"},
				},
			},
		},
	}
	exec := NewOpenAICompatExecutor("openai-compatibility", cfg)
	auth := &cliproxyauth.Auth{
		ID:       "groq-1",
		Provider: "openai-compatibility",
		Attributes: map[string]string{
			"base_url":    srv.URL,
			"api_key":     "gsk_test_key",
			"compat_name": "groq",
		},
	}

	resp, errExec := exec.Execute(context.Background(), auth, cliproxyexecutor.Request{
		Model:   "qwen/qwen3.8-27b",
		Payload: rawClaude,
	}, cliproxyexecutor.Options{
		SourceFormat: sdktranslator.FromString("claude"),
	})
	if errExec != nil {
		t.Fatalf("expected automatic 413 compaction retry to succeed, got error: %v", errExec)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 upstream calls (initial 413 + compacted retry), got %d", calls.Load())
	}
	if len(secondBody) > 16000 {
		t.Fatalf("expected compacted retry payload <= 16KB for 7000 ITPM limit, got %d bytes", len(secondBody))
	}
	// Verify Bash's "description" parameter inside properties was preserved while prose descriptions were stripped.
	if !ojson.GetBytes(secondBody, "tools.0.function.parameters.properties.description.type").Exists() {
		t.Fatalf("expected required 'description' property inside tool schema to stay intact: %s", string(secondBody))
	}
	if !strings.Contains(string(resp.Payload), "Hi there!") {
		t.Fatalf("unexpected translated Claude response: %s", string(resp.Payload))
	}
}
