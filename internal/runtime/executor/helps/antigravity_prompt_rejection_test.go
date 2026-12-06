package helps

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
)

func TestIsAntigravityPromptRejection(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"bare", `{"error":{"code":429,"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED"}}`, true},
		{"bare_pretty_no_dot", "{\n  \"error\": {\n    \"code\": 429,\n    \"message\": \"Resource has been exhausted (e.g. check quota)\",\n    \"status\": \"RESOURCE_EXHAUSTED\"\n  }\n}", true},
		{"empty_details", `{"error":{"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED","details":[]}}`, true},
		{"with_error_info", `{"error":{"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"RATE_LIMIT_EXCEEDED"}]}}`, false},
		{"quota_message", `{"error":{"message":"Individual quota reached. Resets in 1h56m","status":"RESOURCE_EXHAUSTED"}}`, false},
		{"other_status", `{"error":{"message":"Resource has been exhausted (e.g. check quota).","status":"UNAVAILABLE"}}`, false},
		{"not_json", `rate limited`, false},
		{"empty", ``, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsAntigravityPromptRejection([]byte(tc.body)); got != tc.want {
				t.Fatalf("IsAntigravityPromptRejection() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMoveAntigravitySystemInstructionToContentsDoc(t *testing.T) {
	t.Run("merges_into_leading_user_turn", func(t *testing.T) {
		doc := ojson.NewDocString(`{"request":{"systemInstruction":{"role":"user","parts":[{"text":"SYS1"},{"text":"  "},{"inlineData":{}},{"text":"SYS2"}]},"contents":[{"role":"user","parts":[{"text":"hello"}],"extra":1},{"role":"model","parts":[{"text":"hi"}]}]}}`)
		if !MoveAntigravitySystemInstructionToContentsDoc(doc) {
			t.Fatal("expected a move")
		}
		if doc.Get("request.systemInstruction").Exists() {
			t.Fatalf("systemInstruction still present: %s", doc.String())
		}
		parts := doc.Get("request.contents.0.parts").Array()
		if len(parts) != 3 || parts[0].Get("text").String() != "SYS1" || parts[1].Get("text").String() != "SYS2" || parts[2].Get("text").String() != "hello" {
			t.Fatalf("unexpected leading parts: %s", doc.Get("request.contents.0.parts").Raw)
		}
		if doc.Get("request.contents.0.extra").Int() != 1 {
			t.Fatalf("leading content lost its other fields: %s", doc.String())
		}
		if n := len(doc.Get("request.contents").Array()); n != 2 {
			t.Fatalf("contents length = %d, want 2", n)
		}
	})

	t.Run("prepends_user_turn_when_first_is_model", func(t *testing.T) {
		doc := ojson.NewDocString(`{"request":{"systemInstruction":{"parts":[{"text":"SYS"}]},"contents":[{"role":"model","parts":[{"text":"hi"}]}]}}`)
		if !MoveAntigravitySystemInstructionToContentsDoc(doc) {
			t.Fatal("expected a move")
		}
		contents := doc.Get("request.contents").Array()
		if len(contents) != 2 || contents[0].Get("role").String() != "user" || contents[0].Get("parts.0.text").String() != "SYS" || contents[1].Get("role").String() != "model" {
			t.Fatalf("unexpected contents: %s", doc.Get("request.contents").Raw)
		}
	})

	t.Run("no_system_text_is_untouched", func(t *testing.T) {
		raw := `{"request":{"systemInstruction":{"parts":[{"text":"   "}]},"contents":[{"role":"user","parts":[{"text":"hello"}]}]}}`
		doc := ojson.NewDocString(raw)
		if MoveAntigravitySystemInstructionToContentsDoc(doc) {
			t.Fatal("expected no move")
		}
		if doc.String() != raw {
			t.Fatalf("document changed: %s", doc.String())
		}
	})
}
