package management

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubopt"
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
