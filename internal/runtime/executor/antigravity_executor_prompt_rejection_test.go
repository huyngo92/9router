package executor

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

const (
	testAntigravityBare429     = `{"error":{"code":429,"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED"}}`
	testAntigravityRateLimited = `{"error":{"code":429,"message":"Rate limit exceeded","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"RATE_LIMIT_EXCEEDED"}]}}`
	testAntigravityOKBody      = `{"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"hi there"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":2,"totalTokenCount":5}}}`
	testAntigravityPromptModel = "gemini-2.5-flash"
	testAntigravitySystemText  = "FLAGGED SYSTEM TEXT"
)

type antigravityPromptRecorder struct {
	mu        sync.Mutex
	bodies    [][]byte
	responses []func(stream bool) *http.Response
}

func (r *antigravityPromptRecorder) roundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bodies = append(r.bodies, body)
	idx := len(r.bodies) - 1
	if idx >= len(r.responses) {
		idx = len(r.responses) - 1
	}
	return r.responses[idx](strings.Contains(req.URL.String(), "streamGenerateContent")), nil
}

func (r *antigravityPromptRecorder) calls() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([][]byte(nil), r.bodies...)
}

func antigravityJSONResponse(status int, body string) func(bool) *http.Response {
	return func(stream bool) *http.Response {
		h := make(http.Header)
		h.Set("Content-Type", "application/json")
		if status == http.StatusOK && stream {
			h.Set("Content-Type", "text/event-stream")
			body = "data: " + testAntigravityOKBody + "\n\n"
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}
	}
}

func newAntigravityPromptTest(t *testing.T, retry bool, responses ...func(bool) *http.Response) (*AntigravityExecutor, *cliproxyauth.Auth, context.Context, *antigravityPromptRecorder) {
	t.Helper()
	resetAntigravityCreditsRetryState()
	t.Cleanup(resetAntigravityCreditsRetryState)
	cfg := &config.Config{
		Payload: config.PayloadConfig{
			Override: []config.PayloadRule{{
				Models: []config.PayloadModelRule{{Name: "gemini-*"}},
				Params: map[string]any{"generationConfig.temperature": 0.25},
			}},
		},
		Antigravity: config.AntigravityConfig{PromptRejectionRetry: retry},
	}
	exec := NewAntigravityExecutor(cfg)
	auth := &cliproxyauth.Auth{
		ID: "prompt-rejection-" + t.Name(),
		Metadata: map[string]any{
			"access_token": "token",
			"project_id":   "test-project",
			"expired":      time.Now().Add(time.Hour).Format(time.RFC3339),
		},
	}
	rec := &antigravityPromptRecorder{responses: responses}
	ctx := context.WithValue(context.Background(), "cliproxy.roundtripper", roundTripperFunc(rec.roundTrip))
	return exec, auth, ctx, rec
}

func antigravityPromptRequest() (cliproxyexecutor.Request, cliproxyexecutor.Options) {
	req := cliproxyexecutor.Request{
		Model:   testAntigravityPromptModel,
		Payload: []byte(`{"systemInstruction":{"parts":[{"text":"` + testAntigravitySystemText + `"}]},"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`),
	}
	return req, cliproxyexecutor.Options{SourceFormat: sdktranslator.FormatGemini}
}

func assertAntigravityFallbackBody(t *testing.T, body []byte) {
	t.Helper()
	if ojson.GetBytes(body, "request.systemInstruction").Exists() {
		t.Fatalf("fallback request still carries systemInstruction: %s", body)
	}
	if got := ojson.GetBytes(body, "request.contents.0.parts.0.text").String(); got != testAntigravitySystemText {
		t.Fatalf("fallback leading user part = %q, want system text; body: %s", got, body)
	}
	if got := ojson.GetBytes(body, "request.contents.0.role").String(); got != "user" {
		t.Fatalf("fallback leading role = %q, want user", got)
	}
	// Payload rules must still be the final barrier on the rebuilt request.
	if got := ojson.GetBytes(body, "request.generationConfig.temperature").Float(); got != 0.25 {
		t.Fatalf("payload override missing on fallback request: temperature = %v; body: %s", got, body)
	}
}

func assertAntigravityPromptRejectedErr(t *testing.T, err error) {
	t.Helper()
	var se statusErr
	if !errors.As(err, &se) {
		t.Fatalf("error = %T %v, want statusErr", err, err)
	}
	if se.StatusCode() != http.StatusBadRequest || !se.IsRequestScoped() {
		t.Fatalf("error = status %d requestScoped %v, want 400 request-scoped", se.StatusCode(), se.IsRequestScoped())
	}
	body := []byte(se.Error())
	if got := ojson.GetBytes(body, "error.type").String(); got != "invalid_request_error" {
		t.Fatalf("error.type = %q, want invalid_request_error; body: %s", got, body)
	}
	if msg := ojson.GetBytes(body, "error.message").String(); !strings.Contains(msg, "Terms of Service") || !strings.Contains(msg, "NOT a quota limit") {
		t.Fatalf("client message lacks the suspension warning: %q", msg)
	}
	alert := onehubkeys.ParseAccountAlert(se.Error())
	if alert == nil || alert.Reason != onehubkeys.AlertPromptRejected || !strings.Contains(alert.Message, "bị khoá") {
		t.Fatalf("console alert = %+v, want PROMPT_REJECTED with warning", alert)
	}
}

func TestAntigravityPromptRejection_RetryEnabled_ExecuteRetriesWithSystemInUserTurn(t *testing.T) {
	exec, auth, ctx, rec := newAntigravityPromptTest(t, true,
		antigravityJSONResponse(http.StatusTooManyRequests, testAntigravityBare429),
		antigravityJSONResponse(http.StatusOK, testAntigravityOKBody),
	)
	req, opts := antigravityPromptRequest()
	if _, err := exec.Execute(ctx, auth, req, opts); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	calls := rec.calls()
	if len(calls) != 2 {
		t.Fatalf("upstream calls = %d, want 2", len(calls))
	}
	if got := ojson.GetBytes(calls[0], "request.systemInstruction.parts.0.text").String(); got != testAntigravitySystemText {
		t.Fatalf("first request system text = %q", got)
	}
	if got := ojson.GetBytes(calls[0], "request.generationConfig.temperature").Float(); got != 0.25 {
		t.Fatalf("payload override missing on first request: %s", calls[0])
	}
	assertAntigravityFallbackBody(t, calls[1])
}

func TestAntigravityPromptRejection_RetryEnabled_ExecuteReturnsRequestScopedErrorWhenStillRefused(t *testing.T) {
	exec, auth, ctx, rec := newAntigravityPromptTest(t, true,
		antigravityJSONResponse(http.StatusTooManyRequests, testAntigravityBare429),
	)
	req, opts := antigravityPromptRequest()
	_, err := exec.Execute(ctx, auth, req, opts)
	assertAntigravityPromptRejectedErr(t, err)
	if n := len(rec.calls()); n != 2 {
		t.Fatalf("upstream calls = %d, want 2 (one fallback retry)", n)
	}
	if inCooldown, _, _ := antigravityIsInShortCooldownRequired(context.Background(), auth, testAntigravityPromptModel, time.Now()); inCooldown {
		t.Fatal("prompt rejection must not record a credential cooldown")
	}
}

func TestAntigravityPromptRejection_RealRateLimitIsNotRetried(t *testing.T) {
	exec, auth, ctx, rec := newAntigravityPromptTest(t, true,
		antigravityJSONResponse(http.StatusTooManyRequests, testAntigravityRateLimited),
	)
	req, opts := antigravityPromptRequest()
	_, err := exec.Execute(ctx, auth, req, opts)
	var se statusErr
	if !errors.As(err, &se) || se.StatusCode() != http.StatusTooManyRequests || se.IsRequestScoped() {
		t.Fatalf("error = %v, want plain upstream 429", err)
	}
	if !strings.Contains(se.Error(), "RATE_LIMIT_EXCEEDED") {
		t.Fatalf("upstream body not preserved for caller: %q", se.Error())
	}
	if n := len(rec.calls()); n != 1 {
		t.Fatalf("upstream calls = %d, want 1", n)
	}
}

func TestAntigravityPromptRejection_RetryEnabled_ExecuteStreamRetriesWithSystemInUserTurn(t *testing.T) {
	exec, auth, ctx, rec := newAntigravityPromptTest(t, true,
		antigravityJSONResponse(http.StatusTooManyRequests, testAntigravityBare429),
		antigravityJSONResponse(http.StatusOK, testAntigravityOKBody),
	)
	req, opts := antigravityPromptRequest()
	opts.Stream = true
	result, err := exec.ExecuteStream(ctx, auth, req, opts)
	if err != nil {
		t.Fatalf("ExecuteStream() error = %v", err)
	}
	for chunk := range result.Chunks {
		if chunk.Err != nil {
			t.Fatalf("stream chunk error = %v", chunk.Err)
		}
	}
	calls := rec.calls()
	if len(calls) != 2 {
		t.Fatalf("upstream calls = %d, want 2", len(calls))
	}
	assertAntigravityFallbackBody(t, calls[1])
}

func TestAntigravityPromptRejection_RetryEnabled_ExecuteStreamReturnsRequestScopedError(t *testing.T) {
	exec, auth, ctx, rec := newAntigravityPromptTest(t, true,
		antigravityJSONResponse(http.StatusTooManyRequests, testAntigravityBare429),
	)
	req, opts := antigravityPromptRequest()
	opts.Stream = true
	_, err := exec.ExecuteStream(ctx, auth, req, opts)
	assertAntigravityPromptRejectedErr(t, err)
	if n := len(rec.calls()); n != 2 {
		t.Fatalf("upstream calls = %d, want 2", n)
	}
}

// By default the executor stops at the first refusal: one upstream call, no
// fallback retry, no cooldown, and a request-scoped 400 carrying the warning.
func TestAntigravityPromptRejection_DefaultStopsWithoutRetry(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		name := "execute"
		if streaming {
			name = "stream"
		}
		t.Run(name, func(t *testing.T) {
			exec, auth, ctx, rec := newAntigravityPromptTest(t, false,
				antigravityJSONResponse(http.StatusTooManyRequests, testAntigravityBare429),
				antigravityJSONResponse(http.StatusOK, testAntigravityOKBody),
			)
			req, opts := antigravityPromptRequest()
			opts.Stream = streaming
			var err error
			if streaming {
				_, err = exec.ExecuteStream(ctx, auth, req, opts)
			} else {
				_, err = exec.Execute(ctx, auth, req, opts)
			}
			assertAntigravityPromptRejectedErr(t, err)
			calls := rec.calls()
			if len(calls) != 1 {
				t.Fatalf("upstream calls = %d, want 1 (no retry by default)", len(calls))
			}
			if got := ojson.GetBytes(calls[0], "request.systemInstruction.parts.0.text").String(); got != testAntigravitySystemText {
				t.Fatalf("request system text = %q, want it untouched", got)
			}
			if inCooldown, _, _ := antigravityIsInShortCooldownRequired(context.Background(), auth, testAntigravityPromptModel, time.Now()); inCooldown {
				t.Fatal("prompt rejection must not record a credential cooldown")
			}
		})
	}
}
