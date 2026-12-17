package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/googleapis/mcp-toolbox/internal/log"
	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/googleapis/mcp-toolbox/internal/studio/apps"
	studioconfig "github.com/googleapis/mcp-toolbox/internal/studio/config"
	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	"github.com/googleapis/mcp-toolbox/internal/studio/runtime"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	"github.com/googleapis/mcp-toolbox/internal/telemetry"
	"github.com/googleapis/mcp-toolbox/internal/tools"
	"github.com/googleapis/mcp-toolbox/internal/util"
	"github.com/googleapis/mcp-toolbox/internal/util/parameters"
)

// APIHandler serves the Studio control-plane REST API under /api/v1.
type APIHandler struct {
	uploads           uploadTickets
	AgentEnabled      bool
	ManagementTenant  string
	ManagementURL     string
	AdminToken        string
	TrustedOrigins    []string
	TrustProxyHeaders bool
	SessionTTL        time.Duration
	SessionIdle       time.Duration
	LoginLimiter      *LoginLimiter
	Store             *store.Store
	Cipher            *crypto.Cipher
	RuntimeMgr        *runtime.TenantRuntimeManager
	Logger            log.Logger
	Instrumentation   *telemetry.Instrumentation
}

// Router returns the chi router for /api/v1.
func (h *APIHandler) Router() chi.Router {
	r := chi.NewRouter()
	r.Post("/auth/login", h.login)
	r.Group(func(r chi.Router) {
		r.Use(h.authMiddleware)

		r.Get("/auth/me", h.authMe)
		r.Post("/auth/logout", h.logout)
		r.Post("/auth/change-password", h.changePassword)
		r.Get("/auth/sessions", h.listSessions)
		r.Delete("/auth/sessions/{id}", h.revokeSession)

		r.Group(func(r chi.Router) {
			r.Use(requireAdmin)
			r.Get("/meta/schemas", h.getMetaSchemas)
			r.Get("/skills/ai-development", h.getAIDevelopmentSkill)
			r.Get("/meta/management-mcp", h.managementStatus)
			r.Get("/workspaces", h.listWorkspaces)
			r.Post("/workspaces", h.createWorkspace)
			r.Get("/tenants", h.listTenants)
			r.Post("/tenants", h.createTenant)
		})

		r.Route("/workspaces/{workspace}", func(r chi.Router) {
			r.Use(h.workspaceAccessMiddleware("workspace"))
			r.Get("/", h.getWorkspace)
			r.With(requireAdmin).Patch("/", h.updateWorkspace)
			r.With(requireAdmin).Post("/disable", h.disableWorkspace)
			r.With(requireAdmin).Post("/enable", h.enableWorkspace)
			r.With(requireAdmin).Get("/api-keys", h.listWorkspaceAPIKeys)
			r.With(requireAdmin).Post("/api-keys", h.createWorkspaceAPIKey)
			r.With(requireAdmin).Delete("/api-keys/{id}", h.revokeWorkspaceAPIKey)
			h.registerWorkspaceResources(r)
		})

		// Deprecated compatibility alias: /api/v1/tenants/{tenant} -> workspace resources.
		r.Route("/tenants/{tenant}", func(r chi.Router) {
			r.Use(h.workspaceAccessMiddleware("tenant"))
			r.Get("/", h.getTenant)
			h.registerWorkspaceResources(r)
		})
	})
	return r
}

func (h *APIHandler) registerWorkspaceResources(r chi.Router) {
	r.Get("/draft", h.workspaceDraft)
	r.Post("/draft", h.workspaceDraft)
	r.Get("/agents", h.agentKeys)
	r.Post("/agents", h.agentKeys)
	r.Delete("/agents/{id}", h.agentKeys)

	r.Get("/sources", h.listSources)
	r.Post("/sources", h.upsertSource)
	r.Post("/sources/test", h.testSource)
	r.Post("/sources/{name}/test", h.testStoredSource)
	r.Get("/sources/{name}/schema", h.getSourceSchema)
	r.Delete("/sources/{name}", h.deleteSource)

	r.Get("/tools", h.listTools)
	r.Post("/tools", h.upsertTool)
	r.Post("/tools/debug", h.debugTool)
	r.Delete("/tools/{name}", h.deleteTool)

	r.Get("/apps", h.listApps)
	r.Post("/apps", h.upsertApp)
	r.Delete("/apps/{name}", h.deleteApp)

	r.Get("/endpoints", h.listEndpoints)
	r.Post("/endpoints", h.upsertEndpoint)
	r.Delete("/endpoints/{slug}", h.deleteEndpoint)
	r.Post("/endpoints/{slug}/playground", h.playgroundEndpoint)

	r.Get("/endpoints/{slug}/tokens", h.listTokens)
	r.Post("/endpoints/{slug}/tokens", h.createToken)
	r.Delete("/endpoints/{slug}/tokens/{tokenId}", h.revokeToken)

	r.Post("/publish", h.publishTenant)
	r.Post("/rollback", h.rollbackTenant)
	r.Get("/deployments", h.listDeployments)
	r.Get("/export-yaml", h.exportYAML)
	r.Post("/import-yaml", h.importYAML)
	r.Get("/audit-logs", h.listAuditLogs)
}

func (h *APIHandler) resolveTenant(w http.ResponseWriter, r *http.Request) (store.Tenant, bool) {
	slug := chi.URLParam(r, "workspace")
	if slug == "" {
		slug = chi.URLParam(r, "tenant")
	}
	t, err := h.Store.GetTenantBySlug(r.Context(), slug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, r, http.StatusNotFound, fmt.Sprintf("workspace %q not found", slug))
			return store.Tenant{}, false
		}
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return store.Tenant{}, false
	}
	if isWriteMethod(r.Method) && t.Status != store.TenantStatusActive {
		writeError(w, r, http.StatusForbidden, "workspace is disabled")
		return store.Tenant{}, false
	}
	return t, true
}

func (h *APIHandler) listTenants(w http.ResponseWriter, r *http.Request) {
	items, err := h.Store.ListTenants(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	render.JSON(w, r, map[string]any{"items": items})
}

func (h *APIHandler) createTenant(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	t, err := h.Store.CreateTenant(r.Context(), req.Slug, req.Name)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	render.Status(r, http.StatusCreated)
	render.JSON(w, r, t)
}

func (h *APIHandler) getTenant(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	render.JSON(w, r, t)
}

func (h *APIHandler) listSources(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	items, err := h.Store.ListSources(r.Context(), t.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	redacted := make([]map[string]any, 0, len(items))
	for _, s := range items {
		var cfg map[string]any
		_ = json.Unmarshal([]byte(s.ConfigJSON), &cfg)
		plain := cfg
		if h.Cipher != nil {
			plain, err = h.Cipher.DecryptSensitiveMap(cfg)
		}
		redacted = append(redacted, map[string]any{
			"needsConfiguration": err != nil || studioconfig.HasSourcePlaceholder(plain),
			"id":                 s.ID,
			"tenantId":           s.TenantID,
			"name":               s.Name,
			"type":               s.Type,
			"config":             crypto.RedactSensitiveMap(cfg),
			"enabled":            s.Enabled,
			"createdAt":          s.CreatedAt,
			"updatedAt":          s.UpdatedAt,
		})
	}
	render.JSON(w, r, map[string]any{"items": redacted})
}

func (h *APIHandler) upsertSource(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	var req struct {
		Name    string         `json:"name"`
		Type    string         `json:"type"`
		Config  map[string]any `json:"config"`
		Enabled *bool          `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if req.Config == nil {
		req.Config = map[string]any{}
	}

	if err := studioconfig.ValidateSourceDatabase(req.Type, req.Config); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	// Validate against upstream strict source decoder before persisting.
	valMap := cloneMap(req.Config)
	valMap["name"] = req.Name
	valMap["type"] = req.Type
	if _, err := server.UnmarshalYAMLSourceConfig(r.Context(), req.Name, valMap); err != nil {
		writeError(w, r, http.StatusBadRequest, fmt.Sprintf("invalid source config: %v", err))
		return
	}

	encMap := req.Config
	if h.Cipher != nil {
		var err error
		encMap, err = h.Cipher.EncryptSensitiveMap(req.Config)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, err.Error())
			return
		}
	}
	rawJSON, err := json.Marshal(encMap)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	saved, err := saveRow(r, h.Store, t.ID, "source", strings.TrimSpace(req.Name), func(tx *store.Store) (store.Source, error) {
		return tx.UpsertSource(r.Context(), t.ID, store.Source{
			Name:       req.Name,
			Type:       req.Type,
			ConfigJSON: string(rawJSON),
			Enabled:    enabled,
		})
	})
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	render.JSON(w, r, map[string]any{
		"updatedAt": saved.UpdatedAt,
		"id":        saved.ID,
		"name":      saved.Name,
		"type":      saved.Type,
		"config":    crypto.RedactSensitiveMap(req.Config),
		"enabled":   saved.Enabled,
	})
}

func (h *APIHandler) testSource(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.resolveTenant(w, r); !ok {
		return
	}
	var req struct {
		Name   string         `json:"name"`
		Type   string         `json:"type"`
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if err := studioconfig.ValidateSourceDatabase(req.Type, req.Config); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if req.Name == "" {
		req.Name = "connection_test"
	}
	valMap := cloneMap(req.Config)
	valMap["name"] = req.Name
	valMap["type"] = req.Type

	sc, err := server.UnmarshalYAMLSourceConfig(r.Context(), req.Name, valMap)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	testCtx, cancel := context.WithTimeout(util.WithUserAgent(r.Context(), "toolbox-studio"), 10*time.Second)
	defer cancel()
	start := time.Now()
	src, err := sc.Initialize(testCtx, h.Instrumentation.Tracer)
	latencyMs := time.Since(start).Milliseconds()
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = runtime.CloseSource(src)
	render.JSON(w, r, map[string]any{"ok": true, "latencyMs": latencyMs})
}

func (h *APIHandler) testStoredSource(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	name := chi.URLParam(r, "name")
	testCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	start := time.Now()
	src, err := h.openStoredSource(testCtx, t.ID, name)
	latencyMs := time.Since(start).Milliseconds()
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeStoreErr(w, r, err)
			return
		}
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = runtime.CloseSource(src)
	render.JSON(w, r, map[string]any{"ok": true, "latencyMs": latencyMs})
}

// ManagementPath is separate from workspace business endpoints.
const ManagementPath = "/management/mcp"

func (h *APIHandler) managementStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	exists := false
	if h.ManagementTenant != "" {
		_, err := h.Store.GetTenantBySlug(r.Context(), h.ManagementTenant)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeError(w, r, http.StatusInternalServerError, "could not verify management workspace")
			return
		}
		exists = err == nil
	}
	render.JSON(w, r, map[string]any{
		"enabled":      h.ManagementTenant != "",
		"tenant":       h.ManagementTenant,
		"tenantExists": exists,
		"url":          h.ManagementURL,
	})
}

func (h *APIHandler) getMetaSchemas(w http.ResponseWriter, r *http.Request) {
	schemas := BuiltinSchemas()
	render.JSON(w, r, map[string]any{
		"sources":       schemas["sources"],
		"tools":         schemas["tools"],
		"prebuiltTools": studioconfig.BuiltinPrebuiltTools(),
	})
}

func (h *APIHandler) openStoredSource(ctx context.Context, tenantID, sourceName string) (sources.Source, error) {
	srcRow, err := h.Store.GetSource(ctx, tenantID, sourceName)
	if err != nil {
		return nil, err
	}
	var cfgMap map[string]any
	if err := json.Unmarshal([]byte(srcRow.ConfigJSON), &cfgMap); err != nil {
		return nil, fmt.Errorf("parse source config: %w", err)
	}
	if h.Cipher != nil {
		cfgMap, err = h.Cipher.DecryptSensitiveMap(cfgMap)
		if err != nil {
			return nil, fmt.Errorf("decrypt source secrets: %w", err)
		}
	}
	cfgMap["name"] = srcRow.Name
	cfgMap["type"] = srcRow.Type
	sc, err := server.UnmarshalYAMLSourceConfig(ctx, srcRow.Name, cfgMap)
	if err != nil {
		return nil, err
	}
	initCtx := util.WithUserAgent(ctx, "toolbox-studio")
	return sc.Initialize(initCtx, h.Instrumentation.Tracer)
}

func (h *APIHandler) getSourceSchema(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	name := chi.URLParam(r, "name")
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	src, err := h.openStoredSource(ctx, t.ID, name)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	defer func() { _ = runtime.CloseSource(src) }()

	tables, supported, err := introspectSourceSchema(ctx, src)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	render.JSON(w, r, map[string]any{
		"source":    name,
		"supported": supported,
		"tables":    tables,
	})
}

type debugInput struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	SourceName  string          `json:"sourceName"`
	Description string          `json:"description"`
	Config      map[string]any  `json:"config"`
	Arguments   json.RawMessage `json:"arguments"`
}

func (h *APIHandler) debugTool(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	var req debugInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	result, err := h.executeTool(r.Context(), t.ID, req)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, object{"ok": false, "error": err.Error()})
		return
	}
	render.JSON(w, r, result)
}
func (h *APIHandler) executeTool(ctx context.Context, tenantID string, req debugInput) (object, error) {
	var err error
	// Match MCP decoding: preserve integer arguments without changing how the
	// YAML-backed configuration (including parameter defaults) is decoded.
	var arguments map[string]any
	if len(req.Arguments) > 0 {
		if err := util.DecodeJSON(bytes.NewReader(req.Arguments), &arguments); err != nil {
			return nil, err
		}
	}
	if req.Name == "" {
		req.Name = "debug_tool"
	}
	if req.Description == "" {
		req.Description = "Debug execution"
	}
	if req.Config == nil {
		req.Config = map[string]any{}
	}

	valMap := cloneMap(req.Config)
	valMap["name"] = req.Name
	valMap["type"] = req.Type
	valMap["description"] = req.Description
	if req.SourceName != "" {
		valMap["source"] = req.SourceName
	}

	toolCfg, err := server.UnmarshalYAMLToolConfig(ctx, req.Name, valMap)
	if err != nil {
		return nil, err
	}

	execCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var src sources.Source
	if req.SourceName != "" {
		src, err = h.openStoredSource(execCtx, tenantID, req.SourceName)
		if err != nil {
			return nil, err
		}
		defer func() { _ = runtime.CloseSource(src) }()
	}

	tool, err := toolCfg.Initialize(execCtx)
	if err != nil {
		return nil, err
	}
	if err := tool.ValidateSource(src); err != nil {
		return nil, err
	}
	toolParams, err := tool.GetParameters(src)
	if err != nil {
		return nil, err
	}
	parsedParams, err := parameters.ParseParams(toolParams, arguments, nil)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	result, tbErr := tool.Invoke(execCtx, src, parsedParams, tools.AccessToken(""))
	durationMs := time.Since(start).Milliseconds()
	if tbErr != nil {
		return nil, tbErr
	}
	return object{"ok": true, "result": result, "durationMs": durationMs}, nil
}

func (h *APIHandler) playgroundEndpoint(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	slug := chi.URLParam(r, "slug")
	rt, ok := h.RuntimeMgr.Acquire(t.ID)
	if !ok {
		writeError(w, r, http.StatusNotFound, "tenant has no active published runtime")
		return
	}
	defer rt.Release()

	ep, ok := rt.Endpoints[slug]
	if !ok {
		writeError(w, r, http.StatusNotFound, fmt.Sprintf("endpoint %q is not published", slug))
		return
	}

	var body json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	mcpH := &MCPHandler{
		Version:         "studio-playground",
		Store:           h.Store,
		RuntimeMgr:      h.RuntimeMgr,
		Instrumentation: h.Instrumentation,
	}
	ctx := util.WithLogger(r.Context(), h.Logger)
	ctx = util.WithInstrumentation(ctx, h.Instrumentation)
	ctx = util.WithToolboxVersionKey(ctx, "studio-playground")
	ctx = util.WithEnableDraftSpecs(ctx, false)
	ctx = util.WithDisableExtensionCheck(ctx, true)
	ctx = util.WithUserAgent(ctx, "studio-playground")

	_, res, _, _, _ := mcpH.processMessage(ctx, body, rt, ep, "", r.Header)
	render.JSON(w, r, res)
}

func (h *APIHandler) deleteSource(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeleteSource(r.Context(), t.ID, chi.URLParam(r, "name")); err != nil {
		writeStoreErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *APIHandler) listTools(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	items, err := h.Store.ListTools(r.Context(), t.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	render.JSON(w, r, map[string]any{"items": items})
}

func (h *APIHandler) upsertTool(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	var req struct {
		Name           string         `json:"name"`
		Type           string         `json:"type"`
		SourceName     string         `json:"sourceName"`
		Description    string         `json:"description"`
		Config         map[string]any `json:"config"`
		AuthRequired   []string       `json:"authRequired"`
		UIResourceName string         `json:"uiResourceName"`
		Enabled        *bool          `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if req.Config == nil {
		req.Config = map[string]any{}
	}

	valMap := cloneMap(req.Config)
	valMap["name"] = req.Name
	valMap["type"] = req.Type
	valMap["description"] = req.Description
	if req.SourceName != "" {
		valMap["source"] = req.SourceName
	}
	if len(req.AuthRequired) > 0 {
		valMap["authRequired"] = req.AuthRequired
	}
	if req.UIResourceName != "" {
		valMap["ui"] = studioconfig.ToolUI(valMap, req.UIResourceName)
	}
	if _, err := server.UnmarshalYAMLToolConfig(r.Context(), req.Name, valMap); err != nil {
		writeError(w, r, http.StatusBadRequest, fmt.Sprintf("invalid tool config: %v", err))
		return
	}
	if req.SourceName != "" {
		if _, err := h.Store.GetSource(r.Context(), t.ID, req.SourceName); err != nil {
			writeError(w, r, http.StatusBadRequest, "source does not belong to this workspace")
			return
		}
	}
	if req.UIResourceName != "" {
		found := false
		appsList, err := h.Store.ListApps(r.Context(), t.ID)
		if err != nil {
			writeStoreErr(w, r, err)
			return
		}
		for _, a := range appsList {
			if a.Name == req.UIResourceName {
				found = true
				break
			}
		}
		if !found {
			writeError(w, r, http.StatusBadRequest, "app does not belong to this workspace")
			return
		}
	}

	cfgBytes, _ := json.Marshal(req.Config)
	authBytes, _ := json.Marshal(req.AuthRequired)
	if len(req.AuthRequired) == 0 {
		authBytes = []byte("[]")
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	saved, err := saveRow(r, h.Store, t.ID, "tool", strings.TrimSpace(req.Name), func(tx *store.Store) (store.Tool, error) {
		return tx.UpsertTool(r.Context(), t.ID, store.Tool{
			Name:             req.Name,
			Type:             req.Type,
			SourceName:       req.SourceName,
			Description:      req.Description,
			ConfigJSON:       string(cfgBytes),
			AuthRequiredJSON: string(authBytes),
			UIResourceName:   req.UIResourceName,
			Enabled:          enabled,
		})
	})
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	render.JSON(w, r, saved)
}

func (h *APIHandler) deleteTool(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeleteTool(r.Context(), t.ID, chi.URLParam(r, "name")); err != nil {
		writeStoreErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *APIHandler) listApps(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	items, err := h.Store.ListApps(r.Context(), t.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	render.JSON(w, r, map[string]any{"items": items})
}

func (h *APIHandler) upsertApp(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	var req struct {
		Name          string         `json:"name"`
		URI           string         `json:"uri"`
		Type          string         `json:"type"`
		MimeType      string         `json:"mimeType"`
		Content       string         `json:"content"`
		Config        map[string]any `json:"config"`
		CSP           map[string]any `json:"csp"`
		PrefersBorder *bool          `json:"prefersBorder"`
		Enabled       *bool          `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	cfgBytes := marshalOrDefault(req.Config, "{}")
	cspBytes := marshalOrDefault(req.CSP, "{}")
	candidate := store.App{
		Name:          req.Name,
		URI:           req.URI,
		Type:          req.Type,
		MimeType:      req.MimeType,
		Content:       req.Content,
		ConfigJSON:    cfgBytes,
		CSPJSON:       cspBytes,
		PrefersBorder: req.PrefersBorder,
		Enabled:       enabled,
	}
	if candidate.Enabled {
		if _, err := apps.BuildResourceConfig(candidate); err != nil {
			writeError(w, r, http.StatusBadRequest, err.Error())
			return
		}
	}
	saved, err := h.Store.UpsertApp(r.Context(), t.ID, candidate)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	render.JSON(w, r, saved)
}

func (h *APIHandler) deleteApp(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeleteApp(r.Context(), t.ID, chi.URLParam(r, "name")); err != nil {
		writeStoreErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *APIHandler) listEndpoints(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	items, err := h.Store.ListEndpoints(r.Context(), t.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	render.JSON(w, r, map[string]any{"items": items})
}

func (h *APIHandler) upsertEndpoint(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	var req struct {
		Slug          string                             `json:"slug"`
		Name          string                             `json:"name"`
		Description   string                             `json:"description"`
		ToolNames     []string                           `json:"toolNames"`
		PrebuiltTools []studioconfig.PrebuiltToolBinding `json:"prebuiltTools"`
		AppNames      []string                           `json:"appNames"`
		AuthMode      string                             `json:"authMode"`
		Enabled       *bool                              `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	toolsInWorkspace, err := h.Store.ListTools(r.Context(), t.ID)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	toolSet := make(map[string]bool, len(toolsInWorkspace))
	for _, tool := range toolsInWorkspace {
		toolSet[tool.Name] = true
	}
	for _, name := range req.ToolNames {
		if !toolSet[name] {
			writeError(w, r, http.StatusBadRequest, fmt.Sprintf("tool %q does not belong to this workspace", name))
			return
		}
	}
	appsInWorkspace, err := h.Store.ListApps(r.Context(), t.ID)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	appSet := make(map[string]bool, len(appsInWorkspace))
	for _, app := range appsInWorkspace {
		appSet[app.Name] = true
	}
	for _, name := range req.AppNames {
		if !appSet[name] {
			writeError(w, r, http.StatusBadRequest, fmt.Sprintf("app %q does not belong to this workspace", name))
			return
		}
	}
	for _, pb := range req.PrebuiltTools {
		if _, err := h.Store.GetSource(r.Context(), t.ID, pb.SourceName); err != nil {
			writeError(w, r, http.StatusBadRequest, fmt.Sprintf("source %q does not belong to this workspace", pb.SourceName))
			return
		}
	}
	saved, err := saveRow(r, h.Store, t.ID, "endpoint", strings.TrimSpace(req.Slug), func(tx *store.Store) (store.Endpoint, error) {
		return tx.UpsertEndpoint(r.Context(), t.ID, store.Endpoint{
			Slug:              req.Slug,
			Name:              req.Name,
			Description:       req.Description,
			ToolNamesJSON:     marshalOrDefault(req.ToolNames, "[]"),
			PrebuiltToolsJSON: marshalOrDefault(req.PrebuiltTools, "[]"),
			AppNamesJSON:      marshalOrDefault(req.AppNames, "[]"),
			AuthMode:          req.AuthMode,
			Enabled:           enabled,
		})
	})
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	render.JSON(w, r, saved)
}

func (h *APIHandler) deleteEndpoint(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeleteEndpoint(r.Context(), t.ID, chi.URLParam(r, "slug")); err != nil {
		writeStoreErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *APIHandler) listTokens(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	ep, err := h.Store.GetEndpointBySlug(r.Context(), t.ID, chi.URLParam(r, "slug"))
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	items, err := h.Store.ListEndpointTokens(r.Context(), t.ID, ep.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	render.JSON(w, r, map[string]any{"items": items})
}

func (h *APIHandler) createToken(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	ep, err := h.Store.GetEndpointBySlug(r.Context(), t.ID, chi.URLParam(r, "slug"))
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	tok, raw, err := h.Store.CreateEndpointToken(r.Context(), t.ID, ep.ID, req.Name, nil)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	render.Status(r, http.StatusCreated)
	render.JSON(w, r, map[string]any{
		"token":    raw,
		"metadata": tok,
	})
}

func (h *APIHandler) revokeToken(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	ep, err := h.Store.GetEndpointBySlug(r.Context(), t.ID, chi.URLParam(r, "slug"))
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	if err := h.Store.RevokeEndpointToken(r.Context(), t.ID, ep.ID, chi.URLParam(r, "tokenId")); err != nil {
		writeStoreErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *APIHandler) publishTenant(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	var req struct {
		BaseRevision string `json:"baseRevision"`
		Message      string `json:"message"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	snap, err := h.Store.BuildTenantSnapshot(r.Context(), t.ID)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	if req.BaseRevision != "" && req.BaseRevision != studioconfig.Revision(snap) {
		writeError(w, r, 409, studioconfig.ErrStale.Error())
		return
	}
	dep, err := h.publishSnapshot(r.Context(), t.ID, snap, req.Message)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, map[string]any{
			"error":      err.Error(),
			"deployment": dep,
		})
		return
	}
	render.JSON(w, r, dep)
}

func (h *APIHandler) rollbackTenant(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	var req struct {
		Version int    `json:"version"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Version <= 0 {
		writeError(w, r, http.StatusBadRequest, "valid positive version is required")
		return
	}
	targetDep, err := h.Store.GetDeployment(r.Context(), t.ID, req.Version)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	var snap store.TenantSnapshot
	if err := json.Unmarshal([]byte(targetDep.SnapshotJSON), &snap); err != nil {
		writeError(w, r, http.StatusInternalServerError, fmt.Sprintf("corrupt snapshot: %v", err))
		return
	}
	msg := req.Message
	if msg == "" {
		msg = fmt.Sprintf("rollback to v%d", req.Version)
	}
	dep, err := h.publishSnapshot(r.Context(), t.ID, snap, msg)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, map[string]any{
			"error":      err.Error(),
			"deployment": dep,
		})
		return
	}
	render.JSON(w, r, dep)
}

func (h *APIHandler) publishSnapshot(ctx context.Context, tenantID string, snap store.TenantSnapshot, message string) (store.Deployment, error) {
	start := time.Now()
	// Estimate next version by recording only after validation or recording failed attempt cleanly.
	deps, err := h.Store.ListDeployments(ctx, tenantID)
	if err != nil {
		return store.Deployment{}, err
	}
	nextVersion := 1
	if len(deps) > 0 {
		nextVersion = deps[0].Version + 1
	}

	actor := actorFromContext(ctx)
	if actor == "" {
		actor = "api"
	}
	var actorUserID string
	if p, ok := principalFromContext(ctx); ok && p.Kind == "admin" {
		actorUserID = p.User.ID
	}
	if _, err := h.RuntimeMgr.Publish(ctx, snap, nextVersion); err != nil {
		failedDep, recErr := h.Store.RecordDeployment(ctx, tenantID, snap, store.DeploymentStatusFailed, err.Error(), actor)
		if recErr == nil {
			_ = h.Store.AppendAuditLog(ctx, store.AuditLog{
				TenantID:    tenantID,
				Actor:       actor,
				ActorUserID: actorUserID,
				Action:      "deployment.publish",
				TargetType:  "deployment",
				TargetID:    failedDep.ID,
				Status:      "failed",
				DurationMs:  time.Since(start).Milliseconds(),
			})
		}
		return failedDep, err
	}

	dep, err := h.Store.RecordDeployment(ctx, tenantID, snap, store.DeploymentStatusPublished, message, actor)
	if err != nil {
		return store.Deployment{}, err
	}
	_ = h.Store.AppendAuditLog(ctx, store.AuditLog{
		TenantID:    tenantID,
		Actor:       actor,
		ActorUserID: actorUserID,
		Action:      "deployment.publish",
		TargetType:  "deployment",
		TargetID:    dep.ID,
		Status:      "ok",
		DurationMs:  time.Since(start).Milliseconds(),
	})
	return dep, nil
}

func (h *APIHandler) listDeployments(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	items, err := h.Store.ListDeployments(r.Context(), t.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	render.JSON(w, r, map[string]any{"items": items})
}

func (h *APIHandler) exportYAML(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	snap, err := h.Store.BuildTenantSnapshot(r.Context(), t.ID)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	yamlBytes, err := studioconfig.ExportTenantYAML(snap)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(yamlBytes)
}

// readImport accepts the original raw YAML API and bounded multipart uploads.
func readImport(w http.ResponseWriter, r *http.Request) ([]byte, map[string]string, error) {
	const maxYAML = 2 << 20
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxYAML))
		return raw, nil, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, nil, err
	}
	var raw []byte
	files := make(map[string]string)
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		data, err := io.ReadAll(io.LimitReader(part, maxYAML+1))
		if err != nil {
			return nil, nil, err
		}
		if len(data) > maxYAML || !utf8.Valid(data) {
			return nil, nil, fmt.Errorf("each YAML or HTML file must be UTF-8 and at most 2 MiB")
		}
		switch part.FormName() {
		case "yaml":
			if raw != nil {
				return nil, nil, fmt.Errorf("duplicate YAML payload")
			}
			raw = data
		case "html":
			name := part.FileName()
			if ext := strings.ToLower(path.Ext(name)); ext != ".html" && ext != ".htm" {
				return nil, nil, fmt.Errorf("expected an HTML attachment")
			}
			if _, exists := files[name]; exists {
				return nil, nil, fmt.Errorf("duplicate HTML filename %q", name)
			}
			files[name] = string(data)
		default:
			return nil, nil, fmt.Errorf("unexpected import field %q", part.FormName())
		}
	}
	if len(raw) == 0 {
		return nil, nil, fmt.Errorf("missing YAML payload")
	}
	return raw, files, nil
}

func (h *APIHandler) importYAML(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	raw, files, err := readImport(w, r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	summary, err := studioconfig.ImportTenantYAMLWithFiles(r.Context(), h.Store, h.Cipher, t.ID, raw, files, r.URL.Query().Get("preview") == "true")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	render.JSON(w, r, summary)
}

func (h *APIHandler) listAuditLogs(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	items, err := h.Store.ListAuditLogs(r.Context(), t.ID, 100)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	render.JSON(w, r, map[string]any{"items": items})
}

func writeStoreErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, r, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrConflict), errors.Is(err, studioconfig.ErrStale):
		writeError(w, r, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrInvalid):
		writeError(w, r, http.StatusBadRequest, err.Error())
	default:
		writeError(w, r, http.StatusInternalServerError, err.Error())
	}
}

func writeError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	render.Status(r, status)
	render.JSON(w, r, map[string]string{"error": strings.TrimSpace(msg)})
}

func cloneMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func marshalOrDefault(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return fallback
	}
	return string(b)
}
