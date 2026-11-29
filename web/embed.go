// Package web holds the built UI bundle (web/dist), embedded in the binary.
// Build it with 'npm ci && npm run build' in this directory.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Assets returns the bundle's files, with index.html at the top.
func Assets() fs.FS {
	assets, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return assets
}
