package onehubopt

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

// Gin context keys shared between onehubopt Middleware and Server multi-provider failover.
const (
	ComboPlanContextKey       = "onehub.combo_plan"
	GinPinnedAuthIDKey        = "onehub.pinned_auth_id"
	GinExcludedAuthIDsKey     = "onehub.excluded_auth_ids"
	MaxInlineComboCandidates  = 12
	MaxMultiProviderFailovers = 10
)

// ComboAttemptPlan holds the ordered multi-provider candidate list and prepared request body
// so the route handler wrapper can fail over seamlessly across providers on upstream errors.
type ComboAttemptPlan struct {
	ComboName  string
	Strategy   string
	Candidates []ComboTarget
	BaseBody   []byte
}

// ModelAvailability checks whether at least one active credential can serve model right now.
type ModelAvailability func(model string) bool

// TargetAvailability checks whether a specific ComboTarget (model + optional provider/auth_index) is healthy.
type TargetAvailability func(target ComboTarget) bool

// ResolveTierRoute maps Claude Code tier model names (fable/opus/sonnet/haiku) or unserved
// models to user-configured target models or Combos when TierRouting is enabled.
func (e *Engine) ResolveTierRoute(requestedModel string, isAvailable ModelAvailability) (string, string, bool) {
	cfg := e.Config().TierRouting
	if !cfg.Enabled {
		return requestedModel, "", false
	}
	trimmed := strings.TrimSpace(requestedModel)
	if trimmed == "" {
		return requestedModel, "", false
	}
	base, suffix := splitModelSuffix(trimmed)
	lower := strings.ToLower(base)

	applySuffix := func(target string) string {
		if suffix != "" && !strings.Contains(target, "(") {
			return target + suffix
		}
		return target
	}

	if strings.Contains(lower, "claude") {
		switch {
		case strings.Contains(lower, "fable") && cfg.Fable != "":
			return applySuffix(cfg.Fable), "fable", true
		case strings.Contains(lower, "opus") && cfg.Opus != "":
			return applySuffix(cfg.Opus), "opus", true
		case strings.Contains(lower, "sonnet") && cfg.Sonnet != "":
			return applySuffix(cfg.Sonnet), "sonnet", true
		case strings.Contains(lower, "haiku") && cfg.Haiku != "":
			return applySuffix(cfg.Haiku), "haiku", true
		}
	}

	if cfg.Default != "" && !strings.EqualFold(base, cfg.Default) {
		if isAvailable != nil && !isAvailable(base) {
			return applySuffix(cfg.Default), "default", true
		}
	}
	return requestedModel, "", false
}

func splitModelSuffix(model string) (string, string) {
	idx := strings.IndexByte(model, '(')
	if idx > 0 && strings.HasSuffix(model, ")") {
		return strings.TrimSpace(model[:idx]), model[idx:]
	}
	return model, ""
}

// parseInlineMultiProviderTargets parses ad-hoc multi-provider model strings such as
// "claude-sonnet-4|nim-deepseek-r1|groq-llama-70b" or "deepseek-r1@nvidia-nim,deepseek-r1@openrouter".
func parseInlineMultiProviderTargets(raw string) ([]ComboTarget, bool) {
	if !strings.ContainsAny(raw, "|,") {
		return nil, false
	}
	sep := "|"
	if !strings.Contains(raw, "|") {
		sep = ","
	}
	parts := strings.Split(raw, sep)
	out := make([]ComboTarget, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		model := p
		provider := ""
		if at := strings.LastIndexByte(p, '@'); at > 0 && at < len(p)-1 {
			model = strings.TrimSpace(p[:at])
			provider = strings.TrimSpace(p[at+1:])
		}
		if model == "" {
			continue
		}
		out = append(out, ComboTarget{
			Model:    model,
			Provider: provider,
			Tier:     "subscription",
			Weight:   1,
		})
		if len(out) >= MaxInlineComboCandidates {
			break
		}
	}
	if len(out) < 2 {
		return nil, false
	}
	return out, true
}

// ResolveComboPlan resolves an enabled Combo or inline multi-provider model expression into
// an ordered candidate list (healthy targets first, remaining targets as tail backup).
func (e *Engine) ResolveComboPlan(requestedModel string, doc *ojson.Doc, isTargetAvail TargetAvailability) ([]ComboTarget, string, string, bool) {
	trimmed := strings.TrimSpace(requestedModel)
	if trimmed == "" {
		return nil, "", "", false
	}

	// Support inline multi-provider list ("modelA|modelB" or "modelA@prov1,modelB@prov2").
	if inlineTargets, ok := parseInlineMultiProviderTargets(trimmed); ok {
		ordered := orderComboTargets(inlineTargets, "fallback", 2500, doc, isTargetAvail, nil)
		return ordered.targets, "inline-multi", ordered.strategy, len(ordered.targets) > 0
	}

	cfg := e.Config()
	base, suffix := splitModelSuffix(trimmed)
	needle := strings.ToLower(base)
	if needle == "" || len(cfg.Combos) == 0 {
		return nil, "", "", false
	}
	var combo *ModelCombo
	for i := range cfg.Combos {
		if cfg.Combos[i].Enabled && strings.ToLower(cfg.Combos[i].Name) == needle {
			combo = &cfg.Combos[i]
			break
		}
	}
	if combo == nil || len(combo.Models) == 0 {
		return nil, "", "", false
	}

	seq := e.rrCounter(combo.Name)
	res := orderComboTargets(combo.Models, combo.Strategy, combo.ComplexityThresholdChars, doc, isTargetAvail, seq)
	out := make([]ComboTarget, len(res.targets))
	for i, t := range res.targets {
		cp := t
		if suffix != "" && !strings.Contains(cp.Model, "(") {
			cp.Model = cp.Model + suffix
		}
		out[i] = cp
	}
	return out, combo.Name, res.strategy, len(out) > 0
}

// ResolveComboPlanWithDynamic first checks saved Combos/inline expressions, and if requestedModel is
// a built-in auto-* combo name (auto-strong, auto-smart, auto-roll, auto-balanced, auto-fast) that is
// not yet in SQLite (e.g. fresh container or pruned tier), synthesizes it on the fly from live models.
func (e *Engine) ResolveComboPlanWithDynamic(
	requestedModel string,
	doc *ojson.Doc,
	manager *coreauth.Manager,
	store *onehubkeys.Store,
	isTargetAvail TargetAvailability,
) ([]ComboTarget, string, string, bool) {
	if targets, name, strat, ok := e.ResolveComboPlan(requestedModel, doc, isTargetAvail); ok && len(targets) > 0 {
		return targets, name, strat, true
	}
	cfg := e.Config()
	if !IsBuiltInAutoComboName(requestedModel, cfg.AutoCombo.Prefix) {
		return nil, "", "", false
	}

	base, suffix := splitModelSuffix(strings.TrimSpace(requestedModel))
	needle := strings.ToLower(base)

	// 1. Synthesize dynamically from live AuthManager + Registry when available.
	if manager != nil {
		autoCfg := cfg.AutoCombo
		autoCfg.CreateTierCombos = true
		synthCombos, _ := BuildAutoCombos(CollectWorkingCandidates(manager, store, false), autoCfg)
		for i := range synthCombos {
			if strings.ToLower(synthCombos[i].Name) == needle && len(synthCombos[i].Models) > 0 {
				seq := e.rrCounter(synthCombos[i].Name)
				res := orderComboTargets(synthCombos[i].Models, synthCombos[i].Strategy, synthCombos[i].ComplexityThresholdChars, doc, isTargetAvail, seq)
				out := make([]ComboTarget, len(res.targets))
				for idx, t := range res.targets {
					cp := t
					if suffix != "" && !strings.Contains(cp.Model, "(") {
						cp.Model += suffix
					}
					out[idx] = cp
				}
				return out, synthCombos[i].Name, res.strategy, len(out) > 0
			}
		}
	}

	// 2. Fallback to any existing saved auto-smart / auto-roll combo in cfg.Combos.
	prefix := cfg.AutoCombo.Prefix
	if prefix == "" {
		prefix = "auto"
	}
	for _, alt := range []string{prefix + "-smart", prefix + "-roll", prefix + "-balanced", prefix + "-fast"} {
		if targets, name, strat, ok := e.ResolveComboPlan(alt+suffix, doc, isTargetAvail); ok && len(targets) > 0 {
			return targets, name, strat, true
		}
	}
	return nil, "", "", false
}

type orderedComboResult struct {
	targets  []ComboTarget
	strategy string
}

func orderComboTargets(
	models []ComboTarget,
	strategy string,
	thresholdChars int,
	doc *ojson.Doc,
	isTargetAvail TargetAvailability,
	seq *atomic.Uint64,
) orderedComboResult {
	available := func(t ComboTarget) bool {
		if isTargetAvail == nil {
			return true
		}
		base, _ := splitModelSuffix(t.Model)
		cp := t
		cp.Model = base
		return isTargetAvail(cp)
	}

	dedupeAppend := func(dst []ComboTarget, src ...ComboTarget) []ComboTarget {
		seen := make(map[string]struct{}, len(dst)+len(src))
		for _, item := range dst {
			seen[strings.ToLower(item.Provider+"\x00"+item.AuthIndex+"\x00"+item.Model)] = struct{}{}
		}
		for _, item := range src {
			k := strings.ToLower(item.Provider + "\x00" + item.AuthIndex + "\x00" + item.Model)
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			dst = append(dst, item)
		}
		return dst
	}

	switch strategy {
	case "round-robin":
		// Expand weighted slots for starting index selection so higher-weight providers receive proportionally more primary turns.
		weighted := make([]int, 0, len(models)*2)
		for idx, m := range models {
			w := m.Weight
			if w <= 0 {
				w = 1
			}
			if w > 10 {
				w = 10
			}
			for k := 0; k < w; k++ {
				weighted = append(weighted, idx)
			}
		}
		startModelIdx := 0
		if len(weighted) > 0 && seq != nil {
			slot := int(seq.Add(1)-1) % len(weighted)
			startModelIdx = weighted[slot]
		}
		var healthy, unhealthy []ComboTarget
		for offset := 0; offset < len(models); offset++ {
			cand := models[(startModelIdx+offset)%len(models)]
			if available(cand) {
				healthy = dedupeAppend(healthy, cand)
			} else {
				unhealthy = dedupeAppend(unhealthy, cand)
			}
		}
		return orderedComboResult{targets: dedupeAppend(healthy, unhealthy...), strategy: "round-robin"}

	case "complexity":
		simple := isSimplePrompt(doc, thresholdChars)
		tiers := []string{"subscription", "cheap", "free"}
		if simple {
			tiers = []string{"free", "cheap", "subscription"}
		}
		var ordered []ComboTarget
		for _, tier := range tiers {
			for _, t := range models {
				if t.Tier == tier {
					ordered = append(ordered, t)
				}
			}
		}
		if len(ordered) == 0 {
			ordered = append(ordered, models...)
		}
		var healthy, unhealthy []ComboTarget
		for _, t := range ordered {
			if available(t) {
				healthy = dedupeAppend(healthy, t)
			} else {
				unhealthy = dedupeAppend(unhealthy, t)
			}
		}
		return orderedComboResult{targets: dedupeAppend(healthy, unhealthy...), strategy: "complexity"}

	default:
		var healthy, unhealthy []ComboTarget
		firstHealthyIdx := -1
		for idx, t := range models {
			if available(t) {
				if firstHealthyIdx < 0 {
					firstHealthyIdx = idx
				}
				healthy = dedupeAppend(healthy, t)
			} else {
				unhealthy = dedupeAppend(unhealthy, t)
			}
		}
		strat := "fallback"
		if firstHealthyIdx > 0 {
			strat = "fallback-triggered"
		}
		return orderedComboResult{targets: dedupeAppend(healthy, unhealthy...), strategy: strat}
	}
}

// ResolveCombo checks whether requestedModel matches an enabled combo and picks the primary target model.
func (e *Engine) ResolveCombo(requestedModel string, doc *ojson.Doc, isAvailable ModelAvailability) (string, string, string, bool) {
	var targetAvail TargetAvailability
	if isAvailable != nil {
		targetAvail = func(t ComboTarget) bool {
			return isAvailable(t.Model)
		}
	}
	plan, comboName, strat, matched := e.ResolveComboPlan(requestedModel, doc, targetAvail)
	if !matched || len(plan) == 0 {
		return requestedModel, "", "", false
	}
	return plan[0].Model, comboName, strat, true
}

func (e *Engine) rrCounter(name string) *atomic.Uint64 {
	key := strings.ToLower(name)
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.rrSeq[key]
	if c == nil {
		c = &atomic.Uint64{}
		e.rrSeq[key] = c
	}
	return c
}

func isSimplePrompt(doc *ojson.Doc, thresholdChars int) bool {
	if doc == nil {
		return false
	}
	if tools := doc.Get("tools"); tools.IsArray() && len(tools.Array()) > 0 {
		return false
	}
	if doc.Get("thinking").Exists() || doc.Get("reasoning_effort").Exists() || doc.Get("reasoning").Exists() {
		return false
	}
	rawLen := len(doc.Bytes())
	return rawLen <= thresholdChars
}

// repairUnescapedJSONStringControlChars escapes raw \n, \r, and \t bytes inside
// double-quoted JSON string literals (common in copy-pasted multi-line curl payloads).
func repairUnescapedJSONStringControlChars(raw []byte) ([]byte, bool) {
	out := make([]byte, 0, len(raw)+16)
	inString := false
	escaped := false
	changed := false
	for _, b := range raw {
		if !inString {
			if b == '"' {
				inString = true
			}
			out = append(out, b)
			continue
		}
		if escaped {
			escaped = false
			out = append(out, b)
			continue
		}
		switch b {
		case '\\':
			escaped = true
			out = append(out, b)
		case '"':
			inString = false
			out = append(out, b)
		case '\n':
			out = append(out, '\\', 'n')
			changed = true
		case '\r':
			out = append(out, '\\', 'r')
			changed = true
		case '\t':
			out = append(out, '\\', 't')
			changed = true
		default:
			out = append(out, b)
		}
	}
	if !changed || !ojson.ValidBytes(out) {
		return raw, false
	}
	return out, true
}

// Middleware applies Claude Tier Routing, multi-provider combo planning, RTK tool compression,
// Anthropic prompt cache breakpoints, health-based auth exclusions, and SQLite exact response caching.
func Middleware(authManager *coreauth.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request == nil || c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		path := c.Request.URL.Path
		isCountTokens := path == "/v1/messages/count_tokens"
		isChat := path == "/v1/chat/completions" || path == "/v1/completions" || path == "/v1/messages" || path == "/v1/responses"
		if !isChat && !isCountTokens {
			c.Next()
			return
		}

		eng := Default()
		cfg := eng.Config()
		rawBody, errRead := io.ReadAll(c.Request.Body)
		mutated := false
		if errRead == nil && len(rawBody) > 0 && !ojson.ValidBytes(rawBody) {
			if repaired, ok := repairUnescapedJSONStringControlChars(rawBody); ok {
				rawBody = repaired
				mutated = true
			}
		}
		if errRead != nil || len(rawBody) == 0 || !ojson.ValidBytes(rawBody) {
			c.Request.Body = io.NopCloser(bytes.NewReader(rawBody))
			c.Next()
			return
		}
		doc := ojson.NewDoc(rawBody)
		store := onehubkeys.Default()
		rawModel := strings.TrimSpace(doc.Get("model").String())
		model := rawModel

		var avail ModelAvailability
		var targetAvail TargetAvailability
		if authManager != nil {
			avail = func(target string) bool {
				return hasHealthyAuth(authManager, store, cfg.HealthCheck.AutoRemoveUnhealthy, ComboTarget{Model: target})
			}
			targetAvail = func(target ComboTarget) bool {
				return hasHealthyAuth(authManager, store, cfg.HealthCheck.AutoRemoveUnhealthy, target)
			}
		}

		// 1. Claude Code Tier Routing (Fable / Opus / Sonnet / Haiku / Default)
		if model != "" && cfg.TierRouting.Enabled {
			if tierTarget, tierName, matched := eng.ResolveTierRoute(model, avail); matched && tierTarget != "" {
				if errSet := doc.Set("model", tierTarget); errSet == nil {
					mutated = true
					model = tierTarget
					c.Header("X-ONEhub-Tier-Route", tierName+"->"+tierTarget)
					if !isCountTokens {
						store.RecordOptimizerEvent(false, 0, false, 0, false, true)
					}
				}
			}
		}

		// 1b. If a chat/messages client mistakenly targets a non-chat guard/classifier model (e.g. prompt-guard, allam-2-7b),
		// automatically redirect to the best enabled Combo (auto-fast / auto-smart / auto-roll) when available.
		if model != "" && !strings.ContainsAny(model, "|,@") && !IsChatModelID(model) && len(cfg.Combos) > 0 {
			for _, preferred := range []string{cfg.AutoCombo.Prefix + "-fast", cfg.AutoCombo.Prefix + "-smart", cfg.AutoCombo.Prefix + "-roll"} {
				for _, cb := range cfg.Combos {
					if cb.Enabled && len(cb.Models) > 0 && strings.EqualFold(cb.Name, preferred) {
						model = cb.Name
						_ = doc.Set("model", model)
						mutated = true
						break
					}
				}
				if mutated {
					break
				}
			}
		}

		// 2. Multi-Provider Combo / Inline Multi-Provider Plan / Dynamic Auto-Combo Synthesis / Rescue Tail
		var comboCandidates []ComboTarget
		var comboName, comboStrat string
		if model != "" && (len(cfg.Combos) > 0 || strings.ContainsAny(model, "|,") || IsBuiltInAutoComboName(model, cfg.AutoCombo.Prefix)) {
			candidates, cbName, strat, matched := eng.ResolveComboPlanWithDynamic(model, doc, authManager, store, targetAvail)
			if matched && len(candidates) > 0 {
				comboCandidates = candidates
				comboName = cbName
				comboStrat = strat
				primary := candidates[0]
				if errSet := doc.Set("model", primary.Model); errSet == nil {
					mutated = true
					model = primary.Model
					c.Header("X-ONEhub-Combo", comboName)
					c.Header("X-ONEhub-Resolved-Model", primary.Model)
					if primary.Provider != "" {
						c.Header("X-ONEhub-Resolved-Provider", primary.Provider)
					}
					if !isCountTokens {
						if strat == "fallback-triggered" {
							store.RecordOptimizerEvent(false, 0, false, 0, true, false)
						} else if strat == "complexity" {
							store.RecordOptimizerEvent(false, 0, false, 0, false, true)
						}
					}
				}
			}
		}
		if len(comboCandidates) == 0 && model != "" && !isCountTokens && !strings.Contains(rawModel, "@") {
			comboCandidates = BuildSingleModelRescuePlan(model, cfg.AutoCombo.Enabled, authManager, store)
			if len(comboCandidates) > 1 {
				comboName = "auto-rescue"
				comboStrat = "rescue-failover"
			}
		}

		// Apply credential pinning / unhealthy-provider exclusion for the selected model.
		if authManager != nil && model != "" {
			primaryTarget := ComboTarget{Model: model}
			if len(comboCandidates) > 0 {
				primaryTarget = comboCandidates[0]
			}
			ApplyTargetAuthScope(c, authManager, store, cfg.HealthCheck.AutoRemoveUnhealthy, primaryTarget, nil)
		}

		if isCountTokens {
			finalCountBody := rawBody
			if mutated {
				finalCountBody = doc.Bytes()
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(finalCountBody))
			c.Request.ContentLength = int64(len(finalCountBody))
			c.Next()
			return
		}

		// 3. RTK + Headroom Tool-Output Token Compressor + Oversized History Media Diet
		mediaTargetBytes := 4 * 1024 * 1024
		if cfg.RTK.Enabled {
			mediaTargetBytes = 1536 * 1024
			if compressed, savedTok := ApplyRTKToPayload(doc, cfg.RTK); compressed {
				mutated = true
				store.RecordOptimizerEvent(true, savedTok, false, 0, false, false)
				c.Header("X-ONEhub-RTK-Saved-Tokens", strconv.FormatInt(savedTok, 10))
			}
		}
		if mediaCompacted, mediaSavedTok := CompactOversizedHistoryMedia(doc, len(rawBody), mediaTargetBytes); mediaCompacted {
			mutated = true
			store.RecordOptimizerEvent(true, mediaSavedTok, false, 0, false, false)
			c.Header("X-ONEhub-Media-Compacted", "true")
		}

		// 4. Anthropic Prompt Cache auto-breakpoint
		if path == "/v1/messages" && cfg.PromptCache.AutoAnthropicCacheControl {
			if ApplyAnthropicPromptCache(doc, cfg.PromptCache) {
				mutated = true
			}
		}

		finalBody := rawBody
		if mutated {
			finalBody = doc.Bytes()
		}

		// Attach candidate plan (multi-provider failover + 402/404 quarantine tracking).
		if len(comboCandidates) >= 1 {
			limit := len(comboCandidates)
			if limit > MaxMultiProviderFailovers {
				limit = MaxMultiProviderFailovers
			}
			c.Set(ComboPlanContextKey, &ComboAttemptPlan{
				ComboName:  comboName,
				Strategy:   comboStrat,
				Candidates: comboCandidates[:limit],
				BaseBody:   append([]byte(nil), finalBody...),
			})
		}

		// 5. SQLite Exact Response Cache (non-streaming low-temp requests)
		cacheable := IsCacheableRequest(doc, cfg.ResponseCache)
		cacheKey := ""
		if cacheable {
			cacheKey = BuildResponseCacheKey(path, model, finalBody)
			if hit, ok := LookupResponseCache(store, cacheKey); ok {
				saved := hit.InputTokens + hit.OutputTokens
				if saved <= 0 {
					saved = int64((len(finalBody) + len(hit.Body)) / 4)
				}
				store.RecordOptimizerEvent(false, 0, true, saved, false, false)
				c.Header("X-ONEhub-Cache", "HIT")
				ct := hit.ContentType
				if ct == "" {
					ct = "application/json; charset=utf-8"
				}
				c.Data(http.StatusOK, ct, hit.Body)
				c.Abort()
				return
			}
		}

		c.Request.Body = io.NopCloser(bytes.NewReader(finalBody))
		c.Request.ContentLength = int64(len(finalBody))

		if !cacheable {
			c.Next()
			return
		}

		// Capture response body on cache MISS to populate SQLite cache.
		capWriter := &responseCaptureWriter{ResponseWriter: c.Writer}
		c.Writer = capWriter
		c.Header("X-ONEhub-Cache", "MISS")
		c.Next()

		if capWriter.status == http.StatusOK && capWriter.buf.Len() > 0 {
			ct := capWriter.Header().Get("Content-Type")
			if strings.Contains(strings.ToLower(ct), "json") {
				bodyBytes := capWriter.buf.Bytes()
				inTok, outTok := ExtractUsageTokens(bodyBytes)
				StoreResponseCache(store, cfg.ResponseCache, CachedResponse{
					CacheKey:     cacheKey,
					Model:        model,
					ContentType:  ct,
					Body:         append([]byte(nil), bodyBytes...),
					InputTokens:  inTok,
					OutputTokens: outTok,
				})
			}
		}
	}
}

func authMatchesProviderFilter(a *coreauth.Auth, providerFilter string) bool {
	if a == nil {
		return false
	}
	want := strings.ToLower(strings.TrimSpace(providerFilter))
	if want == "" {
		return true
	}
	if strings.EqualFold(AuthProviderKey(a), want) || strings.EqualFold(a.Provider, want) {
		return true
	}
	if strings.EqualFold("openai-compatible-"+want, a.Provider) {
		return true
	}
	return false
}

// ApplyTargetAuthScope sets Gin context keys to pin a specific credential (AuthIndex)
// or exclude credentials from other/unhealthy providers for the current attempt.
func ApplyTargetAuthScope(
	c *gin.Context,
	manager *coreauth.Manager,
	store *onehubkeys.Store,
	respectHealth bool,
	target ComboTarget,
	extraExcludedAuthIDs []string,
) {
	if c == nil || manager == nil {
		return
	}
	c.Set(GinPinnedAuthIDKey, "")
	baseModel, _ := splitModelSuffix(strings.TrimSpace(target.Model))

	if idx := strings.TrimSpace(target.AuthIndex); idx != "" {
		for _, a := range manager.List() {
			if a != nil && a.EnsureIndex() == idx {
				c.Set(GinPinnedAuthIDKey, a.ID)
				break
			}
		}
	}

	excludedSet := map[string]struct{}{}
	for _, id := range extraExcludedAuthIDs {
		if strings.TrimSpace(id) != "" {
			excludedSet[strings.TrimSpace(id)] = struct{}{}
		}
	}

	wantProv := strings.TrimSpace(target.Provider)
	if wantProv != "" || (respectHealth && store != nil) {
		for _, a := range manager.List() {
			if a == nil {
				continue
			}
			if wantProv != "" && !authMatchesProviderFilter(a, wantProv) {
				excludedSet[a.ID] = struct{}{}
				continue
			}
			if respectHealth && store != nil && baseModel != "" {
				provKey := AuthProviderKey(a)
				if store.IsProviderModelBlocked(provKey, baseModel) || store.IsProviderModelBlocked(a.Provider, baseModel) {
					excludedSet[a.ID] = struct{}{}
				}
			}
		}
	}

	if len(excludedSet) > 0 {
		ids := make([]string, 0, len(excludedSet))
		for id := range excludedSet {
			ids = append(ids, id)
		}
		c.Set(GinExcludedAuthIDsKey, ids)
	} else {
		c.Set(GinExcludedAuthIDsKey, []string(nil))
	}
}

func hasHealthyAuth(manager *coreauth.Manager, store *onehubkeys.Store, respectHealth bool, target ComboTarget) bool {
	if manager == nil {
		return true
	}
	auths := manager.List()
	if len(auths) == 0 {
		return false
	}
	baseModel, _ := splitModelSuffix(strings.TrimSpace(target.Model))
	if target.Provider == "" && target.AuthIndex == "" {
		for _, cb := range Default().Config().Combos {
			if cb.Enabled && strings.EqualFold(cb.Name, baseModel) {
				return true
			}
		}
	}

	reg := registry.GetGlobalRegistry()
	anyRegisteredInRegistry := false
	for _, a := range auths {
		if a == nil {
			continue
		}
		models := reg.GetModelsForClient(a.ID)
		if len(models) > 0 {
			anyRegisteredInRegistry = true
		}
		if a.Disabled || a.Unavailable {
			continue
		}
		if target.AuthIndex != "" && a.EnsureIndex() != target.AuthIndex {
			continue
		}
		if target.Provider != "" && !authMatchesProviderFilter(a, target.Provider) {
			continue
		}
		if respectHealth && store != nil {
			provKey := AuthProviderKey(a)
			if store.IsProviderModelBlocked(provKey, baseModel) || store.IsProviderModelBlocked(a.Provider, baseModel) {
				continue
			}
		}
		if a.ModelStates != nil {
			if st, ok := a.ModelStates[baseModel]; ok && st != nil && st.Unavailable {
				continue
			}
		}
		for _, m := range models {
			if m == nil {
				continue
			}
			if strings.EqualFold(m.ID, baseModel) || (a.Prefix != "" && strings.EqualFold(a.Prefix+"/"+m.ID, baseModel)) {
				return true
			}
		}
	}
	if anyRegisteredInRegistry {
		return false
	}
	// Fallback when registry has no per-client entries populated (e.g. unit tests).
	for _, a := range auths {
		if a == nil || a.Disabled || a.Unavailable {
			continue
		}
		if target.AuthIndex != "" && a.EnsureIndex() != target.AuthIndex {
			continue
		}
		if target.Provider != "" && !authMatchesProviderFilter(a, target.Provider) {
			continue
		}
		if respectHealth && store != nil {
			provKey := AuthProviderKey(a)
			if store.IsProviderModelBlocked(provKey, baseModel) || store.IsProviderModelBlocked(a.Provider, baseModel) {
				continue
			}
		}
		if a.ModelStates != nil {
			if st, ok := a.ModelStates[baseModel]; ok && st != nil && st.Unavailable {
				continue
			}
		}
		return true
	}
	return false
}

type responseCaptureWriter struct {
	gin.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (w *responseCaptureWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseCaptureWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.buf.Len() < 2*1024*1024 {
		_, _ = w.buf.Write(p)
	}
	return w.ResponseWriter.Write(p)
}
