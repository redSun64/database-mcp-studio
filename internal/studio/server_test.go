package studio_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/googleapis/mcp-toolbox/internal/log"
	_ "github.com/googleapis/mcp-toolbox/internal/resources/text"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/sqlite"
	"github.com/googleapis/mcp-toolbox/internal/studio"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/sqlite/sqlitesql"
	"github.com/googleapis/mcp-toolbox/web"
	_ "modernc.org/sqlite"
)

func seedOrdersDB(t *testing.T, filename, rowLabel string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), filename)
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatalf("open sqlite %s: %v", filename, err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE orders (id INTEGER PRIMARY KEY, tenant_tag TEXT, total INTEGER);`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO orders (id, tenant_tag, total) VALUES (1, ?, 100), (2, ?, 250);`, rowLabel, rowLabel); err != nil {
		t.Fatalf("insert rows: %v", err)
	}
	return p
}

func doJSON(t *testing.T, client *http.Client, method, url, bearer string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()

	var decoded map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return resp.StatusCode, decoded
}

func doMCP(t *testing.T, client *http.Client, url, bearer string, rpcMethod string, params any) (int, map[string]any) {
	t.Helper()
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  rpcMethod,
		"params":  params,
	}
	return doJSON(t, client, http.MethodPost, url, bearer, payload)
}

func TestManagementStatus(t *testing.T) {
	ctx := context.Background()
	logger, err := log.NewStdLogger(os.Stdout, os.Stderr, "error")
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"", "demo"} {
		token := ""
		if slug != "" {
			token = strings.Repeat("x", 32)
		}
		t.Setenv("TOOLBOX_STUDIO_MANAGEMENT_TENANT", slug)
		t.Setenv("TOOLBOX_STUDIO_MANAGEMENT_TOKEN", token)
		srv, err := studio.NewServer(ctx, studio.ServerConfig{
			Version: "test", Address: "127.0.0.1", Port: 9123, AdminToken: "test-admin",
			DBDSN: filepath.Join(t.TempDir(), "studio.db"), MasterKey: "integration-test-master-key",
		}, logger, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer srv.Shutdown(ctx)
		ts := httptest.NewServer(srv.Handler())
		defer ts.Close()
		url := ts.URL + "/api/v1/meta/management-mcp"
		resp, err := ts.Client().Get(url)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatal("expected admin authentication")
		}
		check := func(exists bool) {
			t.Helper()
			code, status := doJSON(t, ts.Client(), http.MethodGet, url, "test-admin", nil)
			if code != 200 || len(status) != 4 || status["url"] != "http://127.0.0.1:9123/management/mcp" ||
				status["enabled"] != (slug != "") || status["tenant"] != slug || status["tenantExists"] != exists {
				t.Fatal("unexpected management status")
			}
		}
		check(false)
		if _, err := srv.Store().CreateTenant(ctx, "demo", "Demo"); err != nil {
			t.Fatal(err)
		}
		check(slug != "")
	}
}

func TestStudioMultiTenantEndToEndMVP(t *testing.T) {
	ctx := context.Background()
	logger, err := log.NewStdLogger(os.Stdout, os.Stderr, "error")
	if err != nil {
		t.Fatalf("NewStdLogger: %v", err)
	}

	srv, err := studio.NewServer(ctx, studio.ServerConfig{
		Version:    "test-studio",
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(t.TempDir(), "studio.db"),
		MasterKey:  "integration-test-master-key",
		AdminToken: "admin-secret",
	}, logger, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()
	admin := "admin-secret"

	acmeDB := seedOrdersDB(t, "acme.db", "ACME_DATA")
	betaDB := seedOrdersDB(t, "beta.db", "BETA_DATA")

	// 1. Admin auth enforcement
	if code, _ := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/tenants", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without admin token, got %d", code)
	}

	// 2. Create two tenants
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants", admin, map[string]any{"slug": "acme", "name": "Acme"}); code != http.StatusCreated {
		t.Fatalf("create acme status=%d", code)
	}
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants", admin, map[string]any{"slug": "beta", "name": "Beta"}); code != http.StatusCreated {
		t.Fatalf("create beta status=%d", code)
	}

	// 3. Configure independent SQLite sources & test connection
	if code, res := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/sources/test", admin, map[string]any{
		"name":   "main_db",
		"type":   "sqlite",
		"config": map[string]any{"database": filepath.ToSlash(acmeDB)},
	}); code != http.StatusOK || res["ok"] != true {
		t.Fatalf("source test failed: code=%d res=%v", code, res)
	}

	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/sources", admin, map[string]any{
		"name":   "main_db",
		"type":   "sqlite",
		"config": map[string]any{"database": filepath.ToSlash(acmeDB)},
	}); code != http.StatusOK {
		t.Fatalf("upsert acme source status=%d", code)
	}
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/beta/sources", admin, map[string]any{
		"name":   "main_db",
		"type":   "sqlite",
		"config": map[string]any{"database": filepath.ToSlash(betaDB)},
	}); code != http.StatusOK {
		t.Fatalf("upsert beta source status=%d", code)
	}

	// 4. Upload custom HTML MCP App in Acme
	appHTML := `<!doctype html><html><body><h1>Acme KPI</h1></body></html>`
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/apps", admin, map[string]any{
		"name":     "kpi_card",
		"uri":      "ui://kpi_card",
		"type":     "html",
		"mimeType": "text/html;profile=mcp-app",
		"content":  appHTML,
	}); code != http.StatusOK {
		t.Fatalf("upsert acme app status=%d", code)
	}

	// 5. Same-named tool `list_orders` in both tenants + `sales_kpi` bound to `kpi_card` in Acme
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/tools", admin, map[string]any{
		"name":        "list_orders",
		"type":        "sqlite-sql",
		"sourceName":  "main_db",
		"description": "List Acme orders",
		"config":      map[string]any{"statement": "SELECT id, tenant_tag, total FROM orders ORDER BY id"},
	}); code != http.StatusOK {
		t.Fatalf("upsert acme list_orders status=%d", code)
	}
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/tools", admin, map[string]any{
		"name":           "sales_kpi",
		"type":           "sqlite-sql",
		"sourceName":     "main_db",
		"description":    "Acme KPI summary",
		"uiResourceName": "kpi_card",
		"config":         map[string]any{"statement": "SELECT SUM(total) AS revenue FROM orders"},
	}); code != http.StatusOK {
		t.Fatalf("upsert acme sales_kpi status=%d", code)
	}
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/beta/tools", admin, map[string]any{
		"name":        "list_orders",
		"type":        "sqlite-sql",
		"sourceName":  "main_db",
		"description": "List Beta orders",
		"config":      map[string]any{"statement": "SELECT id, tenant_tag, total FROM orders ORDER BY id"},
	}); code != http.StatusOK {
		t.Fatalf("upsert beta list_orders status=%d", code)
	}

	// 6. Create two endpoints in Acme (`sales` and `analytics`) and one in Beta (`sales`)
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/endpoints", admin, map[string]any{
		"slug":      "sales",
		"name":      "Sales",
		"toolNames": []string{"list_orders"},
		"authMode":  "token",
	}); code != http.StatusOK {
		t.Fatalf("upsert acme sales endpoint status=%d", code)
	}
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/endpoints", admin, map[string]any{
		"slug":      "analytics",
		"name":      "Analytics",
		"toolNames": []string{"sales_kpi"},
		"authMode":  "token",
	}); code != http.StatusOK {
		t.Fatalf("upsert acme analytics endpoint status=%d", code)
	}
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/beta/endpoints", admin, map[string]any{
		"slug":      "sales",
		"name":      "Beta Sales",
		"toolNames": []string{"list_orders"},
		"authMode":  "token",
	}); code != http.StatusOK {
		t.Fatalf("upsert beta sales endpoint status=%d", code)
	}

	// Issue endpoint-scoped tokens
	_, tokAcmeSalesRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/endpoints/sales/tokens", admin, map[string]any{"name": "sales-client"})
	tokAcmeSales := tokAcmeSalesRes["token"].(string)

	_, tokAcmeAnalyticsRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/endpoints/analytics/tokens", admin, map[string]any{"name": "analytics-client"})
	tokAcmeAnalytics := tokAcmeAnalyticsRes["token"].(string)

	_, tokBetaSalesRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/beta/endpoints/sales/tokens", admin, map[string]any{"name": "beta-client"})
	tokBetaSales := tokBetaSalesRes["token"].(string)

	// 7. Publish both tenants without restarting
	if code, res := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/publish", admin, map[string]any{"message": "v1"}); code != http.StatusOK {
		t.Fatalf("publish acme failed: code=%d res=%v", code, res)
	}
	if code, res := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/beta/publish", admin, map[string]any{"message": "v1"}); code != http.StatusOK {
		t.Fatalf("publish beta failed: code=%d res=%v", code, res)
	}

	// 8. Verify same-named tool isolation across tenants
	code, acmeCall := doMCP(t, client, ts.URL+"/mcp/acme/sales", tokAcmeSales, "tools/call", map[string]any{"name": "list_orders"})
	if code != http.StatusOK {
		t.Fatalf("acme tools/call status=%d body=%v", code, acmeCall)
	}
	acmeText, _ := json.Marshal(acmeCall)
	if !strings.Contains(string(acmeText), "ACME_DATA") || strings.Contains(string(acmeText), "BETA_DATA") {
		t.Fatalf("unexpected acme result: %s", acmeText)
	}

	code, betaCall := doMCP(t, client, ts.URL+"/mcp/beta/sales", tokBetaSales, "tools/call", map[string]any{"name": "list_orders"})
	if code != http.StatusOK {
		t.Fatalf("beta tools/call status=%d body=%v", code, betaCall)
	}
	betaText, _ := json.Marshal(betaCall)
	if !strings.Contains(string(betaText), "BETA_DATA") || strings.Contains(string(betaText), "ACME_DATA") {
		t.Fatalf("unexpected beta result: %s", betaText)
	}

	// 9. Verify unauthorized / cross-tenant / cross-endpoint rejections
	if code, _ := doMCP(t, client, ts.URL+"/mcp/acme/sales", "", "tools/list", map[string]any{}); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing token, got %d", code)
	}
	if code, _ := doMCP(t, client, ts.URL+"/mcp/acme/sales", tokBetaSales, "tools/list", map[string]any{}); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for cross-tenant token, got %d", code)
	}
	if code, _ := doMCP(t, client, ts.URL+"/mcp/acme/analytics", tokAcmeSales, "tools/list", map[string]any{}); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for cross-endpoint token, got %d", code)
	}
	// Cannot invoke tool belonging to another endpoint in the same tenant
	_, errToolCall := doMCP(t, client, ts.URL+"/mcp/acme/sales", tokAcmeSales, "tools/call", map[string]any{"name": "sales_kpi"})
	if errToolCall["error"] == nil {
		t.Fatalf("expected JSON-RPC error when calling tool outside endpoint group, got %v", errToolCall)
	}

	// 10. Verify MCP Apps UI Resource reading is allowed on `analytics` and BLOCKED on `sales`
	code, uiOK := doMCP(t, client, ts.URL+"/mcp/acme/analytics", tokAcmeAnalytics, "resources/read", map[string]any{"uri": "ui://kpi_card"})
	if code != http.StatusOK || !strings.Contains(mustJSON(uiOK), "Acme KPI") {
		t.Fatalf("expected analytics endpoint to read bound UI resource, code=%d res=%v", code, uiOK)
	}
	code, uiDenied := doMCP(t, client, ts.URL+"/mcp/acme/sales", tokAcmeSales, "resources/read", map[string]any{"uri": "ui://kpi_card"})
	if code == http.StatusOK || uiDenied["error"] == nil {
		t.Fatalf("expected unauthorized endpoint 'sales' to be blocked from reading ui://kpi_card, code=%d res=%v", code, uiDenied)
	}

	// 11. Verify online tool edit + hot publish + rollback without restart
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/tools", admin, map[string]any{
		"name":        "list_orders",
		"type":        "sqlite-sql",
		"sourceName":  "main_db",
		"description": "List Acme orders v2",
		"config":      map[string]any{"statement": "SELECT 'V2_UPDATED' AS marker, COUNT(*) AS cnt FROM orders"},
	}); code != http.StatusOK {
		t.Fatalf("update acme tool status=%d", code)
	}
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/publish", admin, map[string]any{"message": "v2"}); code != http.StatusOK {
		t.Fatalf("publish acme v2 status=%d", code)
	}
	code, acmeV2 := doMCP(t, client, ts.URL+"/mcp/acme/sales", tokAcmeSales, "tools/call", map[string]any{"name": "list_orders"})
	if code != http.StatusOK || !strings.Contains(mustJSON(acmeV2), "V2_UPDATED") {
		t.Fatalf("expected v2 result after hot publish, code=%d res=%v", code, acmeV2)
	}

	// Rollback to v1
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/rollback", admin, map[string]any{"version": 1}); code != http.StatusOK {
		t.Fatalf("rollback status=%d", code)
	}
	code, acmeRolledBack := doMCP(t, client, ts.URL+"/mcp/acme/sales", tokAcmeSales, "tools/call", map[string]any{"name": "list_orders"})
	if code != http.StatusOK || !strings.Contains(mustJSON(acmeRolledBack), "ACME_DATA") {
		t.Fatalf("expected v1 ACME_DATA after rollback, code=%d res=%v", code, acmeRolledBack)
	}

	// 12. Verify Phase 2 Schema introspection, SQL Tool debug, and Playground proxy
	code, schemaRes := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/tenants/acme/sources/main_db/schema", admin, nil)
	if code != http.StatusOK || schemaRes["supported"] != true || !strings.Contains(mustJSON(schemaRes), `"orders"`) {
		t.Fatalf("expected orders table in schema response, code=%d res=%v", code, schemaRes)
	}

	code, debugRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/tools/debug", admin, map[string]any{
		"name":       "ad_hoc_sum",
		"type":       "sqlite-sql",
		"sourceName": "main_db",
		"config":     map[string]any{"statement": "SELECT SUM(total) AS sum_total FROM orders"},
	})
	if code != http.StatusOK || debugRes["ok"] != true || !strings.Contains(mustJSON(debugRes), "350") {
		t.Fatalf("expected debug SQL sum 350, code=%d res=%v", code, debugRes)
	}

	code, debugRes = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/tools/debug", admin, map[string]any{
		"type": "sqlite-sql", "sourceName": "main_db",
		"config": map[string]any{
			"statement": `SELECT {{if eq .metric "double"}}2 * {{end}}?1 AS amount`,
			"templateParameters": []any{map[string]any{
				"name": "metric", "type": "string", "description": "Calculation",
				"default": "single", "allowedValues": []string{"single", "double"},
			}},
			"parameters": []any{map[string]any{
				"name": "count", "type": "integer", "description": "Value", "default": 1,
			}},
		},
		"arguments": map[string]any{"metric": "double", "count": 21},
	})
	if code != http.StatusOK || !strings.Contains(mustJSON(debugRes), `"amount":42`) {
		t.Fatalf("expected template and integer argument to yield 42, code=%d res=%v", code, debugRes)
	}

	code, pgRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/endpoints/sales/playground", admin, map[string]any{
		"jsonrpc": "2.0",
		"id":      99,
		"method":  "tools/list",
		"params":  map[string]any{},
	})
	if code != http.StatusOK || !strings.Contains(mustJSON(pgRes), `"list_orders"`) {
		t.Fatalf("expected playground tools/list to include list_orders, code=%d res=%v", code, pgRes)
	}

	// 13. Verify embedded Studio SPA and App Renderer assets are served
	uiResp, err := client.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	defer uiResp.Body.Close()
	if uiResp.StatusCode != http.StatusOK || !strings.Contains(uiResp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("expected embedded Studio HTML on /, got status=%d ct=%s", uiResp.StatusCode, uiResp.Header.Get("Content-Type"))
	}
	rendererHTML, err := web.AppRendererHTML()
	if err != nil || !strings.Contains(rendererHTML, "<!doctype html>") {
		t.Fatalf("expected embedded app-renderer HTML, err=%v", err)
	}

	// 14. Verify Phase 4 Template MCP App & YAML import
	if code, res := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/apps", admin, map[string]any{
		"name":   "orders_board",
		"uri":    "ui://orders_board",
		"type":   "template",
		"config": map[string]any{"title": "Acme Orders Board", "components": []any{map[string]any{"id": "c1", "type": "table"}}},
	}); code != http.StatusOK {
		t.Fatalf("upsert template app failed: code=%d res=%v", code, res)
	}
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/endpoints", admin, map[string]any{
		"slug":      "analytics",
		"name":      "Analytics",
		"toolNames": []string{"sales_kpi"},
		"appNames":  []string{"orders_board"},
		"authMode":  "token",
	}); code != http.StatusOK {
		t.Fatalf("update analytics endpoint status=%d", code)
	}
	if code, res := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/tenants/acme/publish", admin, map[string]any{"message": "v3-template"}); code != http.StatusOK {
		t.Fatalf("publish v3 failed: code=%d res=%v", code, res)
	}
	code, tplUI := doMCP(t, client, ts.URL+"/mcp/acme/analytics", tokAcmeAnalytics, "resources/read", map[string]any{"uri": "ui://orders_board"})
	if code != http.StatusOK || !strings.Contains(mustJSON(tplUI), "Acme Orders Board") {
		t.Fatalf("expected template app HTML with embedded config, code=%d res=%v", code, tplUI)
	}
	code, deniedTpl := doMCP(t, client, ts.URL+"/mcp/acme/sales", tokAcmeSales, "resources/read", map[string]any{"uri": "ui://orders_board"})
	if code == http.StatusOK || deniedTpl["error"] == nil {
		t.Fatalf("expected unauthorized endpoint 'sales' blocked from ui://orders_board, code=%d", code)
	}

	// Import nested YAML into Beta tenant
	yamlBody := "sources:\n  imported_db:\n    type: sqlite\n    database: " + filepath.ToSlash(betaDB) + "\ntools:\n  imported_count:\n    type: sqlite-sql\n    source: imported_db\n    description: Count orders\n    statement: SELECT COUNT(*) AS total FROM orders\n"
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tenants/beta/import-yaml", strings.NewReader(yamlBody))
	req.Header.Set("Authorization", "Bearer "+admin)
	req.Header.Set("Content-Type", "application/yaml")
	impResp, err := client.Do(req)
	if err != nil {
		t.Fatalf("import-yaml: %v", err)
	}
	defer impResp.Body.Close()
	if impResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from import-yaml, got %d", impResp.StatusCode)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
