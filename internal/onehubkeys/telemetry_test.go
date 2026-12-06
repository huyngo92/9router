package onehubkeys

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

func TestSQLiteTelemetryAndBackupRoundTrip(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, DBFileName)
	s := NewStore(dbPath)
	defer func() { _ = s.Close() }()

	at := time.Now()
	name := "Dev Laptop"
	if _, errUpd := s.Update(KeyID("sk-test-1"), Patch{Name: &name}); errUpd != nil {
		t.Fatalf("Update: %v", errUpd)
	}
	s.Record(coreusage.Record{
		APIKey:      "sk-test-1",
		Model:       "claude-sonnet-4",
		Provider:    "claude",
		RequestedAt: at,
		Latency:     240 * time.Millisecond,
		Detail: coreusage.Detail{
			InputTokens:     1000,
			OutputTokens:    200,
			CacheReadTokens: 600,
			TotalTokens:     1200,
		},
	})
	s.RecordOptimizerEvent(true, 150, true, 300, true, false)
	if errFlush := s.Flush(); errFlush != nil {
		t.Fatalf("Flush: %v", errFlush)
	}

	snap := s.TelemetrySnapshot(7, 2, []ActiveFlowInput{
		{ClientKeyID: KeyID("sk-test-1"), Model: "claude-sonnet-4", Provider: "claude", Count: 2},
	})
	if snap.InFlightTotal != 2 || len(snap.Edges) != 1 || snap.Edges[0].ActiveCount != 2 {
		t.Fatalf("unexpected telemetry snapshot: %+v", snap)
	}
	if snap.Edges[0].ClientName != "Dev Laptop" || snap.Edges[0].Provider != "claude" {
		t.Fatalf("unexpected edge metadata: %+v", snap.Edges[0])
	}
	if snap.CacheSummary.TotalSavedTokens != 1050 {
		t.Fatalf("TotalSavedTokens = %d, want 1050", snap.CacheSummary.TotalSavedTokens)
	}

	// Export bundle & import into a fresh SQLite store.
	bundle, errExp := s.ExportBundle("srv-1", []string{"sk-test-1"}, "")
	if errExp != nil {
		t.Fatalf("ExportBundle: %v", errExp)
	}
	snapFile := filepath.Join(dir, "snapshot.db")
	if errSnap := s.ExportSQLiteFile(snapFile); errSnap != nil {
		t.Fatalf("ExportSQLiteFile: %v", errSnap)
	}
	if st, errSt := os.Stat(snapFile); errSt != nil || st.Size() == 0 {
		t.Fatalf("sqlite snapshot invalid: %v", errSt)
	}

	s2 := NewStore(filepath.Join(dir, "restored.db"))
	defer func() { _ = s2.Close() }()
	summary, errImp := s2.ImportBundle(bundle, "replace")
	if errImp != nil {
		t.Fatalf("ImportBundle: %v", errImp)
	}
	if summary.MetaImported != 1 || summary.FlowsImported != 1 {
		t.Fatalf("unexpected import summary: %+v", summary)
	}
	snap2 := s2.TelemetrySnapshot(7, 0, nil)
	if len(snap2.Edges) != 1 || snap2.Edges[0].TotalTokens != 1200 {
		t.Fatalf("restored telemetry mismatch: %+v", snap2.Edges)
	}
}
