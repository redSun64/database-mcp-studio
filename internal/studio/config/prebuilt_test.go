package config_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/googleapis/mcp-toolbox/internal/sources/sqlite"
	studioconfig "github.com/googleapis/mcp-toolbox/internal/studio/config"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/sqlite/sqliteexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/sqlite/sqlitesql"
	_ "modernc.org/sqlite"
)

func TestBuiltinPrebuiltToolsAndBuildServerConfig(t *testing.T) {
	catalog := studioconfig.BuiltinPrebuiltTools()
	for _, key := range []string{"sqlite", "postgres", "mysql", "clickhouse", "mssql"} {
		list, ok := catalog[key]
		if !ok || len(list) == 0 {
			t.Fatalf("expected non-empty prebuilt tools for %q", key)
		}
		foundListTables := false
		foundViews := false
		for _, item := range list {
			if item.ToolName == "list_tables" {
				foundListTables = true
			}
			if item.ToolName == "list_views" && item.Type == key+"-list-views" && item.ReadOnly && item.Category == "schema" && item.Description != "" {
				foundViews = true
			}
		}
		if (key == "mysql" || key == "postgres") && !foundViews {
			t.Fatalf("missing view metadata for %q", key)
		}
		if !foundListTables {
			t.Fatalf("expected list_tables in prebuilt catalog for %q", key)
		}
	}

	dbPath := filepath.Join(t.TempDir(), "prebuilt.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE orders (id INTEGER PRIMARY KEY, amount INTEGER);`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	_ = db.Close()

	cfgBytes, _ := json.Marshal(map[string]any{"database": dbPath})
	pbBytes, _ := json.Marshal([]studioconfig.PrebuiltToolBinding{
		{SourceName: "sales_db", ToolName: "list_tables", Name: "list_tables"},
		{SourceName: "sales_db", ToolName: "execute_sql", Name: "execute_sql"},
	})
	snap := store.TenantSnapshot{
		Tenant: store.Tenant{ID: "t1", Slug: "acme", Name: "Acme"},
		Sources: []store.Source{
			{ID: "s1", TenantID: "t1", Name: "sales_db", Type: "sqlite", ConfigJSON: string(cfgBytes), Enabled: true},
		},
		Endpoints: []store.Endpoint{
			{
				ID:                "ep1",
				TenantID:          "t1",
				Slug:              "analytics",
				Name:              "Analytics",
				ToolNamesJSON:     "[]",
				PrebuiltToolsJSON: string(pbBytes),
				AppNamesJSON:      "[]",
				AuthMode:          "none",
				Enabled:           true,
			},
		},
	}

	srvCfg, epMetas, err := studioconfig.BuildServerConfig(context.Background(), snap, nil)
	if err != nil {
		t.Fatalf("BuildServerConfig failed: %v", err)
	}
	if _, ok := srvCfg.ToolConfigs["list_tables"]; !ok {
		t.Fatalf("expected list_tables in compiled ToolConfigs")
	}
	if _, ok := srvCfg.ToolConfigs["execute_sql"]; !ok {
		t.Fatalf("expected execute_sql in compiled ToolConfigs")
	}
	meta := epMetas["analytics"]
	if _, ok := meta.AllowedTools["list_tables"]; !ok {
		t.Fatalf("expected list_tables allowed on analytics endpoint")
	}

	yamlBytes, err := studioconfig.ExportTenantYAML(snap)
	if err != nil {
		t.Fatalf("ExportTenantYAML failed: %v", err)
	}
	if !strings.Contains(string(yamlBytes), "name: list_tables") {
		t.Fatalf("expected exported YAML to include list_tables, got:\n%s", string(yamlBytes))
	}
}
