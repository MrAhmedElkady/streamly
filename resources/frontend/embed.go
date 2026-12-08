// Package frontend embeds the built SPA (resources/frontend/dist) into the
// Go binary. Run `pnpm --dir resources/frontend build` before `go build`;
// without a build, the server answers with instructions instead of the app.
package frontend

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the build output rooted at dist/.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
