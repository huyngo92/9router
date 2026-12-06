package onehubui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func newTestEngine(enabled func() bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	assets := fstest.MapFS{
		"index.html":    {Data: []byte("<html>onehub</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	handler := newHandler(assets, enabled)
	engine.GET(BasePath+"/*filepath", handler)
	return engine
}

func TestServesIndexAndAssets(t *testing.T) {
	engine := newTestEngine(nil)
	cases := []struct {
		path, want, cache string
	}{
		{"/ui/", "onehub", "no-cache"},
		{"/ui/unknown/route", "onehub", "no-cache"},
		{"/ui/assets/app.js", "console.log", "immutable"},
		{"/ui/../../etc/passwd", "onehub", "no-cache"},
	}
	for _, tc := range cases {
		rr := httptest.NewRecorder()
		engine.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", tc.path, rr.Code)
		}
		if !strings.Contains(rr.Body.String(), tc.want) {
			t.Fatalf("%s: body = %q", tc.path, rr.Body.String())
		}
		if !strings.Contains(rr.Header().Get("Cache-Control"), tc.cache) {
			t.Fatalf("%s: cache-control = %q", tc.path, rr.Header().Get("Cache-Control"))
		}
	}
}

func TestDisableGateBlocksConsole(t *testing.T) {
	allow := true
	engine := newTestEngine(func() bool { return allow })

	rr := httptest.NewRecorder()
	engine.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/ui/", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("enabled status = %d, want 200", rr.Code)
	}

	allow = false
	for _, p := range []string{"/ui/", "/ui/assets/app.js", "/ui/settings"} {
		rr = httptest.NewRecorder()
		engine.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, p, nil))
		if rr.Code != http.StatusNotFound {
			t.Fatalf("%s when disabled: status = %d, want 404", p, rr.Code)
		}
	}
}

func TestEmbeddedIndexExists(t *testing.T) {
	if _, err := distFS.ReadFile("dist/index.html"); err != nil {
		t.Fatalf("embedded index.html missing: %v", err)
	}
}
