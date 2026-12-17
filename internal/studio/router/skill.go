package router

import (
	"io"
	"net/http"

	skillspkg "github.com/googleapis/mcp-toolbox/skills"
)

func (h *APIHandler) getAIDevelopmentSkill(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="SKILL.md"`)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, skillspkg.AIDevelopmentSkill())
}
