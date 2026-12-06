package management

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

// oneHubModelSource is one credential (OAuth account or upstream API key) that serves models.
type oneHubModelSource struct {
	AuthIndex string `json:"auth_index"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Account   string `json:"account,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"`
	Status    string `json:"status,omitempty"`
	BaseURL   string `json:"base_url,omitempty"`
	// NextRetryAfter is set while the credential is cooling down after errors.
	NextRetryAfter string                   `json:"next_retry_after,omitempty"`
	Alert          *onehubkeys.AccountAlert `json:"alert,omitempty"`
}

type oneHubModel struct {
	ID                  string                  `json:"id"`
	DisplayName         string                  `json:"display_name,omitempty"`
	OwnedBy             string                  `json:"owned_by,omitempty"`
	Description         string                  `json:"description,omitempty"`
	ContextLength       int                     `json:"context_length,omitempty"`
	MaxCompletionTokens int                     `json:"max_completion_tokens,omitempty"`
	Thinking            bool                    `json:"thinking,omitempty"`
	ThinkingLevels      []string                `json:"thinking_levels,omitempty"`
	InputModalities     []string                `json:"input_modalities,omitempty"`
	Created             int64                   `json:"created,omitempty"`
	Sources             []string                `json:"sources"`
	Health              *onehubkeys.ModelHealth `json:"health,omitempty"`
}

type oneHubModelProvider struct {
	Provider string              `json:"provider"`
	Sources  []oneHubModelSource `json:"sources"`
	Models   []*oneHubModel      `json:"models"`
}

// ListOneHubModels groups every credential by provider together with the models it serves.
// Each model lists the auth_index values of the credentials that can serve it, which the
// console passes to POST /credentials/verify to test a model on a specific credential.
func (h *Handler) ListOneHubModels(c *gin.Context) {
	h.mu.Lock()
	manager := h.authManager
	h.mu.Unlock()
	if manager == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "core auth manager unavailable"})
		return
	}

	reg := registry.GetGlobalRegistry()
	byProvider := map[string]*oneHubModelProvider{}
	modelIndex := map[string]map[string]*oneHubModel{}

	for _, auth := range manager.List() {
		if auth == nil || !isOneHubModelSourceVisible(auth) {
			continue
		}
		provider := apiKeyUsageProviderKey(auth)
		p := byProvider[provider]
		if p == nil {
			p = &oneHubModelProvider{
				Provider: provider,
				Sources:  make([]oneHubModelSource, 0),
				Models:   make([]*oneHubModel, 0),
			}
			byProvider[provider] = p
			modelIndex[provider] = map[string]*oneHubModel{}
		}
		src := oneHubSourceFromAuth(auth)
		src.Alert = onehubkeys.Default().AlertFor(src.AuthIndex)
		p.Sources = append(p.Sources, src)

		for _, info := range reg.GetModelsForClient(auth.ID) {
			if info == nil || strings.TrimSpace(info.ID) == "" {
				continue
			}
			m := modelIndex[provider][info.ID]
			if m == nil {
				m = oneHubModelFromInfo(info)
				if hEntry, ok := onehubkeys.Default().ModelHealthFor(provider, info.ID); ok {
					cp := hEntry
					m.Health = &cp
				} else if hEntry2, ok2 := onehubkeys.Default().ModelHealthFor(auth.Provider, info.ID); ok2 {
					cp := hEntry2
					m.Health = &cp
				}
				modelIndex[provider][info.ID] = m
				p.Models = append(p.Models, m)
			}
			m.Sources = append(m.Sources, src.AuthIndex)
		}
	}

	providers := make([]*oneHubModelProvider, 0, len(byProvider))
	for _, p := range byProvider {
		sort.SliceStable(p.Sources, func(i, j int) bool {
			if p.Sources[i].Disabled != p.Sources[j].Disabled {
				return !p.Sources[i].Disabled
			}
			return p.Sources[i].Name < p.Sources[j].Name
		})
		sort.SliceStable(p.Models, func(i, j int) bool { return p.Models[i].ID < p.Models[j].ID })
		providers = append(providers, p)
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].Provider < providers[j].Provider })
	c.JSON(http.StatusOK, gin.H{"providers": providers})
}

func isOneHubModelSourceVisible(auth *coreauth.Auth) bool {
	kind, _ := auth.AccountInfo()
	if kind == "api_key" {
		return true
	}
	return isAuthFileListable(auth)
}

func oneHubSourceFromAuth(auth *coreauth.Auth) oneHubModelSource {
	kind, account := auth.AccountInfo()
	src := oneHubModelSource{
		AuthIndex: lockedAuthIndex(auth),
		Kind:      kind,
		Disabled:  auth.Disabled || auth.Status == coreauth.StatusDisabled,
		Status:    string(auth.Status),
		BaseURL:   strings.TrimSpace(authAttribute(auth, "base_url")),
	}
	if auth.Unavailable && auth.NextRetryAfter.After(time.Now()) {
		src.NextRetryAfter = auth.NextRetryAfter.UTC().Format(time.RFC3339)
	}
	if kind == "api_key" {
		src.Account = maskOneHubSecret(account)
		src.Name = strings.TrimSpace(authAttribute(auth, "compat_name"))
		if src.Name == "" {
			src.Name = strings.TrimSpace(auth.Label)
		}
		if src.Name == "" {
			src.Name = src.Account
		}
		return src
	}
	src.Account = account
	src.Name = strings.TrimSpace(auth.FileName)
	if src.Name == "" {
		src.Name = strings.TrimSpace(auth.Label)
	}
	if src.Name == "" {
		src.Name = auth.ID
	}
	return src
}

func oneHubModelFromInfo(info *registry.ModelInfo) *oneHubModel {
	m := &oneHubModel{
		ID:                  info.ID,
		DisplayName:         strings.TrimSpace(info.DisplayName),
		OwnedBy:             strings.TrimSpace(info.OwnedBy),
		Description:         strings.TrimSpace(info.Description),
		ContextLength:       info.ContextLength,
		MaxCompletionTokens: info.MaxCompletionTokens,
		InputModalities:     append([]string(nil), info.SupportedInputModalities...),
		Created:             info.Created,
		Sources:             []string{},
	}
	if m.ContextLength == 0 {
		m.ContextLength = info.InputTokenLimit
	}
	if m.MaxCompletionTokens == 0 {
		m.MaxCompletionTokens = info.OutputTokenLimit
	}
	// User-defined (OpenAI-compatible) models get default thinking levels from the
	// registry; only report thinking when it comes from a catalog or explicit config.
	if info.Thinking != nil && (!info.UserDefined || info.ExplicitThinking) {
		m.Thinking = true
		m.ThinkingLevels = append([]string(nil), info.Thinking.Levels...)
	}
	return m
}

func maskOneHubSecret(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= 10 {
		if value == "" {
			return ""
		}
		return value[:1] + "…"
	}
	return value[:6] + "…" + value[len(value)-4:]
}

// oneHubAlertView is an account alert joined with the credential it belongs to.
type oneHubAlertView struct {
	onehubkeys.AccountAlert
	Name           string `json:"name,omitempty"`
	Account        string `json:"account,omitempty"`
	NextRetryAfter string `json:"next_retry_after,omitempty"`
}

// ListOneHubAccountAlerts returns credential problems that need the account owner to act.
func (h *Handler) ListOneHubAccountAlerts(c *gin.Context) {
	h.mu.Lock()
	manager := h.authManager
	h.mu.Unlock()
	if manager == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "core auth manager unavailable"})
		return
	}
	byIndex := map[string]oneHubModelSource{}
	existing := map[string]struct{}{}
	for _, auth := range manager.List() {
		if auth == nil {
			continue
		}
		src := oneHubSourceFromAuth(auth)
		byIndex[src.AuthIndex] = src
		existing[src.AuthIndex] = struct{}{}
	}
	store := onehubkeys.Default()
	store.PruneAlerts(existing)
	alerts := store.Alerts()
	out := make([]oneHubAlertView, 0, len(alerts))
	for _, a := range alerts {
		src := byIndex[a.AuthIndex]
		out = append(out, oneHubAlertView{AccountAlert: a, Name: src.Name, Account: src.Account, NextRetryAfter: src.NextRetryAfter})
	}
	c.JSON(http.StatusOK, gin.H{"alerts": out})
}

// RetryOneHubAccountAlert clears the alert and the cooldown of a credential after
// the owner resolved the problem, so the next request uses it again immediately.
func (h *Handler) RetryOneHubAccountAlert(c *gin.Context) {
	authIndex := strings.TrimSpace(c.Param("auth_index"))
	auth := h.authByIndex(authIndex)
	if auth == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "auth not found"})
		return
	}
	if _, _, errReset := h.authManager.ResetQuota(c.Request.Context(), auth.ID); errReset != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errReset.Error()})
		return
	}
	if errDismiss := onehubkeys.Default().DismissAlert(authIndex); errDismiss != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errDismiss.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// DismissOneHubAccountAlert hides an alert without touching the credential state.
func (h *Handler) DismissOneHubAccountAlert(c *gin.Context) {
	if errDismiss := onehubkeys.Default().DismissAlert(strings.TrimSpace(c.Param("auth_index"))); errDismiss != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errDismiss.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// PruneOneHubUnhealthyModels removes blocked/unhealthy models from config.yaml:
//   - For OpenAI-compatible groups, drops dead entries from Models (disabling the group if all models were dead).
//   - For OAuth / catalog providers, appends dead model IDs into oauth-excluded-models.
func (h *Handler) PruneOneHubUnhealthyModels(c *gin.Context) {
	store := onehubkeys.Default()
	blockedEntries := make([]onehubkeys.ModelHealth, 0)
	for _, entry := range store.ModelHealthList() {
		if entry.Blocked || (!entry.OK && entry.ConsecutiveFails > 0) {
			blockedEntries = append(blockedEntries, entry)
		}
	}
	if len(blockedEntries) == 0 {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "removed_api_models": 0, "disabled_groups": 0, "added_exclusions": 0})
		return
	}

	isBlockedFor := func(provider, modelID, alias string) bool {
		for _, b := range blockedEntries {
			provMatch := b.Provider == "*" || strings.EqualFold(b.Provider, provider) || strings.EqualFold(b.Provider, "openai-compatible-"+provider)
			if !provMatch {
				continue
			}
			if strings.EqualFold(b.Model, modelID) || (alias != "" && strings.EqualFold(b.Model, alias)) {
				return true
			}
		}
		return false
	}

	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "configuration unavailable"})
		return
	}

	removedAPIModels := 0
	disabledGroups := 0
	addedExclusions := 0

	for i := range h.cfg.OpenAICompatibility {
		grp := &h.cfg.OpenAICompatibility[i]
		provName := strings.TrimSpace(grp.Name)
		if len(grp.Models) == 0 {
			continue
		}
		kept := grp.Models[:0]
		removedHere := 0
		for _, m := range grp.Models {
			effAlias := strings.TrimSpace(m.Alias)
			if grp.Prefix != "" && effAlias != "" {
				if isBlockedFor(provName, grp.Prefix+"/"+effAlias, grp.Prefix+"/"+m.Name) {
					removedHere++
					continue
				}
			}
			if isBlockedFor(provName, m.Name, effAlias) {
				removedHere++
				continue
			}
			kept = append(kept, m)
		}
		if removedHere > 0 {
			if len(kept) == 0 {
				// Keep the model list intact so v8 schema validation passes, but disable the dead group.
				if !grp.Disabled {
					grp.Disabled = true
					disabledGroups++
				}
			} else {
				grp.Models = kept
				removedAPIModels += removedHere
			}
		}
	}

	// Add OAuth provider exclusions for built-in subscription channels.
	oauthChannels := map[string]bool{
		"claude": true, "codex": true, "antigravity": true, "gemini": true,
		"gemini-cli": true, "kimi": true, "kimi-ai": true, "xai": true,
		"meta": true, "devin": true, "copilot": true, "kiro": true, "kiro4cpa": true,
	}
	if h.cfg.OAuthExcludedModels == nil {
		h.cfg.OAuthExcludedModels = map[string][]string{}
	}
	for _, b := range blockedEntries {
		ch := strings.ToLower(strings.TrimSpace(b.Provider))
		if !oauthChannels[ch] || strings.TrimSpace(b.Model) == "" {
			continue
		}
		existing := h.cfg.OAuthExcludedModels[ch]
		dup := false
		for _, ex := range existing {
			if strings.EqualFold(strings.TrimSpace(ex), b.Model) {
				dup = true
				break
			}
		}
		if !dup {
			h.cfg.OAuthExcludedModels[ch] = append(existing, b.Model)
			addedExclusions++
		}
	}

	changed := removedAPIModels > 0 || disabledGroups > 0 || addedExclusions > 0
	var errSave error
	if changed {
		errSave = h.saveConfigLocked(c)
	}
	h.mu.Unlock()

	if errSave != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errSave.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status":             "ok",
		"removed_api_models": removedAPIModels,
		"disabled_groups":    disabledGroups,
		"added_exclusions":   addedExclusions,
	})
}
