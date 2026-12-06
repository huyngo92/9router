package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOneHubConfigTemplatesValidateV8(t *testing.T) {
	root := filepath.Join("..", "..")
	required := []string{"config.simple.yaml", "config.example.yaml"}
	for _, name := range required {
		path := filepath.Join(root, name)
		data, errRead := os.ReadFile(path)
		if errRead != nil {
			t.Fatalf("read %s: %v", name, errRead)
		}
		if errValidate := ValidateV8Config(data); errValidate != nil {
			t.Fatalf("ValidateV8Config(%s) failed: %v", name, errValidate)
		}
		if _, errParse := ParseConfigBytes(data); errParse != nil {
			t.Fatalf("ParseConfigBytes(%s) failed: %v", name, errParse)
		}
	}

	// Validate local config.yaml when present in a developer workspace.
	localPath := filepath.Join(root, "config.yaml")
	if data, errRead := os.ReadFile(localPath); errRead == nil {
		if errValidate := ValidateV8Config(data); errValidate != nil {
			t.Fatalf("ValidateV8Config(config.yaml) failed: %v", errValidate)
		}
		cfg, errParse := ParseConfigBytes(data)
		if errParse != nil {
			t.Fatalf("ParseConfigBytes(config.yaml) failed: %v", errParse)
		}
		if cfg.LogsMaxTotalSizeMB <= 0 {
			t.Fatalf("config.yaml LogsMaxTotalSizeMB = %d, want > 0", cfg.LogsMaxTotalSizeMB)
		}
		if cfg.RequestRetry <= 0 {
			t.Fatalf("config.yaml RequestRetry = %d, want > 0", cfg.RequestRetry)
		}
	}
}
