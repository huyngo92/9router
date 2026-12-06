package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
)

func oneHubMgmtRequest(t *testing.T, s *Server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-management-key")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	s.engine.ServeHTTP(rr, req)
	return rr
}

func TestOneHubClientKeysLifecycle(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "test-management-key")
	server := newTestServer(t)
	if err := os.WriteFile(server.configFilePath, []byte("config-version: 8\naccess:\n  api-keys:\n    - test-key\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	rr := oneHubMgmtRequest(t, server, http.MethodPost, "/v8/management/onehub/client-keys", `{"name":"Alice","group":"Team A","tags":["Dev"," dev "],"note":"laptop"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("create status = %d body=%s", rr.Code, rr.Body.String())
	}
	var created struct {
		Key onehubkeys.Entry `json:"key"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if !strings.HasPrefix(created.Key.Key, "sk-onehub-") || created.Key.ID != onehubkeys.KeyID(created.Key.Key) {
		t.Fatalf("unexpected created key: %+v", created.Key)
	}
	data, _ := os.ReadFile(server.configFilePath)
	if !strings.Contains(string(data), created.Key.Key) {
		t.Fatalf("config missing new key:\n%s", data)
	}

	rr = oneHubMgmtRequest(t, server, http.MethodGet, "/v8/management/onehub/client-keys", "")
	var list struct {
		Keys   []onehubkeys.Entry `json:"keys"`
		Groups []string           `json:"groups"`
		Tags   []string           `json:"tags"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v body=%s", err, rr.Body.String())
	}
	if len(list.Keys) != 2 || list.Keys[1].Meta.Name != "Alice" || len(list.Groups) != 1 || len(list.Tags) != 1 || list.Tags[0] != "dev" {
		t.Fatalf("unexpected list: %s", rr.Body.String())
	}

	rr = oneHubMgmtRequest(t, server, http.MethodDelete, "/v8/management/onehub/client-keys/"+created.Key.ID, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("delete status = %d body=%s", rr.Code, rr.Body.String())
	}
	data, _ = os.ReadFile(server.configFilePath)
	if strings.Contains(string(data), created.Key.Key) {
		t.Fatalf("config still has deleted key:\n%s", data)
	}
	rr = oneHubMgmtRequest(t, server, http.MethodPatch, "/v8/management/onehub/client-keys/"+created.Key.ID, `{"name":"x"}`)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("patch deleted key status = %d", rr.Code)
	}
}

func TestOneHubDisabledClientKeyIsRejected(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "test-management-key")
	server := newTestServer(t)
	id := onehubkeys.KeyID("test-key")

	models := func() int {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Header.Set("Authorization", "Bearer test-key")
		rr := httptest.NewRecorder()
		server.engine.ServeHTTP(rr, req)
		return rr.Code
	}
	if code := models(); code != http.StatusOK {
		t.Fatalf("initial status = %d", code)
	}
	if rr := oneHubMgmtRequest(t, server, http.MethodPatch, "/v8/management/onehub/client-keys/"+id, `{"disabled":true}`); rr.Code != http.StatusOK {
		t.Fatalf("disable status = %d body=%s", rr.Code, rr.Body.String())
	}
	if code := models(); code != http.StatusForbidden {
		t.Fatalf("disabled status = %d, want 403", code)
	}
	if rr := oneHubMgmtRequest(t, server, http.MethodPatch, "/v8/management/onehub/client-keys/"+id, `{"disabled":false}`); rr.Code != http.StatusOK {
		t.Fatalf("enable status = %d", rr.Code)
	}
	if code := models(); code != http.StatusOK {
		t.Fatalf("re-enabled status = %d", code)
	}
}
