package executor

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

func TestOpenAICompatExecutor_AutoClampsMaxTokensOn402(t *testing.T) {
	var calls atomic.Int32
	var secondMaxTokens int64

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if n == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"error":{"message":"This request requires more credits, or fewer max_tokens. You requested up to 32000 tokens, but can only afford 2411.","code":402}}`))
			return
		}
		secondMaxTokens = ojson.GetBytes(body, "max_tokens").Int()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-ok","choices":[{"message":{"role":"assistant","content":"Xin chao!"}}]}`))
	}))
	defer server.Close()

	cfg := &config.Config{
		OpenAICompatibility: []config.OpenAICompatibility{{
			Name: "openrouter-free",
			Models: []config.OpenAICompatibilityModel{
				{Name: "xiaomi/mimo-v2.6-pro"},
			},
		}},
	}
	exec := NewOpenAICompatExecutor("openai-compatibility", cfg)
	auth := &cliproxyauth.Auth{
		Provider: "openai-compatibility",
		Attributes: map[string]string{
			"base_url":    server.URL + "/v1",
			"api_key":     "sk-or-test",
			"compat_name": "openrouter-free",
		},
	}

	resp, err := exec.Execute(context.Background(), auth, cliproxyexecutor.Request{
		Model:   "xiaomi/mimo-v2.6-pro",
		Payload: []byte(`{"model":"xiaomi/mimo-v2.6-pro","max_tokens":32000,"messages":[{"role":"user","content":"xin chào"}]}`),
	}, cliproxyexecutor.Options{
		SourceFormat: sdktranslator.FromString("openai"),
		Stream:       false,
	})
	if err != nil {
		t.Fatalf("expected auto-clamped retry to succeed, got error: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 HTTP calls (initial + clamped retry), got %d", calls.Load())
	}
	if secondMaxTokens != 2411-affordableSafetyMargin {
		t.Fatalf("expected clamped max_tokens = %d, got %d", 2411-affordableSafetyMargin, secondMaxTokens)
	}
	if len(resp.Payload) == 0 {
		t.Fatal("expected non-empty response payload")
	}

	// Verify tiny balance (< 256 tokens, e.g. 94) does NOT retry so failover & quarantine trigger fast.
	if _, _, ok := clampPayloadMaxTokensFrom402(
		[]byte(`{"model":"anthropic/claude-opus-5.5","max_tokens":32000}`),
		[]byte(`This request requires more credits, or fewer max_tokens. You requested up to 32000 tokens, but can only afford 94.`),
	); ok {
		t.Fatal("expected clampPayloadMaxTokensFrom402 to skip retry when affordable tokens < 256")
	}
}
