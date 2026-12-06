package onehubkeys

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

func TestRecordAggregatesByKey(t *testing.T) {
	s := NewStore("")
	at := time.Date(2026, 11, 23, 10, 0, 0, 0, time.Local)
	s.Record(coreusage.Record{APIKey: "k1", Model: "gpt-x", RequestedAt: at, Detail: coreusage.Detail{InputTokens: 10, OutputTokens: 5}})
	s.Record(coreusage.Record{APIKey: "k1", Model: "gpt-x", Alias: "fast", RequestedAt: at.Add(time.Minute), Failed: true, Detail: coreusage.Detail{TotalTokens: 7}})
	s.Record(coreusage.Record{APIKey: "k2", Model: "claude", RequestedAt: at})
	s.Record(coreusage.Record{Model: "ignored"})

	entries := s.List([]string{"k1", "k2"})
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	u := entries[0].Usage
	if u.Requests != 2 || u.Failed != 1 || u.TotalTokens != 22 || u.InputTokens != 10 || u.OutputTokens != 5 {
		t.Fatalf("unexpected totals: %+v", u.Counter)
	}
	if u.LastModel != "fast" || !u.LastUsedAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("last used = %v %q", u.LastUsedAt, u.LastModel)
	}
	if d := u.Daily["2026-11-23"]; d == nil || d.Requests != 2 {
		t.Fatalf("daily = %+v", u.Daily)
	}
	if m := u.Models["gpt-x"]; m == nil || m.Requests != 1 {
		t.Fatalf("models = %+v", u.Models)
	}
	if entries[1].Usage.Requests != 1 {
		t.Fatalf("k2 requests = %d", entries[1].Usage.Requests)
	}
}

func TestDisableAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := NewStore(path)
	id := KeyID("secret-key")
	name, group := "  Alice ", "Team A"
	tags := []string{"Dev", " dev", "", "ops"}
	disabled := true
	if _, err := s.Update(id, Patch{Name: &name, Group: &group, Tags: &tags, Disabled: &disabled}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !s.IsDisabled("secret-key") || s.IsDisabled("other") {
		t.Fatal("disabled state mismatch")
	}
	s.Record(coreusage.Record{APIKey: "secret-key", Model: "m"})
	if err := s.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("store file: %v %v", info, err)
	}

	reloaded := NewStore(path)
	if !reloaded.IsDisabled("secret-key") {
		t.Fatal("disabled state not persisted")
	}
	e := reloaded.List([]string{"secret-key"})[0]
	if e.Meta.Name != "Alice" || e.Meta.Group != "Team A" || len(e.Meta.Tags) != 2 || e.Meta.Tags[0] != "dev" || e.Usage.Requests != 1 {
		t.Fatalf("reloaded entry = %+v usage=%+v", e.Meta, e.Usage.Counter)
	}
}

func TestListPrunesRemovedKeys(t *testing.T) {
	s := NewStore("")
	name := "gone"
	disabled := true
	if _, err := s.Update(KeyID("old"), Patch{Name: &name, Disabled: &disabled}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	s.Record(coreusage.Record{APIKey: "old"})
	s.List([]string{"new"})
	if s.IsDisabled("old") {
		t.Fatal("removed key still disabled")
	}
	if len(s.meta) != 0 || len(s.usage) != 0 {
		t.Fatalf("meta=%d usage=%d, want 0", len(s.meta), len(s.usage))
	}
}

func TestPruneDailyKeepsRecentDays(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.Local)
	daily := map[string]*Counter{"2026-11-23": {}, "2026-01-01": {}}
	pruneDaily(daily, now)
	if _, ok := daily["2026-01-01"]; ok {
		t.Fatal("old day not pruned")
	}
	if _, ok := daily["2026-11-23"]; !ok {
		t.Fatal("today pruned")
	}
}
