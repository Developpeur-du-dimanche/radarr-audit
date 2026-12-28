// Package web embeds the compiled frontend.
package web

import (
	"embed"
	"io/fs"
)

// dist only holds .gitkeep until `make build` has run, so that Go commands work
// without Node.
//
//go:embed all:dist
var dist embed.FS

// Files returns the compiled frontend.
func Files() fs.FS {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // impossible: the path is a constant
	}
	return files
}
