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
