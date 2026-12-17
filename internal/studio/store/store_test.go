package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "studio-test.db")
	db, err := Open(context.Background(), DBConfig{Driver: "sqlite", DSN: dbPath})
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}
	st := New(db)
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestStoreCRUDAndEndpointTokenIsolation(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	tA, err := st.CreateTenant(ctx, "acme", "Acme Corp")
	if err != nil {
		t.Fatalf("CreateTenant A: %v", err)
	}
	tB, err := st.CreateTenant(ctx, "beta", "Beta Corp")
	if err != nil {
		t.Fatalf("CreateTenant B: %v", err)
	}

	epA1, err := st.UpsertEndpoint(ctx, tA.ID, Endpoint{Slug: "sales", Name: "Sales", AuthMode: EndpointAuthToken, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertEndpoint A1: %v", err)
	}
	epA2, err := st.UpsertEndpoint(ctx, tA.ID, Endpoint{Slug: "finance", Name: "Finance", AuthMode: EndpointAuthToken, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertEndpoint A2: %v", err)
	}
	epB1, err := st.UpsertEndpoint(ctx, tB.ID, Endpoint{Slug: "sales", Name: "Sales", AuthMode: EndpointAuthToken, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertEndpoint B1: %v", err)
	}

	tokMeta, rawTok, err := st.CreateEndpointToken(ctx, tA.ID, epA1.ID, "ci", nil)
	if err != nil {
		t.Fatalf("CreateEndpointToken: %v", err)
	}

	// Valid for (tA, epA1)
	if _, ok, err := st.ValidateEndpointToken(ctx, tA.ID, epA1.ID, rawTok); err != nil || !ok {
		t.Fatalf("expected valid token for (tA, epA1), ok=%v, err=%v", ok, err)
	}
	// Rejected for sibling endpoint (tA, epA2)
	if _, ok, err := st.ValidateEndpointToken(ctx, tA.ID, epA2.ID, rawTok); err != nil || ok {
		t.Fatalf("expected token rejected on sibling endpoint, ok=%v, err=%v", ok, err)
	}
	// Rejected for other tenant (tB, epB1)
	if _, ok, err := st.ValidateEndpointToken(ctx, tB.ID, epB1.ID, rawTok); err != nil || ok {
		t.Fatalf("expected token rejected on other tenant, ok=%v, err=%v", ok, err)
	}

	// Revocation takes effect immediately
	if err := st.RevokeEndpointToken(ctx, tA.ID, epA1.ID, tokMeta.ID); err != nil {
		t.Fatalf("RevokeEndpointToken: %v", err)
	}
	if _, ok, err := st.ValidateEndpointToken(ctx, tA.ID, epA1.ID, rawTok); err != nil || ok {
		t.Fatalf("expected revoked token to fail validation")
	}

	// Expired token is rejected
	past := time.Now().UTC().Add(-time.Minute)
	_, expTok, err := st.CreateEndpointToken(ctx, tA.ID, epA1.ID, "expired", &past)
	if err != nil {
		t.Fatalf("CreateEndpointToken expired: %v", err)
	}
	if _, ok, err := st.ValidateEndpointToken(ctx, tA.ID, epA1.ID, expTok); err != nil || ok {
		t.Fatalf("expected expired token rejected")
	}
}

func TestMigrationsAreIdempotent(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "idempotent.db")
	for i := 0; i < 2; i++ {
		db, err := Open(ctx, DBConfig{Driver: "sqlite", DSN: dbPath})
		if err != nil {
			t.Fatalf("open #%d: %v", i+1, err)
		}
		st := New(db)
		if _, err := st.ListWorkspaceSummaries(ctx); err != nil {
			t.Fatalf("schema query #%d: %v", i+1, err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestListWorkspaceSummariesCountsAreScoped(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	a, err := st.CreateWorkspace(ctx, "alpha", "Alpha", "", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateWorkspace(ctx, "beta", "Beta", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []struct {
		tenantID, name, typ, cfg string
	}{{a.ID, "a1", "sqlite", `{}`}, {a.ID, "a2", "sqlite", `{}`}, {b.ID, "b1", "sqlite", `{}`}} {
		if _, err := st.UpsertSource(ctx, src.tenantID, Source{Name: src.name, Type: src.typ, ConfigJSON: src.cfg, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.UpsertTool(ctx, a.ID, Tool{Name: "t1", Type: "sqlite-sql", SourceName: "a1", Description: "d", ConfigJSON: `{"statement":"SELECT 1"}`, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertApp(ctx, b.ID, App{Name: "app", Type: "html", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertEndpoint(ctx, b.ID, Endpoint{Slug: "ep", Name: "EP", AuthMode: EndpointAuthToken, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	summaries, err := st.ListWorkspaceSummaries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 2 {
		t.Fatalf("expected 2 workspaces, got %d", len(summaries))
	}
	bySlug := map[string]WorkspaceCounts{}
	for _, s := range summaries {
		bySlug[s.Slug] = s.Counts
	}
	if bySlug["alpha"] != (WorkspaceCounts{Sources: 2, Tools: 1}) {
		t.Fatalf("alpha counts wrong: %+v", bySlug["alpha"])
	}
	if bySlug["beta"] != (WorkspaceCounts{Sources: 1, Apps: 1, Endpoints: 1}) {
		t.Fatalf("beta counts wrong: %+v", bySlug["beta"])
	}
}
