package onehubopt

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
)

func TestRTKCompressionSavesTokens(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 60; i++ {
		b.WriteString("\x1b[32mPASS\x1b[0m: identical test log line\n\n\n")
	}
	raw := `{"model":"claude-sonnet-4","messages":[{"role":"user","content":"check tests"},{"role":"tool","content":""}]}`
	doc := ojson.NewDocString(raw)
	if errSet := doc.Set("messages.1.content", b.String()); errSet != nil {
		t.Fatalf("Set: %v", errSet)
	}

	cfg := DefaultConfig().RTK
	cfg.Enabled = true
	cfg.MinChars = 100

	changed, saved := ApplyRTKToPayload(doc, cfg)
	if !changed || saved <= 0 {
		t.Fatalf("expected compression savings, got changed=%v saved=%d", changed, saved)
	}
	compressed := doc.Get("messages.1.content").String()
	if strings.Contains(compressed, "\x1b[") {
		t.Fatalf("expected ANSI codes stripped: %q", compressed)
	}
	if !strings.Contains(compressed, "[repeated") {
		t.Fatalf("expected repeated line summary: %q", compressed)
	}
}

func TestAnthropicPromptCacheInjection(t *testing.T) {
	longSys := strings.Repeat("You are an expert software engineer. ", 80)
	doc := ojson.NewDocString(`{"model":"claude-sonnet-4","system":"","messages":[{"role":"user","content":"hi"}]}`)
	_ = doc.Set("system", longSys)

	cfg := PromptCacheConfig{AutoAnthropicCacheControl: true, MinSystemChars: 200}
	if !ApplyAnthropicPromptCache(doc, cfg) {
		t.Fatal("expected cache_control injected")
	}
	if got := doc.Get("system.0.cache_control.type").String(); got != "ephemeral" {
		t.Fatalf("cache_control.type = %q, want ephemeral", got)
	}
}

func TestComboFallbackAndComplexity(t *testing.T) {
	store := onehubkeys.NewStore("")
	defer func() { _ = store.Close() }()
	eng := &Engine{
		cfg:     DefaultConfig(),
		rrSeq:   map[string]*atomic.Uint64{},
		storeFn: func() *onehubkeys.Store { return store },
	}
	_, errSave := eng.SaveConfig(Config{
		Combos: []ModelCombo{
			{
				Name:     "auto-tier",
				Strategy: "fallback",
				Enabled:  true,
				Models: []ComboTarget{
					{Model: "claude-opus-4", Tier: "subscription"},
					{Model: "deepseek-chat", Tier: "cheap"},
					{Model: "gemini-flash-free", Tier: "free"},
				},
			},
			{
				Name:                     "smart-code",
				Strategy:                 "complexity",
				ComplexityThresholdChars: 200,
				Enabled:                  true,
				Models: []ComboTarget{
					{Model: "claude-opus-4", Tier: "subscription"},
					{Model: "gemini-flash-free", Tier: "free"},
				},
			},
		},
	})
	if errSave != nil {
		t.Fatalf("SaveConfig: %v", errSave)
	}

	// Simulate subscription model unavailable -> fallback to cheap tier.
	avail := func(m string) bool { return m != "claude-opus-4" }
	doc := ojson.NewDocString(`{"model":"auto-tier","messages":[{"role":"user","content":"hi"}]}`)
	resolved, name, strat, matched := eng.ResolveCombo("auto-tier", doc, avail)
	if !matched || name != "auto-tier" || resolved != "deepseek-chat" || strat != "fallback-triggered" {
		t.Fatalf("fallback got (%q, %q, %q, %v)", resolved, name, strat, matched)
	}

	// Simple short prompt -> routes to free tier under complexity strategy.
	shortDoc := ojson.NewDocString(`{"model":"smart-code","messages":[{"role":"user","content":"hello"}]}`)
	resolved, _, strat, matched = eng.ResolveCombo("smart-code", shortDoc, func(string) bool { return true })
	if !matched || resolved != "gemini-flash-free" || strat != "complexity" {
		t.Fatalf("complexity short got (%q, %q, %v)", resolved, strat, matched)
	}

	// Complex request with tools -> routes to subscription tier.
	toolDoc := ojson.NewDocString(`{"model":"smart-code","tools":[{"type":"function"}],"messages":[{"role":"user","content":"refactor"}]}`)
	resolved, _, _, _ = eng.ResolveCombo("smart-code", toolDoc, func(string) bool { return true })
	if resolved != "claude-opus-4" {
		t.Fatalf("complexity tool got %q, want claude-opus-4", resolved)
	}
}

func TestSQLiteResponseCacheRoundTrip(t *testing.T) {
	store := onehubkeys.NewStore("")
	defer func() { _ = store.Close() }()
	cfg := DefaultConfig().ResponseCache
	cfg.Enabled = true
	cfg.TTLSeconds = 300

	key := BuildResponseCacheKey("/v1/chat/completions", "gpt-5", []byte(`{"model":"gpt-5","messages":[{"role":"user","content":"2+2"}]}`))
	StoreResponseCache(store, cfg, CachedResponse{
		CacheKey:     key,
		Model:        "gpt-5",
		ContentType:  "application/json",
		Body:         []byte(`{"choices":[{"message":{"content":"4"}}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`),
		InputTokens:  10,
		OutputTokens: 2,
	})
	hit, ok := LookupResponseCache(store, key)
	if !ok || hit.Hits != 1 || hit.InputTokens != 10 {
		t.Fatalf("LookupResponseCache: ok=%v hit=%+v", ok, hit)
	}
	if errClear := ClearResponseCache(store); errClear != nil {
		t.Fatalf("ClearResponseCache: %v", errClear)
	}
	if _, okAfter := LookupResponseCache(store, key); okAfter {
		t.Fatal("expected cache cleared")
	}
}

func TestTierRoutingAndComboChaining(t *testing.T) {
	store := onehubkeys.NewStore("")
	defer func() { _ = store.Close() }()
	eng := &Engine{
		cfg:     DefaultConfig(),
		rrSeq:   map[string]*atomic.Uint64{},
		storeFn: func() *onehubkeys.Store { return store },
	}
	_, errSave := eng.SaveConfig(Config{
		TierRouting: TierRoutingConfig{
			Enabled: true,
			Opus:    "smart-opus",
			Sonnet:  "nim-nemotron",
			Haiku:   "groq-llama-70b",
			Default: "ollama-qwen",
		},
		Combos: []ModelCombo{
			{
				Name:     "smart-opus",
				Strategy: "fallback",
				Enabled:  true,
				Models: []ComboTarget{
					{Model: "gpt-5", Tier: "subscription"},
					{Model: "nim-deepseek-r1", Tier: "free"},
				},
			},
		},
	})
	if errSave != nil {
		t.Fatalf("SaveConfig: %v", errSave)
	}

	avail := func(m string) bool { return m != "gpt-5" && m != "unknown-model" }
	tierTarget, tierName, okTier := eng.ResolveTierRoute("claude-opus-4-5(high)", avail)
	if !okTier || tierName != "opus" || tierTarget != "smart-opus(high)" {
		t.Fatalf("ResolveTierRoute opus = (%q, %q, %v)", tierTarget, tierName, okTier)
	}
	doc := ojson.NewDocString(`{"model":"smart-opus(high)","messages":[{"role":"user","content":"solve"}]}`)
	finalModel, comboName, strat, okCombo := eng.ResolveCombo(tierTarget, doc, avail)
	if !okCombo || comboName != "smart-opus" || finalModel != "nim-deepseek-r1(high)" || strat != "fallback-triggered" {
		t.Fatalf("chained combo = (%q, %q, %q, %v)", finalModel, comboName, strat, okCombo)
	}

	// Unserved arbitrary model falls back to Default.
	defTarget, defTier, okDef := eng.ResolveTierRoute("unknown-model", avail)
	if !okDef || defTier != "default" || defTarget != "ollama-qwen" {
		t.Fatalf("ResolveTierRoute default = (%q, %q, %v)", defTarget, defTier, okDef)
	}
}

func TestRTKResponsesFunctionCallOutputAndSpinners(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 50; i++ {
		b.WriteString("Downloading 10%\rDownloading 50%\rDownloading 100%\n")
	}
	doc := ojson.NewDocString(`{"model":"gpt-5","input":[{"type":"function_call_output","call_id":"c1","output":""}]}`)
	_ = doc.Set("input.0.output", b.String())

	cfg := DefaultConfig().RTK
	cfg.Enabled = true
	cfg.MinChars = 100

	changed, saved := ApplyRTKToPayload(doc, cfg)
	if !changed || saved <= 0 {
		t.Fatalf("expected Responses RTK savings, got changed=%v saved=%d", changed, saved)
	}
	out := doc.Get("input.0.output").String()
	if strings.Contains(out, "Downloading 10%") || !strings.Contains(out, "Downloading 100%") {
		t.Fatalf("expected spinner carriage-return overwrite collapsed, got: %q", out)
	}
}
