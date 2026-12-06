package api

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubopt"
)

func TestOneHubModelsEndpoints(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "test-management-key")
	server := newTestServer(t)

	rr := oneHubMgmtRequest(t, server, http.MethodGet, "/v8/management/onehub/models", "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"providers"`) {
		t.Fatalf("list status = %d body=%s", rr.Code, rr.Body.String())
	}

	rr = oneHubMgmtRequest(t, server, http.MethodPost, "/v8/management/onehub/models/test", `{"model":""}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("empty model status = %d", rr.Code)
	}

	rr = oneHubMgmtRequest(t, server, http.MethodPost, "/v8/management/onehub/models/test", `{"model":"x","auth_index":"missing"}`)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("unknown auth status = %d", rr.Code)
	}

	rr = oneHubMgmtRequest(t, server, http.MethodPost, "/v8/management/onehub/models/test", `{"model":"no-such-model"}`)
	var result struct {
		OK     bool   `json:"ok"`
		Status int    `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode: %v body=%s", err, rr.Body.String())
	}
	if rr.Code != http.StatusOK || result.OK || result.Status < 400 || result.Error == "" || strings.HasPrefix(result.Error, "{") {
		t.Fatalf("unknown model result = %d %+v", rr.Code, result)
	}

	rr = oneHubMgmtRequest(t, server, http.MethodGet, "/v1/models", "")
	if rr.Code == http.StatusOK {
		t.Fatal("management key must not authenticate proxy routes")
	}
}

func TestOneHubAccountAlertsEndpoints(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "test-management-key")
	server := newTestServer(t)
	rr := oneHubMgmtRequest(t, server, http.MethodGet, "/v8/management/onehub/account-alerts", "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"alerts"`) {
		t.Fatalf("alerts status = %d body=%s", rr.Code, rr.Body.String())
	}
	rr = oneHubMgmtRequest(t, server, http.MethodPost, "/v8/management/onehub/account-alerts/missing/retry", "")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("retry unknown status = %d", rr.Code)
	}
	rr = oneHubMgmtRequest(t, server, http.MethodDelete, "/v8/management/onehub/account-alerts/missing", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("dismiss status = %d", rr.Code)
	}
}

func TestOneHubHealthFilterComboInjectionAndMultiProviderFailover(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "test-management-key")
	server := newTestServer(t)

	// 1. Block dead-model-x via management API and enable an auto-roll combo.
	rr := oneHubMgmtRequest(t, server, http.MethodPost, "/v8/management/onehub/models/health/block", `{"provider":"*","model":"dead-model-x","blocked":true}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"total_blocked":1`) {
		t.Fatalf("block status=%d body=%s", rr.Code, rr.Body.String())
	}

	cfg := onehubopt.Default().Config()
	cfg.HealthCheck.AutoRemoveUnhealthy = true
	cfg.Combos = []onehubopt.ModelCombo{
		{
			Name:     "auto-roll",
			Strategy: "round-robin",
			Enabled:  true,
			Models: []onehubopt.ComboTarget{
				{Model: "dead-provider-model", Provider: "prov-a", Tier: "free"},
				{Model: "healthy-provider-model", Provider: "prov-b", Tier: "free"},
			},
		},
	}
	if _, err := onehubopt.Default().SaveConfig(cfg); err != nil {
		t.Fatalf("save optimizer cfg: %v", err)
	}

	// 2. Verify transformOneHubModelList removes dead-model-x and injects auto-roll into /v1/models!
	rawCatalog := []byte(`{"object":"list","data":[{"id":"dead-model-x","object":"model"},{"id":"healthy-provider-model","object":"model"}]}`)
	transformed := server.transformOneHubModelList("openai", rawCatalog)
	if strings.Contains(string(transformed), "dead-model-x") {
		t.Fatalf("expected dead-model-x to be filtered out of /v1/models, got: %s", string(transformed))
	}
	if !strings.Contains(string(transformed), `"auto-roll"`) || !strings.Contains(string(transformed), `"healthy-provider-model"`) {
		t.Fatalf("expected auto-roll combo and healthy-provider-model in /v1/models, got: %s", string(transformed))
	}

	// Cleanup global state after test
	defer func() {
		onehubkeys.Default().UnblockAllModels()
		_, _ = onehubopt.Default().SaveConfig(onehubopt.DefaultConfig())
	}()

	// 3. Verify withOneHubMultiProviderFailover rolls over seamlessly when Provider 1 returns 429
	// and Provider 2 returns 200 OK within the exact same HTTP request!
	var seenModels []string
	r := gin.New()
	r.POST("/v1/chat/completions", onehubopt.Middleware(nil), server.withOneHubMultiProviderFailover(func(c *gin.Context) {
		body, _ := io.ReadAll(c.Request.Body)
		m := ojson.GetBytes(body, "model").String()
		seenModels = append(seenModels, m)
		if len(seenModels) == 1 {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": gin.H{"message": "provider A rate limited"}})
			return
		}
		c.JSON(http.StatusOK, gin.H{"id": "chatcmpl-ok", "model": m, "choices": []any{}})
	}))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"auto-roll","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK after multi-provider failover, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(seenModels) != 2 {
		t.Fatalf("expected 2 provider attempts, got %v", seenModels)
	}
	if rec.Header().Get("X-ONEhub-Combo-Attempts") != "2" {
		t.Fatalf("expected X-ONEhub-Combo-Attempts=2, got %q", rec.Header().Get("X-ONEhub-Combo-Attempts"))
	}
}
