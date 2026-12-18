package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
	"github.com/googleapis/mcp-toolbox/internal/studio/config"
	"github.com/googleapis/mcp-toolbox/internal/studio/runtime"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	skillspkg "github.com/googleapis/mcp-toolbox/skills"
)

func agentTools() []object {
	str := object{"type": "string", "minLength": 1}
	tool := func(name, desc string, props object, required ...string) object {
		schema := object{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		return object{"name": name, "description": desc, "inputSchema": schema}
	}
	edit := object{"yaml": str, "baseRevision": str, "mode": object{"type": "string", "enum": []string{"merge", "replace"}, "default": "merge"}}
	return []object{
		tool("get_workspace", "Start here. Returns the current workspace slug, draft revision, enabled sources/tools/resources/groups and the explicit testSource grant. Read-only.", object{}, []string{}...),
		tool("get_yaml", "Read draft YAML, optionally filtered by kind and name. Source credentials and sensitive tool configuration values are masked or omitted. Read-only.", object{"kind": object{"type": "string", "enum": []string{"source", "tool", "resource", "group"}}, "name": str}),
		tool("get_schema", "Read live table, view and column metadata for a database source in this workspace. Does not execute user SQL. Read-only.", object{"source": str}, "source"),
		tool("get_reference", "Get the Database MCP Studio AI development Skill: business code analysis rules, Toolbox YAML conventions and the management workflow. Read-only.", object{}),
		tool("validate_yaml", "Validate a proposed multi-document YAML edit against this draft revision and return add/update changes without writing. Deletes and credential changes are rejected for agents. Read-only.", edit, "baseRevision", "yaml"),
		tool("update_yaml", "Save draft YAML only after validating it. Merge is the default; replace cannot delete resources as an agent. Returns the new revision. Agents cannot change credentials, authRequired, existing tool source bindings, delete resources or publish.", edit, "baseRevision", "yaml"),
		tool("prepare_file_upload", "Create a one-time 5-minute upload capability bound to this workspace, agent key, resource name/path and baseRevision for PUT of self-contained HTML (max 2 MiB). Uploading saves the draft and returns the next revision.", object{"name": str, "path": str, "baseRevision": str}, "name", "path", "baseRevision"),
		tool("test_tool", "Execute a saved SQL draft on the explicitly granted testSource. SQL is validated read-only and SQLite uses query_only; database account must also be read-only. Results may contain business data. Side effect: runs a real query and appends an audit log.", object{"name": str, "arguments": object{"type": "object"}, "baseRevision": str}, "name", "baseRevision"),
	}
}

func (h *APIHandler) RegisterAgents(r chi.Router) {
	if !h.AgentEnabled {
		return
	}
	r.Post(ManagementPath+"/{tenant}", h.agentRPC)
	r.Get(ManagementPath+"/{tenant}", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Allow", "POST"); w.WriteHeader(405) })
	r.Put("/management/uploads/{tenant}", h.receiveUpload)
}

func (h *APIHandler) agentRPC(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" {
		w.WriteHeader(403)
		return
	}
	t, err := h.Store.GetTenantBySlug(r.Context(), chi.URLParam(r, "tenant"))
	raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	key, authErr := h.Store.AuthenticateAgent(r.Context(), t.ID, raw)
	if err != nil || t.Status != store.TenantStatusActive || authErr != nil || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		w.Header().Set("WWW-Authenticate", "Bearer")
		w.WriteHeader(401)
		return
	}
	serveAgentRPC(w, r, agentTools(), func(name string, args json.RawMessage) (any, error) {
		return h.agentCall(r.Context(), t, key, name, args)
	})
}


func (h *APIHandler) agentCall(ctx context.Context, t store.Tenant, key store.AgentKey, name string, args json.RawMessage) (any, error) {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	actor := "agent:" + key.ID
	if name == "validate_yaml" || name == "update_yaml" {
		var e config.Edit
		if strictArgs(args, &e) != nil || e.ConfirmDelete {
			return nil, errors.New("invalid edit arguments")
		}
		e.Actor = actor
		e.Agent = true
		return config.ApplyDraft(ctx, h.Store, h.Cipher, t.ID, e, name == "validate_yaml")
	}
	var input struct {
		Kind, Name, Source, Path, BaseRevision string
		Arguments                              json.RawMessage
	}
	if strictArgs(args, &input) != nil {
		return nil, errors.New("invalid arguments")
	}
	if name == "get_reference" {
		return skillspkg.AIDevelopmentSkill(), nil
	}
	snap, err := h.Store.BuildTenantSnapshot(ctx, t.ID)
	if err != nil {
		return nil, errors.New("workspace unavailable")
	}
	rev := config.Revision(snap)
	switch name {
	case "get_workspace":
		sources, tools, files, groups := []object{}, []object{}, []object{}, []string{}
		for _, s := range snap.Sources {
			if s.Enabled {
				sources = append(sources, object{"name": s.Name, "type": s.Type})
			}
		}
		for _, v := range snap.Tools {
			if v.Enabled {
				tools = append(tools, object{"name": v.Name, "type": v.Type, "source": v.SourceName})
			}
		}
		for _, a := range snap.Apps {
			if a.Enabled {
				files = append(files, object{"name": a.Name, "path": config.FilePath(a), "type": a.Type, "bytes": len(a.Content)})
			}
		}
		for _, g := range snap.Endpoints {
			if g.Enabled {
				groups = append(groups, g.Slug)
			}
		}
		return object{"workspace": t.Slug, "revision": rev, "sources": sources, "tools": tools, "files": files, "groups": groups, "testSource": key.TestSource}, nil
	case "get_yaml":
		return config.ReadDraft(snap, true, input.Kind, input.Name)
	case "get_schema":
		for _, s := range snap.Sources {
			if s.Name != input.Source || !s.Enabled {
				continue
			}
			if len(config.SourceLegacyJDBCFields(s)) > 0 {
				return nil, errors.New(config.LegacyJDBCMigrationMessage)
			}
			product, err := config.ValidateProductForUse(sourceProductID(s), s.Type)
			if err != nil {
				return nil, err
			}
			policy := catalog.ParsePolicy(s.PolicyJSON)
			perms := catalog.RestrictedPermissions("agent", nil)
			if err := catalog.Authorize(product, policy, perms, catalog.CapSchema); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			src, err := h.openStoredSource(ctx, t.ID, input.Source)
			if err != nil {
				return nil, errors.New("cannot open database")
			}
			defer runtime.CloseSource(src)
			result, err := introspectSourceSchema(ctx, src)
			if err != nil || !result.Supported {
				return nil, errors.New("cannot read schema")
			}
			if result.Model == "sql" {
				return result.Tables, nil
			}
			return result.Objects, nil
		}
		return nil, errors.New("database unavailable")
	case "prepare_file_upload", "test_tool":
		if rev != input.BaseRevision {
			return nil, config.ErrStale
		}
	default:
		return nil, errors.New("unknown management tool")
	}
	if name == "prepare_file_upload" {
		return h.uploads.prepare(snap, key, input.Name, input.Path, rev)
	}
	for _, v := range snap.Tools {
		if !v.Enabled || v.Name != input.Name || v.SourceName != key.TestSource || key.TestSource == "" || v.AuthRequiredJSON != "" && v.AuthRequiredJSON != "[]" {
			continue
		}
		if !strings.HasSuffix(v.Type, "-sql") || catalog.OperationForToolType(v.Type) != catalog.CapQuery {
			continue
		}
		var sourceRow store.Source
		foundSource := false
		for _, s := range snap.Sources {
			if s.Name == v.SourceName {
				sourceRow, foundSource = s, true
				break
			}
		}
		if !foundSource {
			continue
		}
		product, err := config.ValidateProductForUse(sourceProductID(sourceRow), sourceRow.Type)
		if err != nil || !product.ReadOnlyVerification {
			continue
		}
		if err := catalog.Authorize(product, catalog.ParsePolicy(sourceRow.PolicyJSON), catalog.RestrictedPermissions("agent", nil), catalog.CapQuery); err != nil {
			continue
		}
		var cfg object
		if json.Unmarshal([]byte(v.ConfigJSON), &cfg) != nil {
			return nil, errors.New("invalid tool configuration")
		}
		if h.Cipher != nil {
			decrypted, decErr := h.Cipher.DecryptSensitiveMap(cfg)
			if decErr != nil {
				return nil, errors.New("cannot decrypt tool configuration")
			}
			cfg = decrypted
		}
		result, err := h.executeTool(ctx, t.ID, debugInput{Name: v.Name, Description: v.Description, Type: v.Type, SourceName: v.SourceName, Config: cfg, Arguments: input.Arguments}, true)
		status := "ok"
		if err != nil {
			status = "failed"
		}
		if auditErr := h.Store.AppendAuditLog(ctx, store.AuditLog{TenantID: t.ID, Actor: actor, Action: "tool.test", TargetID: v.Name, Status: status}); auditErr != nil {
			return nil, errors.New("audit failed")
		}
		if err != nil {
			return nil, fmt.Errorf("test failed: %w", err)
		}
		data, _ := json.Marshal(result)
		if len(data) > 256<<10 {
			return nil, errors.New("result too large; limit rows")
		}
		return result, nil
	}
	return nil, errors.New("tool outside test grant; only bound SQL drafts on the granted source are supported")
}
