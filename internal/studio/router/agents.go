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
	"github.com/googleapis/mcp-toolbox/internal/studio/config"
	"github.com/googleapis/mcp-toolbox/internal/studio/runtime"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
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
	edit := object{"yaml": str, "baseRevision": str, "mode": object{"enum": []string{"merge", "replace"}}}
	return []object{
		tool("get_workspace", "Start here. List workspace files, sources, tools, groups, test grant and draft revision.", object{}),
		tool("get_yaml", "Read Toolbox YAML, optionally filtered by kind and name. Source secrets and connection settings are omitted.", object{"kind": str, "name": str}),
		tool("get_schema", "Read database table and column metadata. Does not execute user SQL.", object{"source": str}, "source"),
		tool("get_reference", "Get authoring rules and examples for this Studio.", object{}),
		tool("validate_yaml", "Validate a proposed YAML edit and return changes without committing. Use current revision.", edit, "baseRevision", "yaml"),
		tool("update_yaml", "Save draft YAML only. Merge by default. No credential changes, deletion or publication. Reload after conflicts.", edit, "baseRevision", "yaml"),
		tool("prepare_file_upload", "Prepare one 5-minute PUT of self-contained HTML to this server. Upload saves a draft and returns the next revision.", object{"name": str, "path": str, "baseRevision": str}, "name", "path", "baseRevision"),
		tool("test_tool", "Execute a saved SQL draft on the explicitly granted test source. Requires a read-only database account. Results may contain business data.", object{"name": str, "arguments": object{"type": "object"}, "baseRevision": str}, "name", "baseRevision"),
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

func databaseDriver(driver string) bool {
	return driver == "mysql" || driver == "postgres" || driver == "sqlite"
}

const guide = `Read get_workspace first. Use get_yaml(kind,name) for targeted changes. Credentials are managed by humans.
Use multi-document Toolbox YAML separated by ---. Merge edits include complete changed documents only.
Use parameters for bound values (? for MySQL, $1 for PostgreSQL, ?1 for SQLite).
Restrict templateParameters with allowedValues. Never interpolate untrusted text.
Example:
kind: tool
type: mysql-sql
name: sales_by_category
source: sales
description: Total sales by category
statement: SELECT category, SUM(amount) AS total FROM orders GROUP BY category
includeQueryMeta: true
ui:
  resource: dashboard
---
kind: resource
type: file
name: dashboard
path: ./ui/dashboard.html
ui: true
---
kind: group
name: sales-service
tools: [sales_by_category]

Validate, review changes, then update_yaml. For HTML use prepare_file_upload and PUT the local build as raw bytes to the returned path on the same origin, using the single-use bearer. Do not log credentials. Use returned revision after each write. Never retry stale writes without comparing changes. test_tool runs real queries, not a simulation. Leave publication and deletions to a human.`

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
		return guide, nil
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
			if s.Name == input.Source && s.Enabled && databaseDriver(s.Type) {
				ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				src, err := h.openStoredSource(ctx, t.ID, input.Source)
				if err != nil {
					return nil, errors.New("cannot open database")
				}
				defer runtime.CloseSource(src)
				tables, ok, err := introspectSourceSchema(ctx, src)
				if err != nil || !ok {
					return nil, errors.New("cannot read schema")
				}
				return tables, nil
			}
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
		if v.Type != "mysql-sql" && v.Type != "postgres-sql" && v.Type != "sqlite-sql" {
			continue
		}
		var cfg object
		if json.Unmarshal([]byte(v.ConfigJSON), &cfg) != nil {
			return nil, errors.New("invalid tool configuration")
		}
		result, err := h.executeTool(ctx, t.ID, debugInput{Name: v.Name, Description: v.Description, Type: v.Type, SourceName: v.SourceName, Config: cfg, Arguments: input.Arguments})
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
