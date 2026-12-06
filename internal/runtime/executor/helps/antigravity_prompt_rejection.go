package helps

import (
	"strings"

	"github.com/MoeForge/moego/ojson"
)

// antigravityBareExhaustedMessage is the only message Antigravity sends when it
// refuses a request because of fingerprinted system prompt text. Real quota and
// rate-limit errors carry ErrorInfo/RetryInfo details or reset hints.
const antigravityBareExhaustedMessage = "Resource has been exhausted (e.g. check quota)"

// IsAntigravityPromptRejection reports whether an Antigravity 429 body is the
// detail-free RESOURCE_EXHAUSTED that the backend returns for refused system
// prompts. Such a refusal repeats for the same body on every credential, so it
// is request-scoped rather than a quota signal.
func IsAntigravityPromptRejection(body []byte) bool {
	if len(body) == 0 || !ojson.ValidBytes(body) {
		return false
	}
	errNode := ojson.GetBytesNoCopy(body, "error")
	if !errNode.Exists() {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(errNode.Get("status").String()), "RESOURCE_EXHAUSTED") {
		return false
	}
	message := strings.TrimSuffix(strings.TrimSpace(errNode.Get("message").String()), ".")
	if message != antigravityBareExhaustedMessage {
		return false
	}
	details := errNode.Get("details")
	return !details.Exists() || (details.IsArray() && len(details.Array()) == 0)
}

// MoveAntigravitySystemInstructionToContentsDoc moves the text parts of
// request.systemInstruction to the front of the first user turn. Antigravity
// fingerprints systemInstruction only, so the same text is accepted inside a
// user turn. It returns false and leaves the document untouched when there is
// no system text to move.
func MoveAntigravitySystemInstructionToContentsDoc(doc *ojson.Doc) bool {
	if doc == nil {
		return false
	}
	parts := doc.Get("request.systemInstruction.parts")
	if !parts.IsArray() {
		return false
	}
	var systemParts []string
	for _, part := range parts.Array() {
		text := part.Get("text")
		if text.Type != ojson.String || strings.TrimSpace(text.String()) == "" {
			continue
		}
		systemParts = append(systemParts, part.Raw)
	}
	if len(systemParts) == 0 {
		return false
	}

	contents := doc.Get("request.contents")
	var existing []ojson.Result
	if contents.IsArray() {
		existing = contents.Array()
	}

	var errSet error
	if len(existing) > 0 && existing[0].Get("role").String() == "user" {
		// Merge into the leading user turn so roles keep alternating.
		merged := systemParts
		for _, part := range existing[0].Get("parts").Array() {
			merged = append(merged, part.Raw)
		}
		errSet = doc.SetRaw("request.contents.0.parts", "["+strings.Join(merged, ",")+"]")
	} else {
		items := make([]string, 0, len(existing)+1)
		items = append(items, `{"role":"user","parts":[`+strings.Join(systemParts, ",")+`]}`)
		for _, content := range existing {
			items = append(items, content.Raw)
		}
		errSet = doc.SetRaw("request.contents", "["+strings.Join(items, ",")+"]")
	}
	if errSet != nil {
		return false
	}
	_ = doc.Delete("request.systemInstruction")
	return true
}
