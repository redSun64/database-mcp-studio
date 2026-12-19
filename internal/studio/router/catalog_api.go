package router

import (
	"context"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
	"github.com/googleapis/mcp-toolbox/internal/studio/jdbc"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

func sourceProductID(src store.Source) string {
	if id := strings.TrimSpace(src.ProductID); id != "" {
		return id
	}
	return strings.TrimSpace(src.Type)
}

// callerPermissions translates the authenticated Studio principal into the
// catalog permission model shared with MCP and management agent execution.
func callerPermissions(ctx context.Context) catalog.Permissions {
	p, ok := principalFromContext(ctx)
	if !ok {
		return catalog.RestrictedPermissions("anonymous", nil)
	}
	if p.Kind == "admin" || p.Kind == "legacy_admin" {
		return catalog.AdminPermissions(p.Kind)
	}
	return catalog.RestrictedPermissions(p.Kind, store.ParseScopes(p.APIKey.Scopes))
}

func (h *APIHandler) getCatalog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	products := catalog.Search(q.Get("q"), q.Get("category"), q.Get("capability"))
	all := catalog.List()
	var installed, uninstalled []string
	for _, p := range all {
		if p.Legacy {
			continue
		}
		if p.Installed {
			installed = append(installed, p.ID)
		} else {
			uninstalled = append(uninstalled, p.ID)
		}
	}
	render.JSON(w, r, map[string]any{
		"products":   products,
		"categories": catalog.Categories(),
		"operations": catalog.AllCapabilities,
		"distribution": map[string]any{
			"bundled":     catalog.DefaultBundledProducts,
			"installed":   installed,
			"uninstalled": uninstalled,
		},
	})
}

// authorizeSourceOperation checks product, source policy and caller rules for a
// stored source. It is used by management agent calls that do not run through
// debugTool but must share the same authorization model.
func (h *APIHandler) authorizeSourceOperation(ctx context.Context, tenantID, sourceName string, op catalog.Capability) error {
	row, err := h.Store.GetSource(ctx, tenantID, sourceName)
	if err != nil {
		return err
	}
	product, ok := catalog.Get(sourceProductID(row))
	if !ok {
		return nil
	}
	policy := catalog.ParsePolicy(row.PolicyJSON)
	return catalog.Authorize(product, policy, callerPermissions(ctx), op)
}

func (h *APIHandler) installDriver(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "product")
	if err := jdbc.Install(r.Context(), id); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	product, _ := catalog.Get(id)
	render.JSON(w, r, product)
}
