package router

import (
	"testing"
)

func TestMySQLDatabaseRequired(t *testing.T) {
	for _, src := range BuiltinSchemas()["sources"] {
		if src.Type == "mysql" {
			for _, field := range src.Fields {
				if field.Name == "database" && field.Required {
					return
				}
			}
		}
	}
	t.Fatal("missing required MySQL database field")
}

func TestDriverCatalog(t *testing.T) {
	schemas := BuiltinSchemas()
	drivers := map[string]int{}
	for _, s := range schemas["sources"] {
		if _, exists := drivers[s.Type]; exists || len(s.Fields) == 0 {
			t.Errorf("duplicate or empty driver %q", s.Type)
		}
		drivers[s.Type] = 0
	}
	seen := map[string]bool{}
	for _, tool := range schemas["tools"] {
		if _, ok := drivers[tool.SourceType]; !ok || seen[tool.Type] {
			t.Errorf("invalid mapping for %q to %q", tool.Type, tool.SourceType)
		}
		seen[tool.Type] = true
		drivers[tool.SourceType]++
	}
	for name, count := range drivers {
		if count == 0 {
			t.Errorf("%q has no custom tool", name)
		}
	}
	for _, name := range []string{"mysql", "postgres", "sqlite", "oracle", "http", "redis", "mongodb", "neo4j", "elasticsearch"} {
		if drivers[name] == 0 {
			t.Errorf("missing driver %q", name)
		}
	}
	for _, name := range []string{"bigquery", "spanner", "firestore", "cloudsql-postgres"} {
		if _, ok := drivers[name]; ok {
			t.Errorf("unexpected cloud driver %q", name)
		}
	}
}
