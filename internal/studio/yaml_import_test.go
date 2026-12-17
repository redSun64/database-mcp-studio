package studio_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/googleapis/mcp-toolbox/internal/log"
	"github.com/googleapis/mcp-toolbox/internal/studio"
)

func TestYAMLImportGroupsAndRollback(t *testing.T) {
	ctx := context.Background()
	logger, err := log.NewStdLogger(os.Stdout, os.Stderr, "error")
	if err != nil {
		t.Fatal(err)
	}
	adminToken := "test-only"
	srv, err := studio.NewServer(ctx, studio.ServerConfig{Version: "test", DBDriver: "sqlite", DBDSN: filepath.Join(t.TempDir(), "studio.db"), MasterKey: "integration-test-master-key", AdminToken: adminToken}, logger, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown(ctx)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	tenant, err := srv.Store().CreateTenant(ctx, "demo", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	api := ts.URL + "/api/v1/tenants/demo"
	const html = "<!doctype html><p>Sales</p>"
	dbPath := filepath.ToSlash(filepath.Join(t.TempDir(), "sales.db"))
	yaml := `kind: group
name: template
description: Reports only
tools: [report]
---
kind: group
name: analyst
tools: [report, extra]
---
kind: source
name: db
type: sqlite
database: ` + dbPath + `
---
kind: resource
name: dashboard
type: file
ui: true
path: ./ui/dist/index.html
permissions: [clipboardWrite]
prefersBorder: true
---
kind: tool
name: report
type: sqlite-sql
source: db
description: Report
statement: SELECT 1 AS total
ui: {resource: dashboard}
---
kind: tool
name: extra
type: sqlite-sql
source: db
description: Extra
statement: SELECT 2 AS total
`
	importDraft := func(raw string, attachments int, want int) {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		if err := form.WriteField("yaml", raw); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < attachments; i++ {
			file, err := form.CreateFormFile("html", "index.html")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(file, html); err != nil {
				t.Fatal(err)
			}
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest("POST", api+"/import-yaml", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+adminToken)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("import: %d: %s", resp.StatusCode, b)
		}
	}
	previewReq, _ := http.NewRequest("POST", api+"/import-yaml?preview=true", strings.NewReader(yaml))
	previewReq.Header.Set("Content-Type", "application/yaml")
	previewReq.Header.Set("Authorization", "Bearer "+adminToken)
	preview, err := ts.Client().Do(previewReq)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(preview.Body)
	preview.Body.Close()
	if err != nil || preview.StatusCode != 200 || !bytes.Contains(body, []byte(`"status":"pending"`)) {
		t.Fatalf("preview: %s, %v", body, err)
	}
	importDraft(yaml, 2, 400)
	importDraft(strings.Replace(yaml, "[report]", "[report, report]", 1), 1, 400)
	importDraft(strings.Replace(yaml, "[report]", "[missing]", 1), 1, 400)
	snap, err := srv.Store().BuildTenantSnapshot(ctx, tenant.ID)
	if err != nil || len(snap.Sources)+len(snap.Apps)+len(snap.Tools)+len(snap.Endpoints) != 0 {
		t.Fatalf("partial import: %v", err)
	}
	importDraft(yaml, 0, 200)
	snap, err = srv.Store().BuildTenantSnapshot(ctx, tenant.ID)
	if err != nil || len(snap.Apps) != 1 || snap.Apps[0].Content != "" || !strings.Contains(snap.Apps[0].ConfigJSON, "index.html") {
		t.Fatalf("missing pending app: %v", err)
	}
	if code, res := doJSON(t, ts.Client(), "POST", api+"/publish", adminToken, map[string]any{}); code != 400 || !strings.Contains(res["error"].(string), "dashboard") {
		t.Fatalf("publish should require HTML: %v", res)
	}
	importDraft(yaml, 1, 200)
	importDraft(strings.Replace(yaml, "prefersBorder: true", "prefersBorder: false", 1), 0, 200)
	snap, err = srv.Store().BuildTenantSnapshot(ctx, tenant.ID)
	if err != nil || len(snap.Apps) != 1 || snap.Apps[0].PrefersBorder == nil || !*snap.Apps[0].PrefersBorder || snap.Apps[0].Content != html {
		t.Fatalf("existing app was overwritten without attachment: %v", err)
	}
	importDraft(strings.Replace(yaml, "database: "+dbPath, "database: ${SALES_DB}", 1), 0, 200)
	if code, res := doJSON(t, ts.Client(), "POST", api+"/publish", adminToken, map[string]any{}); code != 400 || !strings.Contains(res["error"].(string), "placeholders") {
		t.Fatalf("publish should require source configuration: %v", res)
	}
	importDraft(yaml, 0, 200)
	importDraft(strings.Replace(yaml, "Reports only", "Changed", 1)+"---\nkind: tool\nname: broken\ntype: not-a-tool\n", 1, 400)
	snap, err = srv.Store().BuildTenantSnapshot(ctx, tenant.ID)
	if err != nil || len(snap.Apps) != 1 || snap.Apps[0].Content != html || len(snap.Endpoints) != 2 {
		t.Fatalf("incorrect snapshot: %v", err)
	}
	for _, ep := range snap.Endpoints {
		if ep.Slug == "template" && ep.Description != "Reports only" {
			t.Fatal("failed import changed existing group")
		}
	}
	client := ts.Client()
	if code, res := doJSON(t, client, "POST", api+"/publish", adminToken, map[string]any{"message": "test"}); code != 200 {
		t.Fatalf("publish: %v", res)
	}
	for _, group := range []string{"template", "analyst"} {
		_, res := doJSON(t, client, "POST", api+"/endpoints/"+group+"/tokens", adminToken, map[string]any{"name": "test"})
		token := res["token"].(string)
		url := ts.URL + "/mcp/demo/" + group
		_, call := doMCP(t, client, url, token, "tools/call", map[string]any{"name": "extra"})
		if (call["error"] != nil) != (group == "template") {
			t.Fatalf("unexpected access for %s: %v", group, call)
		}
		_, app := doMCP(t, client, url, token, "resources/read", map[string]any{"uri": "ui://dashboard"})
		if app["result"] == nil {
			t.Fatalf("app unavailable: %v", app)
		}
	}
}
