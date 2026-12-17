package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/googleapis/mcp-toolbox/internal/log"
	"github.com/googleapis/mcp-toolbox/internal/studio"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

func newAuthStudio(t *testing.T, mutate func(*studio.ServerConfig)) (*studio.StudioServer, *httptest.Server, string) {
	t.Helper()
	logger, _ := log.NewStdLogger(os.Stdout, os.Stderr, "error")
	dbPath := filepath.Join(t.TempDir(), "studio.db")
	cfg := studio.ServerConfig{
		Version: "test", Address: "127.0.0.1", Port: 9199,
		DBDriver: "sqlite", DBDSN: dbPath, MasterKey: "integration-test-master-key",
	}
	if mutate != nil {
		mutate(&cfg)
	}
	srv, err := studio.NewServer(context.Background(), cfg, logger, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	if _, err := srv.Store().CreateAdmin(context.Background(), "admin", "correct-horse-battery"); err != nil {
		t.Fatal(err)
	}
	return srv, ts, dbPath
}

func sessionClient(t *testing.T, ts *httptest.Server, username, password string) (*http.Client, string) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	reqBody, _ := json.Marshal(map[string]string{"username": username, "password": password})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/login", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status=%d", resp.StatusCode)
	}
	var login struct {
		User      map[string]any `json:"user"`
		CSRFToken string         `json:"csrfToken"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&login); err != nil {
		t.Fatal(err)
	}
	if login.User["username"] != username || login.CSRFToken == "" {
		t.Fatalf("unexpected login response: %#v", login)
	}
	if strings.Contains(mustJSON(login), "password_hash") || strings.Contains(mustJSON(login), "token_hash") {
		t.Fatal("login leaked secret fields")
	}
	var sessionCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "studio_session" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" {
		t.Fatalf("unexpected session cookie: %#v", sessionCookie)
	}
	return client, login.CSRFToken
}

func sessionJSON(t *testing.T, client *http.Client, csrf, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestAdminAuthSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	srv, ts, _ := newAuthStudio(t, nil)

	if _, err := srv.Store().CreateAdmin(ctx, "admin2", "another-long-password"); err == nil {
		t.Fatal("expected duplicate super admin initialization to fail")
	}
	if _, err := srv.Store().CreateAdmin(ctx, "admin3", "short"); err == nil {
		t.Fatal("expected short password to be rejected")
	}
	if code, _ := sessionJSON(t, ts.Client(), "", http.MethodGet, ts.URL+"/api/v1/workspaces", nil); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth, got %d", code)
	}

	// Wrong password and unknown username return the same generic error.
	wrongBody, _ := json.Marshal(map[string]string{"username": "admin", "password": "wrong-password-value"})
	resp, _ := ts.Client().Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(wrongBody))
	wrongCode := resp.StatusCode
	var wrongResp map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&wrongResp)
	resp.Body.Close()
	unknownBody, _ := json.Marshal(map[string]string{"username": "nobody", "password": "wrong-password-value"})
	resp2, _ := ts.Client().Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(unknownBody))
	unknownCode := resp2.StatusCode
	var unknownResp map[string]any
	_ = json.NewDecoder(resp2.Body).Decode(&unknownResp)
	resp2.Body.Close()
	if wrongCode != http.StatusUnauthorized || unknownCode != http.StatusUnauthorized || wrongResp["error"] != unknownResp["error"] {
		t.Fatalf("login failures leaked account details: %d %v / %d %v", wrongCode, wrongResp, unknownCode, unknownResp)
	}

	client1, csrf1 := sessionClient(t, ts, "admin", "correct-horse-battery")
	client2, csrf2 := sessionClient(t, ts, "admin", "correct-horse-battery")

	if code, _ := sessionJSON(t, client1, csrf1, http.MethodGet, ts.URL+"/api/v1/auth/me", nil); code != http.StatusOK {
		t.Fatalf("me status=%d", code)
	}
	if code, _ := sessionJSON(t, client1, "", http.MethodPost, ts.URL+"/api/v1/workspaces", map[string]any{"slug": "csrf-test", "name": "CSRF"}); code != http.StatusForbidden {
		t.Fatalf("expected CSRF rejection, got %d", code)
	}
	if code, _ := sessionJSON(t, client1, csrf1, http.MethodPost, ts.URL+"/api/v1/workspaces", map[string]any{"slug": "csrf-test", "name": "CSRF"}); code != http.StatusCreated {
		t.Fatalf("expected workspace creation, got %d", code)
	}

	sessionsCode, listed := sessionJSON(t, client1, csrf1, http.MethodGet, ts.URL+"/api/v1/auth/sessions", nil)
	if sessionsCode != http.StatusOK || len(listed["items"].([]any)) != 2 {
		t.Fatalf("expected two active sessions: %d %v", sessionsCode, listed)
	}

	// Password change revokes every session.
	if code, _ := sessionJSON(t, client1, csrf1, http.MethodPost, ts.URL+"/api/v1/auth/change-password", map[string]any{
		"currentPassword": "correct-horse-battery", "newPassword": "new-correct-horse-battery",
	}); code != http.StatusNoContent {
		t.Fatalf("change password status=%d", code)
	}
	if code, _ := sessionJSON(t, client1, csrf1, http.MethodGet, ts.URL+"/api/v1/auth/me", nil); code != http.StatusUnauthorized {
		t.Fatal("old session 1 still valid after password change")
	}
	if code, _ := sessionJSON(t, client2, csrf2, http.MethodGet, ts.URL+"/api/v1/auth/me", nil); code != http.StatusUnauthorized {
		t.Fatal("old session 2 still valid after password change")
	}
	if code, _ := sessionJSON(t, ts.Client(), "", http.MethodGet, ts.URL+"/api/v1/workspaces", nil); code != http.StatusUnauthorized {
		t.Fatal("anonymous access must remain unauthorized")
	}

	// New password login and logout invalidates the session immediately.
	client3, csrf3 := sessionClient(t, ts, "admin", "new-correct-horse-battery")
	if code, _ := sessionJSON(t, client3, csrf3, http.MethodPost, ts.URL+"/api/v1/auth/logout", nil); code != http.StatusNoContent {
		t.Fatalf("logout status=%d", code)
	}
	if code, _ := sessionJSON(t, client3, csrf3, http.MethodGet, ts.URL+"/api/v1/auth/me", nil); code != http.StatusUnauthorized {
		t.Fatal("session still valid after logout")
	}

	// Expired sessions are rejected by the store.
	user, err := srv.Store().AuthenticateAdmin(ctx, "admin", "new-correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	_, hash, _ := store.GenerateSessionToken()
	if _, err := srv.Store().CreateSession(ctx, user.ID, hash, time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := srv.Store().ValidateSession(ctx, hash, time.Now().UTC(), time.Minute); err == nil {
		t.Fatal("expired session validated")
	}

	// Login throttling blocks after repeated failures.
	for i := 0; i < 5; i++ {
		body, _ := json.Marshal(map[string]string{"username": "throttle-user", "password": "wrong-password-value"})
		resp, _ := ts.Client().Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(body))
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d status=%d", i, resp.StatusCode)
		}
	}
	body, _ := json.Marshal(map[string]string{"username": "throttle-user", "password": "wrong-password-value"})
	resp3, _ := ts.Client().Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(body))
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after repeated failures, got %d", resp3.StatusCode)
	}
}

func TestWorkspaceLifecycleIsolationAndAPIKey(t *testing.T) {
	ctx := context.Background()
	_, ts, _ := newAuthStudio(t, nil)
	client, csrf := sessionClient(t, ts, "admin", "correct-horse-battery")
	api := ts.URL + "/api/v1"

	createWorkspace := func(slug, name string) {
		t.Helper()
		code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": slug, "name": name, "description": name + " desc"})
		if code != http.StatusCreated {
			t.Fatalf("create workspace %s: %d %v", slug, code, res)
		}
	}
	createWorkspace("alpha", "Alpha")
	createWorkspace("beta", "Beta")
	if code, _ := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces", map[string]any{"slug": "alpha", "name": "Dup"}); code != http.StatusConflict {
		t.Fatalf("duplicate slug status=%d", code)
	}

	dbA := seedOrdersDB(t, "alpha.db", "ALPHA_DATA")
	dbB := seedOrdersDB(t, "beta.db", "BETA_DATA")
	for _, item := range []struct {
		slug, db string
	}{{"alpha", dbA}, {"beta", dbB}} {
		base := api + "/workspaces/" + item.slug
		if code, res := sessionJSON(t, client, csrf, http.MethodPost, base+"/sources", map[string]any{
			"name": "main_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(item.db)},
		}); code != http.StatusOK {
			t.Fatalf("source %s: %d %v", item.slug, code, res)
		}
		if code, res := sessionJSON(t, client, csrf, http.MethodPost, base+"/tools", map[string]any{
			"name": "list_orders", "type": "sqlite-sql", "sourceName": "main_db", "description": item.slug,
			"config": map[string]any{"statement": "SELECT tenant_tag FROM orders ORDER BY id"},
		}); code != http.StatusOK {
			t.Fatalf("tool %s: %d %v", item.slug, code, res)
		}
		if code, res := sessionJSON(t, client, csrf, http.MethodPost, base+"/endpoints", map[string]any{
			"slug": "sales", "name": "Sales", "toolNames": []string{"list_orders"}, "authMode": "token",
		}); code != http.StatusOK {
			t.Fatalf("endpoint %s: %d %v", item.slug, code, res)
		}
	}

	// Cross-workspace binding fails immediately.
	if code, _ := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/tools", map[string]any{
		"name": "bad", "type": "sqlite-sql", "sourceName": "beta_source", "description": "bad",
		"config": map[string]any{"statement": "SELECT 1"},
	}); code != http.StatusBadRequest {
		t.Fatalf("cross-workspace source binding status=%d", code)
	}
	if code, _ := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/endpoints", map[string]any{
		"slug": "bad", "name": "Bad", "toolNames": []string{"beta_tool"}, "authMode": "token",
	}); code != http.StatusBadRequest {
		t.Fatalf("cross-workspace tool binding status=%d", code)
	}
	// Lists are isolated.
	_, alphaTools := sessionJSON(t, client, csrf, http.MethodGet, api+"/workspaces/alpha/tools", nil)
	if len(alphaTools["items"].([]any)) != 1 {
		t.Fatalf("alpha tools leaked: %v", alphaTools)
	}
	_, betaApps := sessionJSON(t, client, csrf, http.MethodGet, api+"/workspaces/beta/apps", nil)
	if len(betaApps["items"].([]any)) != 0 {
		t.Fatalf("beta apps unexpected: %v", betaApps)
	}

	// Publish and verify runtime isolation.
	for _, slug := range []string{"alpha", "beta"} {
		code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/"+slug+"/publish", map[string]any{"message": "v1"})
		if code != http.StatusOK {
			t.Fatalf("publish %s: %d %v", slug, code, res)
		}
		code, tok := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/"+slug+"/endpoints/sales/tokens", map[string]any{"name": "client"})
		if code != http.StatusCreated {
			t.Fatalf("token %s: %d %v", slug, code, tok)
		}
		url := ts.URL + "/mcp/" + slug + "/sales"
		code, call := doMCP(t, ts.Client(), url, tok["token"].(string), "tools/call", map[string]any{"name": "list_orders"})
		if code != http.StatusOK || !strings.Contains(mustJSON(call), strings.ToUpper(slug)+"_DATA") {
			t.Fatalf("MCP isolation %s: %d %v", slug, code, call)
		}
	}

	// Edit metadata without touching data.
	code, patched := sessionJSON(t, client, csrf, http.MethodPatch, api+"/workspaces/alpha", map[string]any{"name": "Alpha Renamed", "description": "updated"})
	if code != http.StatusOK || patched["name"] != "Alpha Renamed" {
		t.Fatalf("patch workspace: %d %v", code, patched)
	}
	_, alphaDetail := sessionJSON(t, client, csrf, http.MethodGet, api+"/workspaces/alpha", nil)
	if int(alphaDetail["toolCount"].(float64)) != 1 || int(alphaDetail["sourceCount"].(float64)) != 1 {
		t.Fatalf("workspace counts changed after rename: %v", alphaDetail)
	}

	// Disable stops runtime and blocks writes; enable restores runtime.
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/disable", nil); code != http.StatusOK || res["status"] != "disabled" {
		t.Fatalf("disable alpha: %d %v", code, res)
	}
	if code, _ := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/tools", map[string]any{
		"name": "blocked", "type": "sqlite-sql", "sourceName": "main_db", "description": "blocked",
		"config": map[string]any{"statement": "SELECT 1"},
	}); code != http.StatusForbidden {
		t.Fatalf("disabled workspace write status=%d", code)
	}
	code, mcpDisabled := doMCP(t, ts.Client(), ts.URL+"/mcp/alpha/sales", "", "tools/list", map[string]any{})
	if code == http.StatusOK || mcpDisabled["error"] == nil {
		t.Fatalf("disabled workspace MCP still served: %d %v", code, mcpDisabled)
	}
	if code, res := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/enable", nil); code != http.StatusOK || res["status"] != "active" {
		t.Fatalf("enable alpha: %d %v", code, res)
	}
	_, tokA := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/endpoints/sales/tokens", map[string]any{"name": "after-enable"})
	code, call := doMCP(t, ts.Client(), ts.URL+"/mcp/alpha/sales", tokA["token"].(string), "tools/call", map[string]any{"name": "list_orders"})
	if code != http.StatusOK || !strings.Contains(mustJSON(call), "ALPHA_DATA") {
		t.Fatalf("runtime not rebuilt after enable: %d %v", code, call)
	}

	// Workspace API keys: scoped, restricted to their workspace, and cannot publish/delete.
	code, keyRes := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/api-keys", map[string]any{
		"name": "coding-agent", "scopes": []string{"workspace:read", "schema:read", "draft:read", "draft:preview", "draft:write", "tool:debug"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create api key: %d %v", code, keyRes)
	}
	rawKey := keyRes["token"].(string)
	keyClient := ts.Client()
	keyGet := func(path string) (int, map[string]any) {
		return sessionJSON(t, keyClient, "", http.MethodGet, path, nil)
	}
	if code, _ := doJSON(t, keyClient, http.MethodGet, api+"/workspaces/alpha/tools", rawKey, nil); code != http.StatusOK {
		t.Fatalf("api key workspace read status=%d", code)
	}
	if code, _ := doJSON(t, keyClient, http.MethodGet, api+"/workspaces/beta/tools", rawKey, nil); code != http.StatusForbidden {
		t.Fatalf("api key cross-workspace status=%d", code)
	}
	if code, _ := doJSON(t, keyClient, http.MethodPost, api+"/workspaces/alpha/publish", rawKey, map[string]any{}); code != http.StatusForbidden {
		t.Fatalf("api key publish status=%d", code)
	}
	if code, _ := doJSON(t, keyClient, http.MethodDelete, api+"/workspaces/alpha/sources/main_db", rawKey, nil); code != http.StatusForbidden {
		t.Fatalf("api key delete source status=%d", code)
	}
	if code, _ := doJSON(t, keyClient, http.MethodPost, api+"/workspaces/alpha/sources", rawKey, map[string]any{
		"name": "evil", "type": "sqlite", "config": map[string]any{"database": "x"},
	}); code != http.StatusForbidden {
		t.Fatalf("api key source write status=%d", code)
	}

	// API key can read draft, preview and save YAML tool draft.
	code, draft := doJSON(t, keyClient, http.MethodGet, api+"/workspaces/alpha/draft", rawKey, nil)
	if code != http.StatusOK {
		t.Fatalf("api key draft read: %d %v", code, draft)
	}
	rev := draft["revision"].(string)
	edit := map[string]any{
		"baseRevision": rev,
		"yaml":         "kind: tool\nname: api_key_tool\nsource: main_db\ntype: sqlite-sql\ndescription: From API key\nstatement: SELECT 1 AS value\n",
	}
	if code, res := doJSON(t, keyClient, http.MethodPost, api+"/workspaces/alpha/draft?preview=true", rawKey, edit); code != http.StatusOK {
		t.Fatalf("api key preview: %d %v", code, res)
	}
	if code, res := doJSON(t, keyClient, http.MethodPost, api+"/workspaces/alpha/draft", rawKey, edit); code != http.StatusOK || len(res["changes"].([]any)) != 1 {
		t.Fatalf("api key save draft: %d %v", code, res)
	}
	// Agents using API keys still cannot edit source credentials.
	code, afterDraft := doJSON(t, keyClient, http.MethodGet, api+"/workspaces/alpha/draft", rawKey, nil)
	if code != http.StatusOK {
		t.Fatal(code)
	}
	evil := map[string]any{
		"baseRevision": afterDraft["revision"].(string),
		"yaml":         "kind: source\nname: main_db\ntype: sqlite\ndatabase: /tmp/evil.db\n",
	}
	if code, _ := doJSON(t, keyClient, http.MethodPost, api+"/workspaces/alpha/draft", rawKey, evil); code == http.StatusOK {
		t.Fatal("api key draft allowed source credential edit")
	}

	// A narrow key cannot read workspace metadata.
	code, narrowRes := sessionJSON(t, client, csrf, http.MethodPost, api+"/workspaces/alpha/api-keys", map[string]any{
		"name": "draft-only", "scopes": []string{"draft:read"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create narrow key: %d %v", code, narrowRes)
	}
	narrow := narrowRes["token"].(string)
	if code, _ := doJSON(t, keyClient, http.MethodGet, api+"/workspaces/alpha/draft", narrow, nil); code != http.StatusOK {
		t.Fatalf("narrow draft read status=%d", code)
	}
	if code, _ := doJSON(t, keyClient, http.MethodGet, api+"/workspaces/alpha/tools", narrow, nil); code != http.StatusForbidden {
		t.Fatalf("narrow workspace read status=%d", code)
	}
	// Revoked key is rejected immediately.
	keyID := keyRes["key"].(map[string]any)["id"].(string)
	if code, _ := sessionJSON(t, client, csrf, http.MethodDelete, api+"/workspaces/alpha/api-keys/"+keyID, nil); code != http.StatusNoContent {
		t.Fatalf("revoke api key status=%d", code)
	}
	if code, _ := doJSON(t, keyClient, http.MethodGet, api+"/workspaces/alpha/draft", rawKey, nil); code != http.StatusUnauthorized {
		t.Fatalf("revoked api key status=%d", code)
	}
	_ = keyGet
	_ = ctx
	_ = store.ScopeWorkspaceRead
}
