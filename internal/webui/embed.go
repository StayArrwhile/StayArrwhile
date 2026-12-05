//go:build webembed

// Package webui embeds the built web app (internal/webui/dist, produced by
// `make build`). Builds without the webembed tag serve a "not built" page;
// development uses the Vite dev server instead.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS returns the built web app.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
