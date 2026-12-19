package router

import (
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
	"github.com/googleapis/mcp-toolbox/internal/studio/config"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (h *APIHandler) workspaceDraft(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "GET" {
		snap, err := h.Store.BuildTenantSnapshot(ctx, t.ID)
		if err != nil {
			writeStoreErr(w, r, err)
			return
		}
		if r.URL.Query().Get("archive") == "true" {
			serveArchive(w, r, snap)
			return
		}
		agentDraft := false
		if p, ok := principalFromContext(ctx); ok && p.Kind == "workspace_key" {
			agentDraft = true
		}
		draft, err := config.ReadDraft(snap, agentDraft, "", "")
		respondDraft(w, r, draft, err)
		return
	}
	preview := r.URL.Query().Get("preview") == "true"
	var edit config.Edit
	edit.Actor = actorFromContext(r.Context())
	if p, ok := principalFromContext(r.Context()); ok && p.Kind == "workspace_key" {
		edit.Agent = true
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if err := readBundle(w, r, &edit); err != nil {
			writeError(w, r, 400, err.Error())
			return
		}
	} else if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&edit); err != nil {
		writeError(w, r, 400, "invalid draft")
		return
	}
	if preview {
		edit.ConfirmDelete = true
	}
	draft, err := config.ApplyDraft(ctx, h.Store, h.Cipher, t.ID, edit, preview)
	respondDraft(w, r, draft, err)
}
func respondDraft(w http.ResponseWriter, r *http.Request, d config.Draft, err error) {
	if errors.Is(err, config.ErrStale) {
		writeError(w, r, 409, err.Error())
		return
	}
	if err != nil {
		writeError(w, r, 400, err.Error())
		return
	}
	render.JSON(w, r, d)
}

func (h *APIHandler) agentKeys(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.AgentEnabled {
		writeError(w, r, 403, "configure Studio admin authentication first")
		return
	}
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	switch r.Method {
	case "GET":
		keys, err := h.Store.AgentKeys(ctx, t.ID)
		if err != nil {
			writeStoreErr(w, r, err)
			return
		}
		render.JSON(w, r, keys)
	case "POST":
		var input struct{ Name, TestSource string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil || strings.TrimSpace(input.Name) == "" || len(input.Name) > 100 {
			writeError(w, r, 400, "invalid key name")
			return
		}
		if input.TestSource != "" {
			src, err := h.Store.GetSource(ctx, t.ID, input.TestSource)
			if err != nil || !src.Enabled {
				writeError(w, r, 400, "invalid test source")
				return
			}
			if len(config.SourceLegacyJDBCFields(src)) > 0 {
				writeError(w, r, 400, "invalid test source")
				return
			}
			product, err := config.ValidateProductForUse(sourceProductID(src), src.Type)
			if err != nil || !product.ReadOnlyVerification {
				writeError(w, r, 400, "invalid test source")
				return
			}
			policy := catalog.ParsePolicy(src.PolicyJSON)
			if err := catalog.Authorize(product, policy, catalog.RestrictedPermissions("agent", nil), catalog.CapQuery); err != nil {
				writeError(w, r, 400, "invalid test source")
				return
			}
		}
		raw, err := h.Store.IssueAgentKey(ctx, t.ID, input.Name, input.TestSource)
		if err != nil {
			writeStoreErr(w, r, err)
			return
		}
		render.JSON(w, r, object{"token": raw})
	case "DELETE":
		if err := h.Store.RevokeAgentKey(ctx, t.ID, chi.URLParam(r, "id")); err != nil {
			writeStoreErr(w, r, err)
			return
		}
		w.WriteHeader(204)
	}
}

// Editor requests carry the timestamp captured when the form opened. Existing
// clients without this header retain the original upsert contract.
func saveRow[T any](r *http.Request, st *store.Store, id, kind, name string, save func(*store.Store) (T, error)) (T, error) {
	var result T
	ctx := r.Context()
	err := st.Transaction(ctx, func(tx *store.Store) error {
		if err := tx.LockWorkspace(ctx, id); err != nil {
			return err
		}
		if expected := r.Header.Get("X-Studio-Version"); expected != "" {
			current, err := tx.RowVersion(ctx, id, kind, name)
			if err != nil {
				return err
			}
			if current == nil && expected != "new" || current != nil && current.UTC().Format(time.RFC3339Nano) != expected {
				return config.ErrStale
			}
		}
		var err error
		result, err = save(tx)
		return err
	})
	return result, err
}

func (h *APIHandler) deploymentArchive(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	version, err := strconv.Atoi(chi.URLParam(r, "version"))
	if err != nil || version < 1 {
		writeError(w, r, 400, "invalid version")
		return
	}
	dep, err := h.Store.GetDeployment(r.Context(), t.ID, version)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	if dep.Status != store.DeploymentStatusPublished {
		writeError(w, r, 400, "version was not published")
		return
	}
	var snap store.TenantSnapshot
	if json.Unmarshal([]byte(dep.SnapshotJSON), &snap) != nil || snap.Tenant.ID != t.ID {
		writeError(w, r, 400, "invalid snapshot")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	serveArchive(w, r, snap)
}

func (h *APIHandler) unpackDraft(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.resolveTenant(w, r); !ok {
		return
	}
	var edit config.Edit
	if err := readBundle(w, r, &edit); err != nil {
		writeError(w, r, 400, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	render.JSON(w, r, object{"yaml": edit.YAML})
}
