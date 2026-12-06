package management

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/misc"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	log "github.com/sirupsen/logrus"
)

// Quota checks for OAuth subscription accounts.
//
// GET  /onehub/quota        returns what the proxy already knows without calling upstream
//                           (rate-limit headers observed on recent responses, Antigravity credits).
// POST /onehub/quota/check  asks the provider directly with the account's own token:
//   - codex:       GET  chatgpt.com/backend-api/wham/usage
//   - claude:      GET  api.anthropic.com/api/oauth/usage
//   - antigravity: POST <cloudcode base>/v1internal:fetchAvailableModels (per-model remaining fraction)
// All shapes are normalized into windows (used percent + reset time) and per-model quotas.

const (
	oneHubCodexUsageURL       = "https://chatgpt.com/backend-api/wham/usage"
	oneHubClaudeUsageURL      = "https://api.anthropic.com/api/oauth/usage"
	oneHubAntigravityBaseURL  = "https://daily-cloudcode-pa.googleapis.com"
	oneHubCodexUserAgent      = "codex-tui/0.154.0 (Mac OS 26.5.2; arm64) iTerm.app/3.6.11 (codex-tui; 0.154.0)"
	oneHubQuotaMaxBody        = 4 << 20
	oneHubQuotaProviderCodex  = "codex"
	oneHubQuotaProviderClaude = "claude"
	oneHubQuotaProviderAGY    = "antigravity"
)

type oneHubQuotaWindow struct {
	ID            string  `json:"id"`
	Label         string  `json:"label"`
	UsedPercent   float64 `json:"used_percent"`
	ResetsAt      string  `json:"resets_at,omitempty"`
	WindowSeconds int64   `json:"window_seconds,omitempty"`
}

type oneHubQuotaModel struct {
	Model            string  `json:"model"`
	Label            string  `json:"label,omitempty"`
	RemainingPercent float64 `json:"remaining_percent"`
	ResetsAt         string  `json:"resets_at,omitempty"`
}

type oneHubQuotaCredits struct {
	Amount    float64 `json:"amount"`
	Available bool    `json:"available"`
	Unlimited bool    `json:"unlimited,omitempty"`
	Label     string  `json:"label,omitempty"`
}

type oneHubQuotaResult struct {
	AuthIndex    string                   `json:"auth_index"`
	Provider     string                   `json:"provider"`
	Name         string                   `json:"name"`
	Account      string                   `json:"account,omitempty"`
	Disabled     bool                     `json:"disabled,omitempty"`
	Supported    bool                     `json:"supported"`
	Source       string                   `json:"source,omitempty"` // "live" or "observed"
	Plan         string                   `json:"plan,omitempty"`
	LimitReached bool                     `json:"limit_reached,omitempty"`
	Windows      []oneHubQuotaWindow      `json:"windows,omitempty"`
	Models       []oneHubQuotaModel       `json:"models,omitempty"`
	Credits      *oneHubQuotaCredits      `json:"credits,omitempty"`
	ObservedAt   string                   `json:"observed_at,omitempty"`
	CheckedAt    string                   `json:"checked_at,omitempty"`
	Error        string                   `json:"error,omitempty"`
	Status       int                      `json:"status,omitempty"`
	Alert        *onehubkeys.AccountAlert `json:"alert,omitempty"`
}

func oneHubQuotaLiveSupported(provider string) bool {
	switch provider {
	case oneHubQuotaProviderCodex, oneHubQuotaProviderClaude, oneHubQuotaProviderAGY:
		return true
	}
	return false
}

// ListOneHubQuota returns cached quota knowledge for every OAuth account without upstream calls.
func (h *Handler) ListOneHubQuota(c *gin.Context) {
	h.mu.Lock()
	manager := h.authManager
	host := h.pluginHost
	h.mu.Unlock()
	if manager == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "core auth manager unavailable"})
		return
	}
	out := make([]oneHubQuotaResult, 0)
	for _, auth := range manager.List() {
		if auth == nil || !isAuthFileListable(auth) {
			continue
		}
		if kind, _ := auth.AccountInfo(); kind == "api_key" {
			continue
		}
		item := oneHubObservedQuota(auth)
		if !item.Supported && host != nil && host.HasQuotaProviderContext(c.Request.Context(), auth.Provider) {
			item.Supported = true
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Name < out[j].Name
	})
	c.JSON(http.StatusOK, gin.H{"accounts": out})
}

// CheckOneHubQuota asks the provider for the live quota of one account.
func (h *Handler) CheckOneHubQuota(c *gin.Context) {
	var req struct {
		AuthIndex string `json:"auth_index"`
	}
	if errBind := c.ShouldBindJSON(&req); errBind != nil || strings.TrimSpace(req.AuthIndex) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "auth_index is required"})
		return
	}
	auth := h.authByIndex(strings.TrimSpace(req.AuthIndex))
	if auth == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "auth not found"})
		return
	}
	result := oneHubObservedQuota(auth)
	if !oneHubQuotaLiveSupported(result.Provider) {
		h.mu.Lock()
		host := h.pluginHost
		h.mu.Unlock()
		if host != nil {
			quotaResp, handled, errFetch := host.FetchQuota(c.Request.Context(), pluginapi.QuotaFetchRequest{
				AuthIndex:  auth.Index,
				AuthID:     auth.ID,
				Provider:   auth.Provider,
				Metadata:   auth.Metadata,
				Attributes: auth.Attributes,
			})
			if handled {
				result.CheckedAt = time.Now().UTC().Format(time.RFC3339)
				result.Supported = true
				if errFetch != nil {
					result.Error = errFetch.Error()
					result.Status = http.StatusBadGateway
					c.JSON(http.StatusOK, result)
					return
				}
				live := oneHubQuotaFromPluginResponse(quotaResp)
				live.AuthIndex, live.Provider, live.Name, live.Account, live.Disabled = result.AuthIndex, result.Provider, result.Name, result.Account, result.Disabled
				live.Supported, live.Source, live.CheckedAt, live.Alert = true, "live", result.CheckedAt, result.Alert
				if live.Plan == "" {
					live.Plan = result.Plan
				}
				c.JSON(http.StatusOK, live)
				return
			}
		}
		result.Error = "Nhà cung cấp này chưa hỗ trợ kiểm tra quota trực tiếp"
		c.JSON(http.StatusOK, result)
		return
	}

	live, status, errProbe := h.probeOneHubQuota(c.Request.Context(), auth)
	result.CheckedAt = time.Now().UTC().Format(time.RFC3339)
	if errProbe != nil {
		result.Error = errProbe.Error()
		result.Status = status
		if alert := onehubkeys.ParseAccountAlert(errProbe.Error()); alert != nil {
			alert.AuthIndex = result.AuthIndex
			alert.AuthID = auth.ID
			alert.Provider = result.Provider
			alert.At = time.Now().UTC()
			onehubkeys.Default().SetAlert(*alert)
			result.Alert = alert
			result.Error = alert.Message
		} else if msg := ojson.Get(result.Error, "error.message"); msg.Exists() && msg.String() != "" {
			result.Error = msg.String()
		}
		c.JSON(http.StatusOK, result)
		return
	}
	live.AuthIndex, live.Provider, live.Name, live.Account, live.Disabled = result.AuthIndex, result.Provider, result.Name, result.Account, result.Disabled
	live.Supported, live.Source, live.CheckedAt = true, "live", result.CheckedAt
	if live.Credits == nil {
		live.Credits = result.Credits
	}
	if live.Plan == "" {
		live.Plan = result.Plan
	}
	c.JSON(http.StatusOK, live)
}

// oneHubObservedQuota builds a result from data the proxy already holds.
func oneHubObservedQuota(auth *coreauth.Auth) oneHubQuotaResult {
	src := oneHubSourceFromAuth(auth)
	provider := strings.ToLower(strings.TrimSpace(auth.Provider))
	r := oneHubQuotaResult{
		AuthIndex: src.AuthIndex,
		Provider:  provider,
		Name:      src.Name,
		Account:   src.Account,
		Disabled:  src.Disabled,
		Supported: oneHubQuotaLiveSupported(provider) || coreauth.ProviderSupportsQuotaObservation(provider),
	}
	if plan := strings.TrimSpace(authAttributeOrMeta(auth, "plan_type")); plan != "" {
		r.Plan = plan
	}
	if coreauth.ProviderSupportsQuotaObservation(provider) && len(auth.Quota.Signals) > 0 {
		windows, plan, reached := oneHubWindowsFromSignals(provider, auth.Quota.Signals, auth.Quota.ObservedAt)
		if len(windows) > 0 || reached {
			r.Windows, r.LimitReached, r.Source = windows, reached, "observed"
			r.ObservedAt = auth.Quota.ObservedAt.UTC().Format(time.RFC3339)
		}
		if plan != "" {
			r.Plan = plan
		}
	}
	if provider == oneHubQuotaProviderAGY {
		if hint, ok := coreauth.GetAntigravityCreditsHint(auth.ID); ok && hint.Known {
			r.Credits = &oneHubQuotaCredits{Amount: hint.CreditAmount, Available: hint.Available, Label: "Google One AI credits"}
			if hint.PaidTierID != "" && r.Plan == "" {
				r.Plan = hint.PaidTierID
			}
		}
	}
	r.Alert = onehubkeys.Default().AlertFor(r.AuthIndex)
	return r
}

func authAttributeOrMeta(auth *coreauth.Auth, key string) string {
	if v := authAttribute(auth, key); v != "" {
		return v
	}
	if auth != nil && auth.Metadata != nil {
		if v, ok := auth.Metadata[key].(string); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (h *Handler) probeOneHubQuota(ctx context.Context, auth *coreauth.Auth) (oneHubQuotaResult, int, error) {
	token, errToken := h.resolveTokenForAuth(ctx, auth, "")
	if errToken != nil || strings.TrimSpace(token) == "" {
		return oneHubQuotaResult{}, 0, fmt.Errorf("không lấy được token của tài khoản (thử đăng nhập lại)")
	}
	provider := strings.ToLower(strings.TrimSpace(auth.Provider))
	var (
		method, url string
		body        io.Reader
		headers     = map[string]string{"Authorization": "Bearer " + token, "Accept": "application/json"}
	)
	switch provider {
	case oneHubQuotaProviderCodex:
		method, url = http.MethodGet, oneHubCodexUsageURL
		headers["User-Agent"] = oneHubCodexUserAgent
		headers["Originator"] = "codex-tui"
		if accountID := authAttributeOrMeta(auth, "account_id"); accountID != "" {
			headers["ChatGPT-Account-Id"] = accountID
		}
	case oneHubQuotaProviderClaude:
		method, url = http.MethodGet, oneHubClaudeUsageURL
		headers["anthropic-beta"] = "oauth-2025-04-20"
	case oneHubQuotaProviderAGY:
		base := strings.TrimSuffix(authAttributeOrMeta(auth, "base_url"), "/")
		if base == "" {
			base = oneHubAntigravityBaseURL
		}
		method, url = http.MethodPost, base+"/v1internal:fetchAvailableModels"
		doc := ojson.NewDocString(`{}`)
		if project := authAttributeOrMeta(auth, "project_id"); project != "" {
			_ = doc.Set("project", project)
		}
		body = strings.NewReader(doc.String())
		headers["Content-Type"] = "application/json"
		headers["User-Agent"] = misc.AntigravityLoadCodeAssistUserAgent(authAttributeOrMeta(auth, "user_agent"))
	default:
		return oneHubQuotaResult{}, 0, fmt.Errorf("unsupported provider")
	}

	req, errReq := http.NewRequestWithContext(ctx, method, url, body)
	if errReq != nil {
		return oneHubQuotaResult{}, 0, errReq
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{Transport: h.apiCallTransport(auth, "")}
	resp, errDo := client.Do(req)
	if errDo != nil {
		log.WithError(errDo).Debug("onehub quota probe failed")
		return oneHubQuotaResult{}, http.StatusBadGateway, fmt.Errorf("không kết nối được tới nhà cung cấp")
	}
	defer func() {
		if errClose := resp.Body.Close(); errClose != nil {
			log.WithError(errClose).Debug("onehub quota probe: close body")
		}
	}()
	data, errRead := io.ReadAll(io.LimitReader(resp.Body, oneHubQuotaMaxBody))
	if errRead != nil {
		return oneHubQuotaResult{}, http.StatusBadGateway, errRead
	}
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(data))
		if msg == "" {
			msg = resp.Status
		}
		return oneHubQuotaResult{}, resp.StatusCode, fmt.Errorf("%s", msg)
	}

	now := time.Now()
	var r oneHubQuotaResult
	switch provider {
	case oneHubQuotaProviderCodex:
		r = parseOneHubCodexUsage(data, now)
	case oneHubQuotaProviderClaude:
		r = parseOneHubClaudeUsage(data)
	case oneHubQuotaProviderAGY:
		r = parseOneHubAntigravityModels(data)
	}
	if len(r.Windows) == 0 && len(r.Models) == 0 && r.Credits == nil {
		return oneHubQuotaResult{}, resp.StatusCode, fmt.Errorf("nhà cung cấp không trả về thông tin quota")
	}
	return r, resp.StatusCode, nil
}

// ---- Parsers (pure, unit tested) -------------------------------------------

func parseOneHubCodexUsage(data []byte, now time.Time) oneHubQuotaResult {
	root := ojson.ParseBytes(data)
	r := oneHubQuotaResult{Plan: root.Get("plan_type").String()}
	rl := root.Get("rate_limit")
	r.LimitReached = rl.Get("limit_reached").Bool() || (rl.Get("allowed").Exists() && !rl.Get("allowed").Bool())
	for _, w := range []struct{ key, id string }{{"primary_window", "primary"}, {"secondary_window", "secondary"}} {
		if win := rl.Get(w.key); win.IsObject() {
			r.Windows = append(r.Windows, codexWindow(w.id, "", win, now))
		}
	}
	root.Get("additional_rate_limits").ForEach(func(_, item ojson.Result) bool {
		name := firstNonEmptyText(item.Get("limit_name").String(), item.Get("metered_feature").String())
		inner := item.Get("rate_limit")
		for _, w := range []struct{ key, id string }{{"primary_window", "primary"}, {"secondary_window", "secondary"}} {
			if win := inner.Get(w.key); win.IsObject() {
				r.Windows = append(r.Windows, codexWindow(name+"-"+w.id, name, win, now))
			}
		}
		return len(r.Windows) < 12
	})
	if credits := root.Get("credits"); credits.IsObject() {
		balance, _ := strconv.ParseFloat(strings.TrimSpace(credits.Get("balance").String()), 64)
		if credits.Get("has_credits").Bool() || credits.Get("unlimited").Bool() || balance > 0 {
			r.Credits = &oneHubQuotaCredits{Amount: balance, Available: credits.Get("has_credits").Bool() || credits.Get("unlimited").Bool(), Unlimited: credits.Get("unlimited").Bool(), Label: "Codex credits"}
		}
	}
	return r
}

func codexWindow(id, name string, win ojson.Result, now time.Time) oneHubQuotaWindow {
	seconds := win.Get("limit_window_seconds").Int()
	w := oneHubQuotaWindow{ID: id, UsedPercent: clampPercent(win.Get("used_percent").Float()), WindowSeconds: seconds}
	w.Label = windowLabel(seconds, id)
	if name != "" {
		w.Label = name + " · " + w.Label
	}
	if at := win.Get("reset_at").Int(); at > 0 {
		w.ResetsAt = time.Unix(at, 0).UTC().Format(time.RFC3339)
	} else if after := win.Get("reset_after_seconds").Int(); after > 0 {
		w.ResetsAt = now.Add(time.Duration(after) * time.Second).UTC().Format(time.RFC3339)
	}
	return w
}

var oneHubClaudeWindowLabels = map[string]string{
	"five_hour":            "5 giờ",
	"seven_day":            "7 ngày",
	"seven_day_opus":       "7 ngày · Opus",
	"seven_day_sonnet":     "7 ngày · Sonnet",
	"seven_day_oauth_apps": "7 ngày · ứng dụng OAuth",
	"extra_usage":          "Dùng thêm (extra usage)",
}

func parseOneHubClaudeUsage(data []byte) oneHubQuotaResult {
	var r oneHubQuotaResult
	ojson.ParseBytes(data).ForEach(func(key, value ojson.Result) bool {
		util := value.Get("utilization")
		if !value.IsObject() || !util.Exists() || util.Type == ojson.Null {
			return true
		}
		id := key.String()
		label := oneHubClaudeWindowLabels[id]
		if label == "" {
			label = strings.ReplaceAll(id, "_", " ")
		}
		w := oneHubQuotaWindow{ID: id, Label: label, UsedPercent: clampPercent(util.Float())}
		if t := value.Get("resets_at"); t.Exists() && t.String() != "" {
			w.ResetsAt = t.String()
		}
		switch id {
		case "five_hour":
			w.WindowSeconds = 5 * 3600
		case "seven_day", "seven_day_opus", "seven_day_sonnet", "seven_day_oauth_apps":
			w.WindowSeconds = 7 * 86400
		}
		if w.UsedPercent >= 100 {
			r.LimitReached = true
		}
		r.Windows = append(r.Windows, w)
		return true
	})
	sort.SliceStable(r.Windows, func(i, j int) bool { return claudeWindowRank(r.Windows[i].ID) < claudeWindowRank(r.Windows[j].ID) })
	return r
}

func claudeWindowRank(id string) int {
	order := []string{"five_hour", "seven_day", "seven_day_opus", "seven_day_sonnet", "seven_day_oauth_apps", "extra_usage"}
	for i, v := range order {
		if v == id {
			return i
		}
	}
	return len(order)
}

func parseOneHubAntigravityModels(data []byte) oneHubQuotaResult {
	var r oneHubQuotaResult
	add := func(id string, m ojson.Result) {
		q := m.Get("quotaInfo")
		if !q.IsObject() {
			return
		}
		model := oneHubQuotaModel{Model: id, Label: m.Get("displayName").String()}
		if f := q.Get("remainingFraction"); f.Exists() {
			model.RemainingPercent = clampPercent(f.Float() * 100)
		} // a missing fraction means the quota is used up
		if t := q.Get("resetTime"); t.Exists() {
			model.ResetsAt = t.String()
		}
		r.Models = append(r.Models, model)
	}
	models := ojson.ParseBytes(data).Get("models")
	switch {
	case models.IsObject():
		models.ForEach(func(key, value ojson.Result) bool {
			add(key.String(), value)
			return true
		})
	case models.IsArray():
		for _, m := range models.Array() {
			add(firstNonEmptyText(m.Get("model").String(), m.Get("id").String(), m.Get("name").String()), m)
		}
	}
	sort.Slice(r.Models, func(i, j int) bool { return r.Models[i].Model < r.Models[j].Model })
	for _, m := range r.Models {
		if m.RemainingPercent <= 0 {
			r.LimitReached = true
			break
		}
	}
	return r
}

// oneHubWindowsFromSignals converts observed rate-limit headers into windows.
func oneHubWindowsFromSignals(provider string, signals map[string]string, observedAt time.Time) ([]oneHubQuotaWindow, string, bool) {
	get := func(key string) string {
		for k, v := range signals {
			if strings.EqualFold(k, key) {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	num := func(key string) (float64, bool) {
		v, err := strconv.ParseFloat(get(key), 64)
		return v, err == nil
	}
	var windows []oneHubQuotaWindow
	reached := false
	plan := ""
	switch provider {
	case oneHubQuotaProviderCodex:
		plan = get("x-codex-plan-type")
		reached = strings.EqualFold(get("x-codex-limit-reached"), "true")
		for _, id := range []string{"primary", "secondary"} {
			used, ok := num("x-codex-" + id + "-used-percent")
			if !ok {
				continue
			}
			w := oneHubQuotaWindow{ID: id, UsedPercent: clampPercent(used)}
			if mins, okMins := num("x-codex-" + id + "-window-minutes"); okMins {
				w.WindowSeconds = int64(mins * 60)
			}
			w.Label = windowLabel(w.WindowSeconds, id)
			if at, okAt := num("x-codex-" + id + "-reset-at"); okAt && at > 0 {
				w.ResetsAt = time.Unix(int64(at), 0).UTC().Format(time.RFC3339)
			} else if after, okAfter := num("x-codex-" + id + "-reset-after-seconds"); okAfter && !observedAt.IsZero() {
				w.ResetsAt = observedAt.Add(time.Duration(after) * time.Second).UTC().Format(time.RFC3339)
			}
			windows = append(windows, w)
		}
	case oneHubQuotaProviderClaude:
		const prefix = "anthropic-ratelimit-unified-"
		for k, v := range signals {
			lower := strings.ToLower(k)
			if !strings.HasPrefix(lower, prefix) || !strings.HasSuffix(lower, "-utilization") {
				continue
			}
			id := strings.TrimSuffix(strings.TrimPrefix(lower, prefix), "-utilization")
			frac, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			if err != nil {
				continue
			}
			w := oneHubQuotaWindow{ID: id, Label: claudeHeaderWindowLabel(id), UsedPercent: clampPercent(frac * 100)}
			if reset, okReset := num(prefix + id + "-reset"); okReset && reset > 0 {
				w.ResetsAt = time.Unix(int64(reset), 0).UTC().Format(time.RFC3339)
			}
			windows = append(windows, w)
		}
		reached = strings.EqualFold(get(prefix+"status"), "rejected")
		sort.Slice(windows, func(i, j int) bool { return windows[i].ID < windows[j].ID })
	}
	return windows, plan, reached
}

func claudeHeaderWindowLabel(id string) string {
	switch id {
	case "5h":
		return "5 giờ"
	case "7d":
		return "7 ngày"
	case "7d_opus", "7d-opus":
		return "7 ngày · Opus"
	case "7d_sonnet", "7d-sonnet":
		return "7 ngày · Sonnet"
	}
	return id
}

func windowLabel(seconds int64, fallback string) string {
	switch {
	case seconds <= 0:
		if fallback == "primary" {
			return "Ngắn hạn"
		}
		if fallback == "secondary" {
			return "Dài hạn"
		}
		return fallback
	case seconds%86400 == 0:
		return fmt.Sprintf("%d ngày", seconds/86400)
	case seconds%3600 == 0:
		return fmt.Sprintf("%d giờ", seconds/3600)
	default:
		return fmt.Sprintf("%d phút", seconds/60)
	}
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return math.Round(v*10) / 10
}

func firstNonEmptyText(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func oneHubQuotaFromPluginResponse(resp pluginapi.QuotaFetchResponse) oneHubQuotaResult {
	var out oneHubQuotaResult
	if resp.Subscription != nil {
		out.Plan = firstNonEmptyText(resp.Subscription.TierName, resp.Subscription.Plan, resp.Subscription.TierID)
	}
	for gi, g := range resp.Groups {
		groupName := strings.TrimSpace(g.DisplayName)
		for bi, b := range g.Buckets {
			used := clampPercent((1 - b.RemainingFraction) * 100)
			if b.RemainingFraction <= 0 {
				out.LimitReached = true
			}
			label := firstNonEmptyText(b.Window, b.Description, groupName)
			if groupName != "" && b.Window != "" && !strings.EqualFold(groupName, b.Window) {
				label = groupName + " · " + b.Window
			}
			if label == "" {
				label = fmt.Sprintf("Hạn mức %d", bi+1)
			}
			out.Windows = append(out.Windows, oneHubQuotaWindow{
				ID:          fmt.Sprintf("g%d_b%d", gi, bi),
				Label:       label,
				UsedPercent: used,
				ResetsAt:    strings.TrimSpace(b.ResetTime),
			})
		}
	}
	for _, m := range resp.Summary {
		keyLower := strings.ToLower(m.Key + " " + m.Label)
		if strings.Contains(keyLower, "remain") || strings.Contains(keyLower, "credit") || strings.Contains(keyLower, "balance") || strings.Contains(keyLower, "còn") {
			label := strings.TrimSpace(m.Label)
			if m.Unit != "" && !strings.Contains(label, m.Unit) {
				label = strings.TrimSpace(label + " (" + m.Unit + ")")
			}
			out.Credits = &oneHubQuotaCredits{
				Amount:    math.Round(m.Value*100) / 100,
				Available: m.Value > 0,
				Label:     firstNonEmptyText(label, "Credits"),
			}
			break
		}
	}
	return out
}
