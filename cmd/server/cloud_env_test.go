package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestEnsureCloudBootstrapAndRuntimeOverrides(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("RENDER", "true")
	t.Setenv("PORT", "10000")
	t.Setenv("ONEHUB_DATA_DIR", tmpDir)
	t.Setenv("ONEHUB_API_KEY", "sk-onehub-render-prod-1, sk-onehub-render-prod-2")

	cfgPath := resolveDefaultConfigPath("/app")
	wantPath := filepath.Join(tmpDir, "config.yaml")
	if cfgPath != wantPath {
		t.Fatalf("resolveDefaultConfigPath = %q, want %q", cfgPath, wantPath)
	}

	if err := ensureCloudBootstrapConfig(cfgPath, tmpDir); err != nil {
		t.Fatalf("ensureCloudBootstrapConfig failed: %v", err)
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("expected bootstrap config file at %s: %v", cfgPath, err)
	}

	cfg, err := config.LoadConfigOptional(cfgPath, false)
	if err != nil {
		t.Fatalf("LoadConfigOptional failed: %v", err)
	}

	// Simulate an existing local config with 127.0.0.1:8317 and placeholder key, then apply Render overrides.
	cfg.Host = "127.0.0.1"
	cfg.Port = 8317
	cfg.APIKeys = []string{"your-api-key-1"}
	applyCloudRuntimeOverrides(cfg)

	if cfg.Host != "0.0.0.0" {
		t.Fatalf("expected Host 0.0.0.0 on Render, got %q", cfg.Host)
	}
	if cfg.Port != 10000 {
		t.Fatalf("expected Port 10000 from PORT env, got %d", cfg.Port)
	}
	if len(cfg.APIKeys) != 2 || cfg.APIKeys[0] != "sk-onehub-render-prod-1" || cfg.APIKeys[1] != "sk-onehub-render-prod-2" {
		t.Fatalf("unexpected APIKeys after override: %#v", cfg.APIKeys)
	}
}
