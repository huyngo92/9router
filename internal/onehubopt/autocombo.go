package onehubopt

import (
	"sort"
	"strconv"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

var (
	nonChatTokens = map[string]struct{}{
		"embed": {}, "embedding": {}, "embeddings": {},
		"image": {}, "images": {}, "imagen": {}, "dall": {},
		"tts": {}, "whisper": {}, "audio": {}, "transcribe": {},
		"moderation": {}, "veo": {}, "sora": {}, "rerank": {}, "realtime": {},
		"guard": {}, "safeguard": {}, "nemoguard": {}, "promptguard": {}, "shield": {},
		"pii": {}, "gliner": {}, "ocr": {}, "voxtral": {}, "canary": {},
		"bge": {}, "reranker": {}, "classifier": {}, "allam": {},
	}
	fastModelTokens = map[string]struct{}{
		"haiku": {}, "flash": {}, "mini": {}, "nano": {}, "lite": {},
		"luna": {}, "small": {}, "fast": {}, "spark": {}, "instant": {},
		"turbo": {}, "tiny": {}, "air": {},
	}
	strongModelTokens = map[string]struct{}{
		"opus": {}, "fable": {}, "astra": {}, "ultra": {}, "pro": {},
		"max": {}, "large": {}, "wonder": {}, "reasoner": {}, "k3": {},
		"o1": {}, "o3": {}, "o4": {}, "r1": {}, "xhigh": {}, "neon": {}, "hydrogen": {},
	}
	freeProviderHints = []string{
		"ollama", "lmstudio", "llamacpp", "vllm",
		"groq", "cerebras", "nvidia", "openrouter-free",
		"aistudio", "github-models", "codestral",
	}
)

func tokenizeModelID(id string) []string {
	lower := strings.ToLower(strings.TrimSpace(id))
	var out []string
	cur := strings.Builder{}
	for i := 0; i < len(lower); i++ {
		ch := lower[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			cur.WriteByte(ch)
		} else if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// IsPaidModelOnOpenRouterFree reports whether modelID is a non-:free model inside an openrouter-free provider group.
func IsPaidModelOnOpenRouterFree(provider, modelID string) bool {
	lp := strings.ToLower(strings.TrimSpace(provider))
	if !strings.Contains(lp, "openrouter") || !strings.Contains(lp, "free") {
		return false
	}
	lm := strings.ToLower(strings.TrimSpace(modelID))
	return lm != "openrouter/free" && !strings.HasSuffix(lm, ":free")
}

// IsChatModelID reports whether modelID looks like a chat/coding LLM rather than embedding/audio/video/image/guard.
func IsChatModelID(id string) bool {
	if strings.TrimSpace(id) == "" {
		return false
	}
	for _, tok := range tokenizeModelID(id) {
		if _, bad := nonChatTokens[tok]; bad || strings.HasPrefix(tok, "embed") {
			return false
		}
	}
	return true
}

// ClassifyCapabilityTier categorizes a model ID into "strong", "balanced", or "fast".
func ClassifyCapabilityTier(id string) string {
	for _, tok := range tokenizeModelID(id) {
		if _, ok := fastModelTokens[tok]; ok {
			return "fast"
		}
		if strings.HasSuffix(tok, "b") && len(tok) > 1 {
			if n, err := strconv.Atoi(tok[:len(tok)-1]); err == nil && n > 0 && n <= 14 {
				return "fast"
			}
		}
	}
	for _, tok := range tokenizeModelID(id) {
		if _, ok := strongModelTokens[tok]; ok {
			return "strong"
		}
		if strings.HasSuffix(tok, "b") && len(tok) > 1 {
			if n, err := strconv.Atoi(tok[:len(tok)-1]); err == nil && n >= 70 {
				return "strong"
			}
		}
	}
	return "balanced"
}

// InferComboCostTier classifies an auth credential into "subscription", "cheap", or "free".
func InferComboCostTier(provider, kind, modelID string) string {
	lowerProv := strings.ToLower(strings.TrimSpace(provider))
	lowerModel := strings.ToLower(strings.TrimSpace(modelID))
	if strings.HasSuffix(lowerModel, ":free") || strings.Contains(lowerModel, "/free") {
		return "free"
	}
	for _, hint := range freeProviderHints {
		if strings.Contains(lowerProv, hint) {
			return "free"
		}
	}
	if kind != "api_key" {
		return "subscription"
	}
	return "cheap"
}

// WorkingCandidate represents one healthy (provider, model) candidate eligible for Auto-Combos.
type WorkingCandidate struct {
	Model          string
	Provider       string
	CostTier       string // subscription | cheap | free
	CapabilityTier string // strong | balanced | fast
	VerifiedOK     bool
	LatencyMs      int64
	Created        int64
}

// AuthProviderKey derives the canonical provider key matching management ListOneHubModels.
func AuthProviderKey(a *coreauth.Auth) string {
	if a == nil {
		return ""
	}
	if compat := strings.ToLower(strings.TrimSpace(a.Attributes["compat_name"])); compat != "" {
		return compat
	}
	p := strings.ToLower(strings.TrimSpace(a.Provider))
	if strings.HasPrefix(p, "openai-compatible-") {
		return strings.TrimPrefix(p, "openai-compatible-")
	}
	return p
}

// CollectWorkingCandidates inspects active credentials, model registry, and SQLite health state
// to return chat models that are currently healthy and callable.
func CollectWorkingCandidates(manager *coreauth.Manager, store *onehubkeys.Store, verifiedOnly bool) []WorkingCandidate {
	if manager == nil {
		return nil
	}
	reg := registry.GetGlobalRegistry()
	type candKey struct {
		provider string
		model    string
	}
	byKey := map[candKey]*WorkingCandidate{}
	anyVerifiedOK := false

	for _, a := range manager.List() {
		if a == nil || a.Disabled || a.Unavailable || a.Status == coreauth.StatusDisabled {
			continue
		}
		provider := AuthProviderKey(a)
		if provider == "" {
			provider = strings.ToLower(strings.TrimSpace(a.Provider))
		}
		if provider == "" {
			continue
		}
		kind, _ := a.AccountInfo()

		for _, info := range reg.GetModelsForClient(a.ID) {
			if info == nil {
				continue
			}
			modelID := strings.TrimSpace(info.ID)
			if modelID == "" || !IsChatModelID(modelID) || IsPaidModelOnOpenRouterFree(provider, modelID) {
				continue
			}
			if a.Prefix != "" && !strings.HasPrefix(strings.ToLower(modelID), strings.ToLower(a.Prefix)+"/") {
				modelID = a.Prefix + "/" + modelID
			}
			if a.ModelStates != nil {
				if st, ok := a.ModelStates[info.ID]; ok && st != nil && st.Unavailable {
					continue
				}
			}

			var verified bool
			var latency int64
			if store != nil {
				if store.IsProviderModelBlocked(provider, modelID) || store.IsProviderModelBlocked(a.Provider, modelID) {
					continue
				}
				if h, ok := store.ModelHealthFor(provider, modelID); ok {
					if h.Blocked || !h.OK {
						continue
					}
					verified = h.OK
					latency = h.LatencyMs
				} else if h2, ok2 := store.ModelHealthFor(a.Provider, modelID); ok2 {
					if h2.Blocked || !h2.OK {
						continue
					}
					verified = h2.OK
					latency = h2.LatencyMs
				}
			}
			if verified {
				anyVerifiedOK = true
			}

			ck := candKey{provider: provider, model: strings.ToLower(modelID)}
			cur := byKey[ck]
			if cur == nil {
				byKey[ck] = &WorkingCandidate{
					Model:          modelID,
					Provider:       provider,
					CostTier:       InferComboCostTier(provider, kind, modelID),
					CapabilityTier: ClassifyCapabilityTier(modelID),
					VerifiedOK:     verified,
					LatencyMs:      latency,
					Created:        info.Created,
				}
			} else {
				if verified {
					cur.VerifiedOK = true
				}
				if latency > 0 && (cur.LatencyMs == 0 || latency < cur.LatencyMs) {
					cur.LatencyMs = latency
				}
			}
		}
	}

	out := make([]WorkingCandidate, 0, len(byKey))
	for _, c := range byKey {
		if verifiedOnly && anyVerifiedOK && !c.VerifiedOK {
			continue
		}
		out = append(out, *c)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].VerifiedOK != out[j].VerifiedOK {
			return out[i].VerifiedOK
		}
		if out[i].LatencyMs > 0 && out[j].LatencyMs > 0 && out[i].LatencyMs != out[j].LatencyMs {
			return out[i].LatencyMs < out[j].LatencyMs
		}
		if out[i].Created != out[j].Created {
			return out[i].Created > out[j].Created
		}
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Model < out[j].Model
	})
	return out
}

// InterleaveCandidatesByProvider orders candidates so consecutive entries alternate across
// distinct providers (ProviderA -> ProviderB -> ProviderC -> ProviderA...), maximizing
// multi-provider rate-limit distribution and resilience.
func InterleaveCandidatesByProvider(candidates []WorkingCandidate) []WorkingCandidate {
	if len(candidates) <= 1 {
		return append([]WorkingCandidate(nil), candidates...)
	}
	var providerOrder []string
	buckets := map[string][]WorkingCandidate{}
	for _, c := range candidates {
		p := c.Provider
		if _, seen := buckets[p]; !seen {
			providerOrder = append(providerOrder, p)
		}
		buckets[p] = append(buckets[p], c)
	}
	sort.SliceStable(providerOrder, func(i, j int) bool {
		bi, bj := buckets[providerOrder[i]][0], buckets[providerOrder[j]][0]
		if bi.VerifiedOK != bj.VerifiedOK {
			return bi.VerifiedOK
		}
		return len(buckets[providerOrder[i]]) > len(buckets[providerOrder[j]])
	})

	out := make([]WorkingCandidate, 0, len(candidates))
	for round := 0; len(out) < len(candidates); round++ {
		added := false
		for _, p := range providerOrder {
			if round < len(buckets[p]) {
				out = append(out, buckets[p][round])
				added = true
			}
		}
		if !added {
			break
		}
	}
	return out
}

func candidatesToComboTargets(list []WorkingCandidate, capLimit int) []ComboTarget {
	if capLimit > 0 && len(list) > capLimit {
		list = list[:capLimit]
	}
	out := make([]ComboTarget, 0, len(list))
	for _, c := range list {
		out = append(out, ComboTarget{
			Model:    c.Model,
			Provider: c.Provider,
			Tier:     c.CostTier,
			Weight:   1,
		})
	}
	return out
}

// AutoComboSummary describes the result of generating/syncing multi-provider Auto-Combos.
type AutoComboSummary struct {
	WorkingModels   int          `json:"working_models"`
	ProvidersMerged int          `json:"providers_merged"`
	CombosGenerated []string     `json:"combos_generated"`
	Combos          []ModelCombo `json:"combos"`
}

// BuildAutoCombos constructs multi-provider Combos from healthy candidates according to AutoComboConfig.
func BuildAutoCombos(candidates []WorkingCandidate, autoCfg AutoComboConfig) ([]ModelCombo, AutoComboSummary) {
	prefix := strings.ToLower(strings.TrimSpace(autoCfg.Prefix))
	if prefix == "" {
		prefix = "auto"
	}

	provSet := map[string]struct{}{}
	for _, c := range candidates {
		if c.Provider != "" {
			provSet[c.Provider] = struct{}{}
		}
	}

	summary := AutoComboSummary{
		WorkingModels:   len(candidates),
		ProvidersMerged: len(provSet),
		CombosGenerated: []string{},
		Combos:          []ModelCombo{},
	}
	if len(candidates) == 0 {
		return nil, summary
	}

	orderedAll := candidates
	if autoCfg.InterleaveProviders {
		orderedAll = InterleaveCandidatesByProvider(candidates)
	}

	var generated []ModelCombo
	addCombo := func(suffix, strategy string, list []WorkingCandidate, limit int) {
		if len(list) == 0 {
			return
		}
		if autoCfg.InterleaveProviders {
			list = InterleaveCandidatesByProvider(list)
		}
		name := prefix + "-" + suffix
		cb := ModelCombo{
			Name:                     name,
			Strategy:                 strategy,
			Models:                   candidatesToComboTargets(list, limit),
			ComplexityThresholdChars: 2500,
			AutoGenerated:            true,
			Enabled:                  true,
		}
		generated = append(generated, cb)
		summary.CombosGenerated = append(summary.CombosGenerated, name)
	}

	// 1. Primary multi-provider rolling pool across all working chat models.
	addCombo("roll", "round-robin", orderedAll, 24)

	// 2. Smart fallback / complexity pool ordered Strong -> Balanced -> Fast across providers.
	smartOrdered := make([]WorkingCandidate, 0, len(candidates))
	for _, tier := range []string{"strong", "balanced", "fast"} {
		var tierSlice []WorkingCandidate
		for _, c := range candidates {
			if c.CapabilityTier == tier {
				tierSlice = append(tierSlice, c)
			}
		}
		if autoCfg.InterleaveProviders {
			tierSlice = InterleaveCandidatesByProvider(tierSlice)
		}
		smartOrdered = append(smartOrdered, tierSlice...)
	}
	if len(smartOrdered) > 0 {
		cb := ModelCombo{
			Name:                     prefix + "-smart",
			Strategy:                 "fallback",
			Models:                   candidatesToComboTargets(smartOrdered, 18),
			ComplexityThresholdChars: 2500,
			AutoGenerated:            true,
			Enabled:                  true,
		}
		generated = append(generated, cb)
		summary.CombosGenerated = append(summary.CombosGenerated, cb.Name)
	}

	// 3. Per-capability tier multi-provider combos (strong / balanced / fast).
	// Always populate fallback tails across tiers so auto-strong / auto-balanced / auto-fast
	// are always present and callable whenever at least 1 healthy chat model exists.
	if autoCfg.CreateTierCombos {
		tierOrderMap := map[string][]string{
			"strong":   {"strong", "balanced", "fast"},
			"balanced": {"balanced", "strong", "fast"},
			"fast":     {"fast", "balanced", "strong"},
		}
		for _, primaryTier := range []string{"strong", "balanced", "fast"} {
			var combined []WorkingCandidate
			for _, t := range tierOrderMap[primaryTier] {
				var tierSlice []WorkingCandidate
				for _, c := range candidates {
					if c.CapabilityTier == t {
						tierSlice = append(tierSlice, c)
					}
				}
				if autoCfg.InterleaveProviders {
					tierSlice = InterleaveCandidatesByProvider(tierSlice)
				}
				combined = append(combined, tierSlice...)
			}
			if len(combined) > 0 {
				name := prefix + "-" + primaryTier
				cb := ModelCombo{
					Name:                     name,
					Strategy:                 "round-robin",
					Models:                   candidatesToComboTargets(combined, 16),
					ComplexityThresholdChars: 2500,
					AutoGenerated:            true,
					Enabled:                  true,
				}
				// Use fallback strategy when primaryTier itself was empty so strongest available runs first.
				hasPrimary := false
				for _, c := range candidates {
					if c.CapabilityTier == primaryTier {
						hasPrimary = true
						break
					}
				}
				if !hasPrimary {
					cb.Strategy = "fallback"
				}
				generated = append(generated, cb)
				summary.CombosGenerated = append(summary.CombosGenerated, name)
			}
		}
	}

	summary.Combos = generated
	return generated, summary
}

// SyncAutoCombos rebuilds auto-generated combos from currently healthy models, preserves all
// user-authored manual combos, optionally wires Claude Tier Routing, and saves to SQLite.
func (e *Engine) SyncAutoCombos(manager *coreauth.Manager, override *AutoComboConfig) (Config, AutoComboSummary, error) {
	cfg := e.Config()
	if override != nil {
		cfg.AutoCombo = *override
		cfg.AutoCombo.Enabled = true
	}
	store := e.storeFn()
	candidates := CollectWorkingCandidates(manager, store, cfg.AutoCombo.VerifiedOnly)
	autoCombos, summary := BuildAutoCombos(candidates, cfg.AutoCombo)

	// Keep manual combos intact; replace previous auto-generated combos when new ones exist
	// (or clear stale auto-combos if 0 models are healthy).
	autoNames := map[string]struct{}{}
	for _, ac := range autoCombos {
		autoNames[strings.ToLower(ac.Name)] = struct{}{}
	}
	merged := make([]ModelCombo, 0, len(cfg.Combos)+len(autoCombos))
	for _, existing := range cfg.Combos {
		if existing.AutoGenerated {
			continue
		}
		if _, clobber := autoNames[strings.ToLower(existing.Name)]; clobber {
			// User manually edited/created a combo with the same name: keep user's version!
			continue
		}
		merged = append(merged, existing)
	}
	for _, ac := range autoCombos {
		existsManual := false
		for _, m := range merged {
			if strings.EqualFold(m.Name, ac.Name) {
				existsManual = true
				break
			}
		}
		if !existsManual {
			merged = append(merged, ac)
		}
	}
	cfg.Combos = merged

	if cfg.AutoCombo.BindClaudeTiers && len(autoCombos) > 0 {
		prefix := cfg.AutoCombo.Prefix
		if prefix == "" {
			prefix = "auto"
		}
		hasCombo := func(name string) bool {
			for _, cb := range cfg.Combos {
				if cb.Enabled && strings.EqualFold(cb.Name, name) {
					return true
				}
			}
			return false
		}
		rollName := prefix + "-roll"
		cfg.TierRouting.Enabled = true
		if hasCombo(prefix + "-strong") {
			cfg.TierRouting.Opus = prefix + "-strong"
			cfg.TierRouting.Fable = prefix + "-strong"
		} else if hasCombo(rollName) {
			cfg.TierRouting.Opus = rollName
		}
		if hasCombo(prefix + "-balanced") {
			cfg.TierRouting.Sonnet = prefix + "-balanced"
		} else if hasCombo(rollName) {
			cfg.TierRouting.Sonnet = rollName
		}
		if hasCombo(prefix + "-fast") {
			cfg.TierRouting.Haiku = prefix + "-fast"
		} else if hasCombo(rollName) {
			cfg.TierRouting.Haiku = rollName
		}
		if hasCombo(rollName) {
			cfg.TierRouting.Default = rollName
		}
	}

	saved, errSave := e.SaveConfig(cfg)
	summary.Combos = saved.Combos
	return saved, summary, errSave
}

// BuildSingleModelRescuePlan returns a candidate list starting with requestedModel followed by
// interleaved healthy fallback models from other providers when rescueEnabled is true.
func BuildSingleModelRescuePlan(requestedModel string, rescueEnabled bool, manager *coreauth.Manager, store *onehubkeys.Store) []ComboTarget {
	base, suffix := splitModelSuffix(strings.TrimSpace(requestedModel))
	if base == "" {
		return nil
	}
	primary := ComboTarget{Model: requestedModel}
	if !rescueEnabled || manager == nil {
		return []ComboTarget{primary}
	}

	working := CollectWorkingCandidates(manager, store, false)
	if len(working) == 0 {
		return []ComboTarget{primary}
	}

	wantTier := ClassifyCapabilityTier(base)
	var sameTier, otherTier []WorkingCandidate
	for _, c := range working {
		if strings.EqualFold(c.Model, base) {
			continue
		}
		// Skip OpenRouter non-:free models inside openrouter-free group during emergency rescue.
		if strings.Contains(c.Provider, "openrouter") && strings.Contains(c.Provider, "free") &&
			!strings.EqualFold(c.Model, "openrouter/free") && !strings.HasSuffix(strings.ToLower(c.Model), ":free") {
			continue
		}
		if c.CapabilityTier == wantTier {
			sameTier = append(sameTier, c)
		} else {
			otherTier = append(otherTier, c)
		}
	}

	ordered := append(InterleaveCandidatesByProvider(sameTier), InterleaveCandidatesByProvider(otherTier)...)
	if len(ordered) == 0 {
		return []ComboTarget{primary}
	}

	out := make([]ComboTarget, 0, 1+len(ordered))
	out = append(out, primary)
	for _, t := range candidatesToComboTargets(ordered, MaxMultiProviderFailovers-1) {
		if suffix != "" && !strings.Contains(t.Model, "(") {
			t.Model += suffix
		}
		out = append(out, t)
	}
	return out
}

// BuiltInAutoComboNames returns the 5 canonical virtual combo IDs for prefix (default "auto").
func BuiltInAutoComboNames(prefix string) []string {
	p := strings.ToLower(strings.TrimSpace(prefix))
	if p == "" {
		p = "auto"
	}
	return []string{p + "-roll", p + "-smart", p + "-strong", p + "-balanced", p + "-fast"}
}

// IsBuiltInAutoComboName reports whether modelID matches one of <prefix>-roll|smart|strong|balanced|fast.
func IsBuiltInAutoComboName(modelID, prefix string) bool {
	base, _ := splitModelSuffix(strings.TrimSpace(modelID))
	lower := strings.ToLower(base)
	for _, name := range BuiltInAutoComboNames(prefix) {
		if lower == name {
			return true
		}
	}
	return false
}
