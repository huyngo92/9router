package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/safemode"
	log "github.com/sirupsen/logrus"
)

// resolveDefaultConfigPath returns the default config.yaml location when --config is omitted,
// honoring ONEHUB_DATA_DIR when running in Docker or managed PaaS platforms like Render.
func resolveDefaultConfigPath(wd string) string {
	if dataDir := strings.TrimSpace(os.Getenv("ONEHUB_DATA_DIR")); dataDir != "" {
		return filepath.Join(dataDir, "config.yaml")
	}
	return filepath.Join(wd, "config.yaml")
}

// isManagedCloudEnv reports whether platform environment variables indicate a container or PaaS runtime.
func isManagedCloudEnv() bool {
	for _, key := range []string{"RENDER", "ONEHUB_DATA_DIR", "PORT", "RAILWAY_ENVIRONMENT", "FLY_APP_NAME", "K_SERVICE"} {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	return false
}

// ensureCloudBootstrapConfig creates a starter config.yaml when missing in managed cloud/container environments
// so first-boot deployments on Render, Railway, Fly.io, or Docker start cleanly without manual file copying.
func ensureCloudBootstrapConfig(configFilePath, wd string) error {
	if strings.TrimSpace(configFilePath) == "" || !isManagedCloudEnv() {
		return nil
	}
	if _, err := os.Stat(configFilePath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	configDir := filepath.Dir(configFilePath)
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return fmt.Errorf("create config directory %s: %w", configDir, err)
	}
	authDir := filepath.Join(configDir, "auths")
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		return fmt.Errorf("create auth directory %s: %w", authDir, err)
	}

	port := 8317
	if rawPort := strings.TrimSpace(os.Getenv("PORT")); rawPort != "" {
		if parsed, err := strconv.Atoi(rawPort); err == nil && parsed > 0 && parsed <= 65535 {
			port = parsed
		}
	}

	apiKeyLine := `    - "your-api-key-1"`
	if rawKeys := parseEnvAPIKeys(os.Getenv("ONEHUB_API_KEY")); len(rawKeys) > 0 {
		lines := make([]string, 0, len(rawKeys))
		for _, k := range rawKeys {
			lines = append(lines, fmt.Sprintf("    - %q", k))
		}
		apiKeyLine = strings.Join(lines, "\n")
	}

	content := fmt.Sprintf(`# Auto-generated cloud configuration for ONEhub Proxy
config-version: 8

server:
  host: "0.0.0.0"
  port: %d
  shutdown-timeout: 10
  response-compression:
    enabled: true
    min-bytes: 1024

management:
  allow-remote: true
  disable-control-panel: false
  disable-auto-update-panel: true

access:
  api-keys:
%s

routing:
  strategy: "round-robin"
  session-affinity: true
  session-affinity-ttl: "1h"
  session-affinity-rebind-on: "quota"
  retry:
    request-retry: 3
    max-retry-interval: 30

oauth:
  auth-dir: %q

observability:
  logs:
    logging-to-file: false
    debug: false
    request-log: false
  usage:
    usage-statistics-enabled: true
`, port, apiKeyLine, authDir)

	// Preserve Antigravity provider defaults from config.simple.yaml if available, otherwise write cloud template.
	_ = wd
	if err := os.WriteFile(configFilePath, []byte(content), 0o600); err != nil {
		return fmt.Errorf("write bootstrap config %s: %w", configFilePath, err)
	}
	log.Infof("cloud bootstrap: created starter configuration at %s (port=%d)", configFilePath, port)
	return nil
}

// applyCloudRuntimeOverrides applies standard PaaS environment variables (PORT, HOST, ONEHUB_API_KEY, ONEHUB_DATA_DIR)
// on top of the loaded Config so platforms like Render can bind health-checked ports dynamically.
func applyCloudRuntimeOverrides(cfg *config.Config) {
	if cfg == nil {
		return
	}

	if rawHost, ok := os.LookupEnv("HOST"); ok {
		if trimmed := strings.TrimSpace(rawHost); trimmed != "" {
			cfg.Host = trimmed
		}
	} else if isManagedCloudEnv() && (cfg.Host == "127.0.0.1" || cfg.Host == "localhost") {
		cfg.Host = "0.0.0.0"
	}

	if rawPort := strings.TrimSpace(os.Getenv("PORT")); rawPort != "" {
		if parsed, err := strconv.Atoi(rawPort); err == nil && parsed > 0 && parsed <= 65535 {
			cfg.Port = parsed
		}
	}

	if dataDir := strings.TrimSpace(os.Getenv("ONEHUB_DATA_DIR")); dataDir != "" {
		if strings.TrimSpace(cfg.AuthDir) == "" || strings.TrimSpace(cfg.AuthDir) == "~/.onehub-proxy" {
			cfg.AuthDir = filepath.Join(dataDir, "auths")
		}
	}

	if envKeys := parseEnvAPIKeys(os.Getenv("ONEHUB_API_KEY")); len(envKeys) > 0 {
		filtered := make([]string, 0, len(cfg.APIKeys)+len(envKeys))
		seen := make(map[string]struct{}, len(cfg.APIKeys)+len(envKeys))
		for _, existing := range cfg.APIKeys {
			if safemode.HasExampleAPIKeys([]string{existing}) {
				continue
			}
			if _, ok := seen[existing]; !ok {
				seen[existing] = struct{}{}
				filtered = append(filtered, existing)
			}
		}
		for _, k := range envKeys {
			if _, ok := seen[k]; !ok {
				seen[k] = struct{}{}
				filtered = append(filtered, k)
			}
		}
		cfg.APIKeys = filtered
	}
}

func parseEnvAPIKeys(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
