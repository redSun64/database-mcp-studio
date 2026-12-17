package studio_test

import (
	"context"
	"encoding/json"
	"github.com/googleapis/mcp-toolbox/internal/log"
	"github.com/googleapis/mcp-toolbox/internal/studio"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type payload = map[string]any

func TestWorkspaceAgent(t *testing.T) {
	ctx := context.Background()
	logger, _ := log.NewStdLogger(os.Stdout, os.Stderr, "error")
	srv, err := studio.NewServer(ctx, studio.ServerConfig{Address: "0.0.0.0", AdminToken: "test-only", Version: "test", DBDriver: "sqlite", DBDSN: filepath.Join(t.TempDir(), "studio.db"), MasterKey: "test-only"}, logger, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown(ctx)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	st := srv.Store()
	tenant, err := st.CreateTenant(ctx, "demo", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.CreateTenant(ctx, "other", "Other"); err != nil {
		t.Fatal(err)
	}
	db := seedOrdersDB(t, "orders.db", "example")
	raw, _ := json.Marshal(payload{"database": db})
	_, err = st.UpsertSource(ctx, tenant.ID, store.Source{Name: "db", Type: "sqlite", ConfigJSON: string(raw), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	api := ts.URL + "/api/v1/tenants/demo"
	rpc := ts.URL + "/management/mcp/demo"
	client := ts.Client()
	if code, _ := doJSON(t, client, "POST", api+"/agents", "", payload{"name": "x"}); code != 401 {
		t.Fatal(code)
	}
	issue := func(grant string) string {
		code, v := doJSON(t, client, "POST", api+"/agents", "test-only", payload{"name": "agent", "testSource": grant})
		if code != 200 {
			t.Fatal(code)
		}
		return v["token"].(string)
	}
	token := issue("db")
	if code, _ := doMCP(t, client, ts.URL+"/management/mcp/other", token, "tools/list", payload{}); code != 401 {
		t.Fatal("tenant boundary")
	}
	code, listed := doMCP(t, client, rpc, token, "tools/list", payload{})
	if code != 200 || len(listed["result"].(payload)["tools"].([]any)) != 8 {
		t.Fatal("wrong tool list")
	}
	call := func(name string, args payload, fail bool) payload {
		t.Helper()
		code, v := doMCP(t, client, rpc, token, "tools/call", payload{"name": name, "arguments": args})
		if code != 200 {
			t.Fatal(name, code)
		}
		r := v["result"].(payload)
		text := r["content"].([]any)[0].(payload)["text"].(string)
		if r["isError"] != fail {
			t.Fatalf("%s: %s", name, text)
		}
		out := payload{}
		if !fail && name == "get_reference" {
			out["text"] = text
		} else if !fail && json.Unmarshal([]byte(text), &out) != nil {
			t.Fatal(name)
		}
		return out
	}
	skillRef := call("get_reference", payload{}, false)
	if !strings.Contains(skillRef["text"].(string), "database-mcp-studio-ai-development") {
		t.Fatal("get_reference did not return embedded AI development Skill")
	}
	initial := call("get_yaml", payload{}, false)
	if strings.Contains(initial["yaml"].(string), "orders.db") {
		t.Fatal("source details exposed")
	}
	rev := initial["revision"]
	edit := payload{"baseRevision": rev, "yaml": `kind: tool
name: report
source: db
type: sqlite-sql
description: Report
statement: SELECT 42 AS answer
ui: {resource: dashboard}
---
kind: resource
type: file
ui: true
name: dashboard
path: ./ui/index.html
---
kind: group
name: example
tools: [report]
`}
	call("validate_yaml", edit, false)
	if call("get_workspace", payload{}, false)["revision"] != rev {
		t.Fatal("preview wrote draft")
	}
	rev = call("update_yaml", edit, false)["revision"]
	call("update_yaml", edit, true)
	call("update_yaml", payload{"baseRevision": rev, "yaml": "kind: source\ntype: sqlite\nname: evil\ndatabase: demo"}, true)
	call("update_yaml", payload{"baseRevision": rev, "mode": "replace", "yaml": "kind: group\nname: example\ntools: [report]"}, true)
	call("publish", payload{}, true)
	upload := call("prepare_file_upload", payload{"baseRevision": rev, "name": "dashboard", "path": "./ui/index.html"}, false)
	for _, want := range []int{200, 401} {
		req, _ := http.NewRequest("PUT", ts.URL+upload["path"].(string), strings.NewReader("<html>demo</html>"))
		req.Header.Set("Authorization", "Bearer "+upload["bearer"].(string))
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatal("upload", res.StatusCode)
		}
	}
	current := call("get_yaml", payload{}, false)
	if strings.Contains(current["yaml"].(string), "<html>") || !strings.Contains(current["yaml"].(string), "./ui/index.html") {
		t.Fatal("HTML not externalized")
	}
	same := call("validate_yaml", payload{"baseRevision": current["revision"], "yaml": current["yaml"], "mode": "replace"}, false)
	if len(same["changes"].([]any)) != 0 {
		t.Fatal(same)
	}
	args := payload{"baseRevision": current["revision"], "name": "report", "arguments": payload{}}
	if result := call("test_tool", args, false); result["ok"] != true {
		t.Fatal("query failed")
	}
	token = issue("")
	call("test_tool", args, true)
	keys, _ := st.AgentKeys(ctx, tenant.ID)
	if err := st.RevokeAgentKey(ctx, tenant.ID, keys[0].ID); err != nil {
		t.Fatal(err)
	}
	if code, _ := doMCP(t, client, rpc, token, "tools/list", payload{}); code != 401 {
		t.Fatal("revoke")
	}
}
