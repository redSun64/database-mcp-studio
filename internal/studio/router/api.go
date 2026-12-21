package router

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"reflect"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/googleapis/mcp-toolbox/internal/log"
	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/googleapis/mcp-toolbox/internal/studio/apps"
	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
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
	uploads             uploadTickets
	workspaceLocks      sync.Map // workspace ID -> *sync.Mutex
	AgentEnabled        bool
	ManagementTenant    string
	ManagementURL       string
	AdminToken          string
	TrustedOrigins      []string
	TrustProxyHeaders   bool
	SessionTTL          time.Duration
	SessionIdle         time.Duration
	LoginLimiter        *LoginLimiter
	Store               *store.Store
	Cipher              *crypto.Cipher
	RuntimeMgr          *runtime.TenantRuntimeManager
	Logger              log.Logger
	Instrumentation     *telemetry.Instrumentation
	OnWorkspaceDisabled func(tenantID string)
}

// Router returns the chi router for /api/v1.
func (h *APIHandler) Router() chi.Router {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Body != nil {
				req.Body = http.MaxBytesReader(w, req.Body, 24<<20)
			}
			next.ServeHTTP(w, req)
		})
	})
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
			r.Get("/catalog", h.getCatalog)
			r.Post("/drivers/{product}/install", h.installDriver)
			r.Get("/workspaces", h.listWorkspaces)
			r.Post("/workspaces", h.createWorkspace)
			r.Get("/tenants", h.listTenants)
			r.Post("/tenants", h.createTenant)
		})

		r.Route("/workspaces/{workspace}", func(r chi.Router) {
			r.Use(h.workspaceAccessMiddleware("workspace"))
			r.Get("/", h.getWorkspace)
			r.Get("/catalog", h.getCatalog)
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
	agents := requireAdmin(http.HandlerFunc(h.agentKeys))
	r.Get("/agents", agents.ServeHTTP)
	r.Post("/agents", agents.ServeHTTP)
	r.Delete("/agents/{id}", agents.ServeHTTP)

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
	r.With(requireAdmin).Get("/deployments/{version}/archive", h.deploymentArchive)
	r.With(requireAdmin).Post("/draft/unpack", h.unpackDraft)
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
	perms := callerPermissions(r.Context())
	redacted := make([]map[string]any, 0, len(items))
	for _, s := range items {
		var cfg map[string]any
		_ = json.Unmarshal([]byte(s.ConfigJSON), &cfg)
		plain := cfg
		decryptErr := error(nil)
		if h.Cipher != nil {
			plain, decryptErr = h.Cipher.DecryptSensitiveMap(cfg)
		}
		productID := sourceProductID(s)
		policy := catalog.ParsePolicy(s.PolicyJSON)
		_, _, migrationRequired, migrationReason := studioconfig.SourceProductStatus(s)
		item := map[string]any{
			"needsConfiguration": decryptErr != nil || studioconfig.HasSourcePlaceholder(plain),
			"id":                 s.ID,
			"tenantId":           s.TenantID,
			"name":               s.Name,
			"type":               s.Type,
			"productId":          productID,
			"policy":             policy,
			"config":             crypto.RedactSensitiveMap(cfg),
			"enabled":            s.Enabled,
			"createdAt":          s.CreatedAt,
			"updatedAt":          s.UpdatedAt,
		}
		if migrationRequired {
			item["migrationRequired"] = true
			item["migrationReason"] = migrationReason
			item["unavailableReason"] = migrationReason
		}
		if p, exists := catalog.Get(productID); exists {
			item["capabilities"] = p.Capabilities
			item["installed"] = p.Installed
			if migrationRequired {
				item["effectiveOperations"] = []catalog.Capability{}
			} else {
				item["effectiveOperations"] = catalog.AllowedOperations(p, policy, perms)
			}
			item["available"] = p.Available && !migrationRequired
			if p.UnavailableReason != "" {
				item["unavailableReason"] = p.UnavailableReason
			}
		}
		redacted = append(redacted, item)
	}
	render.JSON(w, r, map[string]any{"items": redacted})
}

func (h *APIHandler) upsertSource(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
		return
	}
	var req struct {
		Name              string          `json:"name"`
		Type              string          `json:"type"`
		ProductID         string          `json:"productId"`
		Config            map[string]any  `json:"config"`
		Policy            *catalog.Policy `json:"policy"`
		Enabled           *bool           `json:"enabled"`
		MigrateLegacyJDBC bool            `json:"migrateLegacyJdbc"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if req.Config == nil {
		req.Config = map[string]any{}
	}
	if strings.TrimSpace(req.Type) == "" {
		req.Type = strings.TrimSpace(req.ProductID)
	}
	if strings.TrimSpace(req.ProductID) == "" {
		req.ProductID = req.Type
	}
	if req.Type != req.ProductID {
		writeError(w, r, http.StatusBadRequest, "productId and source type must match")
		return
	}
	existing, existingErr := h.Store.GetSource(r.Context(), t.ID, strings.TrimSpace(req.Name))
	hasExisting := existingErr == nil
	if existingErr != nil && !errors.Is(existingErr, store.ErrNotFound) {
		writeStoreErr(w, r, existingErr)
		return
	}
	plainConfig, err := h.restoreStoredSecrets(r.Context(), t.ID, "source", strings.TrimSpace(req.Name), req.Config)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if incomingLegacy := studioconfig.LegacyJDBCFields(plainConfig); len(incomingLegacy) > 0 {
		writeError(w, r, http.StatusBadRequest, studioconfig.LegacyJDBCMigrationMessage)
		return
	}
	if hasExisting && len(studioconfig.SourceLegacyJDBCFields(existing)) > 0 {
		if !req.MigrateLegacyJDBC {
			writeError(w, r, http.StatusBadRequest, studioconfig.LegacyJDBCMigrationMessage)
			return
		}
	}
	var product catalog.Product
	sameIdentity := hasExisting && existing.Type == req.Type && sourceProductID(existing) == req.ProductID
	if sameIdentity {
		// Existing rows may be edited/migrated (for example removing legacy JDBC
		// launch parameters) even while an optional dependency is unavailable;
		// test/publish/call still enforce availability.
		product, err = studioconfig.ValidateProductMapping(req.ProductID, req.Type)
	} else {
		product, err = studioconfig.ValidateProductForCreate(req.ProductID, req.Type)
	}
	if err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	// Preserve the stored policy when an edit omits the policy field.
	policyJSON := "{}"
	if req.Policy == nil {
		if hasExisting && strings.TrimSpace(existing.PolicyJSON) != "" {
			policyJSON = existing.PolicyJSON
		}
	} else {
		if err := req.Policy.Validate(); err != nil {
			writeError(w, r, http.StatusBadRequest, err.Error())
			return
		}
		policyJSON = req.Policy.Normalize().JSON()
	}

	if err := studioconfig.ValidateSourceDatabase(req.Type, plainConfig); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	// Validate against upstream strict source decoder before persisting.
	valMap := cloneMap(plainConfig)
	valMap["name"] = req.Name
	valMap["type"] = req.Type
	if _, err := server.UnmarshalYAMLSourceConfig(r.Context(), req.Name, valMap); err != nil {
		writeError(w, r, http.StatusBadRequest, fmt.Sprintf("invalid source config: %v", err))
		return
	}

	encMap := plainConfig
	if h.Cipher != nil {
		encMap, err = h.Cipher.EncryptSensitiveMap(plainConfig)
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
			ProductID:  req.ProductID,
			ConfigJSON: string(rawJSON),
			PolicyJSON: policyJSON,
			Enabled:    enabled,
		})
	})
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	render.JSON(w, r, map[string]any{
		"updatedAt":           saved.UpdatedAt,
		"id":                  saved.ID,
		"name":                saved.Name,
		"type":                saved.Type,
		"productId":           saved.ProductID,
		"policy":              catalog.ParsePolicy(policyJSON),
		"capabilities":        product.Capabilities,
		"installed":           product.Installed,
		"available":           product.Available,
		"effectiveOperations": catalog.AllowedOperations(product, catalog.ParsePolicy(policyJSON), callerPermissions(r.Context())),
		"config":              crypto.RedactSensitiveMap(plainConfig),
		"enabled":             saved.Enabled,
	})
}

func (h *APIHandler) testSource(w http.ResponseWriter, r *http.Request) {
	t, ok := h.resolveTenant(w, r)
	if !ok {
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
	if req.Config == nil {
		req.Config = map[string]any{}
	}
	if legacy := studioconfig.LegacyJDBCFields(req.Config); len(legacy) > 0 {
		writeError(w, r, http.StatusBadRequest, studioconfig.LegacyJDBCMigrationMessage)
		return
	}
	if err := studioconfig.ValidateSourceDatabase(req.Type, req.Config); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if req.Name == "" {
		req.Name = "connection_test"
	}
	existing, existingErr := h.Store.GetSource(r.Context(), t.ID, req.Name)
	if existingErr != nil && !errors.Is(existingErr, store.ErrNotFound) {
		writeStoreErr(w, r, existingErr)
		return
	}
	if existingErr == nil && existing.Type == req.Type && sourceProductID(existing) == req.Type {
		if _, err := studioconfig.ValidateProductForUse(req.Type, req.Type); err != nil {
			writeError(w, r, http.StatusBadRequest, err.Error())
			return
		}
	} else if _, err := studioconfig.ValidateProductForCreate(req.Type, req.Type); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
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

// restoreStoredSecrets replaces redaction masks with the decrypted values from
// the existing source/tool row. A mask without a stored counterpart is rejected.
func (h *APIHandler) restoreStoredSecrets(ctx context.Context, tenantID, kind, name string, incoming map[string]any) (map[string]any, error) {
	var raw string
	switch kind {
	case "source":
		if row, err := h.Store.GetSource(ctx, tenantID, name); err == nil {
			raw = row.ConfigJSON
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	case "tool":
		if row, err := h.Store.GetTool(ctx, tenantID, name); err == nil {
			raw = row.ConfigJSON
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	var old map[string]any
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &old); err != nil {
			return nil, fmt.Errorf("parse stored configuration: %w", err)
		}
		if h.Cipher != nil {
			var err error
			old, err = h.Cipher.DecryptSensitiveMap(old)
			if err != nil {
				return nil, fmt.Errorf("decrypt stored configuration: %w", err)
			}
		}
	} else {
		old = nil
	}
	restored, err := crypto.RestoreMasked(incoming, old)
	if err != nil {
		return nil, fmt.Errorf("restore redacted credentials: %w", err)
	}
	out, ok := restored.(map[string]any)
	if !ok {
		return nil, errors.New("configuration must be a JSON object")
	}
	return out, nil
}

func (h *APIHandler) openStoredSource(ctx context.Context, tenantID, sourceName string) (sources.Source, error) {
	return h.openStoredSourceForTest(ctx, tenantID, sourceName, false)
}

// openStoredSourceForTest opens a source and, when readOnly is requested,
// enables engine-level read-only settings where the driver supports them.
func (h *APIHandler) openStoredSourceForTest(ctx context.Context, tenantID, sourceName string, readOnly bool) (sources.Source, error) {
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
	if err := studioconfig.ValidateStoredSourceConfig(srcRow, cfgMap, false); err != nil {
		return nil, err
	}
	if readOnly {
		switch srcRow.Type {
		case "jdbc", "dameng", "kingbase", "db2":
			cfgMap["readOnly"] = true
		case "postgres":
			params, _ := cfgMap["queryParams"].(map[string]any)
			if params == nil {
				params = map[string]any{}
			}
			params["default_transaction_read_only"] = "on"
			cfgMap["queryParams"] = params
		case "mysql", "mariadb":
			params, _ := cfgMap["queryParams"].(map[string]any)
			if params == nil {
				params = map[string]any{}
			}
			params["transaction_read_only"] = "1"
			cfgMap["queryParams"] = params
		}
	}
	cfgMap["name"] = srcRow.Name
	cfgMap["type"] = srcRow.Type
	sc, err := server.UnmarshalYAMLSourceConfig(ctx, srcRow.Name, cfgMap)
	if err != nil {
		return nil, err
	}
	initCtx := util.WithUserAgent(ctx, "toolbox-studio")
	src, err := sc.Initialize(initCtx, h.Instrumentation.Tracer)
	if err != nil {
		return nil, err
	}
	if readOnly {
		if sqliteSrc, ok := src.(interface{ SQLiteDB() *sql.DB }); ok {
			if db := sqliteSrc.SQLiteDB(); db != nil {
				db.SetMaxOpenConns(1)
				if _, err := db.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
					_ = runtime.CloseSource(src)
					return nil, fmt.Errorf("enable sqlite query_only: %w", err)
				}
			}
		}
	}
	return src, nil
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

	sourceRow, err := h.Store.GetSource(ctx, t.ID, name)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	product, productOK := catalog.Get(sourceProductID(sourceRow))
	policy := catalog.ParsePolicy(sourceRow.PolicyJSON)
	if productOK {
		if err := catalog.Authorize(product, policy, callerPermissions(r.Context()), catalog.CapSchema); err != nil {
			writeError(w, r, http.StatusForbidden, err.Error())
			return
		}
	}
	result, err := introspectSourceSchema(ctx, src)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	response := map[string]any{
		"source":    name,
		"supported": result.Supported,
		"reason":    result.Reason,
		"productId": result.ProductID,
		"protocol":  result.Protocol,
		"model":     result.Model,
		"tables":    result.Tables,
		"objects":   result.Objects,
		"policy":    policy,
	}
	if productOK {
		response["capabilities"] = product.Capabilities
		response["effectiveOperations"] = catalog.AllowedOperations(product, policy, callerPermissions(r.Context()))
	}
	render.JSON(w, r, response)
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
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	result, err := h.executeTool(r.Context(), t.ID, req, true)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, object{"ok": false, "error": err.Error()})
		return
	}
	data, _ := json.Marshal(result)
	if len(data) > 1<<20 {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, object{"ok": false, "error": "debug result exceeds 1 MiB; add filters or LIMIT"})
		return
	}
	render.JSON(w, r, result)
}
func (h *APIHandler) executeTool(ctx context.Context, tenantID string, req debugInput, readOnly bool) (object, error) {
	var err error
	if h.Logger != nil {
		ctx = util.WithLogger(ctx, h.Logger)
	}
	if h.Instrumentation != nil {
		ctx = util.WithInstrumentation(ctx, h.Instrumentation)
	}
	ctx = util.WithUserAgent(ctx, "toolbox-studio")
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
	// Enforce the unified product capability + source policy + caller rules
	// before opening any source or validating SQL. Unknown tools and tools
	// without provable read-only semantics are denied rather than defaulted.
	perms := callerPermissions(ctx)
	var boundSource store.Source
	sourceFound := false
	if req.SourceName != "" {
		if row, rowErr := h.Store.GetSource(ctx, tenantID, req.SourceName); rowErr == nil {
			boundSource = row
			sourceFound = true
		}
	}
	var sem catalog.ToolSemantics
	if sourceFound {
		if len(studioconfig.SourceLegacyJDBCFields(boundSource)) > 0 {
			return nil, errors.New(studioconfig.LegacyJDBCMigrationMessage)
		}
		if _, err := studioconfig.ValidateProductForUse(sourceProductID(boundSource), boundSource.Type); err != nil {
			return nil, err
		}
		var err error
		sem, _, err = studioconfig.PrepareToolConfigForExecution(boundSource, req.Type, perms, req.Config)
		if err != nil {
			return nil, err
		}
	} else {
		sem = catalog.ToolPolicy(req.Type)
		if !sem.Known {
			return nil, fmt.Errorf("unknown tool operation for tool type %q", req.Type)
		}
	}
	if readOnly {
		dialect := sqlDialectForToolType(req.Type)
		isSQL := strings.HasSuffix(req.Type, "-sql")
		if isSQL {
			if err := validateReadOnlyTemplateParameters(req.Config["templateParameters"], dialect); err != nil {
				return nil, err
			}
			if stmt, ok := req.Config["statement"].(string); ok && strings.TrimSpace(stmt) != "" {
				if err := ValidateReadOnlySQL(dialect, stmt); err != nil {
					return nil, err
				}
			}
		}
		if sem.Operation == catalog.CapQuery {
			switch sem.ReadOnly {
			case catalog.ReadOnlyGuaranteed:
			case catalog.ReadOnlySQLVerified:
				if sourceFound {
					if p, ok := catalog.Get(sourceProductID(boundSource)); ok && !p.ReadOnlyVerification {
						return nil, fmt.Errorf("product %q cannot prove read-only SQL semantics", p.ID)
					}
				}
			case catalog.ReadOnlyConfigEnforced:
				if err := studioconfig.EnforceReadOnlyToolConfig(req.Type, req.Config); err != nil {
					return nil, err
				}
			default:
				return nil, fmt.Errorf("tool type %q cannot prove read-only semantics and is not allowed in read-only debug/test", req.Type)
			}
		} else if !perms.Admin {
			return nil, fmt.Errorf("tool type %q is not allowed in restricted debug/test", req.Type)
		}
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
		src, err = h.openStoredSourceForTest(execCtx, tenantID, req.SourceName, readOnly)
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
	if readOnly {
		if err := validateResolvedReadOnlySQL(req.Type, toolCfg, parsedParams); err != nil {
			return nil, err
		}
	}

	start := time.Now()
	result, tbErr := tool.Invoke(execCtx, src, parsedParams, tools.AccessToken(""))
	durationMs := time.Since(start).Milliseconds()
	if tbErr != nil {
		return nil, tbErr
	}
	out := object{"ok": true, "result": result, "durationMs": durationMs}
	if limited, truncated := limitResultRows(result, 200); truncated {
		out["result"] = limited
		out["truncated"] = true
		out["rowLimit"] = 200
	}
	return out, nil
}

// validateResolvedReadOnlySQL validates the final SQL statement after template
// parameters have been interpolated (blocking regex allowedValues and
// cross-parameter keyword concatenation bypasses), as well as dynamic SQL
// passed to *-execute-sql tools.
func validateResolvedReadOnlySQL(toolType string, toolCfg tools.ToolConfig, parsedParams parameters.ParamValues) error {
	if !strings.HasSuffix(toolType, "-sql") {
		return nil
	}
	dialect := sqlDialectForToolType(toolType)
	paramsMap := parsedParams.AsMap()
	if strings.HasSuffix(toolType, "-execute-sql") {
		if sqlStmt, ok := paramsMap["sql"].(string); ok {
			return ValidateReadOnlySQL(dialect, sqlStmt)
		}
		return nil
	}
	resolved, ok, err := resolveToolSQLStatement(toolCfg, paramsMap)
	if err != nil {
		return err
	}
	if ok && strings.TrimSpace(resolved) != "" {
		return ValidateReadOnlySQL(dialect, resolved)
	}
	return nil
}

func resolveToolSQLStatement(toolCfg tools.ToolConfig, paramsMap map[string]any) (string, bool, error) {
	if toolCfg == nil {
		return "", false, nil
	}
	v := reflect.ValueOf(toolCfg)
	for v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return "", false, nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return "", false, nil
	}
	stmtField := v.FieldByName("Statement")
	if !stmtField.IsValid() || stmtField.Kind() != reflect.String {
		return "", false, nil
	}
	stmt := stmtField.String()
	tpField := v.FieldByName("TemplateParameters")
	if tpField.IsValid() && tpField.CanInterface() {
		if tp, ok := tpField.Interface().(parameters.Parameters); ok && len(tp) > 0 {
			resolved, err := parameters.ResolveTemplateParams(tp, stmt, paramsMap)
			if err != nil {
				return "", true, err
			}
			return resolved, true, nil
		}
	}
	return stmt, true, nil
}

// limitResultRows bounds tabular results from debug/test executions.
func limitResultRows(result any, max int) (any, bool) {
	if result == nil || max <= 0 {
		return result, false
	}
	v := reflect.ValueOf(result)
	if v.Kind() != reflect.Slice || v.IsNil() || v.Len() <= max {
		return result, false
	}
	return v.Slice(0, max).Interface(), true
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
	for i := range items {
		items[i].ConfigJSON = crypto.RedactJSON(items[i].ConfigJSON)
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
	plainConfig, err := h.restoreStoredSecrets(r.Context(), t.ID, "tool", strings.TrimSpace(req.Name), req.Config)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	valMap := cloneMap(plainConfig)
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
		sourceRow, err := h.Store.GetSource(r.Context(), t.ID, req.SourceName)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "source does not belong to this workspace")
			return
		}
		if err := studioconfig.ValidateToolPolicyForCaller(sourceRow, req.Type, req.Name, plainConfig, callerPermissions(r.Context())); err != nil {
			writeError(w, r, http.StatusBadRequest, err.Error())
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

	cfgBytes, _ := json.Marshal(plainConfig)
	if h.Cipher != nil {
		encrypted, encErr := h.Cipher.EncryptSensitiveMap(plainConfig)
		if encErr != nil {
			writeError(w, r, http.StatusInternalServerError, encErr.Error())
			return
		}
		cfgBytes, _ = json.Marshal(encrypted)
	}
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
	saved.ConfigJSON = crypto.RedactJSON(saved.ConfigJSON)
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
		sourceRow, err := h.Store.GetSource(r.Context(), t.ID, pb.SourceName)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, fmt.Sprintf("source %q does not belong to this workspace", pb.SourceName))
			return
		}
		if len(studioconfig.SourceLegacyJDBCFields(sourceRow)) > 0 {
			writeError(w, r, http.StatusBadRequest, studioconfig.LegacyJDBCMigrationMessage)
			return
		}
		product, err := studioconfig.ValidateProductForUse(sourceProductID(sourceRow), sourceRow.Type)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, err.Error())
			return
		}
		policy := catalog.ParsePolicy(sourceRow.PolicyJSON)
		sem := catalog.PrebuiltToolPolicy(pb.ToolName, "")
		readOnlySatisfied := strings.EqualFold(strings.TrimSpace(pb.ToolName), studioconfig.RenderSQLChartToolName) && sem.ReadOnly == catalog.ReadOnlySQLVerified
		if err := catalog.AuthorizeTool(product, policy, callerPermissions(r.Context()), sem, readOnlySatisfied); err != nil {
			writeError(w, r, http.StatusBadRequest, err.Error())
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
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, r, http.StatusBadRequest, "invalid publish request")
		return
	}

	unlock := h.lockWorkspace(t.ID)
	defer unlock()
	snap, err := h.Store.BuildTenantSnapshot(r.Context(), t.ID)
	if err != nil {
		writeStoreErr(w, r, err)
		return
	}
	if req.BaseRevision != "" && req.BaseRevision != studioconfig.Revision(snap) {
		writeError(w, r, 409, studioconfig.ErrStale.Error())
		return
	}
	dep, err := h.publishSnapshotLocked(r.Context(), t.ID, snap, req.Message)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, map[string]any{
			"error":      err.Error(),
			"deployment": sanitizeDeployment(dep),
		})
		return
	}
	render.JSON(w, r, sanitizeDeployment(dep))
}

func (h *APIHandler) lockWorkspace(workspaceID string) func() {
	value, _ := h.workspaceLocks.LoadOrStore(workspaceID, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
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
			"deployment": sanitizeDeployment(dep),
		})
		return
	}
	render.JSON(w, r, sanitizeDeployment(dep))
}

func (h *APIHandler) publishSnapshot(ctx context.Context, tenantID string, snap store.TenantSnapshot, message string) (store.Deployment, error) {
	unlock := h.lockWorkspace(tenantID)
	defer unlock()
	return h.publishSnapshotLocked(ctx, tenantID, snap, message)
}

// encryptSnapshotSecrets upgrades legacy plaintext configs before a snapshot is
// persisted or passed to runtime building. Already-encrypted values are left as-is.
func (h *APIHandler) encryptSnapshotSecrets(snap store.TenantSnapshot) (store.TenantSnapshot, error) {
	if h.Cipher == nil {
		return snap, nil
	}
	encryptRaw := func(raw string) (string, error) {
		var m map[string]any
		if raw == "" {
			return "{}", nil
		}
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			return "", err
		}
		enc, err := h.Cipher.EncryptSensitiveMap(m)
		if err != nil {
			return "", err
		}
		b, err := json.Marshal(enc)
		return string(b), err
	}
	for i := range snap.Sources {
		raw, err := encryptRaw(snap.Sources[i].ConfigJSON)
		if err != nil {
			return snap, fmt.Errorf("encrypt source %q secrets: %w", snap.Sources[i].Name, err)
		}
		snap.Sources[i].ConfigJSON = raw
	}
	for i := range snap.Tools {
		raw, err := encryptRaw(snap.Tools[i].ConfigJSON)
		if err != nil {
			return snap, fmt.Errorf("encrypt tool %q secrets: %w", snap.Tools[i].Name, err)
		}
		snap.Tools[i].ConfigJSON = raw
	}
	return snap, nil
}

func (h *APIHandler) publishSnapshotLocked(ctx context.Context, tenantID string, snap store.TenantSnapshot, message string) (store.Deployment, error) {
	start := time.Now()
	actor := actorFromContext(ctx)
	if actor == "" {
		actor = "api"
	}
	var actorUserID string
	if p, ok := principalFromContext(ctx); ok && p.Kind == "admin" {
		actorUserID = p.User.ID
	}
	snap, err := h.encryptSnapshotSecrets(snap)
	if err != nil {
		return store.Deployment{}, err
	}
	candidate, err := h.RuntimeMgr.Build(ctx, snap)
	if err != nil {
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

	// Persist first, then activate the already-validated candidate. If the DB
	// write fails, the existing live runtime is never swapped or damaged.
	dep, err := h.Store.RecordDeployment(ctx, tenantID, snap, store.DeploymentStatusPublished, message, actor)
	if err != nil {
		h.RuntimeMgr.Discard(candidate)
		return store.Deployment{}, err
	}
	h.RuntimeMgr.Activate(candidate, dep.Version)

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

// sanitizeDeployment returns a response copy whose snapshot has redacted
// source/tool credentials. Stored snapshots themselves keep ciphertext only.
func sanitizeDeployment(dep store.Deployment) store.Deployment {
	if dep.SnapshotJSON == "" {
		return dep
	}
	var snap store.TenantSnapshot
	if err := json.Unmarshal([]byte(dep.SnapshotJSON), &snap); err != nil {
		dep.SnapshotJSON = "{}"
		return dep
	}
	for i := range snap.Sources {
		snap.Sources[i].ConfigJSON = crypto.RedactJSON(snap.Sources[i].ConfigJSON)
	}
	for i := range snap.Tools {
		snap.Tools[i].ConfigJSON = crypto.RedactJSON(snap.Tools[i].ConfigJSON)
	}
	clean, err := json.Marshal(snap)
	if err != nil {
		dep.SnapshotJSON = "{}"
		return dep
	}
	dep.SnapshotJSON = string(clean)
	return dep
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
	for i := range items {
		items[i] = sanitizeDeployment(items[i])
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
