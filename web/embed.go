// Package web embeds the compiled SvelteKit SPA.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:build
var assets embed.FS

// Assets returns the SPA build output rooted at its index.html.
func Assets() (fs.FS, error) {
	return fs.Sub(assets, "build")
}
