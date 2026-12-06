package management

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestListOneHubModels_EmptyModelsSerializesArrayNotNull(t *testing.T) {
	gin.SetMode(gin.TestMode)
	manager := coreauth.NewManager(nil, nil, nil)
	if _, err := manager.Register(context.Background(), &coreauth.Auth{
		ID:       "zero-models-auth",
		Provider: "claude",
		Attributes: map[string]string{
			"api_key":  "sk-test-empty-models-1234",
			"base_url": "https://api.example.com",
		},
	}); err != nil {
		t.Fatalf("register auth: %v", err)
	}

	h := NewHandlerWithoutConfigFilePath(&config.Config{AuthDir: t.TempDir()}, manager)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v8/management/onehub/models", nil)

	h.ListOneHubModels(c)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}

	raw := rec.Body.String()
	providers := ojson.Get(raw, "providers")
	if !providers.IsArray() || len(providers.Array()) != 1 {
		t.Fatalf("expected providers array with 1 entry, got: %s", raw)
	}
	models := providers.Array()[0].Get("models")
	if !models.IsArray() {
		t.Fatalf("expected models to serialize as JSON [] (not null), got: %s", raw)
	}
	sources := providers.Array()[0].Get("sources")
	if !sources.IsArray() || len(sources.Array()) != 1 {
		t.Fatalf("expected sources array with 1 entry, got: %s", raw)
	}
}
