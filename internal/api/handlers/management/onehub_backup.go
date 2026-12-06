package management

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubopt"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/safemode"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/util"
	log "github.com/sirupsen/logrus"
)

type oauthAccountInfo struct {
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Label     string `json:"label"`
	Disabled  bool   `json:"disabled"`
	SizeBytes int    `json:"size_bytes"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

type oneHubBackupStatusResponse struct {
	OAuthCount             int                    `json:"oauth_count"`
	OAuthProviders         map[string]int         `json:"oauth_providers"`
	OAuthFiles             []oauthAccountInfo     `json:"oauth_files"`
	ConfigExists           bool                   `json:"config_exists"`
	ConfigPath             string                 `json:"config_path,omitempty"`
	ConfigSizeBytes        int                    `json:"config_size_bytes"`
	UpstreamProvidersCount int                    `json:"upstream_providers_count"`
	UpstreamProviderNames  []string               `json:"upstream_provider_names"`
	ClientKeysCount        int                    `json:"client_keys_count"`
	PluginsEnabled         bool                   `json:"plugins_enabled"`
	CombosCount            int                    `json:"combos_count"`
	RTKEnabled             bool                   `json:"rtk_enabled"`
	TierRoutingEnabled     bool                   `json:"tier_routing_enabled"`
	HealthRecordsCount     int                    `json:"health_records_count"`
	HealthyModelsCount     int                    `json:"healthy_models_count"`
	DBSizeBytes            int64                  `json:"db_size_bytes"`
	TotalFlows             int                    `json:"total_flows"`
	TotalKeysMeta          int                    `json:"total_keys_meta"`
	CacheEntries           int                    `json:"cache_entries"`
	ServerID               string                 `json:"server_id,omitempty"`
}

type oneHubImportPreview struct {
	Format                 string             `json:"format"`
	Version                int                `json:"version"`
	ExportedAt             string             `json:"exported_at,omitempty"`
	OAuthCount             int                `json:"oauth_count"`
	OAuthAccounts          []oauthAccountInfo `json:"oauth_accounts"`
	HasConfigYAML          bool               `json:"has_config_yaml"`
	ConfigValid            bool               `json:"config_valid"`
	ConfigError            string             `json:"config_error,omitempty"`
	UpstreamProvidersCount int                `json:"upstream_providers_count"`
	UpstreamProviderNames  []string           `json:"upstream_provider_names"`
	ClientKeysCount        int                `json:"client_keys_count"`
	MetaCount              int                `json:"meta_count"`
	CombosCount            int                `json:"combos_count"`
	HealthRecordsCount     int                `json:"health_records_count"`
	FlowsCount             int                `json:"flows_count"`
	UsageCount             int                `json:"usage_count"`
	AlertsCount            int                `json:"alerts_count"`
	HasOptimizer           bool               `json:"has_optimizer"`
}

type oneHubFullImportOptions struct {
	Mode                  string `json:"mode"`
	ImportOAuth           bool   `json:"import_oauth"`
	ReplaceOAuth          bool   `json:"replace_oauth"`
	ImportConfig          bool   `json:"import_config"`
	PreserveServerNetwork bool   `json:"preserve_server_network"`
	ImportKeys            bool   `json:"import_keys"`
	ImportOptimizer       bool   `json:"import_optimizer"`
	ImportTelemetry       bool   `json:"import_telemetry"`
}

func defaultFullImportOptions() oneHubFullImportOptions {
	return oneHubFullImportOptions{
		Mode:                  "merge",
		ImportOAuth:           true,
		ReplaceOAuth:          false,
		ImportConfig:          true,
		PreserveServerNetwork: true,
		ImportKeys:            true,
		ImportOptimizer:       true,
		ImportTelemetry:       true,
	}
}

type oneHubImportJSONEnvelope struct {
	Mode                  string                    `json:"mode"`
	ImportOAuth           *bool                     `json:"import_oauth"`
	ReplaceOAuth          *bool                     `json:"replace_oauth"`
	ImportConfig          *bool                     `json:"import_config"`
	PreserveServerNetwork *bool                     `json:"preserve_server_network"`
	ImportKeys            *bool                     `json:"import_keys"`
	ImportOptimizer       *bool                     `json:"import_optimizer"`
	ImportTelemetry       *bool                     `json:"import_telemetry"`
	Bundle                *onehubkeys.BackupBundle  `json:"bundle"`
}

func queryBoolDefault(c *gin.Context, key string, def bool) bool {
	raw := strings.TrimSpace(strings.ToLower(c.Query(key)))
	if raw == "" {
		return def
	}
	switch raw {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

func formOrQueryBool(c *gin.Context, key string, def bool) bool {
	raw := strings.TrimSpace(strings.ToLower(c.PostForm(key)))
	if raw == "" {
		raw = strings.TrimSpace(strings.ToLower(c.Query(key)))
	}
	if raw == "" {
		return def
	}
	switch raw {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

func (h *Handler) resolvedBackupAuthDir() string {
	if h == nil {
		return ""
	}
	authDir := strings.TrimSpace(h.currentHandlerAuthDir())
	if authDir == "" {
		return ""
	}
	if resolved, errResolve := util.ResolveAuthDir(authDir); errResolve == nil && resolved != "" {
		return resolved
	}
	return authDir
}

func parseOAuthCredentialSummary(name string, raw []byte, modTime time.Time) onehubkeys.OAuthAccountBackup {
	item := onehubkeys.OAuthAccountBackup{
		Name:      filepath.Base(name),
		Provider:  "oauth",
		Label:     strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)),
		SizeBytes: len(raw),
		Data:      string(raw),
	}
	if !modTime.IsZero() {
		item.UpdatedAt = modTime.UTC().Format(time.RFC3339)
	}
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err == nil && meta != nil {
		if t, ok := meta["type"].(string); ok && strings.TrimSpace(t) != "" {
			item.Provider = strings.ToLower(strings.TrimSpace(t))
		} else if p, ok := meta["provider"].(string); ok && strings.TrimSpace(p) != "" {
			item.Provider = strings.ToLower(strings.TrimSpace(p))
		}
		for _, k := range []string{"email", "label", "name", "username", "account_id"} {
			if v, ok := meta[k].(string); ok && strings.TrimSpace(v) != "" {
				item.Label = strings.TrimSpace(v)
				break
			}
		}
		if d, ok := meta["disabled"].(bool); ok {
			item.Disabled = d
		}
	}
	return item
}

func (h *Handler) collectOAuthAccountBackups() []onehubkeys.OAuthAccountBackup {
	authDir := h.resolvedBackupAuthDir()
	if authDir == "" {
		return []onehubkeys.OAuthAccountBackup{}
	}
	entries, err := os.ReadDir(authDir)
	if err != nil {
		return []onehubkeys.OAuthAccountBackup{}
	}
	out := make([]onehubkeys.OAuthAccountBackup, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(strings.ToLower(name), ".json") {
			continue
		}
		fullPath := filepath.Join(authDir, name)
		raw, errRead := os.ReadFile(fullPath)
		if errRead != nil || len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var modTime time.Time
		if info, errInfo := entry.Info(); errInfo == nil && info != nil {
			modTime = info.ModTime()
		}
		out = append(out, parseOAuthCredentialSummary(name, raw, modTime))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func summarizeConfigProviders(cfg *config.Config) (int, []string) {
	if cfg == nil {
		return 0, []string{}
	}
	names := make([]string, 0, len(cfg.OpenAICompatibility)+6)
	count := 0
	for _, oc := range cfg.OpenAICompatibility {
		count++
		label := strings.TrimSpace(oc.Name)
		if label == "" {
			label = "openai-compat"
		}
		names = append(names, label)
	}
	if len(cfg.GeminiKey) > 0 {
		count += len(cfg.GeminiKey)
		names = append(names, fmt.Sprintf("Gemini API (%d)", len(cfg.GeminiKey)))
	}
	if len(cfg.ClaudeKey) > 0 {
		count += len(cfg.ClaudeKey)
		names = append(names, fmt.Sprintf("Claude API (%d)", len(cfg.ClaudeKey)))
	}
	if len(cfg.CodexKey) > 0 {
		count += len(cfg.CodexKey)
		names = append(names, fmt.Sprintf("Codex API (%d)", len(cfg.CodexKey)))
	}
	if len(cfg.XAIKey) > 0 {
		count += len(cfg.XAIKey)
		names = append(names, fmt.Sprintf("xAI API (%d)", len(cfg.XAIKey)))
	}
	if len(cfg.MetaKey) > 0 {
		count += len(cfg.MetaKey)
		names = append(names, fmt.Sprintf("Meta API (%d)", len(cfg.MetaKey)))
	}
	if len(cfg.VertexCompatAPIKey) > 0 {
		count += len(cfg.VertexCompatAPIKey)
		names = append(names, fmt.Sprintf("Vertex API (%d)", len(cfg.VertexCompatAPIKey)))
	}
	return count, names
}

// GetOneHubBackupStatus returns a live inventory of OAuth files, config.yaml providers,
// Multi-Provider Combos, Model Health Guard states, and SQLite telemetry.
func (h *Handler) GetOneHubBackupStatus(c *gin.Context) {
	oauthBackups := h.collectOAuthAccountBackups()
	providersMap := make(map[string]int)
	files := make([]oauthAccountInfo, 0, len(oauthBackups))
	for _, acc := range oauthBackups {
		providersMap[acc.Provider]++
		files = append(files, oauthAccountInfo{
			Name:      acc.Name,
			Provider:  acc.Provider,
			Label:     acc.Label,
			Disabled:  acc.Disabled,
			SizeBytes: acc.SizeBytes,
			UpdatedAt: acc.UpdatedAt,
		})
	}

	var (
		cfgExists      bool
		cfgPath        string
		cfgSize        int
		provCount      int
		provNames      = []string{}
		clientKeys     int
		pluginsEnabled bool
		serverID       string
	)
	if h != nil {
		h.mu.Lock()
		cfgPath = h.configFilePath
		if h.cfg != nil {
			provCount, provNames = summarizeConfigProviders(h.cfg)
			pluginsEnabled = h.cfg.Plugins.Enabled
			serverID = h.cfg.ServerID
			for _, k := range h.cfg.APIKeys {
				if strings.TrimSpace(k) != "" && !safemode.HasExampleAPIKeys([]string{k}) {
					clientKeys++
				}
			}
		}
		h.mu.Unlock()
		if cfgPath != "" {
			if info, errStat := os.Stat(cfgPath); errStat == nil {
				cfgExists = true
				cfgSize = int(info.Size())
			}
		}
	}

	optCfg := onehubopt.Default().Config()
	healthList := onehubkeys.Default().ModelHealthList()
	healthyCount := 0
	for _, rec := range healthList {
		if rec.OK && !rec.Blocked {
			healthyCount++
		}
	}
	tele := onehubkeys.Default().TelemetrySnapshot(30, 0, nil)

	c.JSON(http.StatusOK, oneHubBackupStatusResponse{
		OAuthCount:             len(files),
		OAuthProviders:         providersMap,
		OAuthFiles:             files,
		ConfigExists:           cfgExists,
		ConfigPath:             filepath.Base(cfgPath),
		ConfigSizeBytes:        cfgSize,
		UpstreamProvidersCount: provCount,
		UpstreamProviderNames:  provNames,
		ClientKeysCount:        clientKeys,
		PluginsEnabled:         pluginsEnabled,
		CombosCount:            len(optCfg.Combos),
		RTKEnabled:             optCfg.RTK.Enabled,
		TierRoutingEnabled:     optCfg.TierRouting.Enabled,
		HealthRecordsCount:     len(healthList),
		HealthyModelsCount:     healthyCount,
		DBSizeBytes:            tele.DBInfo.SizeBytes,
		TotalFlows:             tele.DBInfo.TotalFlows,
		TotalKeysMeta:          tele.DBInfo.TotalKeys,
		CacheEntries:           int(tele.CacheSummary.ResponseCacheEntries),
		ServerID:               serverID,
	})
}

func (h *Handler) buildRequestedBackupBundle(c *gin.Context) (*onehubkeys.BackupBundle, bool, bool, onehubkeys.ExportOptions, error) {
	includeOAuth := queryBoolDefault(c, "include_oauth", true)
	includeConfig := queryBoolDefault(c, "include_config", true)
	opts := onehubkeys.ExportOptions{
		IncludeKeys:      queryBoolDefault(c, "include_keys", true),
		IncludeOptimizer: queryBoolDefault(c, "include_optimizer", true),
		IncludeTelemetry: queryBoolDefault(c, "include_telemetry", true),
	}

	configYAML := ""
	serverID := ""
	if h != nil {
		h.mu.Lock()
		cfgPath := h.configFilePath
		if h.cfg != nil {
			serverID = h.cfg.ServerID
		}
		h.mu.Unlock()
		if includeConfig && cfgPath != "" {
			if raw, errRead := os.ReadFile(cfgPath); errRead == nil {
				configYAML = string(raw)
			}
		}
	}

	var oauthAccounts []onehubkeys.OAuthAccountBackup
	if includeOAuth {
		oauthAccounts = h.collectOAuthAccountBackups()
	}

	var keys []string
	if opts.IncludeKeys {
		keys = h.configuredClientKeys()
	}

	bundle, err := onehubkeys.Default().ExportBundleWithOptions(serverID, keys, configYAML, oauthAccounts, opts)
	return bundle, includeOAuth, includeConfig, opts, err
}

// ExportOneHubData exports a unified JSON backup bundle (v3) containing OAuth credential files,
// config.yaml, client keys, Multi-Provider Combos, Model Health Guard states, and SQLite telemetry.
func (h *Handler) ExportOneHubData(c *gin.Context) {
	bundle, _, _, _, errExport := h.buildRequestedBackupBundle(c)
	if errExport != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errExport.Error()})
		return
	}
	data, errEnc := json.MarshalIndent(bundle, "", "  ")
	if errEnc != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errEnc.Error()})
		return
	}
	filename := fmt.Sprintf("onehub-system-backup-%s.json", time.Now().Format("2006-01-02"))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(http.StatusOK, "application/json; charset=utf-8", data)
}

// ExportOneHubZip streams a complete, inspectable .zip system archive containing:
// config.yaml, auths/*.json (OAuth credentials), onehub-data.db, bundle.json, and manifest.json.
func (h *Handler) ExportOneHubZip(c *gin.Context) {
	bundle, includeOAuth, includeConfig, opts, errExport := h.buildRequestedBackupBundle(c)
	if errExport != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errExport.Error()})
		return
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	writeZipEntry := func(relPath string, content []byte) error {
		hdr := &zip.FileHeader{
			Name:     relPath,
			Method:   zip.Deflate,
			Modified: time.Now().UTC(),
		}
		w, errCreate := zw.CreateHeader(hdr)
		if errCreate != nil {
			return errCreate
		}
		_, errWrite := w.Write(content)
		return errWrite
	}

	manifest := map[string]any{
		"format":              "onehub-system-archive",
		"version":             bundle.Version,
		"exported_at":         bundle.ExportedAt.Format(time.RFC3339),
		"include_oauth":       includeOAuth,
		"include_config":      includeConfig,
		"include_keys":        opts.IncludeKeys,
		"include_optimizer":   opts.IncludeOptimizer,
		"include_telemetry":   opts.IncludeTelemetry,
		"oauth_files_count":   len(bundle.OAuthAccounts),
		"client_keys_count":   len(bundle.ClientAPIKeys),
		"flows_count":         len(bundle.Flows),
		"model_health_count":  len(bundle.ModelHealth),
	}
	if manifestJSON, errMan := json.MarshalIndent(manifest, "", "  "); errMan == nil {
		if err := writeZipEntry("manifest.json", manifestJSON); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	bundleBytes, errEnc := json.MarshalIndent(bundle, "", "  ")
	if errEnc != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errEnc.Error()})
		return
	}
	if err := writeZipEntry("bundle.json", bundleBytes); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if includeConfig && strings.TrimSpace(bundle.ConfigYAML) != "" {
		if err := writeZipEntry("config.yaml", []byte(bundle.ConfigYAML)); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	if includeOAuth {
		for _, acc := range bundle.OAuthAccounts {
			safeName := filepath.Base(strings.TrimSpace(acc.Name))
			if safeName == "" || safeName == "." {
				continue
			}
			if err := writeZipEntry("auths/"+safeName, []byte(acc.Data)); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
	}

	if opts.IncludeKeys || opts.IncludeOptimizer || opts.IncludeTelemetry {
		tmpDB := filepath.Join(os.TempDir(), fmt.Sprintf("onehub-zip-%d.db", time.Now().UnixNano()))
		if errSnap := onehubkeys.Default().ExportSQLiteFile(tmpDB); errSnap == nil {
			if dbBytes, errRead := os.ReadFile(tmpDB); errRead == nil && len(dbBytes) > 0 {
				_ = writeZipEntry("onehub-data.db", dbBytes)
			}
		}
		_ = os.Remove(tmpDB)
	}

	if errClose := zw.Close(); errClose != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errClose.Error()})
		return
	}

	filename := fmt.Sprintf("onehub-system-backup-%s.zip", time.Now().Format("2006-01-02"))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(http.StatusOK, "application/zip", buf.Bytes())
}

// ExportOneHubYAML downloads config.yaml directly as an attachment.
func (h *Handler) ExportOneHubYAML(c *gin.Context) {
	if h == nil || strings.TrimSpace(h.configFilePath) == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "config file path unavailable"})
		return
	}
	raw, err := os.ReadFile(h.configFilePath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	filename := fmt.Sprintf("onehub-config-%s.yaml", time.Now().Format("2006-01-02"))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(http.StatusOK, "application/x-yaml; charset=utf-8", raw)
}

// ExportOneHubSQLite streams a consistent snapshot of the unified SQLite database file.
func (h *Handler) ExportOneHubSQLite(c *gin.Context) {
	tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("onehub-export-%d.db", time.Now().UnixNano()))
	defer func() {
		if errRem := os.Remove(tmpFile); errRem != nil && !os.IsNotExist(errRem) {
			log.WithError(errRem).Debug("onehub export: failed to remove temp sqlite snapshot")
		}
	}()
	if errSnap := onehubkeys.Default().ExportSQLiteFile(tmpFile); errSnap != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errSnap.Error()})
		return
	}
	data, errRead := os.ReadFile(tmpFile)
	if errRead != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errRead.Error()})
		return
	}
	filename := fmt.Sprintf("onehub-data-%s.db", time.Now().Format("2006-01-02"))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(http.StatusOK, "application/x-sqlite3", data)
}

func looksLikeOAuthCredentialJSON(raw []byte) bool {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return false
	}
	// BackupBundle has version + exported_at or nested maps; OAuth credential files have provider/token fields.
	if _, hasExported := obj["exported_at"]; hasExported {
		return false
	}
	if _, hasBundle := obj["bundle"]; hasBundle {
		return false
	}
	for _, tokenField := range []string{"access_token", "refresh_token", "id_token", "api_key", "cookie", "session_key", "client_id", "project_id"} {
		if _, ok := obj[tokenField]; ok {
			return true
		}
	}
	if t, ok := obj["type"].(string); ok && strings.TrimSpace(t) != "" {
		return true
	}
	return false
}

func parseZipIntoBackupBundle(raw []byte) (*onehubkeys.BackupBundle, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("invalid zip archive: %w", err)
	}

	var bundle onehubkeys.BackupBundle
	hasBundleJSON := false
	extraOAuth := make(map[string]onehubkeys.OAuthAccountBackup)
	var fallbackYAML string

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		cleanName := filepath.ToSlash(strings.TrimPrefix(filepath.Clean(f.Name), "/"))
		baseName := filepath.Base(cleanName)
		if strings.HasPrefix(baseName, ".") || strings.Contains(cleanName, "__MACOSX") {
			continue
		}
		rc, errOpen := f.Open()
		if errOpen != nil {
			continue
		}
		content, errRead := io.ReadAll(io.LimitReader(rc, 64*1024*1024))
		_ = rc.Close()
		if errRead != nil || len(bytes.TrimSpace(content)) == 0 {
			continue
		}

		lowerClean := strings.ToLower(cleanName)
		lowerBase := strings.ToLower(baseName)
		switch {
		case lowerBase == "bundle.json":
			if errDec := json.Unmarshal(content, &bundle); errDec == nil {
				hasBundleJSON = true
			}
		case lowerBase == "manifest.json":
			continue
		case strings.HasSuffix(lowerBase, ".yaml") || strings.HasSuffix(lowerBase, ".yml"):
			if fallbackYAML == "" || lowerBase == "config.yaml" || lowerBase == "config.yml" {
				fallbackYAML = string(content)
			}
		case strings.HasSuffix(lowerBase, ".json"):
			if strings.HasPrefix(lowerClean, "auths/") || looksLikeOAuthCredentialJSON(content) {
				extraOAuth[baseName] = parseOAuthCredentialSummary(baseName, content, f.Modified)
			} else if !hasBundleJSON {
				var candidate onehubkeys.BackupBundle
				if errDec := json.Unmarshal(content, &candidate); errDec == nil && (candidate.Version > 0 || len(candidate.OAuthAccounts) > 0 || candidate.ConfigYAML != "" || len(candidate.Flows) > 0) {
					bundle = candidate
					hasBundleJSON = true
				}
			}
		}
	}

	if strings.TrimSpace(bundle.ConfigYAML) == "" && fallbackYAML != "" {
		bundle.ConfigYAML = fallbackYAML
	}
	if len(extraOAuth) > 0 {
		existing := make(map[string]struct{}, len(bundle.OAuthAccounts))
		for _, acc := range bundle.OAuthAccounts {
			existing[filepath.Base(acc.Name)] = struct{}{}
		}
		names := make([]string, 0, len(extraOAuth))
		for name := range extraOAuth {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if _, ok := existing[name]; !ok {
				bundle.OAuthAccounts = append(bundle.OAuthAccounts, extraOAuth[name])
			}
		}
	}
	if bundle.Version == 0 {
		bundle.Version = 3
	}
	return &bundle, nil
}

func parseSinglePayloadIntoBundle(filename string, raw []byte) (*onehubkeys.BackupBundle, string, *oneHubFullImportOptions, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, "", nil, fmt.Errorf("empty backup file")
	}

	// 1. Detect ZIP archive via PK\x03\x04 magic bytes or .zip extension
	if (len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' && raw[2] == 3 && raw[3] == 4) || strings.HasSuffix(strings.ToLower(filename), ".zip") {
		b, err := parseZipIntoBackupBundle(raw)
		return b, "zip", nil, err
	}

	lowerName := strings.ToLower(strings.TrimSpace(filename))

	// 2. Detect JSON (envelope, BackupBundle, or standalone OAuth credential .json)
	if trimmed[0] == '{' {
		if looksLikeOAuthCredentialJSON(trimmed) {
			name := filepath.Base(filename)
			if name == "" || name == "." || !strings.HasSuffix(strings.ToLower(name), ".json") {
				acc := parseOAuthCredentialSummary("credential.json", trimmed, time.Now())
				safeLabel := strings.NewReplacer("/", "_", "\\", "_", " ", "_").Replace(acc.Label)
				name = fmt.Sprintf("%s-%s.json", acc.Provider, safeLabel)
			}
			acc := parseOAuthCredentialSummary(name, trimmed, time.Now())
			return &onehubkeys.BackupBundle{
				Version:       3,
				ExportedAt:    time.Now().UTC(),
				OAuthAccounts: []onehubkeys.OAuthAccountBackup{acc},
			}, "oauth_json", nil, nil
		}

		var env oneHubImportJSONEnvelope
		if errEnv := json.Unmarshal(trimmed, &env); errEnv == nil && env.Bundle != nil {
			opts := defaultFullImportOptions()
			if strings.TrimSpace(env.Mode) != "" {
				opts.Mode = env.Mode
			}
			if env.ImportOAuth != nil {
				opts.ImportOAuth = *env.ImportOAuth
			}
			if env.ReplaceOAuth != nil {
				opts.ReplaceOAuth = *env.ReplaceOAuth
			}
			if env.ImportConfig != nil {
				opts.ImportConfig = *env.ImportConfig
			}
			if env.PreserveServerNetwork != nil {
				opts.PreserveServerNetwork = *env.PreserveServerNetwork
			}
			if env.ImportKeys != nil {
				opts.ImportKeys = *env.ImportKeys
			}
			if env.ImportOptimizer != nil {
				opts.ImportOptimizer = *env.ImportOptimizer
			}
			if env.ImportTelemetry != nil {
				opts.ImportTelemetry = *env.ImportTelemetry
			}
			return env.Bundle, "bundle_json", &opts, nil
		}

		var direct onehubkeys.BackupBundle
		if errDirect := json.Unmarshal(trimmed, &direct); errDirect == nil {
			if direct.Version == 0 {
				direct.Version = 2
			}
			return &direct, "bundle_json", nil, nil
		}
	}

	// 3. Detect YAML configuration file (.yaml / .yml or valid config YAML)
	if strings.HasSuffix(lowerName, ".yaml") || strings.HasSuffix(lowerName, ".yml") || bytes.Contains(trimmed, []byte("config-version:")) || bytes.Contains(trimmed, []byte("openai-compatibility:")) || bytes.Contains(trimmed, []byte("server:")) {
		if _, errParse := config.ParseConfigBytes(raw); errParse != nil {
			return nil, "config_yaml", nil, fmt.Errorf("invalid config.yaml: %w", errParse)
		}
		return &onehubkeys.BackupBundle{
			Version:    3,
			ExportedAt: time.Now().UTC(),
			ConfigYAML: string(raw),
		}, "config_yaml", nil, nil
	}

	return nil, "", nil, fmt.Errorf("unsupported backup format (expected .zip, .json, or .yaml)")
}

func extractImportRequest(c *gin.Context) (*onehubkeys.BackupBundle, string, oneHubFullImportOptions, error) {
	opts := defaultFullImportOptions()
	if mode := strings.TrimSpace(c.PostForm("mode")); mode != "" {
		opts.Mode = mode
	} else if mode := strings.TrimSpace(c.Query("mode")); mode != "" {
		opts.Mode = mode
	}
	opts.ImportOAuth = formOrQueryBool(c, "import_oauth", true)
	opts.ReplaceOAuth = formOrQueryBool(c, "replace_oauth", false)
	opts.ImportConfig = formOrQueryBool(c, "import_config", true)
	opts.PreserveServerNetwork = formOrQueryBool(c, "preserve_server_network", true)
	opts.ImportKeys = formOrQueryBool(c, "import_keys", true)
	opts.ImportOptimizer = formOrQueryBool(c, "import_optimizer", true)
	opts.ImportTelemetry = formOrQueryBool(c, "import_telemetry", true)

	if strings.HasPrefix(strings.ToLower(c.ContentType()), "multipart/form-data") {
		form, errForm := c.MultipartForm()
		if errForm != nil || form == nil || len(form.File) == 0 {
			return nil, "", opts, fmt.Errorf("no backup file uploaded")
		}
		merged := &onehubkeys.BackupBundle{Version: 3, ExportedAt: time.Now().UTC()}
		detectedFormat := "bundle_json"
		fileCount := 0
		for _, headers := range form.File {
			for _, fh := range headers {
				if fh == nil {
					continue
				}
				rc, errOpen := fh.Open()
				if errOpen != nil {
					return nil, "", opts, errOpen
				}
				raw, errRead := io.ReadAll(io.LimitReader(rc, 128*1024*1024))
				_ = rc.Close()
				if errRead != nil {
					return nil, "", opts, errRead
				}
				part, format, envOpts, errParse := parseSinglePayloadIntoBundle(fh.Filename, raw)
				if errParse != nil {
					return nil, "", opts, fmt.Errorf("%s: %w", fh.Filename, errParse)
				}
				if envOpts != nil && fileCount == 0 {
					opts = *envOpts
				}
				detectedFormat = format
				fileCount++
				mergeParsedBundles(merged, part)
			}
		}
		if fileCount > 1 && detectedFormat == "oauth_json" {
			detectedFormat = "oauth_multi_json"
		}
		return merged, detectedFormat, opts, nil
	}

	raw, errRead := c.GetRawData()
	if errRead != nil || len(raw) == 0 {
		return nil, "", opts, fmt.Errorf("empty import payload")
	}
	bundle, format, envOpts, errParse := parseSinglePayloadIntoBundle(c.Query("filename"), raw)
	if errParse != nil {
		return nil, "", opts, errParse
	}
	if envOpts != nil {
		opts = *envOpts
	}
	return bundle, format, opts, nil
}

func mergeParsedBundles(dst, src *onehubkeys.BackupBundle) {
	if dst == nil || src == nil {
		return
	}
	if !src.ExportedAt.IsZero() {
		dst.ExportedAt = src.ExportedAt
	}
	if src.ServerID != "" {
		dst.ServerID = src.ServerID
	}
	if src.ConfigYAML != "" {
		dst.ConfigYAML = src.ConfigYAML
	}
	if len(src.OAuthAccounts) > 0 {
		dst.OAuthAccounts = append(dst.OAuthAccounts, src.OAuthAccounts...)
	}
	if len(src.ClientAPIKeys) > 0 {
		dst.ClientAPIKeys = append(dst.ClientAPIKeys, src.ClientAPIKeys...)
	}
	if len(src.Meta) > 0 {
		if dst.Meta == nil {
			dst.Meta = make(map[string]*onehubkeys.Meta, len(src.Meta))
		}
		for k, v := range src.Meta {
			dst.Meta[k] = v
		}
	}
	if len(src.Usage) > 0 {
		if dst.Usage == nil {
			dst.Usage = make(map[string]*onehubkeys.Usage, len(src.Usage))
		}
		for k, v := range src.Usage {
			dst.Usage[k] = v
		}
	}
	if len(src.Flows) > 0 {
		dst.Flows = append(dst.Flows, src.Flows...)
	}
	if len(src.Alerts) > 0 {
		if dst.Alerts == nil {
			dst.Alerts = make(map[string]*onehubkeys.AccountAlert, len(src.Alerts))
		}
		for k, v := range src.Alerts {
			dst.Alerts[k] = v
		}
	}
	if len(src.ModelHealth) > 0 {
		dst.ModelHealth = append(dst.ModelHealth, src.ModelHealth...)
	}
	if strings.TrimSpace(src.OptimizerConfig) != "" {
		dst.OptimizerConfig = src.OptimizerConfig
	}
	if src.OptimizerStats != (onehubkeys.OptimizerStats{}) {
		dst.OptimizerStats = src.OptimizerStats
	}
}

func inspectBundlePreview(bundle *onehubkeys.BackupBundle, format string) oneHubImportPreview {
	p := oneHubImportPreview{
		Format:                format,
		Version:               bundle.Version,
		OAuthCount:            len(bundle.OAuthAccounts),
		OAuthAccounts:         make([]oauthAccountInfo, 0, len(bundle.OAuthAccounts)),
		UpstreamProviderNames: []string{},
		ClientKeysCount:       len(bundle.ClientAPIKeys),
		MetaCount:             len(bundle.Meta),
		HealthRecordsCount:    len(bundle.ModelHealth),
		FlowsCount:            len(bundle.Flows),
		UsageCount:            len(bundle.Usage),
		AlertsCount:           len(bundle.Alerts),
		HasOptimizer:          strings.TrimSpace(bundle.OptimizerConfig) != "",
	}
	if !bundle.ExportedAt.IsZero() {
		p.ExportedAt = bundle.ExportedAt.UTC().Format(time.RFC3339)
	}
	for _, acc := range bundle.OAuthAccounts {
		info := parseOAuthCredentialSummary(acc.Name, []byte(acc.Data), time.Time{})
		if acc.Provider != "" {
			info.Provider = acc.Provider
		}
		if acc.Label != "" {
			info.Label = acc.Label
		}
		p.OAuthAccounts = append(p.OAuthAccounts, oauthAccountInfo{
			Name:      info.Name,
			Provider:  info.Provider,
			Label:     info.Label,
			Disabled:  info.Disabled,
			SizeBytes: len(acc.Data),
			UpdatedAt: acc.UpdatedAt,
		})
	}

	if strings.TrimSpace(bundle.ConfigYAML) != "" {
		p.HasConfigYAML = true
		parsedCfg, errCfg := config.ParseConfigBytes([]byte(bundle.ConfigYAML))
		if errCfg != nil {
			p.ConfigValid = false
			p.ConfigError = errCfg.Error()
		} else {
			p.ConfigValid = true
			p.UpstreamProvidersCount, p.UpstreamProviderNames = summarizeConfigProviders(parsedCfg)
			if p.ClientKeysCount == 0 && parsedCfg != nil {
				for _, k := range parsedCfg.APIKeys {
					if strings.TrimSpace(k) != "" && !safemode.HasExampleAPIKeys([]string{k}) {
						p.ClientKeysCount++
					}
				}
			}
		}
	}

	if strings.TrimSpace(bundle.OptimizerConfig) != "" {
		var optCfg onehubopt.Config
		if errOpt := json.Unmarshal([]byte(bundle.OptimizerConfig), &optCfg); errOpt == nil {
			p.CombosCount = len(optCfg.Combos)
		}
	}

	return p
}

// PreviewOneHubImport parses and validates an uploaded .zip, .json, or .yaml backup
// without mutating server state so the UI can show a pre-import checklist.
func (h *Handler) PreviewOneHubImport(c *gin.Context) {
	bundle, format, _, err := extractImportRequest(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"preview": inspectBundlePreview(bundle, format),
	})
}

func mergePortableConfig(dst, src *config.Config, mode string, importKeys bool) (providersImported int, keysAdded int) {
	if dst == nil || src == nil {
		return 0, 0
	}
	isReplace := strings.EqualFold(strings.TrimSpace(mode), "replace")

	if isReplace {
		dst.OpenAICompatibility = append([]config.OpenAICompatibility(nil), src.OpenAICompatibility...)
		dst.GeminiKey = append([]config.GeminiKey(nil), src.GeminiKey...)
		dst.InteractionsKey = append([]config.GeminiKey(nil), src.InteractionsKey...)
		dst.CodexKey = append([]config.CodexKey(nil), src.CodexKey...)
		dst.ClaudeKey = append([]config.ClaudeKey(nil), src.ClaudeKey...)
		dst.XAIKey = append([]config.XAIKey(nil), src.XAIKey...)
		dst.MetaKey = append([]config.MetaKey(nil), src.MetaKey...)
		dst.VertexCompatAPIKey = append([]config.VertexCompatKey(nil), src.VertexCompatAPIKey...)
		providersImported, _ = summarizeConfigProviders(src)
	} else {
		// Merge OpenAI-Compatible providers by Name (case-insensitive)
		byName := make(map[string]int, len(dst.OpenAICompatibility))
		for idx, item := range dst.OpenAICompatibility {
			byName[strings.ToLower(strings.TrimSpace(item.Name))] = idx
		}
		for _, item := range src.OpenAICompatibility {
			key := strings.ToLower(strings.TrimSpace(item.Name))
			if idx, exists := byName[key]; exists && key != "" {
				dst.OpenAICompatibility[idx] = item
			} else {
				dst.OpenAICompatibility = append(dst.OpenAICompatibility, item)
				if key != "" {
					byName[key] = len(dst.OpenAICompatibility) - 1
				}
			}
			providersImported++
		}

		// Merge vendor API key slices deduplicated by APIKey
		seenGemini := make(map[string]struct{}, len(dst.GeminiKey))
		for _, k := range dst.GeminiKey {
			seenGemini[strings.TrimSpace(k.APIKey)] = struct{}{}
		}
		for _, k := range src.GeminiKey {
			if _, ok := seenGemini[strings.TrimSpace(k.APIKey)]; !ok {
				dst.GeminiKey = append(dst.GeminiKey, k)
				seenGemini[strings.TrimSpace(k.APIKey)] = struct{}{}
				providersImported++
			}
		}

		seenInter := make(map[string]struct{}, len(dst.InteractionsKey))
		for _, k := range dst.InteractionsKey {
			seenInter[strings.TrimSpace(k.APIKey)] = struct{}{}
		}
		for _, k := range src.InteractionsKey {
			if _, ok := seenInter[strings.TrimSpace(k.APIKey)]; !ok {
				dst.InteractionsKey = append(dst.InteractionsKey, k)
				seenInter[strings.TrimSpace(k.APIKey)] = struct{}{}
				providersImported++
			}
		}

		seenCodex := make(map[string]struct{}, len(dst.CodexKey))
		for _, k := range dst.CodexKey {
			seenCodex[strings.TrimSpace(k.APIKey)] = struct{}{}
		}
		for _, k := range src.CodexKey {
			if _, ok := seenCodex[strings.TrimSpace(k.APIKey)]; !ok {
				dst.CodexKey = append(dst.CodexKey, k)
				seenCodex[strings.TrimSpace(k.APIKey)] = struct{}{}
				providersImported++
			}
		}

		seenClaude := make(map[string]struct{}, len(dst.ClaudeKey))
		for _, k := range dst.ClaudeKey {
			seenClaude[strings.TrimSpace(k.APIKey)] = struct{}{}
		}
		for _, k := range src.ClaudeKey {
			if _, ok := seenClaude[strings.TrimSpace(k.APIKey)]; !ok {
				dst.ClaudeKey = append(dst.ClaudeKey, k)
				seenClaude[strings.TrimSpace(k.APIKey)] = struct{}{}
				providersImported++
			}
		}

		seenXAI := make(map[string]struct{}, len(dst.XAIKey))
		for _, k := range dst.XAIKey {
			seenXAI[strings.TrimSpace(k.APIKey)] = struct{}{}
		}
		for _, k := range src.XAIKey {
			if _, ok := seenXAI[strings.TrimSpace(k.APIKey)]; !ok {
				dst.XAIKey = append(dst.XAIKey, k)
				seenXAI[strings.TrimSpace(k.APIKey)] = struct{}{}
				providersImported++
			}
		}

		seenMeta := make(map[string]struct{}, len(dst.MetaKey))
		for _, k := range dst.MetaKey {
			seenMeta[strings.TrimSpace(k.APIKey)] = struct{}{}
		}
		for _, k := range src.MetaKey {
			if _, ok := seenMeta[strings.TrimSpace(k.APIKey)]; !ok {
				dst.MetaKey = append(dst.MetaKey, k)
				seenMeta[strings.TrimSpace(k.APIKey)] = struct{}{}
				providersImported++
			}
		}

		seenVertex := make(map[string]struct{}, len(dst.VertexCompatAPIKey))
		for _, k := range dst.VertexCompatAPIKey {
			seenVertex[strings.TrimSpace(k.APIKey)] = struct{}{}
		}
		for _, k := range src.VertexCompatAPIKey {
			if _, ok := seenVertex[strings.TrimSpace(k.APIKey)]; !ok {
				dst.VertexCompatAPIKey = append(dst.VertexCompatAPIKey, k)
				seenVertex[strings.TrimSpace(k.APIKey)] = struct{}{}
				providersImported++
			}
		}
	}

	// Routing, retry, payload & OAuth mapping settings
	if src.Routing.Strategy != "" {
		dst.Routing = src.Routing
	}
	if src.RequestRetry > 0 || isReplace {
		dst.RequestRetry = src.RequestRetry
		dst.MaxRetryCredentials = src.MaxRetryCredentials
		dst.MaxRetryInterval = src.MaxRetryInterval
	}
	dst.DisableCooling = src.DisableCooling
	dst.QuotaExceeded = src.QuotaExceeded
	dst.Antigravity = src.Antigravity
	dst.Codex = src.Codex
	dst.Claude = src.Claude
	dst.DisableClaudeCloakMode = src.DisableClaudeCloakMode
	dst.Payload = src.Payload

	if len(src.OAuthModelAlias) > 0 {
		if dst.OAuthModelAlias == nil || isReplace {
			dst.OAuthModelAlias = make(map[string][]config.OAuthModelAlias, len(src.OAuthModelAlias))
		}
		for k, v := range src.OAuthModelAlias {
			dst.OAuthModelAlias[k] = append([]config.OAuthModelAlias(nil), v...)
		}
	}
	if len(src.OAuthExcludedModels) > 0 {
		if dst.OAuthExcludedModels == nil || isReplace {
			dst.OAuthExcludedModels = make(map[string][]string, len(src.OAuthExcludedModels))
		}
		for k, v := range src.OAuthExcludedModels {
			dst.OAuthExcludedModels[k] = append([]string(nil), v...)
		}
	}
	if len(src.OAuthSettings) > 0 {
		if dst.OAuthSettings == nil || isReplace {
			dst.OAuthSettings = make(map[string][]config.OAuthModelSetting, len(src.OAuthSettings))
		}
		for k, v := range src.OAuthSettings {
			dst.OAuthSettings[k] = append([]config.OAuthModelSetting(nil), v...)
		}
	}

	// Preserve OS-safe plugin enablement and per-plugin configs without copying foreign .dylib/.dll paths
	if src.Plugins.Enabled {
		dst.Plugins.Enabled = true
	}
	if len(src.Plugins.Configs) > 0 {
		if dst.Plugins.Configs == nil {
			dst.Plugins.Configs = make(map[string]config.PluginInstanceConfig, len(src.Plugins.Configs))
		}
		for id, pc := range src.Plugins.Configs {
			dst.Plugins.Configs[id] = pc
		}
	}

	if importKeys && len(src.APIKeys) > 0 {
		cleaned := make([]string, 0, len(dst.APIKeys)+len(src.APIKeys))
		seen := make(map[string]struct{}, len(dst.APIKeys)+len(src.APIKeys))
		if !isReplace {
			for _, existing := range dst.APIKeys {
				trimmed := strings.TrimSpace(existing)
				if trimmed == "" || safemode.HasExampleAPIKeys([]string{trimmed}) {
					continue
				}
				if _, ok := seen[trimmed]; !ok {
					seen[trimmed] = struct{}{}
					cleaned = append(cleaned, trimmed)
				}
			}
		}
		for _, k := range src.APIKeys {
			trimmed := strings.TrimSpace(k)
			if trimmed == "" || safemode.HasExampleAPIKeys([]string{trimmed}) {
				continue
			}
			if _, ok := seen[trimmed]; !ok {
				seen[trimmed] = struct{}{}
				cleaned = append(cleaned, trimmed)
				keysAdded++
			}
		}
		if len(cleaned) > 0 {
			dst.APIKeys = cleaned
		}
	}

	return providersImported, keysAdded
}

func (h *Handler) restoreOAuthAccounts(ctx context.Context, accounts []onehubkeys.OAuthAccountBackup, replaceExisting bool) (int, []string) {
	if h == nil {
		return 0, nil
	}
	authDir := h.resolvedBackupAuthDir()
	if authDir != "" {
		_ = os.MkdirAll(authDir, 0o700)
	}

	incomingSet := make(map[string]struct{}, len(accounts))
	for _, acc := range accounts {
		name := filepath.Base(strings.TrimSpace(acc.Name))
		if name != "" && name != "." {
			incomingSet[name] = struct{}{}
		}
	}

	if replaceExisting && authDir != "" && len(incomingSet) > 0 {
		if entries, err := os.ReadDir(authDir); err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
					continue
				}
				if _, keep := incomingSet[e.Name()]; !keep {
					full := filepath.Join(authDir, e.Name())
					_ = os.Remove(full)
					_ = h.deleteTokenRecord(ctx, full)
				}
			}
		}
	}

	imported := 0
	var failed []string
	for _, acc := range accounts {
		name := filepath.Base(strings.TrimSpace(acc.Name))
		if isUnsafeAuthFileName(name) || !strings.HasSuffix(strings.ToLower(name), ".json") {
			failed = append(failed, fmt.Sprintf("%s: invalid filename", acc.Name))
			continue
		}
		raw := []byte(acc.Data)
		if len(bytes.TrimSpace(raw)) == 0 {
			failed = append(failed, fmt.Sprintf("%s: empty credential content", name))
			continue
		}
		if h.authManager != nil {
			if errWrite := h.writeAuthFileV8(ctx, name, raw); errWrite != nil {
				failed = append(failed, fmt.Sprintf("%s: %v", name, errWrite))
				continue
			}
		} else if authDir != "" {
			if errWrite := writeV8AuthFilePayload(filepath.Join(authDir, name), raw); errWrite != nil {
				failed = append(failed, fmt.Sprintf("%s: %v", name, errWrite))
				continue
			}
		}
		imported++
	}
	return imported, failed
}

// ImportOneHubData restores a .zip system archive, .json BackupBundle, standalone config.yaml,
// or one/multiple OAuth credential .json files with cloud-safe network preservation and live hot-reload.
func (h *Handler) ImportOneHubData(c *gin.Context) {
	bundle, _, opts, errExtract := extractImportRequest(c)
	if errExtract != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errExtract.Error()})
		return
	}

	if queryBoolDefault(c, "dry_run", false) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "preview",
			"preview": inspectBundlePreview(bundle, "dry_run"),
		})
		return
	}

	ctx := c.Request.Context()

	// 1. Restore SQLite sections (client keys metadata, optimizer/combos/health, telemetry flows)
	summary, errImp := onehubkeys.Default().ImportBundleWithOptions(bundle, onehubkeys.ImportOptions{
		Mode:            opts.Mode,
		ImportKeys:      opts.ImportKeys,
		ImportOptimizer: opts.ImportOptimizer,
		ImportTelemetry: opts.ImportTelemetry,
	})
	if errImp != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errImp.Error()})
		return
	}

	if summary.OptimizerRestored {
		onehubopt.Default().Reload()
	}

	// 2. Restore config.yaml (Cloud-safe portable merge by default, or full YAML overwrite when requested)
	if opts.ImportConfig && strings.TrimSpace(bundle.ConfigYAML) != "" && h != nil {
		parsedSrc, errParse := config.ParseConfigBytes([]byte(bundle.ConfigYAML))
		if errParse != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("invalid config.yaml in backup: %v", errParse)})
			return
		}

		h.mu.Lock()
		if opts.PreserveServerNetwork && h.cfg != nil {
			provImported, keysAdded := mergePortableConfig(h.cfg, parsedSrc, opts.Mode, opts.ImportKeys)
			if errSave := h.saveConfigLocked(c); errSave != nil {
				h.mu.Unlock()
				c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("failed to save merged config.yaml: %v", errSave)})
				return
			}
			summary.ConfigRestored = true
			summary.ProvidersImported = provImported
			summary.APIKeysAdded += keysAdded
		} else if h.configFilePath != "" {
			prevAuthDir := ""
			if h.cfg != nil {
				prevAuthDir = h.cfg.AuthDir
			}
			if errWrite := WriteConfig(h.configFilePath, []byte(bundle.ConfigYAML)); errWrite != nil {
				h.mu.Unlock()
				c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("failed to write config.yaml: %v", errWrite)})
				return
			}
			if reloaded, errLoad := config.LoadConfig(h.configFilePath); errLoad == nil && reloaded != nil {
				// If the imported AuthDir points to an unreachable foreign OS home path, keep current AuthDir.
				if resolved, errRes := util.ResolveAuthDir(reloaded.AuthDir); errRes != nil || (resolved != "" && os.MkdirAll(resolved, 0o700) != nil && prevAuthDir != "") {
					reloaded.AuthDir = prevAuthDir
					_ = config.SaveConfigPreserveComments(h.configFilePath, reloaded, true)
				}
				h.cfg = reloaded
				provImported, _ := summarizeConfigProviders(reloaded)
				summary.ProvidersImported = provImported
				summary.ConfigRestored = true
				snapshot := h.reloadSnapshotConfigLocked()
				h.reloadConfigAfterManagementSaveAsync(ctx, snapshot)
			}
		}
		h.mu.Unlock()
	}

	// 3. Ensure ClientAPIKeys from bundle are registered in config.yaml even if ConfigYAML was omitted
	if opts.ImportKeys && len(bundle.ClientAPIKeys) > 0 && h != nil {
		h.mu.Lock()
		if h.cfg != nil {
			existing := make(map[string]struct{}, len(h.cfg.APIKeys))
			cleaned := make([]string, 0, len(h.cfg.APIKeys)+len(bundle.ClientAPIKeys))
			for _, k := range h.cfg.APIKeys {
				trimmed := strings.TrimSpace(k)
				if trimmed == "" || safemode.HasExampleAPIKeys([]string{trimmed}) {
					continue
				}
				if _, ok := existing[trimmed]; !ok {
					existing[trimmed] = struct{}{}
					cleaned = append(cleaned, trimmed)
				}
			}
			added := 0
			for _, k := range bundle.ClientAPIKeys {
				trimmed := strings.TrimSpace(k)
				if trimmed == "" || safemode.HasExampleAPIKeys([]string{trimmed}) {
					continue
				}
				if _, ok := existing[trimmed]; !ok {
					cleaned = append(cleaned, trimmed)
					existing[trimmed] = struct{}{}
					added++
				}
			}
			if added > 0 {
				h.cfg.APIKeys = cleaned
				if errSave := h.saveConfigLocked(c); errSave != nil {
					log.WithError(errSave).Warn("onehub import: failed to save restored client API keys to config")
				} else {
					summary.APIKeysAdded += added
				}
			}
		}
		h.mu.Unlock()
	}

	// 4. Restore OAuth credential files into auth-dir and hot-register in AuthManager
	if opts.ImportOAuth && len(bundle.OAuthAccounts) > 0 {
		oauthImported, oauthFailed := h.restoreOAuthAccounts(ctx, bundle.OAuthAccounts, strings.EqualFold(opts.Mode, "replace") && opts.ReplaceOAuth)
		summary.OAuthImported = oauthImported
		summary.OAuthFailed = oauthFailed
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"summary": summary,
	})
}
