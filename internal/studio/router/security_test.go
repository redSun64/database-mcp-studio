package router

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	"github.com/googleapis/mcp-toolbox/internal/tools"
	"github.com/googleapis/mcp-toolbox/internal/util/parameters"
)

func TestValidateReadOnlySQL(t *testing.T) {
	allowed := []string{
		"SELECT 1",
		"select id, update_time from orders where note = 'DELETE FROM orders' -- trailing comment",
		"WITH totals AS (SELECT COUNT(*) AS c FROM orders) SELECT c FROM totals",
		"VALUES (1)",
		"SELECT {{if eq .metric \"double\"}}2 * {{end}}?1 AS amount",
		"SELECT 1;",
		"SELECT $1::text",
	}
	for _, stmt := range allowed {
		for _, dialect := range []string{"sqlite", "postgres", "mysql"} {
			if err := ValidateReadOnlySQL(dialect, stmt); err != nil {
				t.Fatalf("expected %s allowed for %s: %v", stmt, dialect, err)
			}
		}
	}
	denied := []string{
		"UPDATE orders SET total = 0",
		"DELETE FROM orders",
		"INSERT INTO orders(id) VALUES (1)",
		"REPLACE INTO orders(id) VALUES (1)",
		"CREATE TABLE x(id int)",
		"ALTER TABLE orders ADD COLUMN x int",
		"DROP TABLE orders",
		"TRUNCATE orders",
		"PRAGMA query_only = OFF",
		"ATTACH DATABASE 'x.db' AS x",
		"SELECT 1; DELETE FROM orders",
		"WITH x AS (DELETE FROM orders RETURNING id) SELECT * FROM x",
		"SELECT * FROM orders FOR UPDATE",
		"SELECT load_extension('evil')",
		"/* comment */ UPDATE orders SET total = 1",
		"-- only comment",
	}
	for _, stmt := range denied {
		if err := ValidateReadOnlySQL("sqlite", stmt); err == nil {
			t.Fatalf("expected read-only guard to reject %q", stmt)
		}
	}
	if got := sqlDialectForToolType("postgres-execute-sql"); got != "postgres" {
		t.Fatalf("sqlDialectForToolType(postgres-execute-sql)=%q", got)
	}
	if got := sqlDialectForToolType("mysql-sql"); got != "mysql" {
		t.Fatalf("sqlDialectForToolType(mysql-sql)=%q", got)
	}
	if err := ValidateReadOnlySQL("postgres", "SELECT 'unterminated"); err == nil {
		t.Fatal("expected unterminated quote to be rejected")
	}
}

func requestWithWorkspaceParam(method, path, param, slug string) *http.Request {
	req := httptest.NewRequest(method, path, nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(param, slug)
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

func TestWorkspaceKeyScopeExplicitAllowlist(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		param  string
		slug   string
		scope  string
		ok     bool
	}{
		{"workspace read", "GET", "/api/v1/workspaces/alpha", "workspace", "alpha", store.ScopeWorkspaceRead, true},
		{"tenant alias read", "GET", "/api/v1/tenants/alpha/tools", "tenant", "alpha", store.ScopeWorkspaceRead, true},
		{"schema read", "GET", "/api/v1/workspaces/alpha/sources/main_db/schema", "workspace", "alpha", store.ScopeSchemaRead, true},
		{"draft read", "GET", "/api/v1/workspaces/alpha/draft", "workspace", "alpha", store.ScopeDraftRead, true},
		{"export read", "GET", "/api/v1/workspaces/alpha/export-yaml", "workspace", "alpha", store.ScopeDraftRead, true},
		{"preview", "POST", "/api/v1/workspaces/alpha/draft?preview=true", "workspace", "alpha", store.ScopeDraftPreview, true},
		{"draft write", "POST", "/api/v1/workspaces/alpha/draft", "workspace", "alpha", store.ScopeDraftWrite, true},
		{"tool debug", "POST", "/api/v1/workspaces/alpha/tools/debug", "workspace", "alpha", store.ScopeToolDebug, true},
		{"agents denied", "GET", "/api/v1/workspaces/alpha/agents", "workspace", "alpha", "", false},
		{"tokens denied", "GET", "/api/v1/workspaces/alpha/endpoints/ep/tokens", "workspace", "alpha", "", false},
		{"deployments denied", "GET", "/api/v1/workspaces/alpha/deployments", "workspace", "alpha", "", false},
		{"audit logs denied", "GET", "/api/v1/workspaces/alpha/audit-logs", "workspace", "alpha", "", false},
		{"api keys denied", "GET", "/api/v1/workspaces/alpha/api-keys", "workspace", "alpha", "", false},
		{"source collection post denied", "POST", "/api/v1/workspaces/alpha/sources", "workspace", "alpha", "", false},
		{"import denied", "POST", "/api/v1/workspaces/alpha/import-yaml", "workspace", "alpha", "", false},
		{"publish denied", "POST", "/api/v1/workspaces/alpha/publish", "workspace", "alpha", "", false},
		{"delete denied", "DELETE", "/api/v1/workspaces/alpha/sources/main_db", "workspace", "alpha", "", false},
		{"unknown get denied", "GET", "/api/v1/workspaces/alpha/unknown", "workspace", "alpha", "", false},
		{"unknown post denied", "POST", "/api/v1/workspaces/alpha/sources/test", "workspace", "alpha", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := requestWithWorkspaceParam(tc.method, tc.path, tc.param, tc.slug)
			scope, ok := workspaceKeyScope(req)
			if ok != tc.ok || scope != tc.scope {
				t.Fatalf("got (%q,%v), want (%q,%v)", scope, ok, tc.scope, tc.ok)
			}
		})
	}
}

func TestSSESessionExpiryAndTenantShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := newSSEManager(ctx)
	m.ttl = time.Minute

	a := &sseSession{done: make(chan struct{}), tenantID: "t1", endpointSlug: "ep1", actor: "a"}
	b := &sseSession{done: make(chan struct{}), tenantID: "t2", endpointSlug: "ep2", actor: "b"}
	m.add("a", a)
	m.add("b", b)
	if _, ok := m.get("a"); !ok {
		t.Fatal("session a not found")
	}
	// Expire only a.
	m.mu.Lock()
	a.lastActive = time.Now().Add(-2 * time.Minute)
	m.mu.Unlock()
	m.expire(time.Now())
	select {
	case <-a.done:
	default:
		t.Fatal("expired session was not closed")
	}
	if _, ok := m.get("a"); ok {
		t.Fatal("expired session still returned")
	}
	if _, ok := m.get("b"); !ok {
		t.Fatal("non-expired session was removed")
	}
	// Tenant shutdown only closes that tenant's sessions.
	m.closeTenant("t2")
	select {
	case <-b.done:
	default:
		t.Fatal("tenant session was not closed")
	}
	c := &sseSession{done: make(chan struct{}), tenantID: "t3"}
	m.add("c", c)
	m.closeAll()
	select {
	case <-c.done:
	default:
		t.Fatal("closeAll did not close session")
	}
}

func TestLoginLimiterBoundsMemory(t *testing.T) {
	l := NewLoginLimiter()
	now := time.Now()
	for i := 0; i < 6000; i++ {
		l.RecordFailure(fmt.Sprintf("ip|10.0.%d.%d", i/256, i%256), now)
	}
	l.mu.Lock()
	count := len(l.attempts)
	l.mu.Unlock()
	if count > 4096 {
		t.Fatalf("login limiter grew without bound: %d entries", count)
	}
	// Expired entries are removed on access.
	l.RecordFailure("account|expired", now.Add(-11*time.Minute))
	if retry := l.RetryAfter("account|expired", now); retry != 0 {
		t.Fatalf("expired key still throttled: %v", retry)
	}
}

func TestValidateReadOnlySQLConditionalCommentsAndDialects(t *testing.T) {
	if err := ValidateReadOnlySQL("mysql", "SELECT /*!50000 1; DELETE FROM orders */"); err == nil {
		t.Fatal("expected MySQL executable conditional comment to be rejected")
	}
	if err := ValidateReadOnlySQL("mysql", "SELECT /*M!100100 1; DELETE FROM orders */"); err == nil {
		t.Fatal("expected MariaDB executable conditional comment to be rejected")
	}
	if err := ValidateReadOnlySQL("postgres", "SELECT 1 # DELETE FROM orders"); err == nil {
		t.Fatal("expected # not to hide write keywords in PostgreSQL")
	}
	if err := ValidateReadOnlySQL("mysql", "SELECT 1--x; DELETE FROM orders"); err == nil {
		t.Fatal("expected MySQL --x not to be treated as a comment and hide DELETE")
	}
}

func TestValidateReadOnlyTemplateParameters(t *testing.T) {
	valid := []any{map[string]any{
		"name": "metric", "type": "string", "default": "single",
		"allowedValues": []any{"single", "double"},
	}}
	if err := validateReadOnlyTemplateParameters(valid, "sqlite"); err != nil {
		t.Fatalf("safe whitelist template parameter rejected: %v", err)
	}
	noWhitelist := []any{map[string]any{"name": "fragment", "type": "string"}}
	if err := validateReadOnlyTemplateParameters(noWhitelist, "sqlite"); err == nil {
		t.Fatal("template parameter without allowedValues was accepted")
	}
	for _, badValue := range []string{"1; DELETE FROM orders", "'; DELETE FROM orders; --", "/*!50000 DELETE FROM orders */", "1 -- comment"} {
		bad := []any{map[string]any{
			"name": "fragment", "type": "string", "allowedValues": []any{badValue},
		}}
		if err := validateReadOnlyTemplateParameters(bad, "mysql"); err == nil {
			t.Fatalf("unsafe template value %q was accepted", badValue)
		}
	}
	if err := validateReadOnlyTemplateParameters([]any{map[string]any{
		"name": "limit", "type": "integer", "allowedValues": []any{10, 20},
	}}, "postgres"); err != nil {
		t.Fatalf("numeric whitelist template parameter rejected: %v", err)
	}
}

func TestSessionLimitsAreBounded(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := newSSEManager(ctx)
	for i := 0; i < maxSSESessions; i++ {
		if !m.add(fmt.Sprintf("s-%d", i), &sseSession{done: make(chan struct{})}) {
			t.Fatalf("add failed before reaching limit at %d", i)
		}
	}
	if m.add("overflow", &sseSession{done: make(chan struct{})}) {
		t.Fatal("SSE session limit did not reject overflow")
	}
	m.closeAll()

	h := &MCPHandler{streamSessionTTL: time.Minute, streamSessions: make(map[string]streamSession)}
	now := time.Now()
	for i := 0; i < maxStreamSessions; i++ {
		h.streamSessions[fmt.Sprintf("stream-%d", i)] = streamSession{
			tenantID: "t", endpointSlug: "e", actor: "a", expiresAt: now.Add(time.Duration(i+1) * time.Second),
		}
	}
	h.saveStreamSession("new-stream", "t", "e", "a", "2025-11-25")
	if len(h.streamSessions) > maxStreamSessions {
		t.Fatalf("stream session map exceeded limit: %d", len(h.streamSessions))
	}
	if _, ok := h.streamSessions["stream-0"]; ok {
		t.Fatal("oldest stream session was not evicted")
	}
	if _, ok := h.streamSessions["new-stream"]; !ok {
		t.Fatal("new stream session was not stored")
	}
}

func TestClientIPTrustsProxyHeadersOnlyWhenEnabled(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.RemoteAddr = "10.0.0.2:44321"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.2")

	untrusted := &APIHandler{TrustProxyHeaders: false}
	if got := untrusted.clientIP(req); got != "10.0.0.2" {
		t.Fatalf("untrusted clientIP = %q, want 10.0.0.2", got)
	}
	trusted := &APIHandler{TrustProxyHeaders: true}
	if got := trusted.clientIP(req); got != "203.0.113.9" {
		t.Fatalf("trusted clientIP = %q, want 203.0.113.9", got)
	}
}

type stubTemplateSQLConfig struct {
	tools.ToolConfig
	Statement          string
	TemplateParameters parameters.Parameters
}

func TestValidateResolvedReadOnlySQLBlocksRegexAndSplitBypass(t *testing.T) {
	// Bypass 1: regex allowedValues (".*") letting arbitrary SQL through template interpolation.
	regexCfg := stubTemplateSQLConfig{
		Statement: "SELECT {{.expr}}",
		TemplateParameters: parameters.Parameters{
			parameters.NewStringParameter("expr", "expr", parameters.WithStringAllowedValues([]any{".*"})),
		},
	}
	params := parameters.ParamValues{{Name: "expr", Value: "1; DELETE FROM orders"}}
	if err := validateResolvedReadOnlySQL("mysql-sql", regexCfg, params); err == nil {
		t.Fatal("expected resolved SQL guard to block regex allowedValues bypass")
	}

	// Bypass 2: split-keyword concatenation across two template parameters.
	splitCfg := stubTemplateSQLConfig{
		Statement: "WITH x AS ({{.a}}{{.b}} FROM orders RETURNING id) SELECT * FROM x",
		TemplateParameters: parameters.Parameters{
			parameters.NewStringParameter("a", "a", parameters.WithStringAllowedValues([]any{"DEL"})),
			parameters.NewStringParameter("b", "b", parameters.WithStringAllowedValues([]any{"ETE"})),
		},
	}
	splitParams := parameters.ParamValues{{Name: "a", Value: "DEL"}, {Name: "b", Value: "ETE"}}
	if err := validateResolvedReadOnlySQL("postgres-sql", splitCfg, splitParams); err == nil {
		t.Fatal("expected resolved SQL guard to block split-keyword concatenation")
	}

	// Dynamic *-execute-sql check.
	execParams := parameters.ParamValues{{Name: "sql", Value: "DROP TABLE orders"}}
	if err := validateResolvedReadOnlySQL("postgres-execute-sql", nil, execParams); err == nil {
		t.Fatal("expected execute-sql read-only guard to reject DROP TABLE")
	}
}

func TestClientIPIgnoresSpoofedLeftmostXFF(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.RemoteAddr = "10.0.0.2:44321"
	req.Header.Set("X-Forwarded-For", "198.51.100.99, 203.0.113.9, 10.0.0.2")

	trusted := &APIHandler{TrustProxyHeaders: true}
	if got := trusted.clientIP(req); got != "203.0.113.9" {
		t.Fatalf("trusted clientIP = %q, want 203.0.113.9 (right-most non-proxy hop)", got)
	}
}
