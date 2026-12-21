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

func TestSQLQueryMetaFields(t *testing.T) {
	want := map[string]bool{
		"mysql-sql":            false,
		"mysql-execute-sql":    true,
		"postgres-sql":         false,
		"postgres-execute-sql": true,
		"sqlite-sql":           false,
		"sqlite-execute-sql":   true,
		"mssql-sql":            false,
		"mssql-execute-sql":    true,
	}
	for _, tool := range BuiltinSchemas()["tools"] {
		if wantChart, ok := want[tool.Type]; ok {
			hasMeta := false
			hasChart := false
			hasReadOnly := false
			for _, f := range tool.Fields {
				if f.Name == "includeChartParams" {
					hasChart = true
					if f.Title != "启用显式图表参数" {
						t.Fatalf("unexpected includeChartParams label on %q: %q", tool.Type, f.Title)
					}
				}
				if f.Name == "readOnly" {
					hasReadOnly = true
					if f.Title != "强制只读 SQL 校验" {
						t.Fatalf("unexpected readOnly label on %q: %q", tool.Type, f.Title)
					}
				}
				if f.Name == "includeQueryMeta" {
					hasMeta = true
				}
			}
			if !hasMeta {
				t.Fatalf("expected includeQueryMeta field on %q", tool.Type)
			}
			if hasChart != wantChart {
				t.Fatalf("includeChartParams presence mismatch on %q: got %v want %v", tool.Type, hasChart, wantChart)
			}
			if wantChart != hasReadOnly {
				t.Fatalf("readOnly presence mismatch on %q: got %v want %v", tool.Type, hasReadOnly, wantChart)
			}
			delete(want, tool.Type)
		}
	}
	if len(want) > 0 {
		t.Fatalf("missing SQL tools in BuiltinSchemas: %+v", want)
	}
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
