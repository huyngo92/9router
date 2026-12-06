package onehubopt

import (
	"strings"
	"testing"

	"github.com/MoeForge/moego/ojson"
)

func TestCompactOversizedHistoryMediaPreservesLatestTurns(t *testing.T) {
	bigImg := strings.Repeat("A", 20000)
	recentImg := strings.Repeat("B", 20000)
	raw := `{"model":"claude-sonnet-4-5","messages":[` +
		`{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + bigImg + `"}},{"type":"text","text":"old screenshot"}]},` +
		`{"role":"assistant","content":"ack"},` +
		`{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + recentImg + `"}},{"type":"text","text":"latest screenshot"}]}` +
		`]}`

	doc := ojson.NewDoc([]byte(raw))
	changed, savedTok := CompactOversizedHistoryMedia(doc, len(raw), 30000)
	if !changed || savedTok <= 0 {
		t.Fatalf("expected older image to be compacted, changed=%v savedTok=%d", changed, savedTok)
	}
	out := string(doc.Bytes())
	if strings.Contains(out, bigImg) {
		t.Fatal("expected older image base64 to be omitted")
	}
	if !strings.Contains(out, recentImg) {
		t.Fatal("expected latest turn image base64 to be preserved intact")
	}
}
