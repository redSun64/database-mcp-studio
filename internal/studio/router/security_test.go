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
