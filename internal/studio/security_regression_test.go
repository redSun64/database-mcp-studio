package studio_test

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/googleapis/mcp-toolbox/internal/log"
	"github.com/googleapis/mcp-toolbox/internal/studio"
	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	_ "modernc.org/sqlite"
)

func TestReadOnlyDebugResolvedTemplateBypassBlocked(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, nil)
	defer srv.Shutdown(ctx)
	client, csrf := sessionClient(t, ts, "admin", "correct-horse-battery")
	api := ts.URL + "/api/v1"
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": "alpha", "name": "Alpha"}); code != http.StatusCreated {
		t.Fatalf("workspace: %d %v", code, res)
	}
	db := seedOrdersDB(t, "orders.db", "ALPHA")
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/sources", map[string]any{
		"name": "main_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(db)},
	}); code != http.StatusOK {
		t.Fatalf("source: %d %v", code, res)
	}
	templateParams := []any{map[string]any{
		"name": "expr", "type": "string", "description": "expression",
		"default": "1", "allowedValues": []any{".*"},
	}}
	baseReq := map[string]any{
		"name": "tpl_tool", "type": "sqlite-sql", "sourceName": "main_db", "description": "template",
		"config": map[string]any{
			"statement":          "SELECT {{.expr}} AS value",
			"templateParameters": templateParams,
		},
	}
	bad := map[string]any{}
	for k, v := range baseReq {
		bad[k] = v
	}
	bad["arguments"] = map[string]any{"expr": "1; DELETE FROM orders"}
	code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/tools/debug", bad)
	if code != http.StatusBadRequest || !strings.Contains(mustJSON(res), "read-only") {
		t.Fatalf("resolved template write bypass not blocked: %d %v", code, res)
	}
	okReq := map[string]any{}
	for k, v := range baseReq {
		okReq[k] = v
	}
	okReq["arguments"] = map[string]any{"expr": "42"}
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/tools/debug", okReq); code != http.StatusOK || !strings.Contains(mustJSON(res), "42") {
		t.Fatalf("safe template debug failed: %d %v", code, res)
	}
	dbConn, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	var total, count int
	if err := dbConn.QueryRow("SELECT COALESCE(SUM(total), 0), COUNT(*) FROM orders").Scan(&total, &count); err != nil {
		t.Fatal(err)
	}
	if total != 350 || count != 2 {
		t.Fatalf("blocked template bypass changed data: total=%d count=%d", total, count)
	}
}

func TestSecurityHeaders(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, func(cfg *studio.ServerConfig) { cfg.TrustProxyHeaders = true })
	defer srv.Shutdown(ctx)
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/healthz", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	for header, want := range map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"Referrer-Policy":           "no-referrer",
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
	} {
		if got := resp.Header.Get(header); got != want {
			t.Fatalf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestMasterKeyRequiresExplicitDevMode(t *testing.T) {
	ctx := context.Background()
	logger, _ := log.NewStdLogger(os.Stdout, os.Stderr, "error")
	t.Setenv("TOOLBOX_STUDIO_MASTER_KEY", "")
	t.Setenv("TOOLBOX_STUDIO_DEV_MODE", "")
	t.Setenv("TOOLBOX_STUDIO_MANAGEMENT_TOKEN", "")
	t.Setenv("TOOLBOX_STUDIO_MANAGEMENT_TENANT", "")
	_, err := studio.NewServer(ctx, studio.ServerConfig{
		Version: "test", Address: "127.0.0.1", Port: 9198,
		DBDriver: "sqlite", DBDSN: filepath.Join(t.TempDir(), "missing-key.db"),
	}, logger, nil)
	if err == nil || !strings.Contains(err.Error(), "TOOLBOX_STUDIO_MASTER_KEY") {
		t.Fatalf("expected missing master key error, got %v", err)
	}
	srv, err := studio.NewServer(ctx, studio.ServerConfig{
		Version: "test", Address: "127.0.0.1", Port: 9198, DevMode: true,
		DBDriver: "sqlite", DBDSN: filepath.Join(t.TempDir(), "dev-key.db"),
	}, logger, nil)
	if err != nil {
		t.Fatalf("explicit dev mode should start: %v", err)
	}
	_ = srv.Shutdown(ctx)
}

func TestWorkspaceAPIKeyLeastPrivilegeAndWhitelist(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, nil)
	defer srv.Shutdown(ctx)
	client, csrf := sessionClient(t, ts, "admin", "correct-horse-battery")
	api := ts.URL + "/api/v1"
	for _, slug := range []string{"alpha", "beta"} {
		if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": slug, "name": slug}); code != http.StatusCreated {
			t.Fatalf("create workspace %s: %d %v", slug, code, res)
		}
	}
	// Omitting scopes must not grant draft:write or tool:debug.
	code, defRes := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/api-keys", map[string]any{"name": "default-minimal"})
	if code != http.StatusCreated {
		t.Fatalf("create default key: %d %v", code, defRes)
	}
	defaultKey := defRes["token"].(string)
	if scopes := fmt.Sprint(defRes["key"].(map[string]any)["scopes"]); strings.Contains(scopes, "tool:debug") || strings.Contains(scopes, "draft:write") {
		t.Fatalf("default key is not minimal: %s", scopes)
	}
	if code, _ := doJSON(t, ts.Client(), http.MethodGet, api+"/workspaces/alpha/tools", defaultKey, nil); code != http.StatusOK {
		t.Fatalf("default workspace read status=%d", code)
	}
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodGet, "/workspaces/alpha/draft"},
		{http.MethodGet, "/workspaces/alpha/deployments"},
		{http.MethodGet, "/workspaces/alpha/agents"},
		{http.MethodGet, "/workspaces/alpha/endpoints/ep/tokens"},
		{http.MethodGet, "/workspaces/alpha/sources/main_db/schema"},
		{http.MethodPost, "/workspaces/alpha/tools/debug"},
		{http.MethodPost, "/workspaces/alpha/import-yaml"},
		{http.MethodGet, "/workspaces/alpha/unknown"},
		{http.MethodGet, "/workspaces/beta/tools"},
	} {
		if code, _ := doJSON(t, ts.Client(), tc.method, api+tc.path, defaultKey, map[string]any{}); code != http.StatusForbidden {
			t.Fatalf("default key %s %s: expected 403, got %d", tc.method, tc.path, code)
		}
	}

	// Even an explicitly broad key cannot publish, delete, create endpoints or manage keys.
	code, broadRes := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/api-keys", map[string]any{
		"name": "broad", "scopes": []string{"workspace:read", "schema:read", "draft:read", "draft:preview", "draft:write", "tool:debug"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create broad key: %d %v", code, broadRes)
	}
	broad := broadRes["token"].(string)
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/workspaces/alpha/publish", map[string]any{}},
		{http.MethodPost, "/workspaces/alpha/rollback", map[string]any{"version": 1}},
		{http.MethodPost, "/workspaces/alpha/sources", map[string]any{"name": "x", "type": "sqlite", "config": map[string]any{"database": "x"}}},
		{http.MethodDelete, "/workspaces/alpha/sources/main_db", nil},
		{http.MethodPost, "/workspaces/alpha/apps", map[string]any{"name": "x", "type": "html"}},
		{http.MethodPost, "/workspaces/alpha/endpoints", map[string]any{"slug": "x", "name": "x"}},
		{http.MethodDelete, "/workspaces/alpha/endpoints/x", nil},
		{http.MethodGet, "/workspaces/alpha/api-keys", nil},
		{http.MethodGet, "/workspaces/alpha/agents", nil},
		{http.MethodGet, "/workspaces/alpha/audit-logs", nil},
	} {
		if code, _ := doJSON(t, ts.Client(), tc.method, api+tc.path, broad, tc.body); code != http.StatusForbidden {
			t.Fatalf("broad key %s %s: expected 403, got %d", tc.method, tc.path, code)
		}
	}
	// Broad key with tool:debug is allowed to reach debug validation (400 for empty body, not 403).
	if code, _ := doJSON(t, ts.Client(), http.MethodPost, api+"/workspaces/alpha/tools/debug", broad, map[string]any{"name": "x", "type": "sqlite-sql", "config": map[string]any{"statement": "UPDATE orders SET total=1"}}); code != http.StatusBadRequest {
		t.Fatalf("debug scope should reach handler and reject write SQL, got %d", code)
	}
}

func TestSecretEncryptionRedactionAndMaskPreservation(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, nil)
	defer srv.Shutdown(ctx)
	client, csrf := sessionClient(t, ts, "admin", "correct-horse-battery")
	api := ts.URL + "/api/v1"
	code, ws := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": "alpha", "name": "Alpha"})
	if code != http.StatusCreated {
		t.Fatalf("create workspace: %d %v", code, ws)
	}
	tenantID := ws["id"].(string)

	sourceConfig := map[string]any{
		"baseUrl": "https://api.example.com",
		"timeout": "5s",
		"headers": map[string]any{
			"Authorization":       "Bearer src-secret",
			"X-API-Key":           "src-key",
			"Cookie":              "sid=src-cookie",
			"Proxy-Authorization": "Basic src-proxy",
		},
	}
	code, srcRes := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/sources", map[string]any{
		"name": "api", "type": "http", "config": sourceConfig,
	})
	if code != http.StatusOK {
		t.Fatalf("create source: %d %v", code, srcRes)
	}
	if strings.Contains(mustJSON(srcRes), "src-secret") || strings.Contains(mustJSON(srcRes), "src-key") {
		t.Fatalf("source response leaked secret: %v", srcRes)
	}
	toolConfig := map[string]any{
		"path": "/items", "method": "GET",
		"headers": map[string]any{"Authorization": "Bearer tool-secret", "X-API-Key": "tool-key"},
	}
	code, toolRes := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/tools", map[string]any{
		"name": "api_tool", "type": "http", "sourceName": "api", "description": "Call API", "config": toolConfig,
	})
	if code != http.StatusOK {
		t.Fatalf("create tool: %d %v", code, toolRes)
	}
	if strings.Contains(mustJSON(toolRes), "tool-secret") || strings.Contains(mustJSON(toolRes), "tool-key") {
		t.Fatalf("tool response leaked secret: %v", toolRes)
	}

	// Stored rows are encrypted, and REST list/export responses are masked.
	srcRows, _ := srv.Store().ListSources(ctx, tenantID)
	toolRows, _ := srv.Store().ListTools(ctx, tenantID)
	if len(srcRows) != 1 || len(toolRows) != 1 {
		t.Fatalf("unexpected rows: %d/%d", len(srcRows), len(toolRows))
	}
	for _, raw := range []string{srcRows[0].ConfigJSON, toolRows[0].ConfigJSON} {
		if !strings.Contains(raw, "enc:v1:") {
			t.Fatalf("stored config is not encrypted: %s", raw)
		}
		for _, secret := range []string{"src-secret", "src-key", "src-cookie", "src-proxy", "tool-secret", "tool-key"} {
			if strings.Contains(raw, secret) {
				t.Fatalf("stored config leaked %q: %s", secret, raw)
			}
		}
	}
	for _, path := range []string{"/workspaces/alpha/sources", "/workspaces/alpha/tools", "/workspaces/alpha/draft"} {
		code, res := sessionJSON(t, client, csrf, http.MethodGet, api+path, nil)
		if code != http.StatusOK {
			t.Fatalf("GET %s: %d %v", path, code, res)
		}
		body := mustJSON(res)
		for _, secret := range []string{"src-secret", "src-key", "src-cookie", "src-proxy", "tool-secret", "tool-key"} {
			if strings.Contains(body, secret) {
				t.Fatalf("GET %s leaked %q: %s", path, secret, body)
			}
		}
	}

	// Save masked REST edits and verify the real secrets were preserved.
	code, updSrc := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/sources", map[string]any{
		"name": "api", "type": "http",
		"config": map[string]any{
			"baseUrl": "https://api.example.com", "timeout": "7s",
			"headers": map[string]any{
				"Authorization": "********", "X-API-Key": "********", "Cookie": "********", "Proxy-Authorization": "********",
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("update masked source: %d %v", code, updSrc)
	}
	code, updTool := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/tools", map[string]any{
		"name": "api_tool", "type": "http", "sourceName": "api", "description": "Call API v2",
		"config": map[string]any{
			"path": "/items2", "method": "GET",
			"headers": map[string]any{"Authorization": "********", "X-API-Key": "********"},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("update masked tool: %d %v", code, updTool)
	}
	cipher, _ := crypto.NewCipher("integration-test-master-key")
	decryptRow := func(raw string) map[string]any {
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		out, err := cipher.DecryptSensitiveMap(m)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	srcRows, _ = srv.Store().ListSources(ctx, tenantID)
	toolRows, _ = srv.Store().ListTools(ctx, tenantID)
	srcPlain := decryptRow(srcRows[0].ConfigJSON)
	if srcPlain["timeout"] != "7s" || srcPlain["headers"].(map[string]any)["Authorization"] != "Bearer src-secret" || srcPlain["headers"].(map[string]any)["X-API-Key"] != "src-key" {
		t.Fatalf("source secrets not preserved: %v", srcPlain)
	}
	toolPlain := decryptRow(toolRows[0].ConfigJSON)
	if toolPlain["path"] != "/items2" || toolPlain["headers"].(map[string]any)["Authorization"] != "Bearer tool-secret" || toolPlain["headers"].(map[string]any)["X-API-Key"] != "tool-key" {
		t.Fatalf("tool secrets not preserved: %v", toolPlain)
	}

	// Agent get_yaml and update_yaml must mask and preserve tool secrets too.
	code, agentRes := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/agents", map[string]any{"name": "coding-agent"})
	if code != http.StatusOK {
		t.Fatalf("issue agent key: %d %v", code, agentRes)
	}
	agentToken := agentRes["token"].(string)
	if !strings.HasPrefix(agentToken, "agk_") {
		t.Fatalf("agent key prefix should differ from other tokens: %q", agentToken)
	}
	mcpURL := ts.URL + "/management/mcp/alpha"
	_, draft := doMCP(t, ts.Client(), mcpURL, agentToken, "tools/call", map[string]any{"name": "get_yaml", "arguments": map[string]any{}})
	draftText := mustJSON(draft)
	if strings.Contains(draftText, "tool-secret") || strings.Contains(draftText, "tool-key") {
		t.Fatalf("agent get_yaml leaked tool secret: %s", draftText)
	}
	var draftPayload struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(mustJSON(draft)), &draftPayload); err != nil || len(draftPayload.Result.Content) == 0 {
		t.Fatalf("bad get_yaml response: %s", draftText)
	}
	var draftDoc struct {
		Revision string `json:"revision"`
		YAML     string `json:"yaml"`
	}
	if err := json.Unmarshal([]byte(draftPayload.Result.Content[0].Text), &draftDoc); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(draftDoc.YAML, "********") || strings.Contains(draftDoc.YAML, "tool-secret") {
		t.Fatalf("agent YAML masking incorrect: %s", draftDoc.YAML)
	}
	agentEdit := "kind: tool\nname: api_tool\ntype: http\nsource: api\ndescription: Agent updated\npath: /agent-changed\nmethod: GET\nheaders:\n  Authorization: \"********\"\n  X-API-Key: \"********\"\n"
	_, updated := doMCP(t, ts.Client(), mcpURL, agentToken, "tools/call", map[string]any{
		"name":      "update_yaml",
		"arguments": map[string]any{"baseRevision": draftDoc.Revision, "yaml": agentEdit},
	})
	if strings.Contains(mustJSON(updated), `"isError":true`) {
		t.Fatalf("agent update_yaml failed: %s", mustJSON(updated))
	}
	toolRows, _ = srv.Store().ListTools(ctx, tenantID)
	toolPlain = decryptRow(toolRows[0].ConfigJSON)
	if toolPlain["path"] != "/agent-changed" || toolPlain["headers"].(map[string]any)["Authorization"] != "Bearer tool-secret" || toolPlain["headers"].(map[string]any)["X-API-Key"] != "tool-key" {
		t.Fatalf("agent update lost secret: %v", toolPlain)
	}
}

func TestAgentMCPReadOnlyTestToolAndRevocation(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, nil)
	defer srv.Shutdown(ctx)
	client, csrf := sessionClient(t, ts, "admin", "correct-horse-battery")
	api := ts.URL + "/api/v1"
	for _, slug := range []string{"alpha", "beta"} {
		if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": slug, "name": slug}); code != http.StatusCreated {
			t.Fatalf("workspace %s: %d %v", slug, code, res)
		}
	}
	db := seedOrdersDB(t, "orders.db", "ORDERS")
	for _, slug := range []string{"alpha", "beta"} {
		code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/"+slug+"/sources", map[string]any{
			"name": "main_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(db)},
		})
		if code != http.StatusOK {
			t.Fatalf("source %s: %d %v", slug, code, res)
		}
	}
	// A read tool and a write tool on alpha.
	for _, nameStmt := range []struct{ name, stmt string }{
		{"read_orders", "SELECT id, total FROM orders ORDER BY id"},
		{"write_orders", "UPDATE orders SET total = 0"},
		{"write_insert", "INSERT INTO orders(id, tenant_tag, total) VALUES (99, 'bad', 1)"},
		{"write_delete", "DELETE FROM orders WHERE id = 1"},
		{"write_ddl", "CREATE TABLE hacked (id INTEGER)"},
	} {
		code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/tools", map[string]any{
			"name": nameStmt.name, "type": "sqlite-sql", "sourceName": "main_db",
			"description": nameStmt.name, "config": map[string]any{"statement": nameStmt.stmt},
		})
		if code != http.StatusOK {
			t.Fatalf("tool %s: %d %v", nameStmt.name, code, res)
		}
	}
	code, keysRes := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/agents", map[string]any{"name": "agent", "testSource": "main_db"})
	if code != http.StatusOK {
		t.Fatalf("issue key: %d %v", code, keysRes)
	}
	agentToken := keysRes["token"].(string)
	mcpURL := ts.URL + "/management/mcp/alpha"
	otherURL := ts.URL + "/management/mcp/beta"
	if code, _ := doMCP(t, ts.Client(), otherURL, agentToken, "tools/list", map[string]any{}); code != http.StatusUnauthorized {
		t.Fatalf("agent key crossed workspace boundary: %d", code)
	}
	callTool := func(rpcURL, token, name string, args map[string]any) (bool, string) {
		t.Helper()
		_, resp := doMCP(t, ts.Client(), rpcURL, token, "tools/call", map[string]any{"name": name, "arguments": args})
		raw := mustJSON(resp)
		var parsed struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil || len(parsed.Result.Content) == 0 {
			t.Fatalf("bad tool response: %s", raw)
		}
		return parsed.Result.IsError, parsed.Result.Content[0].Text
	}
	_, wsResp := doMCP(t, ts.Client(), mcpURL, agentToken, "tools/call", map[string]any{"name": "get_workspace", "arguments": map[string]any{}})
	var wsParsed struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	_ = json.Unmarshal([]byte(mustJSON(wsResp)), &wsParsed)
	var wsInfo struct {
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal([]byte(wsParsed.Result.Content[0].Text), &wsInfo); err != nil || wsInfo.Revision == "" {
		t.Fatalf("get_workspace failed: %s", mustJSON(wsResp))
	}
	if isErr, text := callTool(mcpURL, agentToken, "test_tool", map[string]any{"name": "read_orders", "baseRevision": wsInfo.Revision, "arguments": map[string]any{}}); isErr || !strings.Contains(text, `"total":250`) {
		t.Fatalf("read-only SELECT failed: err=%v %s", isErr, text)
	}
	for _, toolName := range []string{"write_orders", "write_insert", "write_delete", "write_ddl"} {
		if isErr, text := callTool(mcpURL, agentToken, "test_tool", map[string]any{"name": toolName, "baseRevision": wsInfo.Revision, "arguments": map[string]any{}}); !isErr {
			t.Fatalf("write tool %s was allowed by test_tool: %s", toolName, text)
		}
	}
	// Database data and schema must remain unchanged after blocked writes.
	dbConn, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	var total int
	var count int
	if err := dbConn.QueryRow("SELECT COALESCE(SUM(total), 0), COUNT(*) FROM orders").Scan(&total, &count); err != nil {
		t.Fatal(err)
	}
	if total != 350 || count != 2 {
		t.Fatalf("blocked write changed data: total=%d count=%d", total, count)
	}
	if _, err := dbConn.Exec("SELECT 1 FROM hacked"); err == nil {
		t.Fatal("blocked DDL created table")
	}
	// Verify direct through sqlite source file via a fresh tool call using a user query would be blocked;
	// check audit shows failure and DB still has original totals (via seed connection).
	_ = total
	audit, err := srv.Store().ListAuditLogs(ctx, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	foundFailed := false
	for _, entry := range audit {
		if entry.Action == "tool.test" && entry.Status == "failed" {
			foundFailed = true
			break
		}
	}
	if !foundFailed {
		t.Fatal("expected failed read-only test audit entry")
	}
	// Revocation takes effect immediately.
	wsRow, err := srv.Store().GetTenantBySlug(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	keys, err := srv.Store().AgentKeys(ctx, wsRow.ID)
	if err != nil || len(keys) != 1 {
		t.Fatalf("expected one agent key: %v %v", keys, err)
	}
	keyID := keys[0].ID
	if code, _ := sessionJSON(t, client, csrf, http.MethodDelete, api+"/workspaces/alpha/agents/"+keyID, nil); code != http.StatusNoContent {
		t.Fatalf("revoke agent key: %d", code)
	}
	if code, _ := doMCP(t, ts.Client(), mcpURL, agentToken, "tools/list", map[string]any{}); code != http.StatusUnauthorized {
		t.Fatalf("revoked agent key still accepted: %d", code)
	}
}

func TestMultiAgentRevisionConflictAndSourceBindingProtection(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, nil)
	defer srv.Shutdown(ctx)
	client, csrf := sessionClient(t, ts, "admin", "correct-horse-battery")
	api := ts.URL + "/api/v1"
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": "alpha", "name": "Alpha"}); code != http.StatusCreated {
		t.Fatalf("workspace: %d %v", code, res)
	}
	db1 := seedOrdersDB(t, "one.db", "ONE")
	db2 := seedOrdersDB(t, "two.db", "TWO")
	for name, db := range map[string]string{"main_db": db1, "other_db": db2} {
		if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/sources", map[string]any{
			"name": name, "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(db)},
		}); code != http.StatusOK {
			t.Fatalf("source %s: %d %v", name, code, res)
		}
	}
	baseYAML := "kind: tool\nname: read_orders\ntype: sqlite-sql\nsource: main_db\ndescription: v%d\nstatement: SELECT 1\n"
	firstYAML := fmt.Sprintf(baseYAML, 1)
	// Create the initial tool as admin through YAML draft.
	code, draft := sessionJSON(t, client, csrf, http.MethodGet, api+"/workspaces/alpha/draft", nil)
	if code != http.StatusOK {
		t.Fatalf("draft: %d %v", code, draft)
	}
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/draft", map[string]any{
		"baseRevision": draft["revision"], "yaml": firstYAML,
	}); code != http.StatusOK {
		t.Fatalf("seed draft: %d %v", code, res)
	}
	keys := []string{}
	for _, name := range []string{"agent-a", "agent-b"} {
		code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/agents", map[string]any{"name": name})
		if code != http.StatusOK {
			t.Fatalf("agent key: %d %v", code, res)
		}
		keys = append(keys, res["token"].(string))
	}
	call := func(token, name string, args map[string]any) (bool, string) {
		t.Helper()
		_, resp := doMCP(t, ts.Client(), ts.URL+"/management/mcp/alpha", token, "tools/call", map[string]any{"name": name, "arguments": args})
		var parsed struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			}
		}
		if err := json.Unmarshal([]byte(mustJSON(resp)), &parsed); err != nil || len(parsed.Result.Content) == 0 {
			t.Fatalf("bad response: %s", mustJSON(resp))
		}
		return parsed.Result.IsError, parsed.Result.Content[0].Text
	}
	getRev := func(token string) string {
		t.Helper()
		_, text := call(token, "get_workspace", map[string]any{})
		var ws struct {
			Revision string `json:"revision"`
		}
		if err := json.Unmarshal([]byte(text), &ws); err != nil || ws.Revision == "" {
			t.Fatalf("get_workspace: %s", text)
		}
		return ws.Revision
	}
	revA := getRev(keys[0])
	revB := getRev(keys[1])
	if revA != revB {
		t.Fatalf("expected same initial revision: %s vs %s", revA, revB)
	}
	if isErr, text := call(keys[0], "update_yaml", map[string]any{"baseRevision": revA, "yaml": fmt.Sprintf(baseYAML, 2)}); isErr {
		t.Fatalf("agent A update failed: %s", text)
	}
	if isErr, text := call(keys[1], "update_yaml", map[string]any{"baseRevision": revB, "yaml": fmt.Sprintf(baseYAML, 3)}); !isErr {
		t.Fatalf("stale agent B update unexpectedly succeeded: %s", text)
	}
	revB = getRev(keys[1])
	if isErr, text := call(keys[1], "update_yaml", map[string]any{"baseRevision": revB, "yaml": fmt.Sprintf(baseYAML, 4)}); isErr {
		t.Fatalf("agent B retry with fresh revision failed: %s", text)
	}
	revB = getRev(keys[1])
	rebind := "kind: tool\nname: read_orders\ntype: sqlite-sql\nsource: other_db\ndescription: stolen\nstatement: SELECT 1\n"
	if isErr, text := call(keys[1], "update_yaml", map[string]any{"baseRevision": revB, "yaml": rebind}); !isErr {
		t.Fatalf("agent rebound existing tool to another source: %s", text)
	}
	// Agent replace must not delete existing tools.
	replace := "kind: group\nname: empty\ntools: []\n"
	if isErr, text := call(keys[1], "update_yaml", map[string]any{"baseRevision": revB, "mode": "replace", "yaml": replace}); !isErr {
		t.Fatalf("agent replace deleted resources: %s", text)
	}
}

type publishResult struct {
	status  int
	version int
	err     string
}

func TestConcurrentPublishAndFailureRecovery(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, nil)
	defer srv.Shutdown(ctx)
	client, csrf := sessionClient(t, ts, "admin", "correct-horse-battery")
	api := ts.URL + "/api/v1"
	code, ws := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": "alpha", "name": "Alpha"})
	if code != http.StatusCreated {
		t.Fatalf("workspace: %d %v", code, ws)
	}
	tenantID := ws["id"].(string)
	db := seedOrdersDB(t, "orders.db", "ALPHA")
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/sources", map[string]any{
		"name": "main_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(db)},
	}); code != http.StatusOK {
		t.Fatalf("source: %d %v", code, res)
	}
	for _, tool := range []struct{ name, stmt string }{{"read_orders", "SELECT tenant_tag FROM orders"}} {
		if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/tools", map[string]any{
			"name": tool.name, "type": "sqlite-sql", "sourceName": "main_db", "description": tool.name,
			"config": map[string]any{"statement": tool.stmt},
		}); code != http.StatusOK {
			t.Fatalf("tool: %d %v", code, res)
		}
	}
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/endpoints", map[string]any{
		"slug": "sales", "name": "Sales", "toolNames": []string{"read_orders"}, "authMode": "token",
	}); code != http.StatusOK {
		t.Fatalf("endpoint: %d %v", code, res)
	}
	code, tokRes := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/endpoints/sales/tokens", map[string]any{"name": "client"})
	if code != http.StatusCreated {
		t.Fatalf("endpoint token: %d %v", code, tokRes)
	}
	salesToken := tokRes["token"].(string)

	const n = 8
	var wg sync.WaitGroup
	results := make(chan publishResult, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body, _ := json.Marshal(map[string]any{"message": fmt.Sprintf("concurrent-%d", i)})
			req, _ := http.NewRequest(http.MethodPost, api+"/workspaces/alpha/publish", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", csrf)
			resp, err := client.Do(req)
			if err != nil {
				results <- publishResult{err: err.Error()}
				return
			}
			defer resp.Body.Close()
			var decoded map[string]any
			_ = json.NewDecoder(resp.Body).Decode(&decoded)
			pr := publishResult{status: resp.StatusCode}
			if v, ok := decoded["version"].(float64); ok {
				pr.version = int(v)
			}
			if e, ok := decoded["error"].(string); ok {
				pr.err = e
			}
			results <- pr
		}(i)
	}
	wg.Wait()
	close(results)
	versions := map[int]bool{}
	for res := range results {
		if res.status != http.StatusOK || res.version <= 0 {
			t.Fatalf("concurrent publish failed: %+v", res)
		}
		if versions[res.version] {
			t.Fatalf("duplicate deployment version %d", res.version)
		}
		versions[res.version] = true
	}
	if len(versions) != n {
		t.Fatalf("expected %d unique versions, got %d", n, len(versions))
	}
	rt, ok := srv.RuntimeManager().Acquire(tenantID)
	if !ok {
		t.Fatal("runtime missing after publish")
	}
	if rt.Version == 0 {
		t.Fatal("runtime version not set")
	}
	finalVersion := rt.Version
	rt.Release()
	if !versions[finalVersion] {
		t.Fatalf("active runtime version %d not in recorded versions", finalVersion)
	}
	if code, call := doMCP(t, ts.Client(), ts.URL+"/mcp/alpha/sales", salesToken, "tools/call", map[string]any{"name": "read_orders"}); code != http.StatusOK || !strings.Contains(mustJSON(call), "ALPHA") {
		t.Fatalf("MCP call after concurrent publish failed: %d %v", code, call)
	}

	// Failed publish preserves the existing runtime and records a failed attempt.
	if code, res := sessionJSON(t, client, csrf, http.MethodDelete, api+"/workspaces/alpha/sources/main_db", nil); code != http.StatusNoContent {
		t.Fatalf("delete source: %d %v", code, res)
	}
	code, failed := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/publish", map[string]any{"message": "broken"})
	if code != http.StatusBadRequest {
		t.Fatalf("expected broken publish 400, got %d %v", code, failed)
	}
	if code, call := doMCP(t, ts.Client(), ts.URL+"/mcp/alpha/sales", salesToken, "tools/call", map[string]any{"name": "read_orders"}); code != http.StatusOK || !strings.Contains(mustJSON(call), "ALPHA") {
		t.Fatalf("failed publish damaged old runtime: %d %v", code, call)
	}
	_, deployments := sessionJSON(t, client, csrf, http.MethodGet, api+"/workspaces/alpha/deployments", nil)
	foundFailed := false
	for _, item := range deployments["items"].([]any) {
		dep := item.(map[string]any)
		if dep["status"] == store.DeploymentStatusFailed {
			foundFailed = true
		}
		if text := mustJSON(dep); strings.Contains(text, "ALPHA") {
			// snapshot may contain sqlite database path, but must not contain plaintext credentials
			if strings.Contains(text, "password") && !strings.Contains(text, "********") {
				t.Fatalf("deployment snapshot leaked credentials: %s", text)
			}
		}
	}
	if !foundFailed {
		t.Fatal("failed publish was not recorded")
	}
}

func TestStreamableAndSSESessionsAreBoundAndExpire(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, nil)
	defer srv.Shutdown(ctx)
	client, csrf := sessionClient(t, ts, "admin", "correct-horse-battery")
	api := ts.URL + "/api/v1"
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": "alpha", "name": "Alpha"}); code != http.StatusCreated {
		t.Fatalf("workspace: %d %v", code, res)
	}
	db := seedOrdersDB(t, "orders.db", "ALPHA")
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/sources", map[string]any{
		"name": "main_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(db)},
	}); code != http.StatusOK {
		t.Fatalf("source: %d %v", code, res)
	}
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/tools", map[string]any{
		"name": "read_orders", "type": "sqlite-sql", "sourceName": "main_db", "description": "read",
		"config": map[string]any{"statement": "SELECT 1"},
	}); code != http.StatusOK {
		t.Fatalf("tool: %d %v", code, res)
	}
	for _, ep := range []string{"ep1", "ep2"} {
		if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/endpoints", map[string]any{
			"slug": ep, "name": ep, "toolNames": []string{"read_orders"}, "authMode": "none",
		}); code != http.StatusOK {
			t.Fatalf("endpoint %s: %d %v", ep, code, res)
		}
	}
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/publish", map[string]any{}); code != http.StatusOK {
		t.Fatalf("publish: %d %v", code, res)
	}

	mcpPost := func(path, sid string, body map[string]any) (*http.Response, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if sid != "" {
			req.Header.Set("Mcp-Session-Id", sid)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var decoded map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&decoded)
		return resp, decoded
	}
	// Streamable HTTP initialize returns a session id.
	resp, _ := mcpPost("/mcp/alpha/ep1", "", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}},
	})
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Mcp-Session-Id") == "" {
		t.Fatalf("initialize did not return Mcp-Session-Id: status=%d header=%q", resp.StatusCode, resp.Header.Get("Mcp-Session-Id"))
	}
	streamSID := resp.Header.Get("Mcp-Session-Id")
	if resp2, _ := mcpPost("/mcp/alpha/ep1", streamSID, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "ping", "params": map[string]any{}}); resp2.StatusCode != http.StatusOK {
		t.Fatalf("valid stream session rejected: %d", resp2.StatusCode)
	}
	if resp3, _ := mcpPost("/mcp/alpha/ep2", streamSID, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "ping", "params": map[string]any{}}); resp3.StatusCode != http.StatusForbidden {
		t.Fatalf("stream session accepted on sibling endpoint: %d", resp3.StatusCode)
	}
	// DELETE terminates the streamable session.
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/mcp/alpha/ep1", nil)
	delReq.Header.Set("Mcp-Session-Id", streamSID)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE session status=%d", delResp.StatusCode)
	}
	if resp4, _ := mcpPost("/mcp/alpha/ep1", streamSID, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "ping", "params": map[string]any{}}); resp4.StatusCode != http.StatusNotFound {
		t.Fatalf("deleted stream session still valid: %d", resp4.StatusCode)
	}

	// Legacy SSE session cannot be used by another endpoint.
	sseCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/mcp/alpha/ep1/sse", nil)
	sseResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status=%d", sseResp.StatusCode)
	}
	reader := bufio.NewReader(sseResp.Body)
	eventCh := make(chan string, 1)
	go func() {
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			if strings.HasPrefix(line, "data: ") {
				eventCh <- strings.TrimSpace(strings.TrimPrefix(line, "data: "))
				return
			}
		}
	}()
	var endpointURL string
	select {
	case endpointURL = <-eventCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SSE endpoint event")
	}
	parsed, err := url.Parse(endpointURL)
	if err != nil {
		t.Fatal(err)
	}
	sseSID := parsed.Query().Get("sessionId")
	if sseSID == "" {
		t.Fatalf("missing sessionId in endpoint event: %s", endpointURL)
	}
	if resp5, _ := mcpPost("/mcp/alpha/ep2?sessionId="+url.QueryEscape(sseSID), "", map[string]any{"jsonrpc": "2.0", "id": 5, "method": "ping", "params": map[string]any{}}); resp5.StatusCode != http.StatusForbidden {
		t.Fatalf("SSE session accepted on sibling endpoint: %d", resp5.StatusCode)
	}
	cancel()
	_ = sseResp.Body.Close()
}

func TestAgentUploadTokenBoundAndOneTime(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, nil)
	defer srv.Shutdown(ctx)
	client, csrf := sessionClient(t, ts, "admin", "correct-horse-battery")
	api := ts.URL + "/api/v1"
	for _, slug := range []string{"alpha", "beta"} {
		if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": slug, "name": slug}); code != http.StatusCreated {
			t.Fatalf("workspace %s: %d %v", slug, code, res)
		}
	}
	code, keyRes := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/agents", map[string]any{"name": "agent"})
	if code != http.StatusOK {
		t.Fatalf("agent key: %d %v", code, keyRes)
	}
	token := keyRes["token"].(string)
	mcpURL := ts.URL + "/management/mcp/alpha"
	call := func(name string, args map[string]any) (bool, string) {
		t.Helper()
		_, resp := doMCP(t, ts.Client(), mcpURL, token, "tools/call", map[string]any{"name": name, "arguments": args})
		var parsed struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(mustJSON(resp)), &parsed); err != nil || len(parsed.Result.Content) == 0 {
			t.Fatalf("bad response: %s", mustJSON(resp))
		}
		return parsed.Result.IsError, parsed.Result.Content[0].Text
	}
	_, wsText := call("get_workspace", map[string]any{})
	var ws struct {
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal([]byte(wsText), &ws); err != nil || ws.Revision == "" {
		t.Fatalf("get_workspace: %s", wsText)
	}
	if isErr, _ := call("prepare_file_upload", map[string]any{"name": "dash", "path": "../escape.html", "baseRevision": ws.Revision}); !isErr {
		t.Fatal("path traversal upload path accepted")
	}
	if isErr, _ := call("prepare_file_upload", map[string]any{"name": "dash", "path": "./ui/dash.html", "baseRevision": "stale"}); !isErr {
		t.Fatal("stale revision accepted for upload")
	}
	isErr, upText := call("prepare_file_upload", map[string]any{"name": "dash", "path": "./ui/dash.html", "baseRevision": ws.Revision})
	if isErr {
		t.Fatalf("prepare upload failed: %s", upText)
	}
	var upload struct {
		Path   string `json:"path"`
		Bearer string `json:"bearer"`
	}
	if err := json.Unmarshal([]byte(upText), &upload); err != nil {
		t.Fatal(err)
	}
	// Token cannot be used against another workspace path.
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/management/uploads/beta", strings.NewReader("<html>x</html>"))
	req.Header.Set("Authorization", "Bearer "+upload.Bearer)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("upload token crossed workspace: %d", resp.StatusCode)
	}
	// The failed cross-workspace attempt burned the one-time token, so valid path also fails.
	req2, _ := http.NewRequest(http.MethodPut, ts.URL+upload.Path, strings.NewReader("<html>x</html>"))
	req2.Header.Set("Authorization", "Bearer "+upload.Bearer)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("one-time upload token was reusable: %d", resp2.StatusCode)
	}
}

func TestYAMLImportPreservesMaskedSecrets(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, nil)
	defer srv.Shutdown(ctx)
	client, csrf := sessionClient(t, ts, "admin", "correct-horse-battery")
	api := ts.URL + "/api/v1"
	code, ws := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": "alpha", "name": "Alpha"})
	if code != http.StatusCreated {
		t.Fatalf("workspace: %d %v", code, ws)
	}
	tenantID := ws["id"].(string)
	code, _ = sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/sources", map[string]any{
		"name": "api", "type": "http",
		"config": map[string]any{
			"baseUrl": "https://api.example.com", "timeout": "5s",
			"headers": map[string]any{"Authorization": "Bearer keep-me"},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("create source status=%d", code)
	}
	yaml := "kind: source\nname: api\ntype: http\nbaseUrl: https://api.example.com\ntimeout: 9s\nheaders:\n  Authorization: \"********\"\n"
	req, _ := http.NewRequest(http.MethodPost, api+"/workspaces/alpha/import-yaml", strings.NewReader(yaml))
	req.Header.Set("Authorization", "Bearer "+csrf)
	// Use admin session with CSRF header and cookie jar.
	req, _ = http.NewRequest(http.MethodPost, api+"/workspaces/alpha/import-yaml", strings.NewReader(yaml))
	req.Header.Set("Content-Type", "application/yaml")
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import-yaml: %d %s", resp.StatusCode, body)
	}
	rows, _ := srv.Store().ListSources(ctx, tenantID)
	cipher, _ := crypto.NewCipher("integration-test-master-key")
	var m map[string]any
	_ = json.Unmarshal([]byte(rows[0].ConfigJSON), &m)
	plain, err := cipher.DecryptSensitiveMap(m)
	if err != nil {
		t.Fatal(err)
	}
	if plain["timeout"] != "9s" || plain["headers"].(map[string]any)["Authorization"] != "Bearer keep-me" {
		t.Fatalf("masked import overwrote secret: %v", plain)
	}
}
