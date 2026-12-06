package management

import (
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestParseOneHubCodexUsage(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"plan_type":"pro","rate_limit":{"allowed":true,"limit_reached":false,
	"primary_window":{"used_percent":42.5,"limit_window_seconds":18000,"reset_after_seconds":600},
	"secondary_window":{"used_percent":7,"limit_window_seconds":604800,"reset_at":1800500000}},
	"additional_rate_limits":[{"limit_name":"GPT-Spark","rate_limit":{"primary_window":{"used_percent":100,"limit_window_seconds":18000}}}],
	"credits":{"has_credits":true,"unlimited":false,"balance":"12.5"}}`)
	r := parseOneHubCodexUsage(body, now)
	if r.Plan != "pro" || r.LimitReached || len(r.Windows) != 3 {
		t.Fatalf("unexpected result: %+v", r)
	}
	if w := r.Windows[0]; w.Label != "5 giờ" || w.UsedPercent != 42.5 || w.ResetsAt != now.Add(600*time.Second).UTC().Format(time.RFC3339) {
		t.Fatalf("primary window = %+v", w)
	}
	if w := r.Windows[1]; w.Label != "7 ngày" || w.ResetsAt != time.Unix(1800500000, 0).UTC().Format(time.RFC3339) {
		t.Fatalf("secondary window = %+v", w)
	}
	if w := r.Windows[2]; w.Label != "GPT-Spark · 5 giờ" || w.UsedPercent != 100 {
		t.Fatalf("additional window = %+v", w)
	}
	if r.Credits == nil || r.Credits.Amount != 12.5 || !r.Credits.Available {
		t.Fatalf("credits = %+v", r.Credits)
	}
	if blocked := parseOneHubCodexUsage([]byte(`{"rate_limit":{"allowed":false}}`), now); !blocked.LimitReached {
		t.Fatal("allowed=false must mark the limit as reached")
	}
}

func TestParseOneHubClaudeUsage(t *testing.T) {
	body := []byte(`{"seven_day":{"utilization":35,"resets_at":"2026-11-30T00:00:00Z"},"five_hour":{"utilization":100.4,"resets_at":"2026-11-23T08:00:00Z"},
	"seven_day_opus":{"utilization":null},"seven_day_oauth_apps":null,"extra_usage":{"is_enabled":false,"utilization":0}}`)
	r := parseOneHubClaudeUsage(body)
	if len(r.Windows) != 3 || r.Windows[0].ID != "five_hour" || r.Windows[1].ID != "seven_day" || r.Windows[2].ID != "extra_usage" {
		t.Fatalf("windows = %+v", r.Windows)
	}
	if r.Windows[0].UsedPercent != 100 || !r.LimitReached || r.Windows[0].WindowSeconds != 18000 || r.Windows[1].Label != "7 ngày" {
		t.Fatalf("unexpected values: %+v", r)
	}
}

func TestParseOneHubAntigravityModels(t *testing.T) {
	body := []byte(`{"models":{
	"gemini-3-flash":{"displayName":"Gemini 3 Flash","quotaInfo":{"remainingFraction":0.8,"resetTime":"2026-11-23T10:00:00Z"}},
	"claude-opus-5-5-high":{"displayName":"Claude Opus 5.5","quotaInfo":{"resetTime":"2026-11-23T12:00:00Z"}},
	"chat_internal":{"displayName":"internal"}}}`)
	r := parseOneHubAntigravityModels(body)
	if len(r.Models) != 2 || r.Models[0].Model != "claude-opus-5-5-high" || r.Models[0].RemainingPercent != 0 || r.Models[1].RemainingPercent != 80 || !r.LimitReached {
		t.Fatalf("unexpected result: %+v", r)
	}
	arr := parseOneHubAntigravityModels([]byte(`{"models":[{"model":"m1","quotaInfo":{"remainingFraction":1}}]}`))
	if len(arr.Models) != 1 || arr.Models[0].RemainingPercent != 100 || arr.LimitReached {
		t.Fatalf("array form: %+v", arr)
	}
}

func TestOneHubWindowsFromSignals(t *testing.T) {
	observed := time.Unix(1_800_000_000, 0)
	codex, plan, reached := oneHubWindowsFromSignals("codex", map[string]string{
		"X-Codex-Plan-Type":                   "plus",
		"X-Codex-Primary-Used-Percent":        "12",
		"X-Codex-Primary-Window-Minutes":      "300",
		"X-Codex-Primary-Reset-After-Seconds": "60",
		"X-Codex-Limit-Reached":               "true",
	}, observed)
	if plan != "plus" || !reached || len(codex) != 1 || codex[0].Label != "5 giờ" || codex[0].UsedPercent != 12 || codex[0].ResetsAt != observed.Add(time.Minute).UTC().Format(time.RFC3339) {
		t.Fatalf("codex signals: %+v %q %v", codex, plan, reached)
	}
	claude, _, rejected := oneHubWindowsFromSignals("claude", map[string]string{
		"anthropic-ratelimit-unified-5h-utilization": "0.25",
		"anthropic-ratelimit-unified-5h-reset":       "1800003600",
		"anthropic-ratelimit-unified-7d-utilization": "0.5",
		"anthropic-ratelimit-unified-status":         "allowed",
	}, observed)
	if rejected || len(claude) != 2 || claude[0].Label != "5 giờ" || claude[0].UsedPercent != 25 || claude[1].UsedPercent != 50 {
		t.Fatalf("claude signals: %+v", claude)
	}
}

func TestOneHubQuotaFromPluginResponse(t *testing.T) {
	resp := pluginapi.QuotaFetchResponse{
		Subscription: &pluginapi.QuotaSubscription{TierName: "KIRO PRO"},
		Summary: []pluginapi.QuotaMetric{
			{Key: "remaining_credits", Label: "Credits còn lại", Value: 420.5},
		},
		Groups: []pluginapi.QuotaGroup{
			{
				DisplayName: "Kiro Monthly",
				Buckets: []pluginapi.QuotaBucket{
					{Window: "Base", RemainingFraction: 0.65, ResetTime: "2026-12-31T00:00:00Z"},
				},
			},
		},
	}
	r := oneHubQuotaFromPluginResponse(resp)
	if r.Plan != "KIRO PRO" || r.LimitReached || len(r.Windows) != 1 {
		t.Fatalf("unexpected plugin quota result: %+v", r)
	}
	if r.Windows[0].UsedPercent != 35 || r.Windows[0].Label != "Kiro Monthly · Base" {
		t.Fatalf("unexpected window: %+v", r.Windows[0])
	}
	if r.Credits == nil || r.Credits.Amount != 420.5 || !r.Credits.Available {
		t.Fatalf("unexpected credits: %+v", r.Credits)
	}
}
