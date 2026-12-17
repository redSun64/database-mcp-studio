package web

import (
	"embed"
	"io/fs"
)

// StudioFS embeds the built Vite SPA bundle for Database MCP Studio.
//
//go:embed all:studio/dist
var StudioFS embed.FS

// StudioDistFS returns the sub-filesystem rooted at studio/dist.
func StudioDistFS() (fs.FS, error) {
	return fs.Sub(StudioFS, "studio/dist")
}
