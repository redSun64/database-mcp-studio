package runtime

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/googleapis/mcp-toolbox/internal/log"
	_ "github.com/googleapis/mcp-toolbox/internal/resources/text"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/sqlite"
	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	"github.com/googleapis/mcp-toolbox/internal/telemetry"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/sqlite/sqlitesql"
	_ "modernc.org/sqlite"
)

func createSQLiteBusinessDB(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, label TEXT); INSERT INTO items (id, label) VALUES (1, 'init');`); err != nil {
		t.Fatalf("seed db: %v", err)
	}
	_ = db.Close()
	return p
}

func TestManagerHotSwapDrainsAndClosesOldSources(t *testing.T) {
	ctx := context.Background()
	logger, err := log.NewStdLogger(nil, nil, "error")
	if err != nil {
		t.Fatalf("NewStdLogger: %v", err)
	}
	inst, err := telemetry.CreateTelemetryInstrumentation("test")
	if err != nil {
		t.Fatalf("CreateTelemetryInstrumentation: %v", err)
	}
	cipher, err := crypto.NewCipher("test-master-key")
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}

	mgr := NewManager(cipher, logger, inst)
	mgr.drainTimeout = 2 * time.Second

	db1 := createSQLiteBusinessDB(t, "v1.db")
	db2 := createSQLiteBusinessDB(t, "v2.db")

	snap1 := store.TenantSnapshot{
		Tenant: store.Tenant{ID: "t1", Slug: "acme", Name: "Acme", Status: store.TenantStatusActive},
		Sources: []store.Source{{
			Name:       "main_db",
			Type:       "sqlite",
			ConfigJSON: `{"database":` + `"` + filepath.ToSlash(db1) + `"` + `}`,
			Enabled:    true,
		}},
		Tools: []store.Tool{{
			Name:        "get_items",
			Type:        "sqlite-sql",
			SourceName:  "main_db",
			Description: "List items",
			ConfigJSON:  `{"statement":"SELECT id, label FROM items"}`,
			Enabled:     true,
		}},
		Endpoints: []store.Endpoint{{
			ID:            "e1",
			Slug:          "default",
			Name:          "Default",
			ToolNamesJSON: `["get_items"]`,
			AuthMode:      store.EndpointAuthNone,
			Enabled:       true,
		}},
	}

	rt1, err := mgr.Publish(ctx, snap1, 1)
	if err != nil {
		t.Fatalf("Publish v1: %v", err)
	}

	// Simulate an active in-flight request holding rt1.
	held, ok := mgr.Acquire("t1")
	if !ok || held != rt1 {
		t.Fatalf("Acquire v1 failed")
	}

	// Publish v2 pointing to db2; rt1's source must stay open while held.
	snap2 := snap1
	snap2.Sources = []store.Source{{
		Name:       "main_db",
		Type:       "sqlite",
		ConfigJSON: `{"database":` + `"` + filepath.ToSlash(db2) + `"` + `}`,
		Enabled:    true,
	}}
	rt2, err := mgr.Publish(ctx, snap2, 2)
	if err != nil {
		t.Fatalf("Publish v2: %v", err)
	}
	if rt2.Version != 2 {
		t.Fatalf("expected version 2, got %d", rt2.Version)
	}

	// Old source SQLiteDB should still be usable while request holds rt1.
	oldSQLDB := rt1.Sources["main_db"].(interface{ SQLiteDB() *sql.DB }).SQLiteDB()
	if err := oldSQLDB.Ping(); err != nil {
		t.Fatalf("old source closed prematurely while in-flight request active: %v", err)
	}

	// Release in-flight request and verify old source closes cleanly.
	held.Release()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := oldSQLDB.Ping(); err != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := oldSQLDB.Ping(); err == nil {
		t.Fatalf("expected old source DB pool to be closed after drain")
	}

	// Failed publish must preserve live rt2.
	badSnap := snap2
	badSnap.Tools = []store.Tool{{
		Name:        "broken_tool",
		Type:        "sqlite-sql",
		SourceName:  "missing_src",
		Description: "Broken",
		ConfigJSON:  `{"statement":"SELECT 1"}`,
		Enabled:     true,
	}}
	if _, err := mgr.Publish(ctx, badSnap, 3); err == nil {
		t.Fatalf("expected failed publish on missing source")
	}
	current, ok := mgr.Acquire("t1")
	if !ok || current.Version != 2 {
		t.Fatalf("expected live runtime to stay at v2 after failed publish")
	}
	current.Release()

	if err := mgr.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func TestBuildActivateDoesNotSwapUntilCommit(t *testing.T) {
	ctx := context.Background()
	logger, _ := log.NewStdLogger(nil, nil, "error")
	inst, err := telemetry.CreateTelemetryInstrumentation("test")
	if err != nil {
		t.Fatal(err)
	}
	cipher, _ := crypto.NewCipher("test-master-key")
	mgr := NewManager(cipher, logger, inst)
	mgr.drainTimeout = 2 * time.Second
	db1 := createSQLiteBusinessDB(t, "v1.db")
	db2 := createSQLiteBusinessDB(t, "v2.db")
	makeSnap := func(db string) store.TenantSnapshot {
		return store.TenantSnapshot{
			Tenant:    store.Tenant{ID: "t1", Slug: "acme", Name: "Acme", Status: store.TenantStatusActive},
			Sources:   []store.Source{{Name: "main_db", Type: "sqlite", ConfigJSON: `{"database":"` + filepath.ToSlash(db) + `"}`, Enabled: true}},
			Tools:     []store.Tool{{Name: "get_items", Type: "sqlite-sql", SourceName: "main_db", Description: "List", ConfigJSON: `{"statement":"SELECT id FROM items"}`, Enabled: true}},
			Endpoints: []store.Endpoint{{ID: "e1", Slug: "default", Name: "Default", ToolNamesJSON: `["get_items"]`, AuthMode: store.EndpointAuthNone, Enabled: true}},
		}
	}
	if _, err := mgr.Publish(ctx, makeSnap(db1), 1); err != nil {
		t.Fatal(err)
	}
	candidate, err := mgr.Build(ctx, makeSnap(db2))
	if err != nil {
		t.Fatalf("Build candidate: %v", err)
	}
	current, ok := mgr.Acquire("t1")
	if !ok || current.Version != 1 {
		t.Fatalf("candidate changed active runtime before Activate: ok=%v", ok)
	}
	current.Release()
	mgr.Activate(candidate, 2)
	current, ok = mgr.Acquire("t1")
	if !ok || current.Version != 2 || current != candidate {
		t.Fatalf("Activate did not swap candidate: ok=%v rt=%v", ok, current)
	}
	current.Release()

	bad, err := mgr.Build(ctx, makeSnap(db1))
	if err != nil {
		t.Fatal(err)
	}
	mgr.Discard(bad)
	current, ok = mgr.Acquire("t1")
	if !ok || current.Version != 2 {
		t.Fatal("Discard changed active runtime")
	}
	current.Release()
	if err := mgr.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}
