package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubopt"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers/openai"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	log "github.com/sirupsen/logrus"
)

// oneHubModelTestPrompt asks for a tiny deterministic answer to keep health checks cheap.
const oneHubModelTestPrompt = "Reply with the single word: OK"

// oneHubModelTestMaxTokens leaves room for providers that reject very small budgets.
const oneHubModelTestMaxTokens = 16

const oneHubProbeTimeout = 35 * time.Second

type oneHubModelTestRequest struct {
	Model     string `json:"model"`
	AuthIndex string `json:"auth_index"`
	Provider  string `json:"provider"`
}

type oneHubModelProbeResult struct {
	OK            bool                     `json:"ok"`
	Model         string                   `json:"model"`
	Provider      string                   `json:"provider,omitempty"`
	Source        string                   `json:"source,omitempty"`
	ResponseModel string                   `json:"response_model,omitempty"`
	LatencyMs     int64                    `json:"latency_ms"`
	Status        int                      `json:"status,omitempty"`
	Error         string                   `json:"error,omitempty"`
	Reply         string                   `json:"reply,omitempty"`
	InputTokens   int64                    `json:"input_tokens,omitempty"`
	OutputTokens  int64                    `json:"output_tokens,omitempty"`
	Blocked       bool                     `json:"blocked,omitempty"`
	Alert         *onehubkeys.AccountAlert `json:"alert,omitempty"`
}

type oneHubHealthScanState struct {
	mu          sync.Mutex
	running     bool
	total       int
	completed   int
	healthy     int
	unhealthy   int
	blocked     int
	startedAt   time.Time
	finishedAt  time.Time
	cancel      context.CancelFunc
	schedStopCh chan struct{}
}

type oneHubProbeJob struct {
	provider  string
	model     string
	authIndex string
}

func (s *Server) resolveProbeCredential(model, authIndex, providerHint string) (authID, resolvedIndex, provider string, notFound bool) {
	if s.handlers == nil || s.handlers.AuthManager == nil {
		return "", "", strings.TrimSpace(providerHint), false
	}
	auths := s.handlers.AuthManager.List()
	authIndex = strings.TrimSpace(authIndex)
	providerHint = strings.TrimSpace(providerHint)

	if authIndex != "" {
		for _, a := range auths {
			if a != nil && a.EnsureIndex() == authIndex {
				return a.ID, authIndex, onehubopt.AuthProviderKey(a), false
			}
		}
		return "", "", "", true
	}

	reg := registry.GetGlobalRegistry()
	baseModel := strings.TrimSpace(model)
	if idx := strings.IndexByte(baseModel, '('); idx > 0 && strings.HasSuffix(baseModel, ")") {
		baseModel = strings.TrimSpace(baseModel[:idx])
	}

	for _, a := range auths {
		if a == nil || a.Disabled || a.Unavailable {
			continue
		}
		prov := onehubopt.AuthProviderKey(a)
		if providerHint != "" && !strings.EqualFold(prov, providerHint) && !strings.EqualFold(a.Provider, providerHint) && !strings.EqualFold("openai-compatible-"+providerHint, a.Provider) {
			continue
		}
		for _, m := range reg.GetModelsForClient(a.ID) {
			if m == nil {
				continue
			}
			if strings.EqualFold(m.ID, baseModel) || (a.Prefix != "" && strings.EqualFold(a.Prefix+"/"+m.ID, baseModel)) {
				if providerHint != "" {
					return a.ID, a.EnsureIndex(), prov, false
				}
				return "", a.EnsureIndex(), prov, false
			}
		}
	}
	return "", "", providerHint, false
}

func (s *Server) probeOneHubModel(parentCtx context.Context, ginCtx *gin.Context, model, authIndex, providerHint string) (oneHubModelProbeResult, int) {
	authID, resolvedIdx, provider, notFound := s.resolveProbeCredential(model, authIndex, providerHint)
	if notFound {
		return oneHubModelProbeResult{OK: false, Model: model, Error: "credential not found for auth_index"}, http.StatusNotFound
	}

	doc := ojson.NewDocString(`{"model":"","messages":[{"role":"user","content":""}],"stream":false}`)
	_ = doc.Set("model", model)
	_ = doc.Set("messages.0.content", oneHubModelTestPrompt)
	_ = doc.Set("max_tokens", oneHubModelTestMaxTokens)
	payload := doc.Bytes()

	if parentCtx == nil {
		parentCtx = context.Background()
	}
	probeCtx, probeCancel := context.WithTimeout(parentCtx, oneHubProbeTimeout)
	defer probeCancel()

	h := openai.NewOpenAIAPIHandler(s.handlers)
	cliCtx, cliCancel := h.GetContextWithCancel(h, ginCtx, probeCtx)
	if authID != "" {
		cliCtx = handlers.WithPinnedAuthID(cliCtx, authID)
	}

	started := time.Now()
	resp, _, errMsg := h.ExecuteWithAuthManager(cliCtx, h.HandlerType(), model, payload, "")
	latency := time.Since(started).Milliseconds()

	optCfg := onehubopt.Default().Config()
	store := onehubkeys.Default()

	if errMsg != nil {
		cliCancel(errMsg.Error)
		status := errMsg.StatusCode
		if status == 0 {
			status = http.StatusBadGateway
		}
		message := "request failed"
		if errMsg.Error != nil {
			message = errMsg.Error.Error()
		}
		alert := onehubkeys.ParseAccountAlert(message)
		if alert == nil && resolvedIdx != "" {
			alert = store.AlertFor(resolvedIdx)
		}
		for _, path := range []string{"error.message", "message", "error"} {
			if v := ojson.Get(message, path); v.Exists() && v.Type == ojson.String && strings.TrimSpace(v.String()) != "" {
				message = strings.TrimSpace(v.String())
				break
			}
		}
		if len(message) > 600 {
			message = message[:600] + "…"
		}

		blocked := false
		if provider != "" {
			rec := store.RecordModelProbe(
				provider, model, resolvedIdx,
				false, status, latency, message, "",
				optCfg.HealthCheck.AutoRemoveUnhealthy,
				optCfg.HealthCheck.FailureThreshold,
			)
			blocked = rec.Blocked
		}
		return oneHubModelProbeResult{
			OK:        false,
			Model:     model,
			Provider:  provider,
			Source:    resolvedIdx,
			LatencyMs: latency,
			Status:    status,
			Error:     message,
			Blocked:   blocked,
			Alert:     alert,
		}, http.StatusOK
	}
	cliCancel()

	reply := strings.TrimSpace(ojson.GetBytes(resp, "choices.0.message.content").String())
	if len([]rune(reply)) > 200 {
		reply = string([]rune(reply)[:200]) + "…"
	}
	if provider != "" {
		store.RecordModelProbe(
			provider, model, resolvedIdx,
			true, http.StatusOK, latency, "", reply,
			optCfg.HealthCheck.AutoRemoveUnhealthy,
			optCfg.HealthCheck.FailureThreshold,
		)
	}
	return oneHubModelProbeResult{
		OK:            true,
		Model:         model,
		Provider:      provider,
		Source:        resolvedIdx,
		ResponseModel: ojson.GetBytes(resp, "model").String(),
		LatencyMs:     latency,
		Status:        http.StatusOK,
		Reply:         reply,
		InputTokens:   ojson.GetBytes(resp, "usage.prompt_tokens").Int(),
		OutputTokens:  ojson.GetBytes(resp, "usage.completion_tokens").Int(),
	}, http.StatusOK
}

// oneHubTestModel tests one model (optionally pinned to auth_index or provider) and persists its health.
func (s *Server) oneHubTestModel(c *gin.Context) {
	var req oneHubModelTestRequest
	if errBind := c.ShouldBindJSON(&req); errBind != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "model is required"})
		return
	}
	if s.handlers == nil || s.handlers.AuthManager == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth manager unavailable"})
		return
	}

	res, httpCode := s.probeOneHubModel(c.Request.Context(), c, model, req.AuthIndex, req.Provider)
	if httpCode != http.StatusOK {
		c.JSON(httpCode, gin.H{"error": res.Error})
		return
	}
	c.JSON(http.StatusOK, res)
}

func (s *Server) collectOneHubProbeJobs(providerFilter string, chatOnly bool) []oneHubProbeJob {
	if s.handlers == nil || s.handlers.AuthManager == nil {
		return nil
	}
	reg := registry.GetGlobalRegistry()
	type key struct{ provider, model string }
	seen := map[key]struct{}{}
	var jobs []oneHubProbeJob

	for _, a := range s.handlers.AuthManager.List() {
		if a == nil || a.Disabled || a.Unavailable || a.Status == coreauth.StatusDisabled {
			continue
		}
		prov := onehubopt.AuthProviderKey(a)
		if prov == "" {
			prov = strings.ToLower(strings.TrimSpace(a.Provider))
		}
		if providerFilter != "" && !strings.EqualFold(prov, providerFilter) && !strings.EqualFold(a.Provider, providerFilter) {
			continue
		}
		idx := a.EnsureIndex()
		for _, m := range reg.GetModelsForClient(a.ID) {
			if m == nil {
				continue
			}
			modelID := strings.TrimSpace(m.ID)
			if modelID == "" {
				continue
			}
			if chatOnly && !onehubopt.IsChatModelID(modelID) {
				continue
			}
			if a.Prefix != "" && !strings.HasPrefix(strings.ToLower(modelID), strings.ToLower(a.Prefix)+"/") {
				modelID = a.Prefix + "/" + modelID
			}
			k := key{provider: strings.ToLower(prov), model: strings.ToLower(modelID)}
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = struct{}{}
			jobs = append(jobs, oneHubProbeJob{
				provider:  prov,
				model:     modelID,
				authIndex: idx,
			})
		}
	}
	sort.Slice(jobs, func(i, j int) bool {
		if jobs[i].provider != jobs[j].provider {
			return jobs[i].provider < jobs[j].provider
		}
		return jobs[i].model < jobs[j].model
	})
	return jobs
}

func (s *Server) executeOneHubHealthScan(ctx context.Context, jobs []oneHubProbeJob, concurrency int, syncCombos bool) {
	if concurrency <= 0 {
		concurrency = 3
	}
	if concurrency > 8 {
		concurrency = 8
	}

	queue := make(chan oneHubProbeJob, len(jobs))
	for _, j := range jobs {
		queue <- j
	}
	close(queue)

	var wg sync.WaitGroup
	workers := concurrency
	if len(jobs) < workers {
		workers = len(jobs)
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range queue {
				if ctx.Err() != nil {
					return
				}
				res, _ := s.probeOneHubModel(ctx, nil, job.model, job.authIndex, job.provider)
				s.healthScan.mu.Lock()
				s.healthScan.completed++
				if res.OK {
					s.healthScan.healthy++
				} else {
					s.healthScan.unhealthy++
					if res.Blocked {
						s.healthScan.blocked++
					}
				}
				s.healthScan.mu.Unlock()
			}
		}()
	}
	wg.Wait()

	optCfg := onehubopt.Default().Config()
	if (syncCombos || (optCfg.HealthCheck.AutoSyncCombos && optCfg.AutoCombo.Enabled)) && s.handlers != nil && s.handlers.AuthManager != nil {
		var override *onehubopt.AutoComboConfig
		if syncCombos && !optCfg.AutoCombo.Enabled {
			ac := optCfg.AutoCombo
			ac.Enabled = true
			override = &ac
		}
		if _, _, errSync := onehubopt.Default().SyncAutoCombos(s.handlers.AuthManager, override); errSync != nil {
			log.WithError(errSync).Warn("onehub health scan: failed to sync auto-combos")
		}
	}

	s.healthScan.mu.Lock()
	s.healthScan.running = false
	s.healthScan.finishedAt = time.Now().UTC()
	s.healthScan.cancel = nil
	s.healthScan.mu.Unlock()
}

func (s *Server) buildOneHubHealthPayload() gin.H {
	entries := onehubkeys.Default().ModelHealthList()
	totalHealthy := 0
	totalUnhealthy := 0
	totalBlocked := 0
	for _, e := range entries {
		if e.Blocked {
			totalBlocked++
		}
		if e.OK && !e.Blocked {
			totalHealthy++
		} else {
			totalUnhealthy++
		}
	}

	s.healthScan.mu.Lock()
	running := s.healthScan.running
	scanTotal := s.healthScan.total
	scanCompleted := s.healthScan.completed
	scanHealthy := s.healthScan.healthy
	scanUnhealthy := s.healthScan.unhealthy
	scanBlocked := s.healthScan.blocked
	startedAt := ""
	if !s.healthScan.startedAt.IsZero() {
		startedAt = s.healthScan.startedAt.UTC().Format(time.RFC3339)
	}
	finishedAt := ""
	if !s.healthScan.finishedAt.IsZero() {
		finishedAt = s.healthScan.finishedAt.UTC().Format(time.RFC3339)
	}
	s.healthScan.mu.Unlock()

	return gin.H{
		"running":         running,
		"scan_total":      scanTotal,
		"scan_completed":  scanCompleted,
		"scan_healthy":    scanHealthy,
		"scan_unhealthy":  scanUnhealthy,
		"scan_blocked":    scanBlocked,
		"started_at":      startedAt,
		"finished_at":     finishedAt,
		"total_healthy":   totalHealthy,
		"total_unhealthy": totalUnhealthy,
		"total_blocked":   totalBlocked,
		"entries":         entries,
	}
}

// oneHubGetModelsHealth returns current model health state and live scan progress.
func (s *Server) oneHubGetModelsHealth(c *gin.Context) {
	c.JSON(http.StatusOK, s.buildOneHubHealthPayload())
}

type oneHubScanRequest struct {
	Provider   string `json:"provider"`
	ChatOnly   *bool  `json:"chat_only"`
	Async      *bool  `json:"async"`
	SyncCombos bool   `json:"sync_combos"`
}

// oneHubScanModelsHealth triggers an active health check across models and auto-excludes unreachable ones.
func (s *Server) oneHubScanModelsHealth(c *gin.Context) {
	var req oneHubScanRequest
	_ = c.ShouldBindJSON(&req)

	optCfg := onehubopt.Default().Config()
	chatOnly := optCfg.HealthCheck.ChatOnly
	if req.ChatOnly != nil {
		chatOnly = *req.ChatOnly
	}

	s.healthScan.mu.Lock()
	if s.healthScan.running {
		s.healthScan.mu.Unlock()
		c.JSON(http.StatusOK, s.buildOneHubHealthPayload())
		return
	}

	jobs := s.collectOneHubProbeJobs(strings.TrimSpace(req.Provider), chatOnly)
	if len(jobs) == 0 {
		s.healthScan.finishedAt = time.Now().UTC()
		s.healthScan.mu.Unlock()
		c.JSON(http.StatusOK, s.buildOneHubHealthPayload())
		return
	}

	scanCtx, cancel := context.WithCancel(context.Background())
	s.healthScan.running = true
	s.healthScan.total = len(jobs)
	s.healthScan.completed = 0
	s.healthScan.healthy = 0
	s.healthScan.unhealthy = 0
	s.healthScan.blocked = 0
	s.healthScan.startedAt = time.Now().UTC()
	s.healthScan.cancel = cancel
	s.healthScan.mu.Unlock()

	runAsync := len(jobs) > 6
	if req.Async != nil {
		runAsync = *req.Async
	}

	if runAsync {
		go s.executeOneHubHealthScan(scanCtx, jobs, optCfg.HealthCheck.Concurrency, req.SyncCombos)
		c.JSON(http.StatusOK, s.buildOneHubHealthPayload())
		return
	}

	s.executeOneHubHealthScan(scanCtx, jobs, optCfg.HealthCheck.Concurrency, req.SyncCombos)
	c.JSON(http.StatusOK, s.buildOneHubHealthPayload())
}

// oneHubStopModelsHealthScan cancels a running background health scan.
func (s *Server) oneHubStopModelsHealthScan(c *gin.Context) {
	s.healthScan.mu.Lock()
	cancel := s.healthScan.cancel
	s.healthScan.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.JSON(http.StatusOK, s.buildOneHubHealthPayload())
}

type oneHubBlockModelRequest struct {
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	Blocked    bool   `json:"blocked"`
	UnblockAll bool   `json:"unblock_all"`
	ClearAll   bool   `json:"clear_all"`
}

// oneHubBlockModel manually hides/restores a model or clears health exclusions.
func (s *Server) oneHubBlockModel(c *gin.Context) {
	var req oneHubBlockModelRequest
	if errBind := c.ShouldBindJSON(&req); errBind != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	store := onehubkeys.Default()
	switch {
	case req.ClearAll:
		if err := store.ClearModelHealth(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	case req.UnblockAll:
		store.UnblockAllModels()
	default:
		if strings.TrimSpace(req.Model) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "model is required"})
			return
		}
		store.SetModelBlocked(req.Provider, req.Model, req.Blocked)
	}

	if onehubopt.Default().Config().AutoCombo.Enabled && s.handlers != nil && s.handlers.AuthManager != nil {
		_, _, _ = onehubopt.Default().SyncAutoCombos(s.handlers.AuthManager, nil)
	}
	c.JSON(http.StatusOK, s.buildOneHubHealthPayload())
}

func (s *Server) startOneHubHealthScheduler() {
	s.healthScan.mu.Lock()
	if s.healthScan.schedStopCh != nil {
		s.healthScan.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	s.healthScan.schedStopCh = stopCh
	s.healthScan.mu.Unlock()

	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				cfg := onehubopt.Default().Config().HealthCheck
				if !cfg.Enabled {
					continue
				}
				interval := time.Duration(cfg.IntervalMinutes) * time.Minute
				if interval < 5*time.Minute {
					interval = 5 * time.Minute
				}
				s.healthScan.mu.Lock()
				busy := s.healthScan.running
				lastAt := s.healthScan.finishedAt
				if s.healthScan.startedAt.After(lastAt) {
					lastAt = s.healthScan.startedAt
				}
				due := !busy && (lastAt.IsZero() || time.Since(lastAt) >= interval)
				if !due {
					s.healthScan.mu.Unlock()
					continue
				}
				jobs := s.collectOneHubProbeJobs("", cfg.ChatOnly)
				if len(jobs) == 0 {
					s.healthScan.finishedAt = time.Now().UTC()
					s.healthScan.mu.Unlock()
					continue
				}
				scanCtx, cancel := context.WithCancel(context.Background())
				s.healthScan.running = true
				s.healthScan.total = len(jobs)
				s.healthScan.completed = 0
				s.healthScan.healthy = 0
				s.healthScan.unhealthy = 0
				s.healthScan.blocked = 0
				s.healthScan.startedAt = time.Now().UTC()
				s.healthScan.cancel = cancel
				s.healthScan.mu.Unlock()

				s.executeOneHubHealthScan(scanCtx, jobs, cfg.Concurrency, false)
			}
		}
	}()
}

func (s *Server) stopOneHubHealthScheduler() {
	s.healthScan.mu.Lock()
	stopCh := s.healthScan.schedStopCh
	s.healthScan.schedStopCh = nil
	cancel := s.healthScan.cancel
	s.healthScan.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if stopCh != nil {
		close(stopCh)
	}
}

func (s *Server) activeProvidersByModel() map[string][]string {
	out := map[string][]string{}
	if s == nil || s.handlers == nil || s.handlers.AuthManager == nil {
		return out
	}
	reg := registry.GetGlobalRegistry()
	for _, a := range s.handlers.AuthManager.List() {
		if a == nil || a.Disabled || a.Unavailable {
			continue
		}
		prov := onehubopt.AuthProviderKey(a)
		if prov == "" {
			prov = strings.ToLower(strings.TrimSpace(a.Provider))
		}
		for _, m := range reg.GetModelsForClient(a.ID) {
			if m == nil || strings.TrimSpace(m.ID) == "" {
				continue
			}
			idLower := strings.ToLower(strings.TrimSpace(m.ID))
			out[idLower] = appendUniqueString(out[idLower], prov)
			if a.Prefix != "" {
				prefLower := strings.ToLower(a.Prefix + "/" + strings.TrimSpace(m.ID))
				out[prefLower] = appendUniqueString(out[prefLower], prov)
			}
		}
	}
	return out
}

func appendUniqueString(list []string, val string) []string {
	for _, existing := range list {
		if strings.EqualFold(existing, val) {
			return list
		}
	}
	return append(list, val)
}

// transformOneHubModelList filters globally blocked/unreachable models out of /v1/models and
// /v1beta/models responses and injects enabled ONEhub Combos into OpenAI & Claude model lists.
func (s *Server) transformOneHubModelList(sourceFormat string, body []byte) []byte {
	if len(body) == 0 || !ojson.ValidBytes(body) {
		return body
	}
	optCfg := onehubopt.Default().Config()
	store := onehubkeys.Default()
	filterUnhealthy := optCfg.HealthCheck.AutoRemoveUnhealthy && store != nil

	var enabledCombos []onehubopt.ModelCombo
	seenComboNames := map[string]struct{}{}
	for _, cb := range optCfg.Combos {
		if cb.Enabled && len(cb.Models) > 0 {
			enabledCombos = append(enabledCombos, cb)
			seenComboNames[strings.ToLower(cb.Name)] = struct{}{}
		}
	}
	if len(enabledCombos) > 0 || optCfg.AutoCombo.Enabled {
		for _, builtin := range onehubopt.BuiltInAutoComboNames(optCfg.AutoCombo.Prefix) {
			if _, ok := seenComboNames[strings.ToLower(builtin)]; !ok {
				enabledCombos = append(enabledCombos, onehubopt.ModelCombo{
					Name:          builtin,
					Enabled:       true,
					AutoGenerated: true,
				})
				seenComboNames[strings.ToLower(builtin)] = struct{}{}
			}
		}
	}
	if !filterUnhealthy && len(enabledCombos) == 0 {
		return body
	}

	var rawMap map[string]any
	if errDec := json.Unmarshal(body, &rawMap); errDec != nil || rawMap == nil {
		return body
	}

	var activeProvMap map[string][]string
	if filterUnhealthy {
		activeProvMap = s.activeProvidersByModel()
	}

	isBlocked := func(id string) bool {
		if !filterUnhealthy {
			return false
		}
		cleanID := strings.TrimPrefix(strings.TrimSpace(id), "models/")
		if cleanID == "" {
			return false
		}
		lowerID := strings.ToLower(cleanID)
		for _, bad := range []string{"prompt-guard", "safeguard", "nemoguard", "gliner", "allam-2"} {
			if strings.Contains(lowerID, bad) {
				return true
			}
		}
		return store.IsModelGloballyBlocked(cleanID, activeProvMap[lowerID])
	}

	changed := false

	// Filter "data" array (OpenAI /v1/models and Claude /v1/models) and inject enabled Combos.
	if dataRaw, ok := rawMap["data"].([]any); ok {
		kept := make([]any, 0, len(dataRaw)+len(enabledCombos))
		seenIDs := map[string]struct{}{}
		for _, item := range dataRaw {
			m, okMap := item.(map[string]any)
			if !okMap {
				kept = append(kept, item)
				continue
			}
			id, _ := m["id"].(string)
			if id != "" && isBlocked(id) {
				changed = true
				continue
			}
			if id != "" {
				seenIDs[strings.ToLower(id)] = struct{}{}
			}
			kept = append(kept, item)
		}

		for _, cb := range enabledCombos {
			if _, exists := seenIDs[strings.ToLower(cb.Name)]; exists {
				continue
			}
			seenIDs[strings.ToLower(cb.Name)] = struct{}{}
			if strings.EqualFold(sourceFormat, "claude") {
				kept = append(kept, map[string]any{
					"id":           cb.Name,
					"type":         "model",
					"display_name": "ONEhub Combo · " + cb.Name,
					"created_at":   "2026-01-01T00:00:00Z",
				})
			} else {
				kept = append(kept, map[string]any{
					"id":       cb.Name,
					"object":   "model",
					"created":  int64(1735689600),
					"owned_by": "onehub-combo",
				})
			}
			changed = true
		}
		rawMap["data"] = kept
	}

	// Filter "models" array (Gemini /v1beta/models and Codex /v1/models?client_version=...).
	if modelsRaw, ok := rawMap["models"].([]any); ok && filterUnhealthy {
		kept := make([]any, 0, len(modelsRaw))
		for _, item := range modelsRaw {
			m, okMap := item.(map[string]any)
			if !okMap {
				kept = append(kept, item)
				continue
			}
			id, _ := m["name"].(string)
			if id == "" {
				id, _ = m["slug"].(string)
			}
			if id == "" {
				id, _ = m["id"].(string)
			}
			if id != "" && isBlocked(id) {
				changed = true
				continue
			}
			kept = append(kept, item)
		}
		rawMap["models"] = kept
	}

	if !changed {
		return body
	}
	encoded, errEnc := json.Marshal(rawMap)
	if errEnc != nil {
		return body
	}
	return encoded
}

// withOneHubMultiProviderFailover wraps chat/messages/responses route handlers so multi-provider
// Combos (and inline modelA|modelB expressions) automatically roll over across providers when
// an upstream candidate returns an error before streaming commits.
func (s *Server) withOneHubMultiProviderFailover(handler gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		rawPlan, exists := c.Get(onehubopt.ComboPlanContextKey)
		if !exists {
			handler(c)
			return
		}
		plan, ok := rawPlan.(*onehubopt.ComboAttemptPlan)
		if !ok || plan == nil || len(plan.Candidates) == 0 {
			handler(c)
			return
		}

		origWriter := c.Writer
		optCfg := onehubopt.Default().Config()
		store := onehubkeys.Default()
		var manager *coreauth.Manager
		if s.handlers != nil {
			manager = s.handlers.AuthManager
		}

		for idx, cand := range plan.Candidates {
			attemptBody, errSet := ojson.SetBytes(plan.BaseBody, "model", cand.Model)
			if errSet != nil {
				attemptBody = plan.BaseBody
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(attemptBody))
			c.Request.ContentLength = int64(len(attemptBody))

			onehubopt.ApplyTargetAuthScope(c, manager, store, optCfg.HealthCheck.AutoRemoveUnhealthy, cand, nil)
			c.Header("X-ONEhub-Resolved-Model", cand.Model)
			if cand.Provider != "" {
				c.Header("X-ONEhub-Resolved-Provider", cand.Provider)
			}
			if len(plan.Candidates) > 1 {
				c.Header("X-ONEhub-Combo-Attempts", strconv.Itoa(idx+1))
			}

			fw := newPreCommitFailoverWriter(origWriter)
			c.Writer = fw
			handler(c)

			errBytes := fw.errBuf.Bytes()
			if !fw.committed && isModelSpecificError(fw.status, errBytes) {
				prov := cand.Provider
				if prov == "" {
					prov = extractFailedProviderFromError(errBytes)
				}
				if prov != "" {
					threshold := optCfg.HealthCheck.FailureThreshold
					if isImmediateQuarantineError(fw.status, errBytes) {
						threshold = 1
					}
					store.RecordModelProbe(
						prov, cand.Model, cand.AuthIndex,
						false, fw.status, 0, extractShortErr(errBytes), "",
						true,
						threshold,
					)
				}
			}

			isLast := idx == len(plan.Candidates)-1
			clientCanceled := c.Request.Context().Err() != nil
			if fw.committed || isLast || clientCanceled || !shouldRetryComboAttempt(fw.status, errBytes) {
				c.Writer = origWriter
				if !fw.committed {
					fw.flushBufferedToOrigin()
				}
				return
			}

			// Candidate failed before committing 200 OK bytes: record fallback and roll to next provider/model.
			store.RecordOptimizerEvent(false, 0, false, 0, true, false)
			c.Writer = origWriter
			delete(c.Keys, "API_RESPONSE")
			delete(c.Keys, "API_RESPONSE_TIMESTAMP")
		}
	}
}

func shouldRetryComboAttempt(status int, body []byte) bool {
	if status == 0 || (status >= 200 && status < 400) {
		return false
	}
	switch status {
	case http.StatusUnauthorized,
		http.StatusPaymentRequired,
		http.StatusForbidden,
		http.StatusNotFound,
		http.StatusRequestTimeout,
		http.StatusConflict,
		http.StatusRequestEntityTooLarge,
		http.StatusUnprocessableEntity,
		http.StatusTooManyRequests:
		return true
	}
	if status >= 500 {
		return true
	}
	if status == http.StatusBadRequest {
		lower := strings.ToLower(string(body))
		for _, hint := range []string{"model_not_found", "unknown provider", "does not exist", "not found", "not supported", "unsupported", "quota", "credit", "overloaded"} {
			if strings.Contains(lower, hint) {
				return true
			}
		}
	}
	return false
}

func isModelSpecificError(status int, body []byte) bool {
	if status == http.StatusNotFound || status == http.StatusPaymentRequired {
		return true
	}
	lower := strings.ToLower(string(body))
	for _, needle := range []string{
		"model_not_found",
		"does not exist",
		"unknown provider",
		"decommissioned",
		"last upstream error: 402",
		"requires more credits",
		"insufficient_quota",
		"credit balance is too low",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func isImmediateQuarantineError(status int, body []byte) bool {
	if status == http.StatusNotFound || status == http.StatusPaymentRequired {
		return true
	}
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "last upstream error: 402") ||
		strings.Contains(lower, "requires more credits") ||
		strings.Contains(lower, "model_not_found") ||
		strings.Contains(lower, "decommissioned")
}

// extractFailedProviderFromError parses "providers=openai-compatible-openrouter-free" from 503 auth_unavailable bodies.
func extractFailedProviderFromError(body []byte) string {
	s := string(body)
	const key = "providers="
	idx := strings.Index(s, key)
	if idx < 0 {
		return ""
	}
	rest := s[idx+len(key):]
	end := strings.IndexAny(rest, ",;)\" \n\r")
	if end > 0 {
		rest = rest[:end]
	}
	prov := strings.ToLower(strings.TrimSpace(rest))
	prov = strings.TrimPrefix(prov, "openai-compatible-")
	if strings.Contains(prov, "+") || prov == "none" {
		return ""
	}
	return prov
}

func extractShortErr(body []byte) string {
	s := strings.TrimSpace(string(body))
	for _, p := range []string{"error.message", "message", "error"} {
		if v := ojson.Get(s, p); v.Exists() && v.Type == ojson.String && strings.TrimSpace(v.String()) != "" {
			s = strings.TrimSpace(v.String())
			break
		}
	}
	if len(s) > 240 {
		s = s[:240] + "…"
	}
	return s
}

// tryServeOneHubVirtualModelDetail answers GET /v1/models/:model directly for enabled Combos and
// built-in auto-* virtual models (auto-strong, auto-smart, auto-roll, auto-balanced, auto-fast)
// so Claude Code / IDEs validating a selected virtual model always receive 200 OK.
func (s *Server) tryServeOneHubVirtualModelDetail(c *gin.Context, rawID string) bool {
	modelID := strings.TrimSpace(strings.TrimPrefix(rawID, "/"))
	if modelID == "" || strings.Contains(modelID, "/") {
		return false
	}
	optCfg := onehubopt.Default().Config()
	matchedName := ""
	for _, cb := range optCfg.Combos {
		if cb.Enabled && len(cb.Models) > 0 && strings.EqualFold(cb.Name, modelID) {
			matchedName = cb.Name
			break
		}
	}
	if matchedName == "" && onehubopt.IsBuiltInAutoComboName(modelID, optCfg.AutoCombo.Prefix) {
		hasBackedModels := len(optCfg.Combos) > 0
		if !hasBackedModels && s != nil && s.handlers != nil && s.handlers.AuthManager != nil {
			hasBackedModels = len(onehubopt.CollectWorkingCandidates(s.handlers.AuthManager, onehubkeys.Default(), false)) > 0
		}
		if hasBackedModels {
			matchedName = strings.ToLower(modelID)
		}
	}
	if matchedName == "" {
		return false
	}
	if isAnthropicModelsRequest(c) {
		c.JSON(http.StatusOK, gin.H{
			"id":           matchedName,
			"type":         "model",
			"display_name": "ONEhub Combo · " + matchedName,
			"created_at":   "2026-01-01T00:00:00Z",
		})
	} else {
		c.JSON(http.StatusOK, gin.H{
			"id":       matchedName,
			"object":   "model",
			"created":  int64(1735689600),
			"owned_by": "onehub-combo",
		})
	}
	return true
}

type preCommitFailoverWriter struct {
	gin.ResponseWriter
	hdr       http.Header
	status    int
	committed bool
	errBuf    bytes.Buffer
}

func newPreCommitFailoverWriter(orig gin.ResponseWriter) *preCommitFailoverWriter {
	hdr := make(http.Header, len(orig.Header()))
	for k, v := range orig.Header() {
		hdr[k] = append([]string(nil), v...)
	}
	return &preCommitFailoverWriter{
		ResponseWriter: orig,
		hdr:            hdr,
	}
}

func (w *preCommitFailoverWriter) Header() http.Header {
	if w.committed {
		return w.ResponseWriter.Header()
	}
	return w.hdr
}

func (w *preCommitFailoverWriter) commit() {
	if w.committed {
		return
	}
	w.committed = true
	dst := w.ResponseWriter.Header()
	for k := range dst {
		delete(dst, k)
	}
	for k, v := range w.hdr {
		dst[k] = append([]string(nil), v...)
	}
	code := w.status
	if code == 0 {
		code = http.StatusOK
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *preCommitFailoverWriter) WriteHeader(code int) {
	if w.committed {
		return
	}
	w.status = code
	if code > 0 && code < 400 {
		w.commit()
	}
}

func (w *preCommitFailoverWriter) WriteHeaderNow() {
	if w.committed {
		w.ResponseWriter.WriteHeaderNow()
		return
	}
	if w.status > 0 && w.status < 400 {
		w.commit()
		w.ResponseWriter.WriteHeaderNow()
	}
}

func (w *preCommitFailoverWriter) Write(p []byte) (int, error) {
	if !w.committed {
		if w.status == 0 {
			w.status = http.StatusOK
		}
		if w.status < 400 {
			w.commit()
		} else {
			if w.errBuf.Len() < 512*1024 {
				_, _ = w.errBuf.Write(p)
			}
			return len(p), nil
		}
	}
	return w.ResponseWriter.Write(p)
}

func (w *preCommitFailoverWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *preCommitFailoverWriter) Flush() {
	if w.committed {
		w.ResponseWriter.Flush()
	}
}

func (w *preCommitFailoverWriter) Status() int {
	if w.committed {
		return w.ResponseWriter.Status()
	}
	if w.status != 0 {
		return w.status
	}
	return http.StatusOK
}

func (w *preCommitFailoverWriter) Written() bool {
	return w.committed || w.errBuf.Len() > 0
}

func (w *preCommitFailoverWriter) Size() int {
	if w.committed {
		return w.ResponseWriter.Size()
	}
	return w.errBuf.Len()
}

func isUpstreamTokenLimit413Body(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	lower := strings.ToLower(string(body))
	for _, needle := range []string{"tokens per minute", "itpm", "tpm", "\"type\":\"tokens\"", "\"type\": \"tokens\"", "request too large for model"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func (w *preCommitFailoverWriter) flushBufferedToOrigin() {
	if w.committed {
		return
	}
	// Translate unrecovered upstream TPM/ITPM 413 responses (e.g. Groq token-per-minute caps)
	// to 429 Too Many Requests at the client boundary so Claude Code displays the true token-limit
	// message instead of its hardcoded "Request too large (max 32MB) Accumulated images" banner.
	if w.status == http.StatusRequestEntityTooLarge && isUpstreamTokenLimit413Body(w.errBuf.Bytes()) {
		w.status = http.StatusTooManyRequests
	}
	w.commit()
	if w.errBuf.Len() > 0 {
		_, _ = w.ResponseWriter.Write(w.errBuf.Bytes())
	}
}
