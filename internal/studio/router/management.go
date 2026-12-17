package router

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	skillspkg "github.com/googleapis/mcp-toolbox/skills"
)

type object = map[string]any

var draftName = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]{0,63}$")

func managementTools() []object {
	str := object{"type": "string", "minLength": 1}
	params := object{"type": "array", "items": object{
		"type": "object", "additionalProperties": false, "required": []string{"name", "type", "description"},
		"properties": object{"name": str, "type": object{"enum": []string{"string", "integer", "float", "boolean"}}, "description": str},
	}}
	schema := object{"type": "object", "additionalProperties": false,
		"properties": object{"name": str, "sourceName": str, "description": str, "statement": str, "parameters": params},
		"required":   []string{"name", "sourceName", "description", "statement"}}
	empty := object{"type": "object", "properties": object{}, "additionalProperties": false}
	return []object{
		{"name": "get_reference", "description": "Read the Database MCP Studio AI development Skill and workflow rules.", "inputSchema": empty},
		{"name": "list_sources", "description": "List source names and types in the configured workspace. No credentials.", "inputSchema": empty},
		{"name": "list_tools", "description": "List draft tool names, types and source names. No SQL or configuration.", "inputSchema": empty},
		{"name": "validate_tool", "description": "Check the SQL tool configuration without executing SQL or writing a draft.", "inputSchema": schema},
		{"name": "create_tool_draft", "description": "Create a new SQLite, MySQL or PostgreSQL parameterized SQL tool draft. Never overwrite, execute, bind or publish.", "inputSchema": schema},
	}
}

// ManagementMCP is a stateless, JSON-only Streamable HTTP endpoint for local agents.
// No client-supplied tenant, source configuration, runtime command or published endpoint is accepted.
func ManagementMCP(st *store.Store, tenant, token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(token) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Origin") != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		serveAgentRPC(w, r, managementTools(), func(name string, args json.RawMessage) (any, error) {
			return runManagementTool(r.Context(), st, tenant, name, args)
		})
	})
}
func serveAgentRPC(w http.ResponseWriter, r *http.Request, tools []object, callTool func(string, json.RawMessage) (any, error)) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	var req struct {
		JSONRPC string
		ID      json.RawMessage
		Method  string
		Params  json.RawMessage
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	reply := func(result any, code int, msg string) {
		resp := object{"jsonrpc": "2.0", "id": req.ID}
		if code != 0 {
			resp["error"] = object{"code": code, "message": msg}
		} else {
			resp["result"] = result
		}
		_ = json.NewEncoder(w).Encode(resp)
	}
	if !json.Valid(body) {
		reply(nil, -32700, "Parse error")
		return
	}
	if json.Unmarshal(body, &req) != nil || req.JSONRPC != "2.0" || req.Method == "" {
		reply(nil, -32600, "Invalid request")
		return
	}
	if req.ID == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if !bytes.ContainsRune([]byte("\"-0123456789"), rune(req.ID[0])) {
		req.ID = nil
		reply(nil, -32600, "Invalid id")
		return
	}
	switch req.Method {
	case "initialize":
		var p struct{ ProtocolVersion string }
		_ = json.Unmarshal(req.Params, &p)
		switch p.ProtocolVersion {
		case "2025-03-26", "2025-06-18", "2025-11-25":
		default:
			p.ProtocolVersion = "2025-06-18"
		}
		reply(object{"protocolVersion": p.ProtocolVersion, "capabilities": object{"tools": object{}}, "serverInfo": object{"name": "database-mcp-studio", "version": "0.1.0"}}, 0, "")
	case "ping":
		reply(object{}, 0, "")
	case "tools/list":
		reply(object{"tools": tools}, 0, "")
	case "tools/call":
		var call struct {
			Name      string
			Arguments json.RawMessage
		}
		if json.Unmarshal(req.Params, &call) != nil || call.Name == "" {
			reply(nil, -32602, "Invalid tool call")
			return
		}
		data, err := callTool(call.Name, call.Arguments)
		content, _ := json.Marshal(data)
		if err != nil {
			content = []byte(err.Error())
		}
		reply(object{"isError": err != nil, "content": []object{{"type": "text", "text": string(content)}}}, 0, "")
	default:
		reply(nil, -32601, "Method not found")
	}
}

func runManagementTool(ctx context.Context, st *store.Store, slug, name string, args json.RawMessage) (any, error) {
	tenant, err := st.GetTenantBySlug(ctx, slug)
	if err != nil || tenant.Status != store.TenantStatusActive {
		return nil, errors.New("workspace unavailable")
	}
	list := []object{}
	switch name {
	case "get_reference":
		var empty struct{}
		if len(args) > 0 && strictArgs(args, &empty) != nil {
			return nil, errors.New("no arguments expected")
		}
		return skillspkg.AIDevelopmentSkill(), nil
	case "list_sources", "list_tools":
		var empty struct{}
		if len(args) > 0 && strictArgs(args, &empty) != nil {
			return nil, errors.New("no arguments expected")
		}
		if name == "list_sources" {
			rows, err := st.ListSources(ctx, tenant.ID)
			if err != nil {
				return nil, errors.New("cannot list sources")
			}
			for _, s := range rows {
				list = append(list, object{"name": s.Name, "type": s.Type, "enabled": s.Enabled})
			}
		} else {
			rows, err := st.ListTools(ctx, tenant.ID)
			if err != nil {
				return nil, errors.New("cannot list tools")
			}
			for _, t := range rows {
				list = append(list, object{"name": t.Name, "type": t.Type, "sourceName": t.SourceName})
			}
		}
		return list, nil
	case "validate_tool", "create_tool_draft":
	default:
		return nil, errors.New("unknown tool")
	}
	var draft struct {
		Name, SourceName, Description, Statement string
		Parameters                               []struct {
			Name        string `json:"name"`
			Type        string `json:"type"`
			Description string `json:"description"`
		}
	}
	if strictArgs(args, &draft) != nil || !draftName.MatchString(draft.Name) || strings.TrimSpace(draft.Description) == "" || strings.TrimSpace(draft.Statement) == "" || draft.SourceName == "" {
		return nil, errors.New("invalid SQL draft: check name, sourceName, description and statement")
	}
	src, err := st.GetSource(ctx, tenant.ID, draft.SourceName)
	if err != nil || !src.Enabled {
		return nil, errors.New("source missing or disabled")
	}
	switch src.Type {
	case "sqlite", "mysql", "postgres":
	default:
		return nil, errors.New("unsupported source type")
	}
	kind := src.Type + "-sql"
	config := object{"statement": draft.Statement}
	if len(draft.Parameters) > 0 {
		params := []object{}
		seen := map[string]bool{}
		for _, p := range draft.Parameters {
			if !draftName.MatchString(p.Name) || seen[p.Name] || strings.TrimSpace(p.Description) == "" {
				return nil, errors.New("invalid or duplicate parameter")
			}
			switch p.Type {
			case "string", "integer", "float", "boolean":
			default:
				return nil, errors.New("invalid parameter type")
			}
			seen[p.Name] = true
			params = append(params, object{"name": p.Name, "type": p.Type, "description": p.Description})
		}
		config["parameters"] = params
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return nil, errors.New("invalid configuration")
	}
	check := cloneMap(config)
	check["type"], check["name"], check["source"], check["description"] = kind, draft.Name, src.Name, draft.Description
	if _, err := server.UnmarshalYAMLToolConfig(ctx, draft.Name, check); err != nil {
		return nil, errors.New("invalid tool configuration")
	}
	create := name == "create_tool_draft"
	if create {
		err = st.CreateToolDraft(ctx, tenant.ID, store.Tool{Name: draft.Name, Type: kind, SourceName: src.Name, Description: draft.Description, ConfigJSON: string(raw), Enabled: true})
		if err != nil {
			return nil, errors.New("unable to create draft; check for an existing name")
		}
	}
	return object{"name": draft.Name, "type": kind, "created": create, "published": false}, nil
}

func strictArgs(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
