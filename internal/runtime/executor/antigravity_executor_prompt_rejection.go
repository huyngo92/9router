package executor

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor/helps"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	log "github.com/sirupsen/logrus"
)

// antigravityPromptRejectedReason is the ErrorInfo reason carried by the error
// body so the console can raise an account alert (see onehubkeys.ParseAccountAlert).
const antigravityPromptRejectedReason = "PROMPT_REJECTED"

// antigravityPromptRejectedMessage is shown to API clients.
const antigravityPromptRejectedMessage = "Antigravity refused this request: Google flagged the prompt as coming from a third-party agent " +
	"(upstream 429 RESOURCE_EXHAUSTED without quota details, so this is NOT a quota limit). " +
	"The proxy stopped the request to protect the account. WARNING: continuing to send this kind of prompt through Antigravity " +
	"may get the Google account suspended for Terms of Service violation. " +
	"/ Antigravity từ chối request vì Google nhận diện prompt của agent bên thứ ba (không phải hết quota). " +
	"Proxy đã dừng request để bảo vệ tài khoản. CẢNH BÁO: tiếp tục gửi loại prompt này qua Antigravity có thể khiến tài khoản Google bị khoá do vi phạm điều khoản."

// antigravityPromptRejectedAlertMessage is shown on the console account alert.
const antigravityPromptRejectedAlertMessage = "Google từ chối prompt của agent bên thứ ba (429 không phải do hết quota). " +
	"Request đã được dừng. Tiếp tục gửi loại prompt này qua tài khoản Antigravity có thể khiến tài khoản bị khoá do vi phạm điều khoản."

// newAntigravityPromptRejectedErr reports a refused prompt as a request-scoped
// 400: every credential refuses the same body, so the conductor must neither
// cool down the credential nor rotate to siblings. The message is a Google-style
// error body so clients read the warning and the console raises an alert.
func newAntigravityPromptRejectedErr() statusErr {
	doc := ojson.NewDocString(`{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","domain":"cloudcode-pa.googleapis.com","metadata":{}}]}}`)
	_ = doc.Set("error.code", http.StatusBadRequest)
	_ = doc.Set("error.type", "invalid_request_error")
	_ = doc.Set("error.status", antigravityPromptRejectedReason)
	_ = doc.Set("error.message", antigravityPromptRejectedMessage)
	_ = doc.Set("error.details.0.reason", antigravityPromptRejectedReason)
	_ = doc.Set("error.details.0.metadata.alert_message", antigravityPromptRejectedAlertMessage)
	return statusErr{
		code:          http.StatusBadRequest,
		msg:           doc.String(),
		requestScoped: true,
		diagnostic:    "antigravity prompt rejection (bare RESOURCE_EXHAUSTED)",
	}
}

func (e *AntigravityExecutor) promptRejectionRetryEnabled() bool {
	return e != nil && e.cfg != nil && e.cfg.Antigravity.PromptRejectionRetry
}

// replayBodyReader serves already-read bytes and then the original read error,
// so callers observe the same body and failure they would have read directly.
type replayBodyReader struct {
	data *bytes.Reader
	err  error
}

func (r *replayBodyReader) Read(p []byte) (int, error) {
	n, errRead := r.data.Read(p)
	if errRead == io.EOF && r.err != nil {
		return n, r.err
	}
	return n, errRead
}

func (r *replayBodyReader) Close() error { return nil }

// readAntigravity429Body reads a 429 body and restores it on the response so the
// caller's existing error handling reads it again unchanged.
func readAntigravity429Body(resp *http.Response) []byte {
	body, errRead := io.ReadAll(resp.Body)
	if errClose := resp.Body.Close(); errClose != nil {
		log.Errorf("antigravity executor: close response body error: %v", errClose)
	}
	resp.Body = &replayBodyReader{data: bytes.NewReader(body), err: errRead}
	if errRead != nil {
		return nil
	}
	return body
}

// sendAntigravityRequestDoc builds and sends one Antigravity request. When the
// upstream refuses the prompt (bare RESOURCE_EXHAUSTED 429), it stops and
// returns a request-scoped error. Only when prompt-rejection-retry is enabled
// does it rebuild the request once with the system text moved into the first
// user turn. The fallback is derived from a snapshot taken before
// buildRequestDoc, so payload rules still run last, exactly once per upstream
// payload.
//
// errBuild reports a request-building failure; errSend reports a transport
// failure or a prompt refusal. Callers keep their existing handling for each.
func (e *AntigravityExecutor) sendAntigravityRequestDoc(ctx context.Context, httpClient *http.Client, operation string, auth *cliproxyauth.Auth, token, modelName string, doc *ojson.Doc, stream bool, alt, baseURL string, derivedSessionIDs ...string) (httpResp *http.Response, requestPayload []byte, errBuild error, errSend error) {
	var fallback *ojson.Doc
	if doc != nil && e.promptRejectionRetryEnabled() {
		candidate := ojson.NewDoc(doc.Bytes())
		if helps.MoveAntigravitySystemInstructionToContentsDoc(candidate) {
			fallback = candidate
		}
	}

	httpResp, requestPayload, errBuild, errSend = e.sendAntigravityRequestAttempt(ctx, httpClient, operation, auth, token, modelName, doc, stream, alt, baseURL, derivedSessionIDs...)
	if errBuild != nil || errSend != nil || httpResp.StatusCode != http.StatusTooManyRequests {
		return httpResp, requestPayload, errBuild, errSend
	}
	body := readAntigravity429Body(httpResp)
	if !helps.IsAntigravityPromptRejection(body) {
		return httpResp, requestPayload, nil, nil
	}
	e.recordAntigravityPromptRejection(ctx, httpResp, body)
	if fallback == nil {
		log.Warnf("antigravity executor: model %s refused the request prompt (bare RESOURCE_EXHAUSTED, not a quota limit); stopped the request, the account risks a Terms of Service suspension", modelName)
		return nil, requestPayload, nil, newAntigravityPromptRejectedErr()
	}

	log.Warnf("antigravity executor: model %s refused the system prompt (bare RESOURCE_EXHAUSTED); retrying once with it in the first user turn", modelName)
	httpResp, requestPayload, errBuild, errSend = e.sendAntigravityRequestAttempt(ctx, httpClient, operation, auth, token, modelName, fallback, stream, alt, baseURL, derivedSessionIDs...)
	if errBuild != nil || errSend != nil || httpResp.StatusCode != http.StatusTooManyRequests {
		return httpResp, requestPayload, errBuild, errSend
	}
	body = readAntigravity429Body(httpResp)
	if !helps.IsAntigravityPromptRejection(body) {
		return httpResp, requestPayload, nil, nil
	}
	e.recordAntigravityPromptRejection(ctx, httpResp, body)
	log.Warnf("antigravity executor: model %s still refused the prompt after moving the system prompt; returning a request-scoped error", modelName)
	return nil, requestPayload, nil, newAntigravityPromptRejectedErr()
}

func (e *AntigravityExecutor) sendAntigravityRequestAttempt(ctx context.Context, httpClient *http.Client, operation string, auth *cliproxyauth.Auth, token, modelName string, doc *ojson.Doc, stream bool, alt, baseURL string, derivedSessionIDs ...string) (*http.Response, []byte, error, error) {
	httpReq, requestPayload, errReq := e.buildRequestDoc(ctx, auth, token, modelName, doc, stream, alt, baseURL, derivedSessionIDs...)
	if errReq != nil {
		return nil, nil, errReq, nil
	}
	httpResp, errDo := helps.WithAntigravityHTTPClientTrace(httpClient, auth, operation).Do(httpReq)
	if errDo != nil {
		return nil, requestPayload, nil, errDo
	}
	return httpResp, requestPayload, nil, nil
}

// recordAntigravityPromptRejection logs the refused attempt in the request log,
// because the caller only records the response it finally receives.
func (e *AntigravityExecutor) recordAntigravityPromptRejection(ctx context.Context, httpResp *http.Response, body []byte) {
	helps.RecordAPIResponseMetadata(ctx, e.cfg, httpResp.StatusCode, httpResp.Header.Clone())
	helps.AppendAPIResponseChunk(ctx, e.cfg, body)
}
