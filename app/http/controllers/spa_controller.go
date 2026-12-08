package controllers

import (
	"io/fs"
	nethttp "net/http"
	"path"
	"strings"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
	"streamly/app/http/middleware"
)

// SpaController serves the embedded React build. Unknown /api paths get a
// JSON 404; any other GET falls back to index.html so client routes work.
type SpaController struct {
	files      fs.FS
	fileServer nethttp.Handler
	index      []byte
}

func NewSpaController(files fs.FS) *SpaController {
	index, _ := fs.ReadFile(files, "index.html")
	return &SpaController{files: files, fileServer: nethttp.FileServerFS(files), index: index}
}

func (c *SpaController) Serve(ctx http.Context) http.Response {
	req := ctx.Request().Origin()
	p := req.URL.Path

	if strings.HasPrefix(p, "/api/") || p == "/api" || strings.HasPrefix(p, "/ws") || strings.HasPrefix(p, "/agent/") {
		return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "No API route matches this path.")
	}
	if req.Method != nethttp.MethodGet && req.Method != nethttp.MethodHead {
		return api.Fail(ctx, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed.")
	}

	middleware.SetSecurityHeaders(ctx)
	w := ctx.Response().Writer()

	if c.index == nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(nethttp.StatusServiceUnavailable)
		_, _ = w.Write([]byte("Streamly frontend is not built.\n\nDevelopment: pnpm --dir resources/frontend dev  (then open http://localhost:5173)\nProduction:  pnpm --dir resources/frontend build && go build\n"))
		return nil
	}

	name := strings.TrimPrefix(path.Clean(p), "/")
	if name != "" && name != "index.html" {
		if info, err := fs.Stat(c.files, name); err == nil && !info.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				// Vite fingerprints everything under assets/.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			c.fileServer.ServeHTTP(w, req)
			return nil
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", middleware.ContentSecurityPolicy)
	w.WriteHeader(nethttp.StatusOK)
	if req.Method == nethttp.MethodGet {
		_, _ = w.Write(c.index)
	}
	return nil
}
