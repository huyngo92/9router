package management

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestFullSystemBackupZipAndCloudSafeRestore(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("MANAGEMENT_PASSWORD", "test-mgmt-secret")

	// 1. Setup Source Server (simulating user's local machine on 127.0.0.1:8317)
	srcDir := t.TempDir()
	srcAuthDir := filepath.Join(srcDir, "auths")
	if err := os.MkdirAll(srcAuthDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcAuthDir, "claude-pro.json"), []byte(`{"type":"claude","email":"dev@example.com","access_token":"tok-claude-1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcAuthDir, "kiro-builder.json"), []byte(`{"type":"kiro","email":"aws@example.com","refresh_token":"tok-kiro-1"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	srcConfigYAML := `config-version: 8
server:
  host: "127.0.0.1"
  port: 8317
management:
  allow-remote: false
  secret-key: "local-secret"
access:
  api-keys:
    - "sk-onehub-local-main"
oauth:
  auth-dir: "` + filepath.ToSlash(srcAuthDir) + `"
openai-compatibility:
  - name: "nvidia-nim"
    base-url: "https://integrate.api.nvidia.com/v1"
    api-key-entries:
      - api-key: "nvapi-test-123"
    models:
      - name: "deepseek-ai/deepseek-r1"
        alias: "nim-deepseek-r1"
`
	srcCfgPath := filepath.Join(srcDir, "config.yaml")
	if err := os.WriteFile(srcCfgPath, []byte(srcConfigYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	srcCfg, err := config.LoadConfig(srcCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	onehubkeys.Configure(srcCfgPath)
	srcHandler := NewHandler(srcCfg, srcCfgPath, coreauth.NewManager(nil, nil, nil))

	// Export full .zip archive from Source Server
	wZip := httptest.NewRecorder()
	cZip, _ := gin.CreateTestContext(wZip)
	cZip.Request = httptest.NewRequest(http.MethodGet, "/v8/onehub/data/export.zip", nil)
	srcHandler.ExportOneHubZip(cZip)
	if wZip.Code != http.StatusOK {
		t.Fatalf("ExportOneHubZip status = %d, body = %s", wZip.Code, wZip.Body.String())
	}
	zipBytes := wZip.Body.Bytes()
	if len(zipBytes) < 100 || zipBytes[0] != 'P' || zipBytes[1] != 'K' {
		t.Fatalf("expected valid ZIP archive, got %d bytes", len(zipBytes))
	}

	// 2. Setup Target Server (simulating fresh Render container on 0.0.0.0:10000)
	dstDir := t.TempDir()
	dstAuthDir := filepath.Join(dstDir, "auths")
	if err := os.MkdirAll(dstAuthDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dstConfigYAML := `config-version: 8
server:
  host: "0.0.0.0"
  port: 10000
management:
  allow-remote: true
access:
  api-keys:
    - "sk-onehub-render-env"
oauth:
  auth-dir: "` + filepath.ToSlash(dstAuthDir) + `"
`
	dstCfgPath := filepath.Join(dstDir, "config.yaml")
	if err := os.WriteFile(dstCfgPath, []byte(dstConfigYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	dstCfg, err := config.LoadConfig(dstCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	onehubkeys.Configure(dstCfgPath)
	dstHandler := NewHandler(dstCfg, dstCfgPath, coreauth.NewManager(nil, nil, nil))

	// 3. Preview the .zip archive on Target Server before importing
	var previewBody bytes.Buffer
	mwPreview := multipart.NewWriter(&previewBody)
	fwPreview, err := mwPreview.CreateFormFile("file", "onehub-system-backup.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fwPreview.Write(zipBytes); err != nil {
		t.Fatal(err)
	}
	_ = mwPreview.Close()

	wPrev := httptest.NewRecorder()
	cPrev, _ := gin.CreateTestContext(wPrev)
	reqPrev := httptest.NewRequest(http.MethodPost, "/v8/onehub/data/preview", &previewBody)
	reqPrev.Header.Set("Content-Type", mwPreview.FormDataContentType())
	cPrev.Request = reqPrev
	dstHandler.PreviewOneHubImport(cPrev)
	if wPrev.Code != http.StatusOK {
		t.Fatalf("PreviewOneHubImport status = %d, body = %s", wPrev.Code, wPrev.Body.String())
	}
	var prevResp struct {
		Preview oneHubImportPreview `json:"preview"`
	}
	if err := json.Unmarshal(wPrev.Body.Bytes(), &prevResp); err != nil {
		t.Fatal(err)
	}
	if prevResp.Preview.OAuthCount != 2 || !prevResp.Preview.HasConfigYAML || prevResp.Preview.UpstreamProvidersCount != 1 {
		t.Fatalf("unexpected preview response: %+v", prevResp.Preview)
	}

	// 4. Import the .zip archive onto Target Server with cloud-safe network preservation
	var impBody bytes.Buffer
	mwImp := multipart.NewWriter(&impBody)
	_ = mwImp.WriteField("mode", "merge")
	_ = mwImp.WriteField("import_oauth", "true")
	_ = mwImp.WriteField("import_config", "true")
	_ = mwImp.WriteField("preserve_server_network", "true")
	_ = mwImp.WriteField("import_keys", "true")
	fwImp, err := mwImp.CreateFormFile("file", "onehub-system-backup.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fwImp.Write(zipBytes); err != nil {
		t.Fatal(err)
	}
	_ = mwImp.Close()

	wImp := httptest.NewRecorder()
	cImp, _ := gin.CreateTestContext(wImp)
	reqImp := httptest.NewRequest(http.MethodPost, "/v8/onehub/data/import", &impBody)
	reqImp.Header.Set("Content-Type", mwImp.FormDataContentType())
	cImp.Request = reqImp
	dstHandler.ImportOneHubData(cImp)
	if wImp.Code != http.StatusOK {
		t.Fatalf("ImportOneHubData status = %d, body = %s", wImp.Code, wImp.Body.String())
	}

	var impResp struct {
		Summary onehubkeys.ImportSummary `json:"summary"`
	}
	if err := json.Unmarshal(wImp.Body.Bytes(), &impResp); err != nil {
		t.Fatal(err)
	}
	if impResp.Summary.OAuthImported != 2 {
		t.Fatalf("expected 2 OAuth accounts imported, got %+v", impResp.Summary)
	}
	if !impResp.Summary.ConfigRestored || impResp.Summary.ProvidersImported != 1 {
		t.Fatalf("expected config restored with 1 provider, got %+v", impResp.Summary)
	}

	// Verify both OAuth files exist in Target Server's auth-dir
	for _, name := range []string{"claude-pro.json", "kiro-builder.json"} {
		if _, err := os.Stat(filepath.Join(dstAuthDir, name)); err != nil {
			t.Fatalf("expected restored OAuth file %s in dstAuthDir: %v", name, err)
		}
	}

	// Verify Target Server kept 0.0.0.0:10000 & dstAuthDir while gaining nvidia-nim and merged client API keys!
	reloadedCfg, err := config.LoadConfig(dstCfgPath)
	if err != nil {
		t.Fatalf("failed to reload target config.yaml: %v", err)
	}
	if reloadedCfg.Host != "0.0.0.0" || reloadedCfg.Port != 10000 {
		t.Fatalf("expected Render host/port 0.0.0.0:10000 preserved, got %s:%d", reloadedCfg.Host, reloadedCfg.Port)
	}
	if len(reloadedCfg.OpenAICompatibility) != 1 || reloadedCfg.OpenAICompatibility[0].Name != "nvidia-nim" {
		t.Fatalf("expected nvidia-nim restored in target config.yaml, got %+v", reloadedCfg.OpenAICompatibility)
	}
	if len(reloadedCfg.APIKeys) != 2 {
		t.Fatalf("expected both Render and local client API keys merged, got %v", reloadedCfg.APIKeys)
	}

	// 5. Verify ONEHUB_CLOUD_SEED round-trip auto-bootstraps a brand-new empty Render container after sleep!
	wSeed := httptest.NewRecorder()
	cSeed, _ := gin.CreateTestContext(wSeed)
	cSeed.Request = httptest.NewRequest(http.MethodGet, "/v8/management/onehub/data/cloud-seed", nil)
	srcHandler.ExportOneHubCloudSeed(cSeed)
	if wSeed.Code != http.StatusOK {
		t.Fatalf("ExportOneHubCloudSeed status = %d, body = %s", wSeed.Code, wSeed.Body.String())
	}
	var seedResp struct {
		Seed string `json:"seed"`
	}
	if err := json.Unmarshal(wSeed.Body.Bytes(), &seedResp); err != nil || seedResp.Seed == "" {
		t.Fatalf("invalid cloud seed response: %v", err)
	}
	t.Setenv("ONEHUB_CLOUD_SEED", seedResp.Seed)

	coldDir := t.TempDir()
	coldAuthDir := filepath.Join(coldDir, "auths")
	_ = os.MkdirAll(coldAuthDir, 0o700)
	coldCfgPath := filepath.Join(coldDir, "config.yaml")
	_ = os.WriteFile(coldCfgPath, []byte(`config-version: 8
server:
  host: "0.0.0.0"
  port: 10000
access:
  api-keys:
    - "onhub-key-evm-render"
oauth:
  auth-dir: "`+filepath.ToSlash(coldAuthDir)+`"
`), 0o600)
	coldCfg, err := config.LoadConfig(coldCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	onehubkeys.Configure(coldCfgPath)
	coldHandler := NewHandler(coldCfg, coldCfgPath, coreauth.NewManager(nil, nil, nil))
	seededCfg, seeded := coldHandler.BootstrapCloudSeedIfEmpty(nil)
	if !seeded || seededCfg == nil {
		t.Fatal("expected BootstrapCloudSeedIfEmpty to restore state on empty container")
	}
	if len(seededCfg.OpenAICompatibility) != 1 || seededCfg.OpenAICompatibility[0].Name != "nvidia-nim" {
		t.Fatalf("expected nvidia-nim restored from ONEHUB_CLOUD_SEED, got %+v", seededCfg.OpenAICompatibility)
	}
	if _, err := os.Stat(filepath.Join(coldAuthDir, "claude-pro.json")); err != nil {
		t.Fatalf("expected OAuth file restored from ONEHUB_CLOUD_SEED: %v", err)
	}
}
