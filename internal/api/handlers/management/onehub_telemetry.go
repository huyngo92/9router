package management

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubopt"
	log "github.com/sirupsen/logrus"
)

// GetOneHubTelemetryFlow returns SQLite-persisted daily series, flow edges
// (Client -> Model -> Provider), real-time active connections, and cache savings.
func (h *Handler) GetOneHubTelemetryFlow(c *gin.Context) {
	days := 14
	if raw := strings.TrimSpace(c.Query("days")); raw != "" {
		if parsed, errConv := strconv.Atoi(raw); errConv == nil && parsed > 0 {
			days = parsed
		}
	}
	var activeTotal int64
	var activeFlows []onehubkeys.ActiveFlowInput
	if h != nil && h.authManager != nil {
		snap := h.authManager.InFlightSnapshot()
		activeTotal = snap.InFlight
		activeFlows = make([]onehubkeys.ActiveFlowInput, 0, len(snap.ActiveFlows))
		for _, af := range snap.ActiveFlows {
			activeFlows = append(activeFlows, onehubkeys.ActiveFlowInput{
				ClientKeyID: af.ClientKeyID,
				Model:       af.Model,
				Provider:    af.Provider,
				Count:       af.Count,
			})
		}
	}
	snap := onehubkeys.Default().TelemetrySnapshot(days, activeTotal, activeFlows)
	c.JSON(http.StatusOK, snap)
}

// GetOneHubOptimizer returns the active 9router-inspired cost-saving config and stats.
func (h *Handler) GetOneHubOptimizer(c *gin.Context) {
	cfg := onehubopt.Default().Config()
	stats := onehubkeys.Default().OptimizerStatsSnapshot()
	c.JSON(http.StatusOK, gin.H{
		"config": cfg,
		"stats":  stats,
	})
}

// PutOneHubOptimizer updates and persists optimizer settings (RTK, cache, prompt cache, combos).
func (h *Handler) PutOneHubOptimizer(c *gin.Context) {
	raw, errRead := c.GetRawData()
	if errRead != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read body"})
		return
	}
	cfg := onehubopt.Default().Config()
	if errDec := json.Unmarshal(raw, &cfg); errDec != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("invalid optimizer config: %v", errDec)})
		return
	}
	saved, errSave := onehubopt.Default().SaveConfig(cfg)
	if errSave != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errSave.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
		"config": saved,
	})
}

// SyncOneHubAutoCombos builds or refreshes multi-provider Auto-Combos from healthy callable models.
func (h *Handler) SyncOneHubAutoCombos(c *gin.Context) {
	var override *onehubopt.AutoComboConfig
	if raw, errRead := c.GetRawData(); errRead == nil && len(strings.TrimSpace(string(raw))) > 0 && strings.TrimSpace(string(raw)) != "{}" {
		base := onehubopt.Default().Config().AutoCombo
		if errDec := json.Unmarshal(raw, &base); errDec != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("invalid auto_combo options: %v", errDec)})
			return
		}
		override = &base
	}
	h.mu.Lock()
	manager := h.authManager
	h.mu.Unlock()
	saved, summary, errSync := onehubopt.Default().SyncAutoCombos(manager, override)
	if errSync != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errSync.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"config":  saved,
		"summary": summary,
	})
}

// ClearOneHubOptimizerCache empties the SQLite response cache table.
func (h *Handler) ClearOneHubOptimizerCache(c *gin.Context) {
	if errClear := onehubopt.ClearResponseCache(onehubkeys.Default()); errClear != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errClear.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// ExportOneHubData exports a unified JSON backup bundle containing all SQLite data
// (keys metadata, daily/model/flow telemetry, alerts, optimizer config & stats) and optionally config.yaml.
func (h *Handler) ExportOneHubData(c *gin.Context) {
	includeConfig := strings.EqualFold(c.Query("include_config"), "true") || c.Query("include_config") == "1"
	configYAML := ""
	if includeConfig && h != nil && h.configFilePath != "" {
		if raw, errRead := os.ReadFile(h.configFilePath); errRead == nil {
			configYAML = string(raw)
		}
	}
	keys := h.configuredClientKeys()
	bundle, errExport := onehubkeys.Default().ExportBundle("", keys, configYAML)
	if errExport != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errExport.Error()})
		return
	}
	data, errEnc := json.MarshalIndent(bundle, "", "  ")
	if errEnc != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errEnc.Error()})
		return
	}
	filename := fmt.Sprintf("onehub-backup-%s.json", time.Now().Format("2006-01-02"))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(http.StatusOK, "application/json; charset=utf-8", data)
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

type oneHubImportRequest struct {
	Mode       string                  `json:"mode"`
	ImportKeys bool                    `json:"import_keys"`
	Bundle     onehubkeys.BackupBundle `json:"bundle"`
}

// ImportOneHubData restores a previously exported JSON backup bundle into SQLite
// (merge or replace mode) and optionally adds missing client API keys back into config.yaml.
func (h *Handler) ImportOneHubData(c *gin.Context) {
	raw, errRead := c.GetRawData()
	if errRead != nil || len(raw) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "empty import payload"})
		return
	}

	// Accept either wrapped {mode, import_keys, bundle} or a raw BackupBundle JSON directly.
	var req oneHubImportRequest
	if errDec := json.Unmarshal(raw, &req); errDec != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("invalid JSON backup: %v", errDec)})
		return
	}
	if req.Bundle.Version == 0 {
		var direct onehubkeys.BackupBundle
		if errDirect := json.Unmarshal(raw, &direct); errDirect == nil && (direct.Version > 0 || len(direct.Meta) > 0 || len(direct.Flows) > 0 || len(direct.Usage) > 0) {
			req.Bundle = direct
			req.Mode = c.DefaultQuery("mode", "merge")
			req.ImportKeys = true
		}
	}

	summary, errImp := onehubkeys.Default().ImportBundle(&req.Bundle, req.Mode)
	if errImp != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errImp.Error()})
		return
	}

	if summary.OptimizerRestored {
		onehubopt.Default().Reload()
	}

	// Optionally merge client API keys back into config.yaml so restored keys work immediately.
	if req.ImportKeys && len(req.Bundle.ClientAPIKeys) > 0 && h != nil {
		h.mu.Lock()
		if h.cfg != nil {
			existing := make(map[string]struct{}, len(h.cfg.APIKeys))
			for _, k := range h.cfg.APIKeys {
				existing[strings.TrimSpace(k)] = struct{}{}
			}
			added := 0
			for _, k := range req.Bundle.ClientAPIKeys {
				k = strings.TrimSpace(k)
				if k == "" {
					continue
				}
				if _, ok := existing[k]; !ok {
					h.cfg.APIKeys = append(h.cfg.APIKeys, k)
					existing[k] = struct{}{}
					added++
				}
			}
			if added > 0 {
				if errSave := h.saveConfigLocked(c); errSave != nil {
					log.WithError(errSave).Warn("onehub import: failed to save restored client API keys to config")
				} else {
					summary.APIKeysAdded = added
				}
			}
		}
		h.mu.Unlock()
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"summary": summary,
	})
}
