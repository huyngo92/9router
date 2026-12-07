package management

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubopt"
	log "github.com/sirupsen/logrus"
)

const cloudSeedPrefix = "ohseed1:"

var defaultSecretSeedPaths = []string{
	"/etc/secrets/onehub-backup.zip",
	"/etc/secrets/onehub-system-backup.zip",
	"/etc/secrets/onehub-backup.json",
	"/etc/secrets/onehub-system-backup.json",
}

// EncodeCloudSeed compresses a BackupBundle (gzip BestCompression + hex) into a compact
// environment-variable-safe string ("ohseed1:<hex>") suitable for Render Free Tier.
func EncodeCloudSeed(bundle *onehubkeys.BackupBundle) (string, error) {
	if bundle == nil {
		return "", fmt.Errorf("nil backup bundle")
	}
	rawJSON, errEnc := json.Marshal(bundle)
	if errEnc != nil {
		return "", errEnc
	}
	var gzBuf bytes.Buffer
	gw, errGzip := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression)
	if errGzip != nil {
		return "", errGzip
	}
	if _, errWrite := gw.Write(rawJSON); errWrite != nil {
		_ = gw.Close()
		return "", errWrite
	}
	if errClose := gw.Close(); errClose != nil {
		return "", errClose
	}
	return cloudSeedPrefix + hex.EncodeToString(gzBuf.Bytes()), nil
}

// DecodeCloudSeed decodes an "ohseed1:<hex>" string (or raw BackupBundle JSON) back into a BackupBundle.
func DecodeCloudSeed(raw string) (*onehubkeys.BackupBundle, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("empty cloud seed")
	}
	var jsonBytes []byte
	if strings.HasPrefix(trimmed, cloudSeedPrefix) {
		hexPart := strings.TrimSpace(strings.TrimPrefix(trimmed, cloudSeedPrefix))
		gzBytes, errHex := hex.DecodeString(hexPart)
		if errHex != nil {
			return nil, fmt.Errorf("invalid hex in ONEHUB_CLOUD_SEED: %w", errHex)
		}
		gr, errGr := gzip.NewReader(bytes.NewReader(gzBytes))
		if errGr != nil {
			return nil, fmt.Errorf("invalid gzip stream in ONEHUB_CLOUD_SEED: %w", errGr)
		}
		defer gr.Close()
		decoded, errRead := io.ReadAll(io.LimitReader(gr, 64*1024*1024))
		if errRead != nil {
			return nil, fmt.Errorf("decompress ONEHUB_CLOUD_SEED: %w", errRead)
		}
		jsonBytes = decoded
	} else {
		jsonBytes = []byte(trimmed)
	}

	var bundle onehubkeys.BackupBundle
	if errDec := json.Unmarshal(jsonBytes, &bundle); errDec != nil {
		return nil, fmt.Errorf("decode ONEHUB_CLOUD_SEED bundle: %w", errDec)
	}
	if bundle.Version == 0 {
		bundle.Version = 3
	}
	return &bundle, nil
}

// ExportOneHubCloudSeed generates a compact ONEHUB_CLOUD_SEED string containing OAuth accounts,
// config.yaml, Client Keys, Combos, and Health Guard state (omitting heavy historical telemetry)
// so stateless Render Free containers auto-restore after every spin-down or redeploy.
func (h *Handler) ExportOneHubCloudSeed(c *gin.Context) {
	var (
		configYAML string
		serverID   string
		provCount  int
	)
	if h != nil {
		h.mu.Lock()
		cfgPath := h.configFilePath
		if h.cfg != nil {
			serverID = h.cfg.ServerID
			provCount, _ = summarizeConfigProviders(h.cfg)
		}
		h.mu.Unlock()
		if cfgPath != "" {
			if raw, errRead := os.ReadFile(cfgPath); errRead == nil {
				configYAML = string(raw)
			}
		}
	}

	oauthAccounts := h.collectOAuthAccountBackups()
	keys := h.configuredClientKeys()
	bundle, errExp := onehubkeys.Default().ExportBundleWithOptions(serverID, keys, configYAML, oauthAccounts, onehubkeys.ExportOptions{
		IncludeKeys:      true,
		IncludeOptimizer: true,
		IncludeTelemetry: false,
	})
	if errExp != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errExp.Error()})
		return
	}

	seed, errSeed := EncodeCloudSeed(bundle)
	if errSeed != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errSeed.Error()})
		return
	}

	optCfg := onehubopt.Default().Config()
	c.JSON(http.StatusOK, gin.H{
		"status":          "ok",
		"seed":            seed,
		"size_bytes":      len(seed),
		"oauth_count":     len(oauthAccounts),
		"providers_count": provCount,
		"combos_count":    len(optCfg.Combos),
		"keys_count":      len(keys),
	})
}

func loadExternalSeedBundle() (*onehubkeys.BackupBundle, string, error) {
	var candidateFiles []string
	if customFile := strings.TrimSpace(os.Getenv("ONEHUB_SEED_FILE")); customFile != "" {
		candidateFiles = append(candidateFiles, customFile)
	}
	candidateFiles = append(candidateFiles, defaultSecretSeedPaths...)

	for _, path := range candidateFiles {
		info, errStat := os.Stat(path)
		if errStat != nil || info.IsDir() || info.Size() == 0 {
			continue
		}
		raw, errRead := os.ReadFile(path)
		if errRead != nil {
			return nil, path, errRead
		}
		bundle, _, _, errParse := parseSinglePayloadIntoBundle(path, raw)
		if errParse != nil {
			return nil, path, errParse
		}
		return bundle, "file:" + path, nil
	}

	if rawEnv := strings.TrimSpace(os.Getenv("ONEHUB_CLOUD_SEED")); rawEnv != "" {
		bundle, errDec := DecodeCloudSeed(rawEnv)
		if errDec != nil {
			return nil, "env:ONEHUB_CLOUD_SEED", errDec
		}
		return bundle, "env:ONEHUB_CLOUD_SEED", nil
	}
	return nil, "", nil
}

// BootstrapCloudSeedIfEmpty automatically restores OAuth accounts, config.yaml providers,
// Combos, and Client API keys from /etc/secrets/onehub-backup.zip or ONEHUB_CLOUD_SEED
// whenever the server starts with an empty state (e.g. after Render Free Tier spin-down).
func (h *Handler) BootstrapCloudSeedIfEmpty(ctx context.Context) (*config.Config, bool) {
	if h == nil {
		return nil, false
	}
	if ctx == nil {
		ctx = context.Background()
	}

	h.mu.Lock()
	provCount := 0
	if h.cfg != nil {
		provCount, _ = summarizeConfigProviders(h.cfg)
	}
	h.mu.Unlock()
	if provCount > 0 || len(h.collectOAuthAccountBackups()) > 0 {
		return nil, false
	}

	bundle, source, errSeed := loadExternalSeedBundle()
	if errSeed != nil {
		log.WithError(errSeed).Warnf("cloud seed bootstrap failed from %s", source)
		return nil, false
	}
	if bundle == nil {
		return nil, false
	}

	summary, errImp := onehubkeys.Default().ImportBundleWithOptions(bundle, onehubkeys.ImportOptions{
		Mode:            "merge",
		ImportKeys:      true,
		ImportOptimizer: true,
		ImportTelemetry: len(bundle.Flows) > 0,
	})
	if errImp != nil {
		log.WithError(errImp).Warnf("cloud seed SQLite import failed from %s", source)
		return nil, false
	}
	if summary.OptimizerRestored {
		onehubopt.Default().Reload()
	}

	var updatedCfg *config.Config
	h.mu.Lock()
	if strings.TrimSpace(bundle.ConfigYAML) != "" && h.cfg != nil {
		if parsedSrc, errParse := config.ParseConfigBytes([]byte(bundle.ConfigYAML)); errParse == nil && parsedSrc != nil {
			provImported, keysAdded := mergePortableConfig(h.cfg, parsedSrc, "merge", true)
			summary.ProvidersImported = provImported
			summary.APIKeysAdded += keysAdded
			if h.configFilePath != "" {
				_ = config.SaveConfigPreserveComments(h.configFilePath, h.cfg, true)
			}
			snapshot := h.reloadSnapshotConfigLocked()
			updatedCfg = snapshot.cfg
			h.mu.Unlock()
			if h.configReloadHook != nil && snapshot.cfg != nil {
				h.configReloadHook(ctx, snapshot.cfg)
				hook := h.configReloadHook
				cfgCopy := snapshot.cfg
				go func() {
					time.Sleep(500 * time.Millisecond)
					hook(context.Background(), cfgCopy)
				}()
			}
			h.mu.Lock()
		}
	}
	if updatedCfg == nil && h.cfg != nil {
		updatedCfg = h.cfg.CloneForRuntime()
	}
	h.mu.Unlock()

	if len(bundle.OAuthAccounts) > 0 {
		oauthImported, oauthFailed := h.restoreOAuthAccounts(ctx, bundle.OAuthAccounts, false)
		summary.OAuthImported = oauthImported
		summary.OAuthFailed = oauthFailed
	}

	log.Infof(
		"cloud seed bootstrap applied from %s: oauth=%d providers=%d keys_added=%d optimizer=%v",
		source, summary.OAuthImported, summary.ProvidersImported, summary.APIKeysAdded, summary.OptimizerRestored,
	)
	return updatedCfg, true
}
