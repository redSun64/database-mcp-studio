package router

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

type workspaceResponse struct {
	store.Tenant
	Counts        store.WorkspaceCounts `json:"counts"`
	SourceCount   int64                 `json:"sourceCount"`
	ToolCount     int64                 `json:"toolCount"`
	AppCount      int64                 `json:"appCount"`
	EndpointCount int64                 `json:"endpointCount"`
}

func workspaceView(t store.Tenant, counts store.WorkspaceCounts) workspaceResponse {
	return workspaceResponse{
		Tenant: t, Counts: counts,
		SourceCount: counts.Sources, ToolCount: counts.Tools, AppCount: counts.Apps, EndpointCount: counts.Endpoints,
	}
}

func (h *APIHandler) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	summaries, err := h.Store.ListWorkspaceSummaries(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]workspaceResponse, 0, len(summaries))
	for _, s := range summaries {
		items = append(items, workspaceView(s.Tenant, s.Counts))
	}
	render.JSON(w, r, map[string]any{"items": items})
}

func (h *APIHandler) createWorkspace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug        string `json:"slug"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid workspace request")
		return
	}
	createdBy := "legacy-admin"
	if p, ok := principalFromContext(r.Context()); ok && p.Kind == "admin" {
		createdBy = p.User.ID
	}
	t, err := h.Store.CreateWorkspace(r.Context(), req.Slug, req.Name, req.Description, createdBy)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	h.audit(r, store.AuditLog{
		TenantID: t.ID, ActorUserID: createdBy, Action: "workspace.create", TargetType: "workspace", TargetID: t.ID, Status: "ok",
	})
	render.Status(r, http.StatusCreated)
	render.JSON(w, r, workspaceView(t, store.WorkspaceCounts{}))
}

func (h *APIHandler) getWorkspace(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	counts, err := h.Store.WorkspaceCounts(r.Context(), t.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	render.JSON(w, r, workspaceView(t, counts))
}

func (h *APIHandler) updateWorkspace(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid workspace request")
		return
	}
	name := t.Name
	if req.Name != nil {
		name = *req.Name
	}
	description := t.Description
	if req.Description != nil {
		description = *req.Description
	}
	updated, err := h.Store.UpdateWorkspace(r.Context(), t.ID, name, description)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	h.audit(r, store.AuditLog{
		TenantID: t.ID, Action: "workspace.update", TargetType: "workspace", TargetID: t.ID, Status: "ok",
	})
	render.JSON(w, r, workspaceView(updated, store.WorkspaceCounts{}))
}

func (h *APIHandler) disableWorkspace(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	unlock := h.lockWorkspace(t.ID)
	defer unlock()
	updated, err := h.Store.SetWorkspaceStatus(r.Context(), t.ID, store.TenantStatusDisabled)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	if err := h.RuntimeMgr.RetireTenant(t.ID); err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if h.OnWorkspaceDisabled != nil {
		h.OnWorkspaceDisabled(t.ID)
	}
	h.audit(r, store.AuditLog{
		TenantID: t.ID, Action: "workspace.disable", TargetType: "workspace", TargetID: t.ID, Status: "ok",
	})
	render.JSON(w, r, workspaceView(updated, store.WorkspaceCounts{}))
}

func (h *APIHandler) enableWorkspace(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "workspace")
	t, err := h.Store.GetTenantBySlug(r.Context(), slug)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	unlock := h.lockWorkspace(t.ID)
	defer unlock()
	updated, err := h.Store.SetWorkspaceStatus(r.Context(), t.ID, store.TenantStatusActive)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	dep, err := h.Store.GetLatestPublishedDeployment(r.Context(), t.ID)
	if err == nil {
		var snap store.TenantSnapshot
		if uerr := json.Unmarshal([]byte(dep.SnapshotJSON), &snap); uerr != nil {
			_, _ = h.Store.SetWorkspaceStatus(r.Context(), t.ID, store.TenantStatusDisabled)
			writeError(w, r, http.StatusInternalServerError, "corrupt deployment snapshot")
			return
		}
		snap.Tenant = updated
		if _, perr := h.RuntimeMgr.Publish(r.Context(), snap, dep.Version); perr != nil {
			_, _ = h.Store.SetWorkspaceStatus(r.Context(), t.ID, store.TenantStatusDisabled)
			writeError(w, r, http.StatusBadRequest, "failed to rebuild workspace runtime: "+perr.Error())
			return
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		_, _ = h.Store.SetWorkspaceStatus(r.Context(), t.ID, store.TenantStatusDisabled)
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	h.audit(r, store.AuditLog{
		TenantID: t.ID, Action: "workspace.enable", TargetType: "workspace", TargetID: t.ID, Status: "ok",
	})
	render.JSON(w, r, workspaceView(updated, store.WorkspaceCounts{}))
}

func workspaceAPIKeyView(k store.WorkspaceAPIKey) object {
	return object{
		"id": k.ID, "workspaceId": k.WorkspaceID, "name": k.Name, "tokenPrefix": k.TokenPrefix,
		"scopes": store.ParseScopes(k.Scopes), "expiresAt": k.ExpiresAt, "lastUsedAt": k.LastUsedAt,
		"revokedAt": k.RevokedAt, "createdAt": k.CreatedAt,
	}
}

func (h *APIHandler) listWorkspaceAPIKeys(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	keys, err := h.Store.ListWorkspaceAPIKeys(r.Context(), t.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]object, 0, len(keys))
	for _, k := range keys {
		items = append(items, workspaceAPIKeyView(k))
	}
	w.Header().Set("Cache-Control", "no-store")
	render.JSON(w, r, object{"items": items})
}

func (h *APIHandler) createWorkspaceAPIKey(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	var req struct {
		Name      string   `json:"name"`
		Scopes    []string `json:"scopes"`
		ExpiresAt *string  `json:"expiresAt"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid API key request")
		return
	}
	var expiresAt *time.Time
	if req.ExpiresAt != nil && strings.TrimSpace(*req.ExpiresAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*req.ExpiresAt))
		if err != nil || !parsed.After(time.Now().UTC()) {
			writeError(w, r, http.StatusBadRequest, "expiresAt must be a future RFC3339 timestamp")
			return
		}
		parsed = parsed.UTC()
		expiresAt = &parsed
	}
	key, raw, err := h.Store.CreateWorkspaceAPIKey(r.Context(), t.ID, req.Name, req.Scopes, expiresAt)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	h.audit(r, store.AuditLog{
		TenantID: t.ID, Action: "workspace.api_key.create", TargetType: "api_key", TargetID: key.ID, Status: "ok",
	})
	render.Status(r, http.StatusCreated)
	render.JSON(w, r, object{"key": workspaceAPIKeyView(key), "token": raw})
}

func (h *APIHandler) revokeWorkspaceAPIKey(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if err := h.Store.RevokeWorkspaceAPIKey(r.Context(), t.ID, id); err != nil {
		writeStoreErr(w, r, err)
		return
	}
	h.audit(r, store.AuditLog{
		TenantID: t.ID, Action: "workspace.api_key.revoke", TargetType: "api_key", TargetID: id, Status: "ok",
	})
	w.WriteHeader(http.StatusNoContent)
}
