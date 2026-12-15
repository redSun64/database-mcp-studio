package web

import (
	"embed"
	"io/fs"
)

// StudioFS embeds the built Vite SPA bundle for Database MCP Studio.
//
//go:embed all:studio/dist all:app-renderer/dist
var StudioFS embed.FS

// StudioDistFS returns the sub-filesystem rooted at studio/dist.
func StudioDistFS() (fs.FS, error) {
	return fs.Sub(StudioFS, "studio/dist")
}

// AppRendererHTML returns the built self-contained MCP App Renderer HTML.
func AppRendererHTML() (string, error) {
	b, err := StudioFS.ReadFile("app-renderer/dist/index.html")
	if err != nil {
		return "", err
	}
	return string(b), nil
}
