// Package onehubui serves the embedded ONEhub web console.
//
// The console is a static single-page application built from the web/ folder
// (see web/README.md) into internal/onehubui/dist and embedded into the binary,
// so no external download or container runtime is needed at runtime.
package onehubui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
	log "github.com/sirupsen/logrus"
)

// BasePath is the URL prefix where the console is served.
const BasePath = "/ui"

//go:embed all:dist
var distFS embed.FS

// Register mounts the console routes unconditionally on the given engine.
func Register(engine *gin.Engine) {
	RegisterWithGate(engine, nil)
}

// RegisterWithGate mounts the console routes on the given engine, consulting
// enabled on every request when non-nil so runtime reloads of
// management.disable-control-panel take effect immediately.
func RegisterWithGate(engine *gin.Engine, enabled func() bool) {
	if engine == nil {
		return
	}
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		log.WithError(err).Error("onehub ui: failed to open embedded assets")
		return
	}
	handler := newHandler(sub, enabled)
	redirect := func(c *gin.Context) {
		if enabled != nil && !enabled() {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		c.Redirect(http.StatusFound, BasePath+"/")
	}
	engine.GET(BasePath, redirect)
	engine.HEAD(BasePath, redirect)
	engine.GET(BasePath+"/*filepath", handler)
	engine.HEAD(BasePath+"/*filepath", handler)
}

func newHandler(assets fs.FS, enabled func() bool) gin.HandlerFunc {
	fileServer := http.FileServer(http.FS(assets))
	return func(c *gin.Context) {
		if enabled != nil && !enabled() {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+c.Param("filepath")), "/")
		if name == "" || name == "." {
			name = "index.html"
		}
		if info, errStat := fs.Stat(assets, name); errStat != nil || info.IsDir() {
			// Unknown paths fall back to the SPA entry point.
			name = "index.html"
		}
		if name == "index.html" {
			c.Header("Cache-Control", "no-cache")
		} else if strings.HasPrefix(name, "assets/") {
			// Vite emits content-hashed file names under assets/.
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		}
		req := c.Request.Clone(c.Request.Context())
		req.URL.Path = "/" + name
		if name == "index.html" {
			// http.FileServer redirects "/index.html" to "/", so serve the bytes directly.
			data, errRead := fs.ReadFile(assets, name)
			if errRead != nil {
				c.AbortWithStatus(http.StatusNotFound)
				return
			}
			c.Data(http.StatusOK, "text/html; charset=utf-8", data)
			return
		}
		fileServer.ServeHTTP(c.Writer, req)
	}
}
