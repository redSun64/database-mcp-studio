package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

func TestManagementMCP(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, store.DBConfig{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "workspace.db")})
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(db)
	defer st.Close()
	tenant, err := st.CreateTenant(ctx, "demo", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"demo", "other"} {
		item := tenant
		if slug != "demo" {
			item, err = st.CreateTenant(ctx, slug, slug)
			if err != nil {
				t.Fatal(err)
			}
		}
		_, err = st.UpsertSource(ctx, item.ID, store.Source{Name: slug, Type: "sqlite", ConfigJSON: `{"password":"do-not-return"}`, Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	key := strings.Repeat("a", 32)
	h := ManagementMCP(st, "demo", key)
	invoke := func(msg, token, origin string, status int) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/management/mcp", strings.NewReader(msg))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	invoke("{}", "wrong", "", 401)
	invoke("{}", key, "https://example.com", 403)
	invoke(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, key, "", 202)
	for _, m := range []string{"initialize", "tools/list", "ping"} {
		msg := invoke(`{"jsonrpc":"2.0","id":1,"method":"`+m+`","params":{}}`, key, "", 200)
		if !strings.Contains(msg, `"result"`) {
			t.Fatal(msg)
		}
	}
	call := func(name, args string, wantErr bool) string {
		t.Helper()
		raw := invoke(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`, key, "", 200)
		var resp struct{ Result *struct{ IsError bool } }
		if json.Unmarshal([]byte(raw), &resp) != nil || resp.Result == nil || resp.Result.IsError != wantErr {
			t.Fatal(raw)
		}
		return raw
	}
	if got := call("list_sources", "{}", false); strings.Contains(got, "other") || strings.Contains(got, "do-not-return") || !strings.Contains(got, "demo") {
		t.Fatal(got)
	}
	draft := `{"name":"get_item","sourceName":"demo","description":"Example","statement":"SELECT ?1","parameters":[{"name":"id","type":"string","description":"ID"}]}`
	call("validate_tool", draft, false)
	call("create_tool_draft", strings.Replace(draft, "demo", "other", 1), true)
	call("create_tool_draft", strings.Replace(draft, "{", `{"tenant":"other",`, 1), true)
	call("publish", "{}", true)
	if rows, err := st.ListTools(ctx, tenant.ID); err != nil || len(rows) != 0 {
		t.Fatal("validation or denied call wrote data")
	}
	call("create_tool_draft", draft, false)
	call("create_tool_draft", strings.Replace(draft, "SELECT ?1", "SELECT 2", 1), true)
	rows, err := st.ListTools(ctx, tenant.ID)
	if err != nil || len(rows) != 1 || !strings.Contains(rows[0].ConfigJSON, "SELECT ?1") {
		t.Fatal(rows, err)
	}
	logs, err := st.ListAuditLogs(ctx, tenant.ID, 10)
	if err != nil || len(logs) != 1 || logs[0].Actor != "management-mcp" || logs[0].Action != "tool.create_draft" {
		t.Fatal(logs, err)
	}
}
