package onehubkeys

import (
	"path/filepath"
	"testing"
)

func TestModelHealthLifecycleAndMultiProviderBlock(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), DBFileName)
	s := NewStore(dbPath)
	defer func() { _ = s.Close() }()

	// Provider A fails probe -> auto-blocked; Provider B succeeds for the same model ID.
	recA := s.RecordModelProbe("nvidia-nim", "deepseek-r1", "idx-a", false, 404, 120, "model_not_found", "", true, 1)
	if !recA.Blocked || recA.OK {
		t.Fatalf("expected nvidia-nim deepseek-r1 to be auto-blocked, got %+v", recA)
	}
	recB := s.RecordModelProbe("openrouter-free", "deepseek-r1", "idx-b", true, 200, 85, "", "OK", true, 1)
	if recB.Blocked || !recB.OK {
		t.Fatalf("expected openrouter-free deepseek-r1 to be healthy, got %+v", recB)
	}

	if !s.IsProviderModelBlocked("nvidia-nim", "deepseek-r1") {
		t.Fatal("expected nvidia-nim deepseek-r1 blocked")
	}
	if s.IsProviderModelBlocked("openrouter-free", "deepseek-r1") {
		t.Fatal("expected openrouter-free deepseek-r1 not blocked")
	}

	// Because openrouter-free is still healthy, deepseek-r1 must NOT be globally hidden from /v1/models!
	if s.IsModelGloballyBlocked("deepseek-r1", []string{"nvidia-nim", "openrouter-free"}) {
		t.Fatal("expected deepseek-r1 to remain globally visible while openrouter-free is healthy")
	}
	// If only nvidia-nim is active, deepseek-r1 IS globally blocked.
	if !s.IsModelGloballyBlocked("deepseek-r1", []string{"nvidia-nim"}) {
		t.Fatal("expected deepseek-r1 to be globally hidden when all active providers are blocked")
	}

	// Recovery on next probe clears non-manual block automatically.
	healed := s.RecordModelProbe("nvidia-nim", "deepseek-r1", "idx-a", true, 200, 90, "", "OK", true, 1)
	if healed.Blocked || !healed.OK || healed.ConsecutiveFails != 0 {
		t.Fatalf("expected probe recovery to clear block, got %+v", healed)
	}

	// Passive circuit breaker blocks after N consecutive live failures.
	s.RecordPassiveModelResult("groq", "llama-3.3-70b", true, "502 bad gateway", true, 2)
	if s.IsProviderModelBlocked("groq", "llama-3.3-70b") {
		t.Fatal("should not block after 1 passive failure when threshold=2")
	}
	s.RecordPassiveModelResult("groq", "llama-3.3-70b", true, "502 bad gateway", true, 2)
	if !s.IsProviderModelBlocked("groq", "llama-3.3-70b") {
		t.Fatal("expected passive circuit breaker to block on 2nd consecutive failure")
	}
	if err := s.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	// Reopen SQLite store and verify persistence + UnblockAllModels.
	_ = s.Close()
	s2 := NewStore(dbPath)
	defer func() { _ = s2.Close() }()
	if !s2.IsProviderModelBlocked("groq", "llama-3.3-70b") {
		t.Fatal("expected blocked state to persist in SQLite")
	}
	if restored := s2.UnblockAllModels(); restored != 1 {
		t.Fatalf("expected 1 model unblocked, got %d", restored)
	}
	if s2.IsProviderModelBlocked("groq", "llama-3.3-70b") {
		t.Fatal("expected groq llama-3.3-70b to be unblocked")
	}
}
