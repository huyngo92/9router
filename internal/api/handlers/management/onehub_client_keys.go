package management

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
)

// Client access keys with ONEhub metadata (name, group, tags, note, enabled) and
// traffic statistics. The keys stay in access.api-keys; metadata and usage live
// in the onehubkeys store.

const oneHubClientKeyPrefix = "sk-onehub-"

type oneHubClientKeyCreate struct {
	Key   string   `json:"key"`
	Name  string   `json:"name"`
	Group string   `json:"group"`
	Tags  []string `json:"tags"`
	Note  string   `json:"note"`
}

func (h *Handler) oneHubKeyStore() *onehubkeys.Store {
	return onehubkeys.Default()
}

func (h *Handler) configuredClientKeys() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cfg == nil {
		return nil
	}
	return append([]string(nil), h.cfg.APIKeys...)
}

// ListOneHubClientKeys returns every configured client key with metadata and usage.
func (h *Handler) ListOneHubClientKeys(c *gin.Context) {
	entries := h.oneHubKeyStore().List(h.configuredClientKeys())
	groups := map[string]struct{}{}
	tags := map[string]struct{}{}
	for _, e := range entries {
		if e.Meta.Group != "" {
			groups[e.Meta.Group] = struct{}{}
		}
		for _, t := range e.Meta.Tags {
			tags[t] = struct{}{}
		}
	}
	c.JSON(http.StatusOK, gin.H{"keys": entries, "groups": sortedKeys(groups), "tags": sortedKeys(tags)})
}

// CreateOneHubClientKey adds a client key to access.api-keys and stores its metadata.
func (h *Handler) CreateOneHubClientKey(c *gin.Context) {
	var req oneHubClientKeyCreate
	if errBind := c.ShouldBindJSON(&req); errBind != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	key := strings.TrimSpace(req.Key)
	if key == "" {
		generated, errGen := generateOneHubClientKey()
		if errGen != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate key"})
			return
		}
		key = generated
	}
	if len(key) < 8 || strings.ContainsAny(key, " \t\r\n") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key must be at least 8 characters without spaces"})
		return
	}

	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "configuration unavailable"})
		return
	}
	for _, existing := range h.cfg.APIKeys {
		if strings.TrimSpace(existing) == key {
			h.mu.Unlock()
			c.JSON(http.StatusConflict, gin.H{"error": "key already exists"})
			return
		}
	}
	previous := append([]string(nil), h.cfg.APIKeys...)
	h.cfg.APIKeys = append(h.cfg.APIKeys, key)
	if errSave := h.saveConfigLocked(c); errSave != nil {
		h.cfg.APIKeys = previous
		h.mu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": errSave.Error()})
		return
	}
	h.mu.Unlock()

	id := onehubkeys.KeyID(key)
	meta, errMeta := h.oneHubKeyStore().Update(id, onehubkeys.Patch{
		Name: &req.Name, Group: &req.Group, Tags: &req.Tags, Note: &req.Note,
	})
	if errMeta != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("key added but metadata not saved: %v", errMeta)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "key": onehubkeys.Entry{ID: id, Key: key, Meta: meta, Usage: &onehubkeys.Usage{}}})
}

// PatchOneHubClientKey updates metadata or the enabled state of a client key.
func (h *Handler) PatchOneHubClientKey(c *gin.Context) {
	id, ok := h.resolveOneHubClientKey(c)
	if !ok {
		return
	}
	var patch onehubkeys.Patch
	if errBind := c.ShouldBindJSON(&patch); errBind != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	meta, errUpdate := h.oneHubKeyStore().Update(id, patch)
	if errUpdate != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errUpdate.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "meta": meta})
}

// DeleteOneHubClientKey removes a client key from access.api-keys with its metadata.
func (h *Handler) DeleteOneHubClientKey(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "configuration unavailable"})
		return
	}
	previous := append([]string(nil), h.cfg.APIKeys...)
	kept := make([]string, 0, len(previous))
	for _, key := range previous {
		if onehubkeys.KeyID(key) != id {
			kept = append(kept, key)
		}
	}
	if len(kept) == len(previous) {
		h.mu.Unlock()
		c.JSON(http.StatusNotFound, gin.H{"error": "key not found"})
		return
	}
	h.cfg.APIKeys = kept
	if errSave := h.saveConfigLocked(c); errSave != nil {
		h.cfg.APIKeys = previous
		h.mu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": errSave.Error()})
		return
	}
	h.mu.Unlock()
	if errRemove := h.oneHubKeyStore().Remove(id); errRemove != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("key removed but metadata not saved: %v", errRemove)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// ResetOneHubClientKeyUsage clears the traffic counters of a client key.
func (h *Handler) ResetOneHubClientKeyUsage(c *gin.Context) {
	id, ok := h.resolveOneHubClientKey(c)
	if !ok {
		return
	}
	if errReset := h.oneHubKeyStore().ResetUsage(id); errReset != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errReset.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (h *Handler) resolveOneHubClientKey(c *gin.Context) (string, bool) {
	id := strings.TrimSpace(c.Param("id"))
	for _, key := range h.configuredClientKeys() {
		if onehubkeys.KeyID(key) == id {
			return id, true
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "key not found"})
	return "", false
}

// saveConfigLocked persists h.cfg and schedules a reload without writing a response.
// It expects the caller to hold h.mu.
func (h *Handler) saveConfigLocked(c *gin.Context) error {
	if errSave := config.SaveConfigPreserveComments(h.configFilePath, h.cfg, c.GetBool(ConfigV8ContextKey)); errSave != nil {
		return fmt.Errorf("failed to save config: %w", errSave)
	}
	snapshot := h.reloadSnapshotConfigLocked()
	var reqCtx context.Context
	if c.Request != nil {
		reqCtx = c.Request.Context()
	}
	h.reloadConfigAfterManagementSaveAsync(reqCtx, snapshot)
	return nil
}

func generateOneHubClientKey() (string, error) {
	buf := make([]byte, 24)
	if _, errRead := rand.Read(buf); errRead != nil {
		return "", errRead
	}
	return oneHubClientKeyPrefix + hex.EncodeToString(buf), nil
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
