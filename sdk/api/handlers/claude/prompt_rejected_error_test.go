package claude

import (
	"net/http"
	"testing"
)

// The Antigravity executor reports a refused prompt as a Google-style error body;
// Claude clients must see a plain invalid_request_error with the warning text.
func TestClaudeErrorDetailFromPromptRejectedBody(t *testing.T) {
	body := `{"error":{"code":400,"type":"invalid_request_error","status":"PROMPT_REJECTED","message":"Antigravity refused this request. WARNING: may get the Google account suspended for Terms of Service violation.","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"PROMPT_REJECTED","metadata":{"alert_message":"x"}}]}}`
	errType, message := claudeErrorDetailFromText(http.StatusBadRequest, body)
	if errType != "invalid_request_error" {
		t.Fatalf("errType = %q, want invalid_request_error", errType)
	}
	if message != "Antigravity refused this request. WARNING: may get the Google account suspended for Terms of Service violation." {
		t.Fatalf("message = %q", message)
	}
}
