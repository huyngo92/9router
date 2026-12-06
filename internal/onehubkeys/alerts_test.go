package onehubkeys

import (
	"path/filepath"
	"testing"

	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

const validationBody = `{"error":{"code":403,"message":"Verify your account to continue.","status":"PERMISSION_DENIED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"VALIDATION_REQUIRED","domain":"cloudcode-pa.googleapis.com","metadata":{"validation_url":"https://accounts.google.com/signin/continue?sarp=1&token=abc","validation_url_link_text":"Verify","validation_learn_more_url":"https://support.google.com/accounts/answer/1","validation_error_message":"Verify your account to continue."}}]}}`

func TestParseAccountAlert(t *testing.T) {
	a := ParseAccountAlert(validationBody)
	if a == nil || a.Reason != AlertValidationRequired || a.ActionURL != "https://accounts.google.com/signin/continue?sarp=1&token=abc" || a.ActionText != "Verify" || a.LearnMoreURL == "" || a.Message != "Verify your account to continue." {
		t.Fatalf("unexpected alert: %+v", a)
	}
	tos := ParseAccountAlert(`{"error":{"code":403,"status":"PERMISSION_DENIED","message":"banned","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"TOS_VIOLATION","metadata":{"appeal_url":"https://example.com/appeal","appeal_url_link_text":"Appeal"}}]}}`)
	if tos == nil || tos.Reason != AlertTOSViolation || tos.ActionURL != "https://example.com/appeal" {
		t.Fatalf("unexpected tos alert: %+v", tos)
	}
	unsafe := ParseAccountAlert(`{"error":{"details":[{"reason":"VALIDATION_REQUIRED","metadata":{"validation_url":"javascript:alert(1)"}}]}}`)
	if unsafe == nil || unsafe.ActionURL != "" {
		t.Fatalf("non-https url must be dropped: %+v", unsafe)
	}
	for _, body := range []string{"", "plain error", `{"error":{"code":429,"message":"quota"}}`} {
		if ParseAccountAlert(body) != nil {
			t.Fatalf("unexpected alert for %q", body)
		}
	}
}

func TestAlertLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := NewStore(path)
	s.Record(coreusage.Record{AuthIndex: "idx1", AuthID: "a.json", Provider: "antigravity", Failed: true, Fail: coreusage.Failure{StatusCode: 403, Body: validationBody}})
	s.Record(coreusage.Record{AuthIndex: "idx2", Failed: true, Fail: coreusage.Failure{StatusCode: 429, Body: "rate limited"}})
	alerts := s.Alerts()
	if len(alerts) != 1 || alerts[0].AuthIndex != "idx1" || alerts[0].Provider != "antigravity" {
		t.Fatalf("alerts = %+v", alerts)
	}
	if err := s.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if got := NewStore(path).AlertFor("idx1"); got == nil || got.ActionURL == "" {
		t.Fatalf("alert not persisted: %+v", got)
	}

	// A later failure without an actionable body keeps the alert; success clears it.
	s.Record(coreusage.Record{AuthIndex: "idx1", Failed: true, Fail: coreusage.Failure{StatusCode: 503, Body: "cooling down"}})
	if s.AlertFor("idx1") == nil {
		t.Fatal("alert dropped by unrelated failure")
	}
	s.Record(coreusage.Record{AuthIndex: "idx1"})
	if s.AlertFor("idx1") != nil {
		t.Fatal("alert not cleared by success")
	}

	s.Record(coreusage.Record{AuthIndex: "idx3", Failed: true, Fail: coreusage.Failure{Body: validationBody}})
	s.PruneAlerts(map[string]struct{}{"idx1": {}})
	if s.AlertFor("idx3") != nil {
		t.Fatal("alert for removed credential not pruned")
	}
	if err := s.DismissAlert("missing"); err != nil {
		t.Fatalf("DismissAlert: %v", err)
	}
}

const promptRejectedBody = `{"error":{"code":400,"type":"invalid_request_error","status":"PROMPT_REJECTED","message":"client warning","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"PROMPT_REJECTED","metadata":{"alert_message":"Nguy cơ bị khoá tài khoản"}}]}}`

func TestPromptRejectedAlertStaysUntilDismissed(t *testing.T) {
	a := ParseAccountAlert(promptRejectedBody)
	if a == nil || a.Reason != AlertPromptRejected || a.Message != "Nguy cơ bị khoá tài khoản" || a.ActionURL != "" {
		t.Fatalf("unexpected prompt alert: %+v", a)
	}

	s := NewStore(filepath.Join(t.TempDir(), FileName))
	s.Record(coreusage.Record{AuthIndex: "idx1", Provider: "antigravity", Failed: true, Fail: coreusage.Failure{StatusCode: 400, Body: promptRejectedBody}})
	// Requests from other clients keep succeeding on the same account; the warning must stay.
	s.Record(coreusage.Record{AuthIndex: "idx1"})
	if got := s.AlertFor("idx1"); got == nil || got.Reason != AlertPromptRejected {
		t.Fatalf("prompt alert cleared by success: %+v", got)
	}
	// A stronger signal replaces it, and that one clears on success as before.
	s.Record(coreusage.Record{AuthIndex: "idx1", Failed: true, Fail: coreusage.Failure{StatusCode: 403, Body: validationBody}})
	if got := s.AlertFor("idx1"); got == nil || got.Reason != AlertValidationRequired {
		t.Fatalf("validation alert did not replace prompt alert: %+v", got)
	}
	s.Record(coreusage.Record{AuthIndex: "idx1", Failed: true, Fail: coreusage.Failure{StatusCode: 400, Body: promptRejectedBody}})
	if err := s.DismissAlert("idx1"); err != nil {
		t.Fatalf("DismissAlert: %v", err)
	}
	if s.AlertFor("idx1") != nil {
		t.Fatal("prompt alert not dismissed")
	}
}
